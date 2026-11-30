package performer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/stashapp/stash-box/internal/config"
	"github.com/stashapp/stash-box/internal/models"
	"github.com/stashapp/stash-box/internal/queries"
)

const wikidataAPI = "https://www.wikidata.org/w/api.php"

var wikidataHTTP = &http.Client{
	Timeout: 20 * time.Second,
	Jar: func() http.CookieJar {
		jar, _ := cookiejar.New(nil)
		return jar
	}(),
	CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

type wikidataItem struct {
	Revision int64 `json:"lastrevid"`
	Missing  *string
	Labels   map[string]struct{ Value string }
	Claims   map[string]json.RawMessage
}

type wikidataClaim struct {
	Rank     string
	MainSnak struct {
		DataValue struct{ Value json.RawMessage }
	}
	Qualifiers map[string]json.RawMessage
}

type wikidataDate struct {
	Time          string
	Precision     int
	CalendarModel string
}

type birthplaceParent struct {
	qid         string
	from, until *string
	isCountry   bool
}

// dateBound keeps an uncertain part of a year or month out of the inferred relationship.
func (d wikidataDate) dateBound(start bool) (string, bool) {
	if !strings.HasSuffix(d.CalendarModel, "/Q1985727") || len(d.Time) < 11 || d.Time[0] != '+' {
		return "", false
	}
	var value string
	var layout string
	switch d.Precision {
	case 9:
		value, layout = d.Time[1:5], "2006"
	case 10:
		value, layout = d.Time[1:8], "2006-01"
	case 11:
		value, layout = d.Time[1:11], "2006-01-02"
	default:
		return "", false
	}
	date, err := time.Parse(layout, value)
	if err != nil || date.Year() == 0 {
		return "", false
	}
	if start && d.Precision == 9 {
		date = date.AddDate(1, 0, 0)
	}
	if start && d.Precision == 10 {
		date = date.AddDate(0, 1, 0)
	}
	return date.Format(time.DateOnly), true
}

func (claim wikidataClaim) bound(property string, start bool) (*string, bool) {
	raw, present := claim.Qualifiers[property]
	if !present {
		return nil, true
	}
	var values []struct {
		DataValue struct{ Value wikidataDate }
	}
	if json.Unmarshal(raw, &values) != nil || len(values) != 1 {
		return nil, false
	}
	date, ok := values[0].DataValue.Value.dateBound(start)
	return &date, ok
}

func (item wikidataItem) parents() []birthplaceParent {
	var parents []birthplaceParent
	for _, property := range []string{"P131", "P17"} {
		var claims []wikidataClaim
		if json.Unmarshal(item.Claims[property], &claims) != nil {
			continue
		}
		for _, claim := range claims {
			var target struct{ ID string }
			if json.Unmarshal(claim.MainSnak.DataValue.Value, &target) != nil {
				continue
			}
			id := target.ID
			if claim.Rank == "deprecated" || id == "" || models.ValidateBirthplaceQID(&id) != nil || len(claim.Qualifiers["P585"]) != 0 {
				continue
			}
			from, startOK := claim.bound("P580", true)
			until, endOK := claim.bound("P582", false)
			if startOK && endOK && (from == nil || until == nil || *from < *until) {
				parents = append(parents, birthplaceParent{id, from, until, property == "P17"})
			}
		}
	}
	return parents
}

func retryAfter(value string) time.Duration {
	if seconds, err := strconv.Atoi(value); err == nil && seconds >= 0 && seconds <= int((1<<63-1)/time.Second) {
		return time.Duration(seconds) * time.Second
	}
	if date, err := http.ParseTime(value); err == nil {
		return max(0, time.Until(date))
	}
	return 0
}

func fetchWikidata(ctx context.Context, ids []string) (map[string]wikidataItem, time.Duration, error) {
	params := url.Values{
		"action": {"wbgetentities"}, "ids": {strings.Join(ids, "|")}, "format": {"json"},
		"props": {"info|labels|claims"}, "redirects": {"yes"}, "languages": {"en"}, "languagefallback": {"1"}, "maxlag": {"5"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, wikidataAPI+"?"+params.Encode(), nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", config.C.WikidataUserAgent)
	if token := config.C.WikidataAccessToken; token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := wikidataHTTP.Do(req)
	if err != nil {
		return nil, time.Minute, err
	}
	defer resp.Body.Close()
	delay := retryAfter(resp.Header.Get("Retry-After"))
	if resp.StatusCode != http.StatusOK {
		return nil, max(time.Minute, delay), fmt.Errorf("wikidata returned HTTP %d", resp.StatusCode)
	}
	var result struct {
		Entities  map[string]wikidataItem
		Redirects []struct{ From, To string }
		Error     *struct{ Code string }
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&result); err != nil {
		return nil, max(time.Minute, delay), err
	}
	if result.Error != nil {
		return nil, max(time.Minute, delay), fmt.Errorf("wikidata returned %s", result.Error.Code)
	}
	for _, redirect := range result.Redirects {
		if item, ok := result.Entities[redirect.To]; ok {
			result.Entities[redirect.From] = item
		}
	}
	return result.Entities, delay, nil
}

// RefreshBirthplaces fetches at most one batch. The locked row shares the
// request budget and server-directed cooldown across workers using this DB.
func (s *Performer) RefreshBirthplaces(ctx context.Context) error {
	if strings.TrimSpace(config.C.WikidataUserAgent) == "" {
		return nil
	}
	var fetchErr error
	err := s.withTxn(func(tx *queries.Queries) error {
		db := tx.DB()
		var ready bool
		var failures int
		err := db.QueryRow(ctx, `SELECT next_request_at <= clock_timestamp(), consecutive_failures
			FROM wikidata_request_state FOR UPDATE SKIP LOCKED`).Scan(&ready, &failures)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !ready) {
			return nil
		}
		if err != nil {
			return err
		}

		rows, err := db.Query(ctx, `SELECT qid FROM birthplace_places WHERE next_fetch_at <= now()
			ORDER BY next_fetch_at, qid LIMIT 20`)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil || len(ids) == 0 {
			return err
		}

		items, delay, err := fetchWikidata(ctx, ids)
		fetchErr = err
		// Stay within the unidentified tier for anonymous requests and below
		// the lowest authenticated tier, with a single request in flight.
		spacing := 7 * time.Second
		if config.C.WikidataAccessToken != "" {
			spacing = time.Second
		}
		if fetchErr == nil {
			failures = 0
		} else {
			failures = min(failures+1, 7)
			delay = max(delay, time.Minute<<(failures-1))
		}
		_, err = db.Exec(ctx, `UPDATE wikidata_request_state
			SET next_request_at = clock_timestamp() + $1::bigint * interval '1 millisecond',
    consecutive_failures = $2`, max(spacing, delay).Milliseconds(), failures)
		if err != nil || fetchErr != nil {
			return err
		}
		// Preserve the cooldown if a cache write fails.
		if transaction, ok := db.(pgx.Tx); ok {
			nested, err := transaction.Begin(ctx)
			if err != nil {
				return err
			}
			defer func() {
				_ = nested.Rollback(ctx)
			}()
			fetchErr = storeBirthplaces(ctx, nested, ids, items)
			if fetchErr == nil {
				return nested.Commit(ctx)
			}
			return nil
		}
		return storeBirthplaces(ctx, db, ids, items)
	})
	return errors.Join(err, fetchErr)
}

func storeBirthplaces(ctx context.Context, db queries.DBTX, ids []string, items map[string]wikidataItem) error {
	var changed []string
	for _, id := range ids {
		item, ok := items[id]
		if !ok || item.Missing != nil {
			// A bad or missing QID must not starve the rest of the queue.
			if _, err := db.Exec(ctx, `UPDATE birthplace_places SET next_fetch_at = now() + interval '7 days' WHERE qid = $1`, id); err != nil {
				return err
			}
			continue
		}

		_, err := db.Exec(ctx, `UPDATE birthplace_places
			SET label = NULLIF($2, ''), revision = NULLIF($3::bigint, 0), fetched_at = now(), next_fetch_at = now() + interval '30 days'
			WHERE qid = $1`, id, item.Labels["en"].Value, item.Revision)
		if err != nil {
			return err
		}
		// Add the current links, then discard links missing from this snapshot.
		var parents, starts, ends []string
		var countries []bool
		for _, parent := range item.parents() {
			parents = append(parents, parent.qid)
			starts = append(starts, dateString(parent.from))
			ends = append(ends, dateString(parent.until))
			countries = append(countries, parent.isCountry)
		}
		if len(parents) > 0 {
			_, err = db.Exec(ctx, `INSERT INTO birthplace_places (qid)
				SELECT unnest($1::text[]) ON CONFLICT DO NOTHING`, parents)
			if err != nil {
				return err
			}
		}
		const snapshot = `SELECT qid, daterange(NULLIF(first, '')::date, NULLIF(last, '')::date) AS period, is_country
   FROM unnest($2::text[], $3::text[], $4::text[], $5::boolean[]) AS p(qid, first, last, is_country)`
		added, err := db.Exec(ctx, `INSERT INTO birthplace_parents (place_qid, parent_qid, valid_period, is_country)
   SELECT $1, qid, period, is_country FROM (`+snapshot+`) source ON CONFLICT DO NOTHING`, id, parents, starts, ends, countries)
		if err != nil {
			return err
		}
		removed, err := db.Exec(ctx, `DELETE FROM birthplace_parents p WHERE p.place_qid = $1
			AND NOT EXISTS (SELECT 1 FROM (`+snapshot+`) source
				WHERE source.qid = p.parent_qid AND source.period = p.valid_period AND source.is_country = p.is_country)`, id, parents, starts, ends, countries)
		if err != nil {
			return err
		}
		if added.RowsAffected() > 0 || removed.RowsAffected() > 0 {
			changed = append(changed, id)
		}
	}
	if len(changed) == 0 {
		return nil
	}
	return rebuildBirthplaceAncestors(ctx, db, changed)
}

func rebuildBirthplaceAncestors(ctx context.Context, db queries.DBTX, changed []string) error {
	rows, err := db.Query(ctx, `WITH RECURSIVE affected(qid) AS (
  SELECT unnest($1::text[])
  UNION
  SELECT p.place_qid FROM birthplace_parents p JOIN affected a ON p.parent_qid = a.qid
 )
 SELECT qid FROM affected`, changed)
	if err != nil {
		return err
	}
	affected, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `DELETE FROM birthplace_ancestors WHERE place_qid = ANY($1::text[])`, affected); err != nil {
		return err
	}
	// UNION deduplicates converging paths and terminates cycles. Intersections
	// only narrow ranges and use the finite set of bounds already in the graph.
	_, err = db.Exec(ctx, `WITH RECURSIVE ancestry(place_qid, ancestor_qid, valid_period, is_country) AS (
  SELECT place_qid, parent_qid, valid_period, is_country FROM birthplace_parents
  WHERE place_qid = ANY($1::text[])
  UNION
  SELECT a.place_qid, p.parent_qid, a.valid_period * p.valid_period, p.is_country
  FROM ancestry a JOIN birthplace_parents p ON p.place_qid = a.ancestor_qid
  WHERE a.valid_period && p.valid_period
 )
 INSERT INTO birthplace_ancestors (place_qid, ancestor_qid, valid_period, is_country)
 SELECT place_qid, ancestor_qid, valid_period, is_country FROM ancestry WHERE place_qid <> ancestor_qid`, affected)
	return err
}

func dateString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func (s *Performer) BirthplaceLabel(ctx context.Context, qid string) (*string, error) {
	var label *string
	err := s.queries.DB().QueryRow(ctx, `SELECT label FROM birthplace_places WHERE qid = $1`, qid).Scan(&label)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return label, err
}

func (s *Performer) BirthplaceCountry(ctx context.Context, qid string, birthdate *string) (*string, error) {
	var label *string
	err := s.queries.DB().QueryRow(ctx, `SELECT CASE WHEN count(*) = 1 THEN min(label) END
  FROM birthplace_places
  WHERE qid IN (
   SELECT ancestor_qid FROM birthplace_ancestors
   WHERE place_qid = $1 AND is_country
     AND (valid_period = daterange(NULL, NULL) OR valid_period @> birthplace_birth_period($2))
  )`, qid, birthdate).Scan(&label)
	return label, err
}

func (s *Performer) SearchBirthplaces(ctx context.Context, term string) ([]models.Birthplace, error) {
	term = strings.TrimSpace(term)
	if len(term) < 2 || len(term) > 128 {
		return []models.Birthplace{}, nil
	}
	rows, err := s.queries.DB().Query(ctx, `SELECT qid, label FROM birthplace_places
  WHERE qid = upper($1) OR strpos(lower(label), lower($1)) > 0
  ORDER BY (qid = upper($1)) DESC, (lower(label) = lower($1)) DESC NULLS LAST, label, qid
  LIMIT 20`, term)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[models.Birthplace])
}

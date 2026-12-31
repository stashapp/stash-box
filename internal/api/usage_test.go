package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/transport"
	"github.com/gofrs/uuid"
	"github.com/stashapp/stash-box/internal/auth"
	"github.com/stashapp/stash-box/internal/models"
)

func TestUsageOptIn(t *testing.T) {
	for _, settings := range []struct{ windows, limits []string }{
		{}, {[]string{}, []string{}}, {windows: []string{"1h"}}, {limits: []string{"2/m"}},
	} {
		tracker, err := newUsageTracker(settings.windows, settings.limits)
		if err != nil {
			t.Fatal(err)
		}
		if len(settings.windows)+len(settings.limits) == 0 {
			if tracker != nil {
				t.Fatal("expected tracking to be disabled")
			}
		} else if tracker == nil || len(tracker.windows) != len(settings.windows) || len(tracker.limits) != len(settings.limits) {
			t.Fatalf("unexpected tracker configuration for %+v", settings)
		}
	}
}

func TestUsageAcrossClients(t *testing.T) {
	tracker, err := newUsageTracker([]string{"1h", "24h"}, []string{"2/m", "3/h"})
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.Nil
	request := func(client string) *http.Request {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
		r.Header.Set(auth.APIKeyHeader, "key")
		r.Header.Set("User-Agent", "fallback")
		r.Header.Set("Api-User-Agent", client)
		return r.WithContext(context.WithValue(r.Context(), auth.ContextUser, &auth.AuthUser{ID: id}))
	}
	handler := tracker.middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		client := r.Header.Get("Api-User-Agent")
		if client == "" {
			client = r.UserAgent()
		}
		bucket := tracker.shards[0].users[id].clients[client][0]
		if bucket.requests != 1 || bucket.elapsed.Load() != 0 {
			t.Fatal("expected one in-flight request")
		}
	}))
	for _, header := range []string{"Api-User-Agent", "User-Agent"} {
		r := request("")
		r.Header.Set(header, "Caf\xe9")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("invalid UTF-8 in %s: got HTTP %d", header, w.Code)
		}
	}
	// Invalid identifiers must leave both quota slots available.
	for _, client := range []string{"Café", ""} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, request(client))
		if w.Code != 200 {
			t.Fatal(w.Code)
		}
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, request("stash/v1"))
	if w.Code != 429 || w.Header().Get("Retry-After") != "60" {
		t.Fatal(w.Code, w.Header())
	}
	clients := tracker.shards[0].users[id].clients
	if len(clients) != 2 || clients["Café"][0].elapsed.Load() <= 0 || clients["fallback"][0].elapsed.Load() <= 0 {
		t.Fatal("expected completed calls for both clients")
	}
}

func TestUsageIndependentWindows(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tracker, err := newUsageTracker([]string{"1m", "24h"}, []string{"2/m", "3/2m"})
		if err != nil {
			t.Fatal(err)
		}
		u := &auth.AuthUser{Name: "alice"}
		s := &tracker.shards[0]
		start := time.Now()
		first, _ := tracker.admit(u, "app")
		time.Sleep(30 * time.Second)
		second, _ := tracker.admit(u, "app")
		if first != second || first.requests != 2 {
			t.Fatal("expected a single bucket")
		}
		second.finish(time.Now().Add(-time.Second))
		if _, retry := tracker.admit(u, "app"); retry != 30*time.Second {
			t.Fatalf("short limit retry: %v", retry)
		}
		time.Sleep(30 * time.Second)
		third, retry := tracker.admit(u, "app")
		if retry != 0 || third == first {
			t.Fatal("expected admission in new minute")
		}
		first.finish(start)
		if _, retry := tracker.admit(u, "app"); retry != time.Minute {
			t.Fatalf("long limit retry: %v", retry)
		}
		check := func(window string, requests int, seconds float64) {
			t.Helper()
			r, err := tracker.queryReport(t.Context(), models.APIUsageQueryInput{Window: &window, Page: 1, PerPage: 25, Group: models.APIUsageGroupUser})
			if err != nil || r.Requests != requests || r.ProcessingTimeSeconds != seconds {
				t.Fatalf("%s: %+v, %v", window, r, err)
			}
		}
		check("1m", 3, 61)
		time.Sleep(time.Minute)
		tracker.prune()
		check("1m", 1, 0)
		check("24h", 3, 61)
		if len(s.admissions[u.ID]) != 2 {
			t.Fatal("expected oldest admission to expire at exact limit boundary")
		}
		time.Sleep(time.Minute)
		tracker.prune()
		if len(s.admissions) != 0 {
			t.Fatal("quota timestamps retained for report")
		}
		check("24h", 3, 61)
		time.Sleep(24 * time.Hour)
		tracker.prune()
		third.finish(start)
		if len(s.users) != 0 {
			t.Fatal("expired report data retained")
		}
		check("24h", 0, 0)
	})
}

func TestUsageCleanupPreservesLongerQuota(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tracker, err := newUsageTracker([]string{"1m"}, []string{"1/h"})
		if err != nil {
			t.Fatal(err)
		}
		u := &auth.AuthUser{}
		tracker.admit(u, "app")
		time.Sleep(2 * time.Minute)
		tracker.prune()
		if len(tracker.shards[0].users) != 0 {
			t.Fatal("expired usage retained for quota")
		}
		if _, retry := tracker.admit(u, "other"); retry != 58*time.Minute {
			t.Fatalf("retry: %v", retry)
		}
	})
}

func TestConcurrentUsageQuota(t *testing.T) {
	tracker, err := newUsageTracker(nil, []string{"10/h"})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var admitted atomic.Int32
	for range 100 {
		wg.Go(func() {
			if _, retry := tracker.admit(&auth.AuthUser{}, "client"); retry == 0 {
				admitted.Add(1)
			}
		})
	}
	wg.Wait()
	if tracker.shards[0].users != nil {
		t.Fatal("limit-only tracker allocated usage data")
	}
	if admitted.Load() != 10 {
		t.Fatal(admitted.Load())
	}
}

func TestConcurrentUsageReport(t *testing.T) {
	tracker, err := newUsageTracker([]string{"1h"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	input := models.APIUsageQueryInput{Group: models.APIUsageGroupUserAndUserAgent, Page: 1, PerPage: 25}
	var wg sync.WaitGroup
	for range 100 {
		wg.Go(func() {
			bucket, _ := tracker.admit(&auth.AuthUser{}, "app")
			bucket.finish(time.Now().Add(-time.Second))
			if _, err := tracker.queryReport(t.Context(), input); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	r, err := tracker.queryReport(t.Context(), input)
	if err != nil || r.Count != 1 || r.Requests != 100 || r.ProcessingTimeSeconds < 100 {
		t.Fatalf("unexpected concurrent totals: %+v, %v", r, err)
	}
	if tracker.shards[0].admissions != nil {
		t.Fatal("report-only tracker allocated quota data")
	}
}

func BenchmarkUsageAdmission(b *testing.B) {
	tracker, err := newUsageTracker(nil, []string{"1000/m", "10000/h"})
	if err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if len(tracker.shards[0].admissions[uuid.Nil]) == 999 {
			tracker.shards[0].admissions[uuid.Nil] = tracker.shards[0].admissions[uuid.Nil][:0]
		}
		tracker.admit(&auth.AuthUser{}, "benchmark-client")
	}
}

func BenchmarkUsageReport(b *testing.B) {
	tracker, err := newUsageTracker([]string{"24h"}, nil)
	if err != nil {
		b.Fatal(err)
	}
	// Keep the result to one row to isolate the cost of scanning requests.
	const users, callsPerUser = 100, 10_000
	for i := range users {
		user := &auth.AuthUser{ID: uuid.UUID{byte(i)}}
		for range callsPerUser {
			tracker.admit(user, "Client/1.0")
		}
	}
	input := models.APIUsageQueryInput{Group: models.APIUsageGroupUserAgent, Page: 1, PerPage: 25}
	b.ReportAllocs()
	for b.Loop() {
		report, err := tracker.queryReport(b.Context(), input)
		if err != nil {
			b.Fatal(err)
		}
		if report.Requests != users*callsPerUser || report.Count != 1 {
			b.Fatalf("unexpected totals: %d requests, %d rows", report.Requests, report.Count)
		}
	}
}

func BenchmarkUsageReportDistinctClients(b *testing.B) {
	tracker, err := newUsageTracker([]string{"24h"}, nil)
	if err != nil {
		b.Fatal(err)
	}
	const clients = 100_000
	user := &auth.AuthUser{}
	for i := range clients {
		tracker.admit(user, "client-"+strconv.Itoa(i))
	}
	input := models.APIUsageQueryInput{Group: models.APIUsageGroupUserAndUserAgent, Page: 1, PerPage: 25}
	b.ReportAllocs()
	for b.Loop() {
		report, err := tracker.queryReport(b.Context(), input)
		if err != nil {
			b.Fatal(err)
		}
		if report.Count != clients || len(report.Rows) != input.PerPage {
			b.Fatal("unexpected client page")
		}
	}
}

func TestAdminUsageReport(t *testing.T) {
	tracker, err := newUsageTracker([]string{"1h", "24h"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	alice := &auth.AuthUser{Name: "alice"}
	bob := &auth.AuthUser{ID: uuid.Must(uuid.NewV4()), Name: "bob"}
	bucket, _ := tracker.admit(alice, "Old")
	bucket.finish(time.Now().Add(-time.Second))
	tracker.started = tracker.started.Add(-2 * time.Hour)
	for _, user := range []*auth.AuthUser{alice, bob} {
		bucket, _ := tracker.admit(user, "Shared")
		bucket.finish(time.Now().Add(-time.Second))
	}
	tracker.admit(bob, "Other")

	resolver := &Resolver{usage: tracker}
	server := handler.New(models.NewExecutableSchema(models.Config{
		Resolvers:  resolver,
		Directives: models.DirectiveRoot{HasRole: HasRoleDirective},
	}))
	server.AddTransport(transport.POST{})
	query := func(input string, roles ...models.RoleEnum) (*models.APIUsageReport, bool) {
		t.Helper()
		body := `{"query":"{ queryApiUsage(input: {` + input + `}) { enabled windows window page count requests processing_time_seconds rows { user_id username user_agent requests } } }"}`
		ctx := context.WithValue(t.Context(), auth.ContextUser, alice)
		ctx = context.WithValue(ctx, auth.ContextRoles, roles)
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/graphql", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		server.ServeHTTP(w, req)
		var result struct {
			Data   struct{ QueryAPIUsage *models.APIUsageReport }
			Errors []json.RawMessage
		}
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatalf("decode report: %v (%s)", err, w.Body.String())
		}
		return result.Data.QueryAPIUsage, len(result.Errors) > 0
	}
	if report, failed := query(""); !failed || report != nil {
		t.Fatalf("non-admin received %+v", report)
	}
	admin := models.RoleEnumAdmin
	first, failed := query("group: USER_AGENT, per_page: 1", admin)
	if failed || first == nil || first.Window == nil || *first.Window != "1h" || first.Count != 2 || first.Requests != 3 || first.ProcessingTimeSeconds < 2 || len(first.Rows) != 1 || first.Rows[0].UserAgent != "Shared" || first.Rows[0].Requests != 2 {
		t.Fatalf("first page: %+v", first)
	}
	second, failed := query("group: USER_AGENT, page: 2, per_page: 1", admin)
	if failed || second == nil || second.Page != 2 || second.Requests != 3 || len(second.Rows) != 1 || second.Rows[0].UserAgent != "Other" {
		t.Fatalf("second page: %+v", second)
	}
	filtered, failed := query(`group: USER, user_agent: \"shared\", user: \"BOB\"`, admin)
	if failed || filtered == nil || filtered.Requests != 1 || len(filtered.Rows) != 1 || filtered.Rows[0].Username != "bob" {
		t.Fatalf("filtered report: %+v", filtered)
	}
	day, failed := query(`window: \"24h\"`, admin)
	if failed || day == nil || day.Requests != 4 {
		t.Fatalf("24h report: %+v", day)
	}
	resolver.usage = nil
	disabled, failed := query("", admin)
	if failed || disabled == nil || disabled.Enabled || len(disabled.Windows) != 0 {
		t.Fatalf("disabled report: %+v", disabled)
	}
}

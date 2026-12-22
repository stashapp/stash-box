package api

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/gofrs/uuid"
	"github.com/stashapp/stash-box/internal/models"
)

func (t *usageTracker) queryReport(ctx context.Context, input models.APIUsageQueryInput) (*models.APIUsageReport, error) {
	report := &models.APIUsageReport{Windows: []string{}, Rows: []models.APIUsageRow{}, Page: 1}
	if t == nil || len(t.windows) == 0 {
		return report, nil
	}
	if input.Page < 1 || input.PerPage < 1 || input.PerPage > 100 {
		return nil, fmt.Errorf("page must be positive and per_page must be between 1 and 100")
	}

	report.Enabled = true
	for window := range t.windows {
		report.Windows = append(report.Windows, window)
	}
	slices.SortFunc(report.Windows, func(a, b string) int {
		return cmp.Or(cmp.Compare(t.windows[a], t.windows[b]), strings.Compare(a, b))
	})
	window := report.Windows[0]
	if input.Window != nil {
		window = *input.Window
	}
	duration, ok := t.windows[window]
	if !ok {
		return nil, fmt.Errorf("unknown API usage window %q", window)
	}
	report.Window = &window

	userFilter, agentFilter := normalizeUsageFilter(input.User), normalizeUsageFilter(input.UserAgent)
	type rowKey struct{ user, agent string }
	grouped := make(map[rowKey]models.APIUsageRow)
	now := time.Since(t.started)
	var totalTime time.Duration
	// Each user's calls are fully aggregated before the next snapshot.
	var calls []apiCall
	for i := range t.shards {
		shard := &t.shards[i]
		shard.Lock()
		ids := make([]uuid.UUID, 0, len(shard.users))
		for id := range shard.users {
			ids = append(ids, id)
		}
		shard.Unlock()

		for _, id := range ids {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			userID := id.String()
			var username string
			username, calls = shard.snapshot(id, now-duration, now, userID, userFilter, calls)
			for _, call := range calls {
				agent := call.client.Value()
				if agentFilter != "" && !strings.Contains(strings.ToLower(agent), agentFilter) {
					continue
				}
				key := rowKey{user: userID, agent: agent}
				if input.Group == models.APIUsageGroupUser {
					key.agent = ""
				}
				if input.Group == models.APIUsageGroupUserAgent {
					key.user = ""
				}
				row := grouped[key]
				row.UserID, row.UserAgent = key.user, key.agent
				if key.user != "" {
					row.Username = username
				}
				row.Requests++
				row.ProcessingTimeSeconds += call.elapsed.Seconds()
				grouped[key] = row
				report.Requests++
				totalTime += call.elapsed
			}
		}
	}

	rows := make([]models.APIUsageRow, 0, len(grouped))
	for _, row := range grouped {
		rows = append(rows, row)
	}
	slices.SortFunc(rows, func(a, b models.APIUsageRow) int {
		return cmp.Or(cmp.Compare(b.Requests, a.Requests), strings.Compare(a.UserID, b.UserID), strings.Compare(a.UserAgent, b.UserAgent))
	})
	report.Count = len(rows)
	report.ProcessingTimeSeconds = totalTime.Seconds()
	report.Page = min(input.Page, max(1, (len(rows)+input.PerPage-1)/input.PerPage))
	start := (report.Page - 1) * input.PerPage
	report.Rows = rows[start:min(start+input.PerPage, len(rows))]
	return report, nil
}

func normalizeUsageFilter(filter *string) string {
	if filter == nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(*filter))
}

func (s *usageShard) snapshot(id uuid.UUID, cutoff, now time.Duration, userID, filter string, scratch []apiCall) (string, []apiCall) {
	scratch = scratch[:0]
	s.Lock()
	defer s.Unlock()
	name := s.names[id]
	if filter != "" && !strings.Contains(strings.ToLower(name), filter) && !strings.Contains(userID, filter) {
		return name, scratch
	}
	calls := s.users[id]
	first := sort.Search(len(calls), func(i int) bool { return calls[i].at > cutoff })
	last := first + sort.Search(len(calls)-first, func(i int) bool { return calls[first+i].at > now })
	return name, append(scratch, calls[first:last]...)
}

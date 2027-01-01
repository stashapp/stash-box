package usage

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gofrs/uuid"
)

type Group int

const (
	GroupUserAndUserAgent Group = iota
	GroupUser
	GroupUserAgent
)

type Query struct {
	Window, User, UserAgent *string
	Group                   Group
	Page, PerPage           int
}

type Report struct {
	Enabled               bool
	Windows               []string
	Window                *string
	Page, Count, Requests int
	ProcessingTime        time.Duration
	Rows                  []Row
}

type Row struct {
	UserID, Username, UserAgent string
	Requests                    int
	ProcessingTime              time.Duration
}

func (t *Tracker) Report(ctx context.Context, input Query) (*Report, error) {
	report := &Report{Windows: []string{}, Rows: []Row{}, Page: 1}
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
	rows := make([]Row, 0)
	groups := make(map[string]int)
	now := time.Since(t.started)

	var clients []clientUsage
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
			username, clients = shard.snapshot(id, now-duration, userID, userFilter, clients)
			if input.Group == GroupUserAndUserAgent && agentFilter == "" {
				rows = slices.Grow(rows, len(clients))
			}
			for _, client := range clients {
				agent := client.agent
				if agentFilter != "" && !strings.Contains(strings.ToLower(agent), agentFilter) {
					continue
				}
				// Each snapshot already has one total per user/client pair.
				row := Row{
					UserID: userID, Username: username, UserAgent: agent,
					Requests:       client.requests,
					ProcessingTime: client.elapsed,
				}
				report.Requests += client.requests
				report.ProcessingTime += client.elapsed
				var key string
				switch input.Group {
				case GroupUser:
					key = userID
					row.UserAgent = ""
				case GroupUserAgent:
					key = agent
					row.UserID, row.Username = "", ""
				default:
					rows = append(rows, row)
					continue
				}
				if index, ok := groups[key]; ok {
					rows[index].Requests += row.Requests
					rows[index].ProcessingTime += row.ProcessingTime
				} else {
					groups[key] = len(rows)
					rows = append(rows, row)
				}
			}
		}
	}

	slices.SortFunc(rows, func(a, b Row) int {
		return cmp.Or(cmp.Compare(b.Requests, a.Requests), strings.Compare(a.UserID, b.UserID), strings.Compare(a.UserAgent, b.UserAgent))
	})
	report.Count = len(rows)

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

type clientUsage struct {
	agent    string
	requests int
	elapsed  time.Duration
}

func (s *shard) snapshot(id uuid.UUID, cutoff time.Duration, userID, filter string, scratch []clientUsage) (string, []clientUsage) {
	scratch = scratch[:0]
	s.Lock()
	defer s.Unlock()
	u := s.users[id]
	if u == nil || (filter != "" && !strings.Contains(strings.ToLower(u.name), filter) && !strings.Contains(userID, filter)) {
		return "", scratch
	}
	scratch = slices.Grow(scratch, len(u.clients))
	for agent, buckets := range u.clients {
		client := clientUsage{agent: agent}
		for _, b := range recentBuckets(buckets, cutoff) {
			client.requests += b.requests
			client.elapsed += time.Duration(b.elapsed.Load())
		}
		if client.requests > 0 {
			scratch = append(scratch, client)
		}
	}
	return u.name, scratch
}

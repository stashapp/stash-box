package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unique"

	"github.com/gofrs/uuid"
	"github.com/stashapp/stash-box/internal/auth"
)

type quota struct {
	count  int
	period time.Duration
}
type apiCall struct {
	sequence uint64
	elapsed  time.Duration
	at       time.Duration // monotonic elapsed time since tracker startup
	client   unique.Handle[string]
}
type usageShard struct {
	sync.Mutex
	sequence uint64
	users    map[uuid.UUID][]apiCall
	names    map[uuid.UUID]string
}
type usageTracker struct {
	started   time.Time
	windows   map[string]time.Duration
	limits    []quota
	retention time.Duration
	shards    [64]usageShard
}

func newUsageTracker(windows, limits []string) (*usageTracker, error) {
	if len(windows) == 0 && len(limits) == 0 {
		return nil, nil
	}
	t := &usageTracker{started: time.Now(), windows: make(map[string]time.Duration)}
	for _, label := range windows {
		d, err := time.ParseDuration(label)
		if err != nil || d <= 0 {
			return nil, fmt.Errorf("invalid api_usage_windows entry %q", label)
		}
		t.windows[label] = d
		t.retention = max(t.retention, d)
	}
	for _, label := range limits {
		n, p, _ := strings.Cut(label, "/")
		count, err := strconv.Atoi(n)
		switch p {
		case "s", "m", "h":
			p = "1" + p
		}
		d, e := time.ParseDuration(p)
		if err != nil || e != nil || count < 1 || d <= 0 {
			return nil, fmt.Errorf("invalid api_rate_limits entry %q", label)
		}
		t.limits = append(t.limits, quota{count, d})
		t.retention = max(t.retention, d)
	}
	for i := range t.shards {
		t.shards[i].users = make(map[uuid.UUID][]apiCall)
		if len(t.windows) > 0 {
			t.shards[i].names = make(map[uuid.UUID]string)
		}
	}
	return t, nil
}

// Calls stay in admission order because the shard lock also protects the clock read.
func (t *usageTracker) admit(user *auth.AuthUser, client string) (uint64, time.Duration) {
	id := user.ID
	s := &t.shards[id[0]%64]
	s.Lock()
	defer s.Unlock()
	now := time.Since(t.started)
	calls := s.users[id]
	var retry time.Duration
	for _, q := range t.limits {
		if i := len(calls) - q.count; i >= 0 {
			retry = max(retry, q.period-(now-calls[i].at))
		}
	}
	if retry > 0 {
		return 0, retry
	}
	if s.names != nil {
		s.names[id] = user.Name
	}
	s.sequence++
	s.users[id] = append(calls, apiCall{sequence: s.sequence, at: now, client: unique.Make(client)})
	return s.sequence, 0
}

// Locate the original admission even if calls have completed out of order or
// cleanup has removed older entries while the handler was running.
func (t *usageTracker) finish(id uuid.UUID, sequence uint64, start time.Time) {
	elapsed := time.Since(start)
	s := &t.shards[id[0]%64]
	s.Lock()
	defer s.Unlock()
	calls := s.users[id]
	i := sort.Search(len(calls), func(i int) bool { return calls[i].sequence >= sequence })
	if i < len(calls) && calls[i].sequence == sequence {
		calls[i].elapsed = elapsed
	}
}

func (t *usageTracker) cleanup() {
	ticker := time.NewTicker(time.Minute)
	for range ticker.C {
		for i := range t.shards {
			s := &t.shards[i]
			s.Lock()
			cutoff := time.Since(t.started) - t.retention
			for id, calls := range s.users {
				first := sort.Search(len(calls), func(i int) bool { return calls[i].at > cutoff })
				if first == len(calls) {
					delete(s.users, id)
					delete(s.names, id)
				} else if first > 0 {
					clear(calls[:first])
					s.users[id] = calls[first:]
				}
			}
			s.Unlock()
		}
	}
}

func (t *usageTracker) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u := auth.GetCurrentUser(r.Context()); u != nil && r.Header.Get(auth.APIKeyHeader) != "" {
			client := strings.TrimSpace(r.Header.Get("Api-User-Agent"))
			if client == "" {
				client = strings.TrimSpace(r.UserAgent())
			}
			if len(client) == 0 || len(client) > 512 {
				http.Error(w, "Provide a client identifier of 1 to 512 bytes in Api-User-Agent or User-Agent", http.StatusBadRequest)
				return
			}
			sequence, retry := t.admit(u, client)
			if retry > 0 {
				seconds := int64((retry-1)/time.Second) + 1
				w.Header().Set("Retry-After", strconv.FormatInt(seconds, 10))
				http.Error(w, "API rate limit exceeded", http.StatusTooManyRequests)
				return
			}
			if len(t.windows) > 0 {
				defer t.finish(u.ID, sequence, time.Now())
			}
		}
		next.ServeHTTP(w, r)
	})
}

type windowUsage struct {
	ProcessingTimeNS       time.Duration            `json:"processing_time_ns"`
	ClientProcessingTimeNS map[string]time.Duration `json:"client_processing_time_ns"`
	Total                  int                      `json:"total"`
	Clients                map[string]int           `json:"clients"`
}

func (t *usageTracker) report(w http.ResponseWriter, r *http.Request) {
	u := auth.GetCurrentUser(r.Context())
	if u == nil {
		http.Error(w, "Authentication required", http.StatusUnauthorized)
		return
	}
	s := &t.shards[u.ID[0]%64]
	s.Lock()
	now := time.Since(t.started)
	calls := append([]apiCall(nil), s.users[u.ID]...)
	s.Unlock()
	result := make(map[string]windowUsage)
	for label, d := range t.windows {
		cutoff := now - d
		usage := windowUsage{Clients: make(map[string]int), ClientProcessingTimeNS: make(map[string]time.Duration)}
		for i := len(calls) - 1; i >= 0 && calls[i].at > cutoff; i-- {
			usage.Total++
			client := calls[i].client.Value()
			usage.Clients[client]++
			usage.ClientProcessingTimeNS[client] += calls[i].elapsed
			usage.ProcessingTimeNS += calls[i].elapsed
		}
		result[label] = usage
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(result)
}

type adminUsageRow struct {
	UserID           uuid.UUID     `json:"user_id"`
	Username         string        `json:"username"`
	UserAgent        string        `json:"user_agent"`
	Requests         int           `json:"requests"`
	ProcessingTimeNS time.Duration `json:"processing_time_ns"`
}

func (t *usageTracker) adminReport(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if auth.GetCurrentUser(r.Context()) == nil {
		http.Error(w, "Authentication required", http.StatusUnauthorized)
		return
	}
	if auth.ValidateAdmin(r.Context()) != nil {
		http.Error(w, "Administrator access required", http.StatusForbidden)
		return
	}
	if t == nil || len(t.windows) == 0 {
		http.Error(w, "API usage tracking is disabled", http.StatusNotFound)
		return
	}
	windows := make([]string, 0, len(t.windows))
	for label := range t.windows {
		windows = append(windows, label)
	}
	slices.Sort(windows)
	sort.SliceStable(windows, func(i, j int) bool { return t.windows[windows[i]] < t.windows[windows[j]] })
	window := r.URL.Query().Get("window")
	if window == "" {
		window = windows[0]
	}
	duration, ok := t.windows[window]
	if !ok {
		http.Error(w, "Unknown usage window", http.StatusBadRequest)
		return
	}

	rows := make([]adminUsageRow, 0)
	cutoff := time.Since(t.started) - duration
	for i := range t.shards {
		shard := &t.shards[i]
		shard.Lock()
		for id, calls := range shard.users {
			start := sort.Search(len(calls), func(i int) bool { return calls[i].at > cutoff })
			if start == len(calls) {
				continue
			}
			clients := make(map[unique.Handle[string]]adminUsageRow)
			for _, call := range calls[start:] {
				row := clients[call.client]
				row.Requests++
				row.ProcessingTimeNS += call.elapsed
				clients[call.client] = row
			}
			for client, row := range clients {
				row.UserID = id
				row.Username = shard.names[id]
				row.UserAgent = client.Value()
				rows = append(rows, row)
			}
		}
		shard.Unlock()
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(struct {
		Windows []string        `json:"windows"`
		Window  string          `json:"window"`
		Rows    []adminUsageRow `json:"rows"`
	}{windows, window, rows})
}

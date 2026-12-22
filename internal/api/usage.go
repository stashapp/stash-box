package api

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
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
			if len(client) == 0 || len(client) > 512 || !utf8.ValidString(client) {
				http.Error(w, "Provide a valid UTF-8 client identifier of 1 to 512 bytes in Api-User-Agent or User-Agent", http.StatusBadRequest)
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

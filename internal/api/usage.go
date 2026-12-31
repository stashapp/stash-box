package api

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/gofrs/uuid"
	"github.com/stashapp/stash-box/internal/auth"
)

type quota struct {
	count  int
	period time.Duration
}

// Each client has one bucket per active minute since tracker startup.
// In-flight handlers keep their bucket even if cleanup drops it from the report.
type usageBucket struct {
	minute   time.Duration
	requests int
	elapsed  atomic.Int64
}

func (b *usageBucket) finish(start time.Time) {
	b.elapsed.Add(int64(time.Since(start)))
}

type userUsage struct {
	name    string
	clients map[string][]*usageBucket
}

type usageShard struct {
	sync.Mutex
	admissions map[uuid.UUID][]time.Duration
	users      map[uuid.UUID]*userUsage
}

type usageTracker struct {
	started        time.Time
	windows        map[string]time.Duration
	limits         []quota
	usageRetention time.Duration
	limitRetention time.Duration
	shards         [64]usageShard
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
		t.usageRetention = max(t.usageRetention, d)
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
		t.limitRetention = max(t.limitRetention, d)
	}
	for i := range t.shards {
		if len(t.limits) > 0 {
			t.shards[i].admissions = make(map[uuid.UUID][]time.Duration)
		}
		if len(t.windows) > 0 {
			t.shards[i].users = make(map[uuid.UUID]*userUsage)
		}
	}
	return t, nil
}

// The shard lock keeps the clock read, quota check and admission atomic.
func (t *usageTracker) admit(user *auth.AuthUser, client string) (*usageBucket, time.Duration) {
	id := user.ID
	s := &t.shards[id[0]%64]
	s.Lock()
	defer s.Unlock()
	now := time.Since(t.started)
	if s.admissions != nil {
		times := s.admissions[id]
		var retry time.Duration
		for _, q := range t.limits {
			if i := len(times) - q.count; i >= 0 {
				retry = max(retry, q.period-(now-times[i]))
			}
		}
		if retry > 0 {
			return nil, retry
		}
		s.admissions[id] = append(recentAdmissions(times, now-t.limitRetention), now)
	}
	if s.users == nil {
		return nil, 0
	}

	u := s.users[id]
	if u == nil {
		u = &userUsage{clients: make(map[string][]*usageBucket)}
		s.users[id] = u
	}
	u.name = user.Name
	buckets := u.clients[client]
	minute := now.Truncate(time.Minute)
	if len(buckets) == 0 || buckets[len(buckets)-1].minute != minute {
		// Avoid retaining the entire HTTP header backing string.
		client = strings.Clone(client)
		buckets = append(buckets, &usageBucket{minute: minute})
		u.clients[client] = buckets
	}
	b := buckets[len(buckets)-1]
	b.requests++
	return b, 0
}

func recentAdmissions(times []time.Duration, cutoff time.Duration) []time.Duration {
	for len(times) > 0 && times[0] <= cutoff {
		times = times[1:]
	}
	return times
}

// Include the entire minute overlapping the start of the requested window.
func recentBuckets(buckets []*usageBucket, cutoff time.Duration) []*usageBucket {
	first := sort.Search(len(buckets), func(i int) bool { return buckets[i].minute+time.Minute > cutoff })
	return buckets[first:]
}

func (t *usageTracker) cleanup() {
	ticker := time.NewTicker(time.Minute)
	for range ticker.C {
		t.prune()
	}
}

func (t *usageTracker) prune() {
	for i := range t.shards {
		s := &t.shards[i]
		s.Lock()
		now := time.Since(t.started)
		for id, times := range s.admissions {
			if recent := recentAdmissions(times, now-t.limitRetention); len(recent) > 0 {
				s.admissions[id] = recent
			} else {
				delete(s.admissions, id)
			}
		}
		for id, u := range s.users {
			for client, buckets := range u.clients {
				recent := recentBuckets(buckets, now-t.usageRetention)
				if len(recent) == 0 {
					delete(u.clients, client)
				} else if len(recent) < len(buckets) {
					clear(buckets[:len(buckets)-len(recent)])
					u.clients[client] = recent
				}
			}
			if len(u.clients) == 0 {
				delete(s.users, id)
			}
		}
		s.Unlock()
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
			bucket, retry := t.admit(u, client)
			if retry > 0 {
				seconds := int64((retry-1)/time.Second) + 1
				w.Header().Set("Retry-After", strconv.FormatInt(seconds, 10))
				http.Error(w, "API rate limit exceeded", http.StatusTooManyRequests)
				return
			}
			if bucket != nil {
				defer bucket.finish(time.Now())
			}
		}
		next.ServeHTTP(w, r)
	})
}

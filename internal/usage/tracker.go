// Package usage tracks request totals and enforces per-account quotas.
package usage

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gofrs/uuid"
)

// Each client has one bucket per active minute since tracker startup.
// In-flight handlers keep their bucket even if cleanup drops it from the report.
type Bucket struct {
	minute   time.Duration
	requests int
	elapsed  atomic.Int64
}

func (b *Bucket) Finish(start time.Time) {
	b.elapsed.Add(int64(time.Since(start)))
}

const (
	maxNamedClients = 128
	overflowClient  = "(Other clients)"
)

type userUsage struct {
	name    string
	clients map[string][]*Bucket
}

type shard struct {
	sync.Mutex
	admissions map[uuid.UUID][]time.Duration
	users      map[uuid.UUID]*userUsage
}

type Tracker struct {
	started        time.Time
	windows        map[string]time.Duration
	limits         []quota
	usageRetention time.Duration
	limitRetention time.Duration
	shards         [64]shard
}

func NewTracker(windows, limits []string) (*Tracker, error) {
	if len(windows) == 0 && len(limits) == 0 {
		return nil, nil
	}
	t := &Tracker{started: time.Now(), windows: make(map[string]time.Duration)}
	for _, label := range windows {
		d, err := time.ParseDuration(label)
		if err != nil || d <= 0 {
			return nil, fmt.Errorf("invalid api_usage_windows entry %q", label)
		}
		t.windows[label] = d
		t.usageRetention = max(t.usageRetention, d)
	}
	for _, label := range limits {
		q, err := parseQuota(label)
		if err != nil {
			return nil, err
		}
		t.limits = append(t.limits, q)
		t.limitRetention = max(t.limitRetention, q.period)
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

// Admit returns a positive retry delay when the quota is exhausted.
// For an admitted request, call Finish on the returned bucket if non-nil.
// The shard lock keeps the clock read, quota check and admission atomic.
func (t *Tracker) Admit(id uuid.UUID, username, client string) (*Bucket, time.Duration) {
	s := &t.shards[id[0]%64]
	s.Lock()
	defer s.Unlock()
	now := time.Since(t.started)
	if s.admissions != nil {
		times := s.admissions[id]
		retry := t.retryAfter(times, now)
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
		u = &userUsage{clients: make(map[string][]*Bucket)}
		s.users[id] = u
	}
	u.name = username
	buckets := u.clients[client]
	if buckets == nil && len(u.clients) >= maxNamedClients {
		// The reserved overflow row doesn't consume a named client slot.
		overflow := u.clients[overflowClient]
		if overflow == nil || len(u.clients) > maxNamedClients {
			client, buckets = overflowClient, overflow
		}
	}
	minute := now.Truncate(time.Minute)
	if len(buckets) == 0 || buckets[len(buckets)-1].minute != minute {
		// Avoid retaining the entire backing string of a client identifier.
		client = strings.Clone(client)
		buckets = append(buckets, &Bucket{minute: minute})
		u.clients[client] = buckets
	}
	b := buckets[len(buckets)-1]
	b.requests++
	return b, 0
}

// Include the entire minute overlapping the start of the requested window.
func recentBuckets(buckets []*Bucket, cutoff time.Duration) []*Bucket {
	first := sort.Search(len(buckets), func(i int) bool { return buckets[i].minute+time.Minute > cutoff })
	return buckets[first:]
}

func (t *Tracker) RunCleanup() {
	ticker := time.NewTicker(time.Minute)
	for range ticker.C {
		t.prune()
	}
}

func (t *Tracker) prune() {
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

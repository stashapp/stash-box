package usage

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

type quota struct {
	count  int
	period time.Duration
}

func parseQuota(label string) (quota, error) {
	n, p, _ := strings.Cut(label, "/")
	count, err := strconv.Atoi(n)
	switch p {
	case "s", "m", "h":
		p = "1" + p
	}
	d, e := time.ParseDuration(p)
	if err != nil || e != nil || count < 1 || d <= 0 {
		return quota{}, fmt.Errorf("invalid api_rate_limits entry %q", label)
	}

	return quota{count, d}, nil
}

// The timestamps are ordered, so only the nth most recent admission
// matters for a limit of n requests per period.
func (t *Tracker) retryAfter(times []time.Duration, now time.Duration) time.Duration {
	var retry time.Duration
	for _, q := range t.limits {
		if i := len(times) - q.count; i >= 0 {
			retry = max(retry, q.period-(now-times[i]))
		}
	}

	return retry
}

func recentAdmissions(times []time.Duration, cutoff time.Duration) []time.Duration {
	for len(times) > 0 && times[0] <= cutoff {
		times = times[1:]
	}
	return times
}

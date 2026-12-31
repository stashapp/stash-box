package usage

import (
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gofrs/uuid"
)

func TestUsageOptIn(t *testing.T) {
	for _, settings := range []struct{ windows, limits []string }{
		{}, {[]string{}, []string{}}, {windows: []string{"1h"}}, {limits: []string{"2/m"}},
	} {
		tracker, err := NewTracker(settings.windows, settings.limits)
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

func TestUsageIndependentWindows(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tracker, err := NewTracker([]string{"1m", "24h"}, []string{"2/m", "3/2m"})
		if err != nil {
			t.Fatal(err)
		}
		id := uuid.Nil
		s := &tracker.shards[0]
		start := time.Now()
		first, _ := tracker.Admit(id, "alice", "app")
		time.Sleep(30 * time.Second)
		second, _ := tracker.Admit(id, "alice", "app")
		if first != second || first.requests != 2 {
			t.Fatal("expected a single bucket")
		}
		second.Finish(time.Now().Add(-time.Second))
		if _, retry := tracker.Admit(id, "alice", "app"); retry != 30*time.Second {
			t.Fatalf("short limit retry: %v", retry)
		}
		time.Sleep(30 * time.Second)
		third, retry := tracker.Admit(id, "alice", "app")
		if retry != 0 || third == first {
			t.Fatal("expected admission in new minute")
		}
		first.Finish(start)
		if _, retry := tracker.Admit(id, "alice", "app"); retry != time.Minute {
			t.Fatalf("long limit retry: %v", retry)
		}
		check := func(window string, requests int, seconds float64) {
			t.Helper()
			r, err := tracker.Report(t.Context(), Query{Window: &window, Page: 1, PerPage: 25, Group: GroupUser})
			if err != nil || r.Requests != requests || r.ProcessingTime != time.Duration(seconds)*time.Second {
				t.Fatalf("%s: %+v, %v", window, r, err)
			}
		}
		check("1m", 3, 61)
		time.Sleep(time.Minute)
		tracker.prune()
		check("1m", 1, 0)
		check("24h", 3, 61)
		if len(s.admissions[id]) != 2 {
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
		third.Finish(start)
		if len(s.users) != 0 {
			t.Fatal("expired report data retained")
		}
		check("24h", 0, 0)
	})
}

func TestUsageCleanupPreservesLongerQuota(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tracker, err := NewTracker([]string{"1m"}, []string{"1/h"})
		if err != nil {
			t.Fatal(err)
		}
		id := uuid.Nil
		tracker.Admit(id, "alice", "app")
		time.Sleep(2 * time.Minute)
		tracker.prune()
		if len(tracker.shards[0].users) != 0 {
			t.Fatal("expired usage retained for quota")
		}
		if _, retry := tracker.Admit(id, "alice", "other"); retry != 58*time.Minute {
			t.Fatalf("retry: %v", retry)
		}
	})
}

func TestClientOverflow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tracker, err := NewTracker([]string{"1m"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		id := uuid.Nil
		for i := range maxNamedClients {
			tracker.Admit(id, "alice", strconv.Itoa(i))
		}
		time.Sleep(time.Minute)
		for i := range 1000 {
			b, _ := tracker.Admit(id, "alice", "extra-"+strconv.Itoa(i))
			b.Finish(time.Now().Add(-time.Second))
		}
		tracker.Admit(id, "alice", "0")
		report, err := tracker.Report(t.Context(), Query{Page: 1, PerPage: 2})
		if err != nil {
			t.Fatal(err)
		}
		if report.Count != maxNamedClients+1 || report.Requests != maxNamedClients+1001 || len(report.Rows) != 2 {
			t.Fatalf("unexpected totals: %+v", report)
		}
		if row := report.Rows[0]; row.UserAgent != overflowClient || row.Requests != 1000 || row.ProcessingTime != 1000*time.Second {
			t.Fatalf("unexpected overflow: %+v", row)
		}
		if row := report.Rows[1]; row.UserAgent != "0" || row.Requests != 2 {
			t.Fatalf("existing client lost: %+v", row)
		}
		time.Sleep(time.Minute)
		tracker.prune()
		for i := range maxNamedClients {
			tracker.Admit(id, "alice", strconv.Itoa(i))
		}
		clients := tracker.shards[0].users[id].clients
		if len(clients) != maxNamedClients+1 || clients[strconv.Itoa(maxNamedClients-1)] == nil {
			t.Fatal("expired client slots were not reused")
		}
	})
}

func TestConcurrentUsageQuota(t *testing.T) {
	tracker, err := NewTracker(nil, []string{"10/h"})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var admitted atomic.Int32
	for range 100 {
		wg.Go(func() {
			if _, retry := tracker.Admit(uuid.Nil, "", "client"); retry == 0 {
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
	tracker, err := NewTracker([]string{"1h"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	input := Query{Group: GroupUserAndUserAgent, Page: 1, PerPage: 25}
	var wg sync.WaitGroup
	for range 100 {
		wg.Go(func() {
			bucket, _ := tracker.Admit(uuid.Nil, "", "app")
			bucket.Finish(time.Now().Add(-time.Second))
			if _, err := tracker.Report(t.Context(), input); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	r, err := tracker.Report(t.Context(), input)
	if err != nil || r.Count != 1 || r.Requests != 100 || r.ProcessingTime < 100*time.Second {
		t.Fatalf("unexpected concurrent totals: %+v, %v", r, err)
	}
	if tracker.shards[0].admissions != nil {
		t.Fatal("report-only tracker allocated quota data")
	}
}

func BenchmarkUsageAdmission(b *testing.B) {
	tracker, err := NewTracker(nil, []string{"1000/m", "10000/h"})
	if err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if len(tracker.shards[0].admissions[uuid.Nil]) == 999 {
			tracker.shards[0].admissions[uuid.Nil] = tracker.shards[0].admissions[uuid.Nil][:0]
		}
		tracker.Admit(uuid.Nil, "", "benchmark-client")
	}
}

func BenchmarkUsageReport(b *testing.B) {
	tracker, err := NewTracker([]string{"24h"}, nil)
	if err != nil {
		b.Fatal(err)
	}
	// Keep the result to one row to isolate the cost of scanning requests.
	const users, callsPerUser = 100, 10_000
	for i := range users {
		id := uuid.UUID{byte(i)}
		for range callsPerUser {
			tracker.Admit(id, "", "Client/1.0")
		}
	}
	input := Query{Group: GroupUserAgent, Page: 1, PerPage: 25}
	b.ReportAllocs()
	for b.Loop() {
		report, err := tracker.Report(b.Context(), input)
		if err != nil {
			b.Fatal(err)
		}
		if report.Requests != users*callsPerUser || report.Count != 1 {
			b.Fatalf("unexpected totals: %d requests, %d rows", report.Requests, report.Count)
		}
	}
}

func BenchmarkUsageReportDistinctClients(b *testing.B) {
	tracker, err := NewTracker([]string{"24h"}, nil)
	if err != nil {
		b.Fatal(err)
	}
	const clients = 100_000
	for i := range clients {
		user := i / maxNamedClients
		id := uuid.UUID{byte(user), byte(user >> 8)}
		tracker.Admit(id, "", "client-"+strconv.Itoa(i))
	}
	input := Query{Group: GroupUserAndUserAgent, Page: 1, PerPage: 25}
	b.ReportAllocs()
	for b.Loop() {
		report, err := tracker.Report(b.Context(), input)
		if err != nil {
			b.Fatal(err)
		}
		if report.Count != clients || len(report.Rows) != input.PerPage {
			b.Fatal("unexpected client page")
		}
	}
}

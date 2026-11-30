package api

import (
	"context"
	"encoding/json"
	"github.com/gofrs/uuid"
	"github.com/stashapp/stash-box/internal/auth"
	"github.com/stashapp/stash-box/internal/models"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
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
		w := httptest.NewRecorder()
		tracker.report(w, r)
		var counts map[string]windowUsage
		if err := json.Unmarshal(w.Body.Bytes(), &counts); err != nil {
			t.Fatal(err)
		}
		if u := counts["1h"]; u.Total == 1 && u.ProcessingTimeNS != 0 {
			t.Fatalf("in-flight duration = %v", u.ProcessingTimeNS)
		}
	}))
	for _, client := range []string{"one", ""} {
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
	// Age the first call beyond the minute and hour, but within the day.
	tracker.shards[0].users[id][0].at -= 2 * time.Hour
	if _, retry := tracker.admit(&auth.AuthUser{ID: id}, "two"); retry != 0 {
		t.Fatal(retry)
	}
	w = httptest.NewRecorder()
	tracker.report(w, request(""))
	var counts map[string]windowUsage
	if err := json.Unmarshal(w.Body.Bytes(), &counts); err != nil {
		t.Fatal(err)
	}
	if counts["1h"].Total != 2 || counts["24h"].Total != 3 || counts["24h"].Clients["one"] != 1 || counts["1h"].Clients["fallback"] != 1 {
		t.Fatal(counts)
	}
	day, hour := counts["24h"], counts["1h"]
	one, fallback := day.ClientProcessingTimeNS["one"], day.ClientProcessingTimeNS["fallback"]
	if one <= 0 || fallback <= 0 || day.ProcessingTimeNS != one+fallback || hour.ProcessingTimeNS != fallback {
		t.Fatalf("unexpected processing time totals: %+v", counts)
	}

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
	if admitted.Load() != 10 {
		t.Fatal(admitted.Load())
	}
}

func BenchmarkUsageAdmission(b *testing.B) {
	tracker, err := newUsageTracker(nil, []string{"1000/m", "10000/h"})
	if err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if len(tracker.shards[0].users[uuid.Nil]) == 999 {
			tracker.shards[0].users[uuid.Nil] = tracker.shards[0].users[uuid.Nil][:0]
		}
		tracker.admit(&auth.AuthUser{}, "benchmark-client")
	}
}

func TestAdminUsageReport(t *testing.T) {
	tracker, err := newUsageTracker([]string{"1h", "24h"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	user := &auth.AuthUser{ID: uuid.Nil, Name: "alice"}
	sequence, _ := tracker.admit(user, "Client")
	tracker.finish(user.ID, sequence, time.Now().Add(-time.Second))
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/admin/usage?window=24h", nil)
	ctx := context.WithValue(req.Context(), auth.ContextUser, user)
	w := httptest.NewRecorder()
	tracker.adminReport(w, req.WithContext(ctx))
	if w.Code != http.StatusForbidden {
		t.Fatal(w.Code)
	}
	ctx = context.WithValue(ctx, auth.ContextRoles, []models.RoleEnum{models.RoleEnumAdmin})
	w = httptest.NewRecorder()
	tracker.adminReport(w, req.WithContext(ctx))
	var report struct {
		Window string
		Rows   []adminUsageRow
	}
	if err := json.Unmarshal(w.Body.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusOK || report.Window != "24h" || len(report.Rows) != 1 {
		t.Fatalf("status %d, report %+v", w.Code, report)
	}
	row := report.Rows[0]
	if row.Username != "alice" || row.UserAgent != "Client" || row.Requests != 1 || row.ProcessingTimeNS < time.Second {
		t.Fatalf("unexpected row %+v", row)
	}
	w = httptest.NewRecorder()
	(*usageTracker)(nil).adminReport(w, req.WithContext(ctx))
	if w.Code != http.StatusNotFound {
		t.Fatal(w.Code)
	}
}

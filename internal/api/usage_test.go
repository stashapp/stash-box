package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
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
	handler := tracker.middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		calls := tracker.shards[0].users[id]
		if call := calls[len(calls)-1]; call.elapsed != 0 {
			t.Fatalf("in-flight duration = %v", call.elapsed)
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
	// Age the first call beyond the minute and hour, but within the day.
	tracker.shards[0].users[id][0].at -= 2 * time.Hour
	if _, retry := tracker.admit(&auth.AuthUser{ID: id}, "two"); retry != 0 {
		t.Fatal(retry)
	}
	calls := tracker.shards[0].users[id]
	if len(calls) != 3 || calls[0].client.Value() != "Café" || calls[1].client.Value() != "fallback" {
		t.Fatalf("unexpected recorded calls: %+v", calls)
	}
	if calls[0].elapsed <= 0 || calls[1].elapsed <= 0 {
		t.Fatalf("expected completed request durations: %+v", calls)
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

func TestAdminUsageReport(t *testing.T) {
	tracker, err := newUsageTracker([]string{"1h", "24h"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	alice := &auth.AuthUser{Name: "alice"}
	bob := &auth.AuthUser{ID: uuid.Must(uuid.NewV4()), Name: "bob"}
	sequence, _ := tracker.admit(alice, "Old")
	tracker.finish(alice.ID, sequence, time.Now().Add(-time.Second))
	tracker.shards[0].users[alice.ID][0].at -= 2 * time.Hour
	for _, user := range []*auth.AuthUser{alice, bob} {
		sequence, _ := tracker.admit(user, "Shared")
		tracker.finish(user.ID, sequence, time.Now().Add(-time.Second))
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

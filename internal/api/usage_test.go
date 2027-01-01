package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/transport"
	"github.com/gofrs/uuid"
	"github.com/stashapp/stash-box/internal/auth"
	"github.com/stashapp/stash-box/internal/models"
	"github.com/stashapp/stash-box/internal/usage"
)

func TestUsageAcrossClients(t *testing.T) {
	tracker, err := usage.NewTracker([]string{"1h", "24h"}, []string{"2/m", "3/h"})
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.Nil
	request := func(client string) *http.Request {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
		r.Header.Set("Origin", "https://client.example")
		r.Header.Set(auth.APIKeyHeader, "key")
		r.Header.Set("User-Agent", "fallback")
		r.Header.Set("Api-User-Agent", client)
		return r.WithContext(context.WithValue(r.Context(), auth.ContextUser, &auth.AuthUser{ID: id}))
	}
	handler := usageMiddleware(tracker)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		client := r.Header.Get("Api-User-Agent")
		if client == "" {
			client = r.UserAgent()
		}
		report, err := tracker.Report(r.Context(), usage.Query{UserAgent: &client, Page: 1, PerPage: 25})
		if err != nil || report.Requests != 1 || report.ProcessingTime != 0 {
			t.Fatalf("expected one in-flight request: %+v, %v", report, err)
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
	if got := w.Header().Get("Access-Control-Expose-Headers"); got != "Retry-After" {
		t.Fatalf("expected Retry-After exposed to browser clients, got %q", got)
	}
	if w.Code != 429 || w.Header().Get("Retry-After") != "60" {
		t.Fatal(w.Code, w.Header())
	}
	report, err := tracker.Report(t.Context(), usage.Query{Page: 1, PerPage: 25})
	if err != nil || len(report.Rows) != 2 || report.Rows[0].UserAgent != "Café" || report.Rows[1].UserAgent != "fallback" || report.Rows[0].ProcessingTime <= 0 || report.Rows[1].ProcessingTime <= 0 {
		t.Fatalf("expected completed calls for both clients: %+v, %v", report, err)
	}
}

func TestAdminUsageReport(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tracker, err := usage.NewTracker([]string{"1h", "24h"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		alice := &auth.AuthUser{Name: "alice"}
		bob := &auth.AuthUser{ID: uuid.Must(uuid.NewV4()), Name: "bob"}
		bucket, _ := tracker.Admit(alice.ID, alice.Name, "Old")
		bucket.Finish(time.Now().Add(-time.Second))
		time.Sleep(2 * time.Hour)
		for _, user := range []*auth.AuthUser{alice, bob} {
			bucket, _ := tracker.Admit(user.ID, user.Name, "Shared")
			bucket.Finish(time.Now().Add(-time.Second))
		}
		tracker.Admit(bob.ID, bob.Name, "Other")

		resolver := &Resolver{usage: tracker}
		server := handler.New(models.NewExecutableSchema(models.Config{
			Resolvers:  resolver,
			Directives: models.DirectiveRoot{HasRole: HasRoleDirective},
		}))
		server.AddTransport(transport.POST{})
		query := func(input string, roles ...models.RoleEnum) (*models.APIUsageReport, bool) {
			t.Helper()
			body := `{"query":"{ queryApiUsage(input: {` + input + `}) { enabled windows window page count requests processing_time_seconds rows { user_id username user_agent requests processing_time_seconds } } }"}`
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
		if failed || first == nil || first.Window == nil || *first.Window != "1h" || first.Count != 2 || first.Requests != 3 || first.ProcessingTimeSeconds < 2 || len(first.Rows) != 1 || first.Rows[0].UserAgent != "Shared" || first.Rows[0].Requests != 2 || first.Rows[0].ProcessingTimeSeconds != 2 {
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
	})
}

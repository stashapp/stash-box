package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/stashapp/stash-box/internal/auth"
	"github.com/stashapp/stash-box/internal/usage"
)

func usageMiddleware(t *usage.Tracker) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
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
				bucket, retry := t.Admit(u.ID, u.Name, client)
				if retry > 0 {
					seconds := int64((retry-1)/time.Second) + 1
					w.Header().Add("Access-Control-Expose-Headers", "Retry-After")
					w.Header().Set("Retry-After", strconv.FormatInt(seconds, 10))
					http.Error(w, "API rate limit exceeded", http.StatusTooManyRequests)
					return
				}
				if bucket != nil {
					defer bucket.Finish(time.Now())
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

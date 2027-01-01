package api

import (
	"context"
	"crypto/tls"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"net/http"
	"net/http/pprof"
	"os"
	"runtime/debug"
	"strconv"
	"strings"

	"github.com/gofrs/uuid"
	"github.com/klauspost/compress/flate"
	"github.com/stashapp/stash-box/internal/service/errutil"
	"github.com/vektah/gqlparser/v2/gqlerror"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/ravilushqa/otelgqlgen"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/errcode"
	gqlHandler "github.com/99designs/gqlgen/graphql/handler"
	gqlExtension "github.com/99designs/gqlgen/graphql/handler/extension"
	gqlTransport "github.com/99designs/gqlgen/graphql/handler/transport"
	gqlPlayground "github.com/99designs/gqlgen/graphql/playground"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/riandyrn/otelchi"
	"github.com/rs/cors"
	"github.com/stashapp/stash-box/internal/auth"
	"github.com/stashapp/stash-box/internal/autocert"
	"github.com/stashapp/stash-box/internal/config"
	"github.com/stashapp/stash-box/internal/dataloader"
	"github.com/stashapp/stash-box/internal/models"
	"github.com/stashapp/stash-box/internal/service"
	"github.com/stashapp/stash-box/internal/service/user"
	"github.com/stashapp/stash-box/internal/usage"
	"github.com/stashapp/stash-box/pkg/logger"
)

var version string
var buildstamp string
var githash string
var buildtype string

const APIKeyHeader = "ApiKey"

func presentGraphQLError(ctx context.Context, err error) *gqlerror.Error {
	original := graphql.DefaultErrorPresenter(ctx, err)
	// Keep gqlgen's own document parsing and validation errors.
	switch original.Extensions["code"] {
	case errcode.ParseFailed, errcode.ValidationFailed:
		logGraphQLError(ctx, err)
		return original
	}
	// gqlgen adds the argument path when coercion fails before the resolver.
	// Such errors can quote input, so never export them as internal exceptions.
	if field := graphql.GetFieldContext(ctx); field != nil && len(original.Path) > len(field.Path()) {
		logGraphQLError(ctx, err)
		return &gqlerror.Error{Path: original.Path, Locations: original.Locations, Message: "Invalid input"}
	}
	// Only forward routing information and explicitly public messages.
	safe := &gqlerror.Error{Path: original.Path, Locations: original.Locations}
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		safe.Message = "Request canceled"
	case errors.Is(err, sql.ErrNoRows):
		logger.InternalError(graphqlLog(ctx).WithField("graphql.error.kind", "not_found"), err, "GraphQL error")
		safe.Message = "Resource not found"
		return safe
	case errors.Is(err, auth.ErrUnauthorized):
		safe.Message = auth.ErrUnauthorized.Error()
	case errors.Is(err, models.ErrInvalidDate):
		safe.Message = models.ErrInvalidDate.Error()
	default:
		if message, ok := errutil.PublicMessage(err); ok {
			safe.Message = message
		} else {
			safe.Message = "Internal server error"
			logger.InternalError(graphqlLog(ctx).WithField("graphql.error.kind", "internal"), err, "GraphQL error")
			return safe
		}
	}
	logGraphQLError(ctx, err)
	return safe
}

func getUserAndRoles(ctx context.Context, fac service.Factory, userID string) (*auth.AuthUser, []models.RoleEnum, error) {
	if userID == "" {
		return nil, nil, nil
	}
	id, err := uuid.FromString(userID)
	if err != nil {
		return nil, nil, err
	}
	if u, roles, ok := auth.CacheGet(id); ok {
		return u, roles, nil
	}
	u, roles, err := fac.User().FindWithRoles(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	au := auth.FromUser(u)
	auth.CacheSet(au, roles)
	return au, roles, nil
}

func authenticateHandler(fac service.Factory) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()

			if origin := r.Header.Get("Origin"); origin != "" {
				if span := trace.SpanFromContext(ctx); span.SpanContext().IsValid() {
					span.SetAttributes(attribute.String("http.request.header.origin", origin))
				}
			}

			// translate api key into current user, if present
			userID := ""
			apiKey := r.Header.Get(APIKeyHeader)
			var err error
			if apiKey != "" {
				userID, err = user.GetUserIDFromAPIKey(apiKey)
			} else {
				// handle session
				userID, err = getSessionUserID(w, r)
			}

			var u *auth.AuthUser
			var roles []models.RoleEnum
			if err == nil {
				u, roles, err = getUserAndRoles(ctx, fac, userID)
			}

			if err != nil {
				logger.WithContext(ctx).WithError(err).Debug("auth rejected")
				w.WriteHeader(http.StatusUnauthorized)
				return
			}

			// ensure api key of the user matches the passed one
			if apiKey != "" && u != nil && u.APIKey != apiKey {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}

			ctx = context.WithValue(ctx, auth.ContextUser, u)
			ctx = context.WithValue(ctx, auth.ContextRoles, roles)

			span := trace.SpanFromContext(ctx)
			if span.SpanContext().IsValid() && u != nil {
				span.SetAttributes(
					attribute.String("user.id", u.ID.String()),
					attribute.String("user.name", u.Name),
				)
			}

			r = r.WithContext(ctx)

			next.ServeHTTP(w, r)
		})
	}
}

func redirect(w http.ResponseWriter, req *http.Request) {
	target := "https://" + req.Host + req.URL.Path
	if len(req.URL.RawQuery) > 0 {
		target += "?" + req.URL.RawQuery
	}
	http.Redirect(w, req, target, http.StatusPermanentRedirect)
}

func Start(fac service.Factory, ui embed.FS) {
	r := chi.NewRouter()
	r.Use(otelchi.Middleware("", otelchi.WithChiRoutes(r)))

	var corsConfig *cors.Cors
	if config.GetIsProduction() {
		corsConfig = cors.AllowAll()
	} else {
		corsConfig = cors.New(cors.Options{
			AllowOriginFunc:  func(origin string) bool { return true },
			AllowCredentials: true,
			AllowedHeaders:   []string{"*"},
		})
	}

	r.Use(corsConfig.Handler)
	r.Use(authenticateHandler(fac))
	r.Use(middleware.Recoverer)

	compressor := middleware.NewCompressor(flate.DefaultCompression)
	r.Use(compressor.Handler)
	r.Use(middleware.StripSlashes)
	r.Use(BaseURLMiddleware)

	recoverFunc := func(ctx context.Context, err any) error {
		debug.PrintStack()
		return fmt.Errorf("GraphQL panic: %v", err)
	}

	tracker, err := usage.NewTracker(config.C.APIUsageWindows, config.C.APIRateLimits)
	if err != nil {
		logger.Fatal(err)
		return
	}
	resolver := NewResolver(fac)
	resolver.usage = tracker

	gqlConfig := models.Config{
		Resolvers: resolver,
		Directives: models.DirectiveRoot{
			IsUserOwner: IsUserOwnerDirective,
			HasRole:     HasRoleDirective,
		},
	}
	gqlSrv := gqlHandler.New(models.NewExecutableSchema(gqlConfig))
	gqlSrv.SetRecoverFunc(recoverFunc)
	gqlSrv.AddTransport(gqlTransport.Options{})
	gqlSrv.AddTransport(gqlTransport.GET{})
	gqlSrv.AddTransport(gqlTransport.POST{})
	gqlSrv.AddTransport(gqlTransport.MultipartForm{})
	gqlSrv.Use(gqlExtension.Introspection{})
	gqlSrv.Use(otelgqlgen.Middleware(otelgqlgen.WithCreateSpanFromFields(func(*graphql.FieldContext) bool { return false })))
	gqlSrv.AroundRootFields(trackRootCancellation)
	gqlSrv.SetErrorPresenter(presentGraphQLError)

	apiRoutes := chi.Router(r)
	if tracker != nil {
		go tracker.RunCleanup()
		apiRoutes = r.With(usageMiddleware(tracker))
	}
	apiRoutes.Handle("/graphql", dataloader.Middleware(fac)(gqlSrv))

	if !config.GetIsProduction() {
		r.Handle("/playground", gqlPlayground.Handler("GraphQL playground", "/graphql"))
	}

	mountedPrefixes := make(map[string]bool)
	for _, fe := range config.GetFrontends() {
		if fe.Path == "" || fe.Prefix == "" || fe.Prefix == "/" {
			logger.Warnf("skipping frontend with missing path/prefix or reserved prefix: %+v", fe)
			continue
		}
		if mountedPrefixes[fe.Prefix] {
			logger.Warnf("skipping frontend with duplicate prefix %s", fe.Prefix)
			continue
		}
		mountedPrefixes[fe.Prefix] = true
		r.Mount(fe.Prefix, frontendRoutes{dir: fe.Path, prefix: fe.Prefix}.Routes())
		logger.Infof("serving frontend from %s at %s", fe.Path, fe.Prefix)
	}

	r.Mount("/", rootRoutes{ui: ui}.Routes(fac))

	if config.GetProfilerPort() != nil {
		go func() {
			mux := http.NewServeMux()
			mux.HandleFunc("/", pprof.Index)
			mux.HandleFunc("/cmdline", pprof.Cmdline)
			mux.HandleFunc("/profile", pprof.Profile)
			mux.HandleFunc("/symbol", pprof.Symbol)
			mux.HandleFunc("/trace", pprof.Trace)
			mux.Handle("/allocs", pprof.Handler("allocs"))
			mux.Handle("/block", pprof.Handler("block"))
			mux.Handle("/goroutine", pprof.Handler("goroutine"))
			mux.Handle("/heap", pprof.Handler("heap"))
			mux.Handle("/mutex", pprof.Handler("mutex"))
			mux.Handle("/threadcreate", pprof.Handler("threadcreate"))
			logger.Infof("profiler is running at http://localhost:%d/", *config.GetProfilerPort())
			logger.Fatal(http.ListenAndServe(":"+strconv.Itoa(*config.GetProfilerPort()), mux))
		}()
	}

	address := config.GetHost() + ":" + strconv.Itoa(config.GetPort())

	// Priority 1: Autocert (Let's Encrypt)
	if tlsConfig := autocert.Init(); tlsConfig != nil {
		httpsServer := &http.Server{
			Addr:      address,
			Handler:   r,
			TLSConfig: tlsConfig,
		}

		// Start HTTP server for ACME HTTP-01 challenges on port 80
		// Non-challenge requests are redirected to HTTPS
		go func() {
			logger.Infof("Starting HTTP server on %s:80 for ACME challenges", config.GetHost())
			if err := http.ListenAndServe(config.GetHost()+":80", autocert.HTTPHandler(http.HandlerFunc(redirect))); err != nil {
				logger.Errorf("HTTP server error: %v", err)
			}
		}()

		go func() {
			printVersion()
			logger.Infof("stash-box is running on HTTPS (autocert) at https://%s/", address)
			logger.Fatal(httpsServer.ListenAndServeTLS("", ""))
		}()
		return
	}

	// Priority 2: File-based TLS
	if tlsConfig := makeTLSConfig(); tlsConfig != nil {
		httpsServer := &http.Server{
			Addr:      address,
			Handler:   r,
			TLSConfig: tlsConfig,
		}

		if config.GetHTTPUpgrade() {
			go func() {
				logger.Fatal(http.ListenAndServe(config.GetHost()+":80", http.HandlerFunc(redirect)))
			}()
		}

		go func() {
			printVersion()
			logger.Infof("stash-box is running on HTTPS at https://%s/", address)
			logger.Fatal(httpsServer.ListenAndServeTLS("", ""))
		}()
		return
	}

	// Priority 3: HTTP only
	server := &http.Server{
		Addr:    address,
		Handler: r,
	}

	go func() {
		printVersion()
		logger.Infof("stash-box is running on HTTP at http://%s/", address)
		logger.Fatal(server.ListenAndServe())
	}()
}

func printVersion() {
	versionString := version
	if buildtype != "OFFICIAL" {
		versionString += " (" + githash + ")"
	}
	fmt.Printf("stash-box version: %s - %s\n", versionString, buildstamp)
}

func GetVersion() (string, string, string) {
	return version, githash, buildstamp
}

func makeTLSConfig() *tls.Config {
	cert, err := os.ReadFile(config.GetSSLCert())
	if err != nil {
		return nil
	}

	key, err := os.ReadFile(config.GetSSLKey())
	if err != nil {
		return nil
	}

	certs := make([]tls.Certificate, 1)
	certs[0], err = tls.X509KeyPair(cert, key)
	if err != nil {
		return nil
	}
	tlsConfig := &tls.Config{
		Certificates: certs,
		MinVersion:   tls.VersionTLS13,
	}

	return tlsConfig
}

type contextKey struct {
	name string
}

var (
	BaseURLCtxKey = &contextKey{"BaseURL"}
)

func BaseURLMiddleware(next http.Handler) http.Handler {
	fn := func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()

		var scheme string
		if strings.Compare("https", r.URL.Scheme) == 0 || r.Proto == "HTTP/2.0" || r.Header.Get("X-Forwarded-Proto") == "https" {
			scheme = "https"
		} else {
			scheme = "http"
		}
		baseURL := scheme + "://" + r.Host

		r = r.WithContext(context.WithValue(ctx, BaseURLCtxKey, baseURL))

		next.ServeHTTP(w, r)
	}
	return http.HandlerFunc(fn)
}

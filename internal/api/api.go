// Package api serves the REST API under /api and hands every other path to
// the web UI.
package api

import (
	"context"
	"crypto/subtle"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"downstream/internal/config"
	"downstream/internal/engine"
	"downstream/internal/indexer"
	"downstream/internal/postproc"
	"downstream/internal/search"
	"downstream/internal/store"
)

// Searcher is what the search and indexer routes need from the search
// service. *search.Service implements it; see its methods for the
// semantics and errors (search.ErrNotFound, ErrNotRunning, ErrNoIndexers,
// ErrGrabFailed).
type Searcher interface {
	Search(ctx context.Context, raw string, sort search.Sort) (search.Snapshot, error)
	Snapshot(ctx context.Context, id string) (search.Snapshot, error)
	Retry(ctx context.Context, searchID, indexerID string) (search.Snapshot, error)
	Grab(ctx context.Context, resultID string) (search.Grabbed, error)
	RefreshCaps(ctx context.Context, indexerID string) (indexer.Caps, error)
	Subscribe() (<-chan search.Snapshot, func())
}

// Deps are the dependencies of the HTTP router.
type Deps struct {
	Logger *slog.Logger
	// APIKey must be sent in the X-Api-Key header for every /api route
	// except /api/health, /api/auth, /api/setup/login and the session
	// login and logout. A browser may send a session cookie instead (see
	// session.go), and in login mode off no credential is needed; a
	// present X-Api-Key header always decides alone. The API key is also
	// a login on POST /api/session in every mode.
	APIKey string
	// UI serves all paths outside /api.
	UI http.Handler
	// Engine runs the downloads. Queue, job and status routes call it.
	Engine *engine.Engine
	// Store holds servers and settings, and the login (mode, user, hash
	// and session secret, read per request by the auth middleware). Server
	// routes write it and then call Engine.ReloadServers.
	Store *store.Store
	// Search runs searches and grabs for the /api/search routes, tests
	// stored indexers and streams search.snapshot events.
	Search Searcher
	// HTTPClient fetches NZBs for POST /api/nzb with a URL and talks to
	// unsaved indexers for POST /api/indexers/test. Nil uses a client
	// with a 60 s timeout for NZBs and http.DefaultClient for indexers.
	// Tests point it at httptest servers.
	HTTPClient *http.Client
	// TLSConfig is the base TLS configuration for server connection
	// tests, as engine.Deps.TLSConfig. Nil uses the system defaults.
	TLSConfig *tls.Config
	// Tools is what postproc.Discover found at startup, for GET
	// /api/tools.
	Tools []postproc.ToolStatus
	// TrustedProxies are the TCP peers whose X-Forwarded-Proto decides the
	// session cookie's Secure flag (docs/api.md, "Secure flag"). Empty
	// trusts no peer: only the daemon's own TLS makes the cookie Secure.
	TrustedProxies config.TrustedProxies
}

// NewRouter returns the daemon's root HTTP handler.
func NewRouter(d Deps) http.Handler {
	r := chi.NewRouter()
	r.Use(securityHeaders, middleware.RequestID, logRequests(d.Logger), recoverPanics(d.Logger))

	cop := http.NewCrossOriginProtection()
	cop.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusForbidden, "This request came from another website and was blocked.")
	}))
	r.Mount("/api", cop.Handler(apiRouter(d)))
	r.Handle("/*", d.UI)
	return r
}

func apiRouter(d Deps) http.Handler {
	r := chi.NewRouter()
	auth := requireAuth(d.APIKey, d.Store, d.Logger)

	r.Get("/health", handleHealth)

	h := &handlers{deps: d, log: d.Logger, limiter: newLoginLimiter(loginMaxFailures, loginFailureWindow, nil)}
	// Unknown routes also require the key, so callers without one cannot
	// probe which endpoints exist.
	notFound := auth(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, msgNoSuchRoute)
	}))
	// The SABnzbd API (sabnzbd.go) checks its own key, so it sits outside
	// the auth group. Without a mode parameter /api stays an unknown route.
	root := func(w http.ResponseWriter, r *http.Request) {
		if !r.URL.Query().Has("mode") {
			notFound.ServeHTTP(w, r)
			return
		}
		h.sabnzbd(w, r)
	}
	r.Get("/", root)
	r.Post("/", root)
	r.Get("/auth", h.getAuth)
	r.Post("/session", h.login)
	r.Delete("/session", h.logout)
	r.Post("/setup/login", h.setupLogin)
	r.Group(func(r chi.Router) {
		r.Use(auth)

		r.Get("/session", h.getSession)
		r.Get("/status", h.getStatus)
		r.Get("/tools", h.getTools)
		r.Get("/events", h.events)

		r.Get("/queue", h.getQueue)
		r.Patch("/queue", h.patchQueue)
		r.Patch("/queue/{id}", h.patchJob)
		r.Delete("/queue/{id}", h.deleteJob)
		r.Get("/jobs/{id}", h.getJob)
		r.Post("/nzb", h.addNZB)
		r.Get("/settings/downloads", h.getDownloadSettings)
		r.Put("/settings/downloads", h.putDownloadSettings)
		r.Get("/settings/paths", h.getPaths)
		r.Put("/settings/paths", h.putPaths)
		r.Get("/settings/sabnzbd", h.getSabnzbdSettings)
		r.Post("/settings/sabnzbd/key", h.regenerateSabnzbdKey)
		r.Get("/settings/login", h.getLoginSettings)
		r.Put("/settings/login", h.putLoginSettings)

		r.Get("/history", h.listHistory)
		r.Post("/history/{id}/retry", h.retryHistory)
		r.Delete("/history/{id}", h.deleteHistory)

		r.Get("/categories", h.listCategories)
		r.Post("/categories", h.createCategory)
		r.Put("/categories/{id}", h.updateCategory)
		r.Delete("/categories/{id}", h.deleteCategory)

		r.Get("/servers", h.listServers)
		r.Post("/servers", h.createServer)
		r.Post("/servers/test", h.testServerInput)
		r.Put("/servers/{id}", h.updateServer)
		r.Delete("/servers/{id}", h.deleteServer)
		r.Post("/servers/{id}/test", h.testServer)

		r.Get("/indexers", h.listIndexers)
		r.Post("/indexers", h.createIndexer)
		r.Post("/indexers/test", h.testIndexerInput)
		r.Put("/indexers/{id}", h.updateIndexer)
		r.Delete("/indexers/{id}", h.deleteIndexer)
		r.Post("/indexers/{id}/test", h.testIndexer)

		r.Get("/stats", h.getStats)
		r.Delete("/stats", h.deleteStats)

		r.Post("/search", h.startSearch)
		r.Get("/search/recent", h.recentSearches)
		r.Get("/search/saved", h.savedSearches)
		r.Post("/search/grab", h.grab)
		r.Get("/search/{id}", h.getSearch)
		r.Post("/search/{id}/indexers/{indexerId}/retry", h.retrySearch)
	})

	r.NotFound(notFound.ServeHTTP)
	r.MethodNotAllowed(auth(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	})).ServeHTTP)
	return r
}

func handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// requireAuth accepts a request with the right X-Api-Key header. A present
// header decides alone, even when empty. Without it, the login mode decides
// (read per request): in mode off the request passes; otherwise it needs a
// valid session cookie, keyed with the session secret and the API key. An
// empty key never authenticates a cookie. A store error is a 500, logged
// without any secret.
func requireAuth(key string, st *store.Store, log *slog.Logger) func(http.Handler) http.Handler {
	want := []byte(key)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ok := false
			if hdr, present := r.Header["X-Api-Key"]; present {
				ok = len(want) > 0 && len(hdr) == 1 && subtle.ConstantTimeCompare([]byte(hdr[0]), want) == 1
			} else {
				var err error
				if ok, err = sessionAllowed(r, st, key, time.Now()); err != nil {
					log.ErrorContext(r.Context(), "check login mode",
						"method", r.Method, "path", r.URL.Path, "error", err)
					writeError(w, http.StatusInternalServerError, msgInternal)
					return
				}
			}
			if !ok {
				writeError(w, http.StatusUnauthorized, "missing or invalid API key")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// sessionAllowed decides a request without X-Api-Key header: login mode
// off, or a session cookie valid at now.
func sessionAllowed(r *http.Request, st *store.Store, key string, now time.Time) (bool, error) {
	l, err := st.Login(r.Context())
	if err != nil {
		return false, fmt.Errorf("read login: %w", err)
	}
	if l.Mode == store.LoginOff {
		return true, nil
	}
	if key == "" {
		return false, nil
	}
	c, err := r.Cookie(sessionCookieKey)
	if err != nil {
		return false, nil //nolint:nilerr // no cookie: not logged in
	}
	secret, err := st.SessionSecret(r.Context())
	if err != nil {
		return false, fmt.Errorf("read session secret: %w", err)
	}
	return validSession(sessionKey(secret, key), c.Value, now), nil
}

// contentSecurityPolicy allows what the built UI (web/dist) loads: its own
// module script, stylesheet, font and favicon, and fetch and EventSource to
// the same origin. It has no inline scripts or styles, no data: URLs and
// no eval; React sets style attributes through the DOM, which style-src
// does not cover. No plugins, no <base>, forms post only to the daemon,
// and no other site may frame it.
const contentSecurityPolicy = "default-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

// securityHeaders sets the security headers on every response, the web
// UI's and the API's. Referrer-Policy is same-origin, not no-referrer:
// under no-referrer a browser sends "Origin: null" on its own POSTs, which
// the cross-origin check refuses when Sec-Fetch-Site is missing.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

// logRequests logs one line per request. It logs only the path, never the
// query string, because query strings can carry API keys.
func logRequests(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			next.ServeHTTP(ww, r)

			status := ww.Status()
			if status == 0 {
				status = http.StatusOK
			}
			level := slog.LevelDebug
			switch {
			case status >= http.StatusInternalServerError:
				level = slog.LevelError
			case status == http.StatusUnauthorized:
				// Make key guessing visible at the default log level.
				level = slog.LevelWarn
			}
			log.Log(r.Context(), level, "http request",
				"method", r.Method,
				"path", r.URL.Path,
				"status", status,
				"bytes", ww.BytesWritten(),
				"duration", time.Since(start),
				"request_id", middleware.GetReqID(r.Context()),
			)
		})
	}
}

// recoverPanics turns a handler panic into a 500 and logs it with the stack.
func recoverPanics(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func(ctx context.Context) {
				rec := recover()
				if rec == nil {
					return
				}
				if rec == http.ErrAbortHandler { //nolint:errorlint // sentinel compared as recover() value, as net/http does
					panic(rec)
				}
				log.ErrorContext(ctx, "handler panic",
					"panic", rec,
					"path", r.URL.Path,
					"stack", string(debug.Stack()),
				)
				writeError(w, http.StatusInternalServerError, msgInternal)
			}(r.Context())
			next.ServeHTTP(w, r)
		})
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// The status line is already sent; an encode error here only means the
	// client went away, and there is nothing left to tell it.
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

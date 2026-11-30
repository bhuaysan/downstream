package api

import (
	"log/slog"
	"sync"
	"time"
)

// handlers holds the dependencies of the REST handlers.
type handlers struct {
	deps Deps
	log  *slog.Logger
	// limiter counts failed logins for the whole router.
	limiter *loginLimiter
	// bodyTimeout is the read deadline for the body of the unauthenticated
	// login routes (POST /api/session, POST /api/setup/login); 0 uses
	// loginBodyTimeout. Tests set a short one.
	bodyTimeout time.Duration
	// historyMu keeps a history delete (files, then entry) and a retry
	// from interleaving: a retry in between would run on deleted files.
	historyMu sync.Mutex
	// pingInterval is the SSE heartbeat and session re-check; 0 uses the
	// pingInterval constant. Tests set a short one.
	pingInterval time.Duration
	// now is the clock of the event streams' session re-check; nil uses
	// time.Now. Tests move it past a cookie's lifetime.
	now func() time.Time
	// streams holds the cancel functions of the event streams opened
	// with a session cookie, by cookie value, so logout can end them.
	streams sessionStreams
}

// Error mapping shared by all handlers (docs/api.md "Conventions"): bad
// JSON or invalid input 400 with a plain message; engine.ErrNotFound and
// store.ErrNotFound 404 (with the resource's own text where the route names
// it, else "This no longer exists. Reload and try again."); an unknown API
// route 404 "There is no such API route."; engine.ErrInvalidState 409;
// engine.ErrNotRunning 503 "Downstream is starting or stopping. Try again
// in a moment."; anything else 500 "Something went wrong in Downstream. The
// log has the details." with the error logged (never with passwords or URLs
// that carry apikey=). Request bodies are limited with
// http.MaxBytesReader: 1 MiB for JSON, maxUploadBytes for NZB uploads.
const (
	maxJSONBytes   = 1 << 20
	maxUploadBytes = 100 << 20

	// fetchTimeout bounds one NZB download when Deps.HTTPClient is nil.
	fetchTimeout = 60 * time.Second
	// pingInterval is the SSE heartbeat.
	pingInterval = 15 * time.Second
)

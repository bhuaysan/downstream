package api

import (
	"log/slog"
	"time"
)

// handlers holds the dependencies of the REST handlers.
type handlers struct {
	deps Deps
	log  *slog.Logger
}

// Error mapping shared by all handlers (docs/api.md "Conventions"): bad
// JSON or invalid input 400 with a plain message; engine.ErrNotFound and
// store.ErrNotFound 404; engine.ErrInvalidState 409; engine.ErrNotRunning
// 503 "Downstream is starting or stopping. Try again in a moment.";
// anything else 500 "internal error" with the error logged (never with
// passwords or URLs that carry apikey=). Request bodies are limited with
// http.MaxBytesReader: 1 MiB for JSON, maxUploadBytes for NZB uploads.
const (
	maxJSONBytes   = 1 << 20
	maxUploadBytes = 100 << 20

	// fetchTimeout bounds one NZB download when Deps.HTTPClient is nil.
	fetchTimeout = 60 * time.Second
	// pingInterval is the SSE heartbeat.
	pingInterval = 15 * time.Second
)

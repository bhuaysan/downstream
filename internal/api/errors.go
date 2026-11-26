package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"downstream/internal/engine"
	"downstream/internal/store"
)

const (
	msgEngineNotRunning = "Downstream is starting or stopping. Try again in a moment."
	msgInternal         = "Something went wrong in Downstream. The log has the details."
	msgChanged          = "This changed in the meantime. Reload and try again."
	msgServerGone       = "This server no longer exists."
	msgIndexerGone      = "This indexer no longer exists."
	msgGone             = "This no longer exists. Reload and try again."
	msgNoSuchRoute      = "There is no such API route."
)

// fail answers with the status that belongs to err (see the error mapping
// in handlers.go) and logs unexpected errors.
func (h *handlers) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, msgGone)
	case errors.Is(err, store.ErrBadCursor):
		writeError(w, http.StatusBadRequest, "The page cursor is not valid. Reload the list.")
	case errors.Is(err, store.ErrConflict):
		writeError(w, http.StatusConflict, msgChanged)
	case errors.Is(err, engine.ErrInvalidState):
		writeError(w, http.StatusConflict, "The job is no longer in the queue.")
	case errors.Is(err, engine.ErrNotRunning):
		writeError(w, http.StatusServiceUnavailable, msgEngineNotRunning)
	default:
		h.log.ErrorContext(r.Context(), "request failed",
			"method", r.Method, "path", r.URL.Path, "error", err)
		writeError(w, http.StatusInternalServerError, msgInternal)
	}
}

// failGone is fail with msg as the 404 text of the resource the route is
// about.
func (h *handlers) failGone(w http.ResponseWriter, r *http.Request, err error, msg string) {
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, msg)
		return
	}
	h.fail(w, r, err)
}

// failConflict answers store.ErrConflict with msg and everything else as
// fail does with fallback.
func (h *handlers) failConflict(w http.ResponseWriter, r *http.Request, err error, msg string, fallback error) {
	if errors.Is(err, store.ErrConflict) {
		writeError(w, http.StatusConflict, msg)
		return
	}
	h.fail(w, r, fallback)
}

// decodeJSON reads the JSON body into v. On failure it has answered with
// 400 (or 413 for a body over maxJSONBytes) and returns false.
func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBytes)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		if isTooLarge(err) {
			writeError(w, http.StatusRequestEntityTooLarge, "The request body is too large.")
			return false
		}
		writeError(w, http.StatusBadRequest, "The request body is not valid JSON for this route.")
		return false
	}
	return true
}

func isTooLarge(err error) bool {
	var tooLarge *http.MaxBytesError
	return errors.As(err, &tooLarge)
}

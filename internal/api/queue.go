package api

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"

	"downstream/internal/store"
)

const (
	msgJobNotQueued = "This job is no longer in the queue."
	msgJobNotFound  = "This job is no longer in the queue or the history."
)

// getQueue serves GET /api/queue: queueSnapshotDTO from Engine.Queue.
func (h *handlers) getQueue(w http.ResponseWriter, r *http.Request) {
	q, err := h.deps.Engine.Queue(r.Context())
	if err != nil {
		h.fail(w, r, fmt.Errorf("read queue: %w", err))
		return
	}
	writeJSON(w, http.StatusOK, queueToDTO(q))
}

// patchQueue serves PATCH /api/queue {"paused": bool}: Engine.SetPaused,
// 204. A missing paused field is 400.
func (h *handlers) patchQueue(w http.ResponseWriter, r *http.Request) {
	var req patchQueueRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Paused == nil {
		writeError(w, http.StatusBadRequest, "paused is required.")
		return
	}
	if err := h.deps.Engine.SetPaused(r.Context(), *req.Paused); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// patchJob serves PATCH /api/queue/{id}: applies paused (PauseJob or
// ResumeJob), then category (SetJobCategory; unknown category is 400 with
// a message naming it), then position (MoveJob), and returns the updated
// jobDTO. An empty body is 400.
func (h *handlers) patchJob(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req patchJobRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Paused == nil && req.Position == nil && req.Category == nil {
		writeError(w, http.StatusBadRequest, "Nothing to change: send paused, category or position.")
		return
	}
	// Check the category first so a bad name changes nothing.
	var category string
	if req.Category != nil {
		cat, ok := h.category(w, r, *req.Category)
		if !ok {
			return
		}
		category = cat.Name
	}

	ctx := r.Context()
	eng := h.deps.Engine
	if req.Paused != nil {
		var err error
		if *req.Paused {
			err = eng.PauseJob(ctx, id)
		} else {
			err = eng.ResumeJob(ctx, id)
		}
		if err != nil {
			h.failGone(w, r, err, msgJobNotQueued)
			return
		}
	}
	if req.Category != nil {
		if err := eng.SetJobCategory(ctx, id, category); err != nil {
			h.failGone(w, r, err, msgJobNotQueued)
			return
		}
	}
	if req.Position != nil {
		if err := eng.MoveJob(ctx, id, *req.Position); err != nil {
			h.failGone(w, r, err, msgJobNotQueued)
			return
		}
	}

	d, err := eng.Job(ctx, id)
	if err != nil {
		h.failGone(w, r, fmt.Errorf("read job %s: %w", id, err), msgJobNotQueued)
		return
	}
	writeJSON(w, http.StatusOK, jobToDTO(d.Job))
}

// deleteJob serves DELETE /api/queue/{id}?deleteFiles=true|false (default
// false; any other value is 400): Engine.DeleteJob, 204.
func (h *handlers) deleteJob(w http.ResponseWriter, r *http.Request) {
	var deleteFiles bool
	switch r.URL.Query().Get("deleteFiles") {
	case "", "false":
	case "true":
		deleteFiles = true
	default:
		writeError(w, http.StatusBadRequest, "deleteFiles must be true or false.")
		return
	}
	if err := h.deps.Engine.DeleteJob(r.Context(), chi.URLParam(r, "id"), deleteFiles); err != nil {
		h.failGone(w, r, err, msgJobNotQueued)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// getJob serves GET /api/jobs/{id}: jobDetailDTO from Engine.Job, for
// queued and finished jobs.
func (h *handlers) getJob(w http.ResponseWriter, r *http.Request) {
	d, err := h.deps.Engine.Job(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		h.failGone(w, r, err, msgJobNotFound)
		return
	}
	writeJSON(w, http.StatusOK, jobDetailToDTO(d))
}

// category looks up a category by name; "" is the Default category. When
// ok is false the request has been answered: 400 naming an unknown
// category, 500 otherwise.
func (h *handlers) category(w http.ResponseWriter, r *http.Request, name string) (cat store.Category, ok bool) {
	var err error
	if name == "" {
		cat, err = h.deps.Store.DefaultCategory(r.Context())
	} else {
		cat, err = h.deps.Store.CategoryByName(r.Context(), name)
	}
	switch {
	case err == nil:
		return cat, true
	case errors.Is(err, store.ErrNotFound) && name != "":
		writeError(w, http.StatusBadRequest, fmt.Sprintf("Unknown category %q.", name))
	default:
		h.fail(w, r, fmt.Errorf("look up category %q: %w", name, err))
	}
	return store.Category{}, false
}

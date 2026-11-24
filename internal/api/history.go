package api

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"github.com/go-chi/chi/v5"

	"downstream/internal/store"
)

const msgJobInQueue = "The job is still in the queue. Remove it from the queue instead."

// listHistory serves GET /api/history: a historyPageDTO. Invalid status,
// limit or cursor are 400.
func (h *handlers) listHistory(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := store.HistoryFilter{
		Category: q.Get("category"),
		Text:     q.Get("text"),
		Cursor:   q.Get("cursor"),
	}
	switch s := store.JobState(q.Get("status")); s {
	case "", store.StateCompleted, store.StateFailed:
		f.Status = s
	default:
		writeError(w, http.StatusBadRequest, `status must be "completed" or "failed".`)
		return
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "limit must be a positive whole number.")
			return
		}
		f.Limit = n
	}
	page, err := h.deps.Store.ListHistory(r.Context(), f)
	if err != nil {
		h.fail(w, r, fmt.Errorf("list history: %w", err))
		return
	}
	out := historyPageDTO{
		Items:       make([]historyItemDTO, len(page.Items)),
		NextCursor:  stringPtr(page.NextCursor),
		FailedCount: page.FailedCount,
	}
	for i, e := range page.Items {
		out.Items[i] = historyToDTO(e)
	}
	writeJSON(w, http.StatusOK, out)
}

// deleteHistory serves DELETE /api/history/{id}?deleteFiles=: removes the
// finished job and answers 204. With deleteFiles=true it then removes the
// output folder of a completed job, or the job folder of a failed one.
func (h *handlers) deleteHistory(w http.ResponseWriter, r *http.Request) {
	deleteFiles := false
	switch v := r.URL.Query().Get("deleteFiles"); v {
	case "", "false":
	case "true":
		deleteFiles = true
	default:
		writeError(w, http.StatusBadRequest, `deleteFiles must be "true" or "false".`)
		return
	}
	entry, job, err := h.deps.Store.DeleteHistory(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		h.failConflict(w, r, err, msgJobInQueue, fmt.Errorf("delete history: %w", err))
		return
	}
	if deleteFiles {
		if err := h.removeJobFiles(r, entry, job); err != nil {
			h.fail(w, r, err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// removeJobFiles deletes the files of a finished job. A path that is not
// inside the configured completed or incomplete folder is left alone and
// logged: both values come from the database, not from the request, but a
// moved or edited path must never make us delete something else.
func (h *handlers) removeJobFiles(r *http.Request, entry store.HistoryEntry, job store.Job) error {
	paths, err := h.deps.Store.Paths(r.Context())
	if err != nil {
		return fmt.Errorf("read paths: %w", err)
	}
	var target string
	if entry.Status == store.StateCompleted {
		target = entry.OutputPath
		if !inside(paths.Completed, target) {
			h.log.WarnContext(r.Context(), "history delete: output path is outside the completed folder, files kept",
				"job", job.ID)
			return nil
		}
	} else {
		if job.Dir == "" || !filepath.IsLocal(job.Dir) {
			return nil
		}
		target = filepath.Join(paths.Incomplete, job.Dir)
		if !inside(paths.Incomplete, target) {
			return nil
		}
	}
	if err := os.RemoveAll(target); err != nil {
		return fmt.Errorf("delete files of job %s: %w", job.ID, err)
	}
	return nil
}

// inside reports whether target is a strict descendant of root.
func inside(root, target string) bool {
	if root == "" || target == "" {
		return false
	}
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(target))
	return err == nil && rel != "." && filepath.IsLocal(rel)
}

// retryHistory serves POST /api/history/{id}/retry with an optional
// {"stage": "download"|"repair"|"extract"} body (empty body or no stage:
// "download"): 200 with the requeued jobDTO, 400 for an unknown stage,
// 404 for an unknown job, 409 when the job is not failed or the stage is
// later than where it failed.
func (h *handlers) retryHistory(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusNotImplemented, "not implemented")
}

package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"github.com/go-chi/chi/v5"

	"downstream/internal/engine"
	"downstream/internal/store"
)

const (
	errHistoryGone     = "This item is no longer in the history."
	msgJobInQueue      = "The job is still in the queue. Remove it from the queue instead."
	msgCannotRetry     = "This job cannot be retried from that step. Only failed jobs can be retried, and not from a later step than the one that failed."
	msgDownloadDamaged = "Downloading again cannot help: some articles of this job arrived damaged and would fail again."
	msgJobDamaged      = "The stored job is damaged and cannot be retried."
)

// listHistory serves GET /api/history: a historyPageDTO. Invalid status,
// limit (not a whole number from 1 to 200) or cursor are 400.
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
		if err != nil || n < 1 || n > store.MaxHistoryLimit {
			writeError(w, http.StatusBadRequest, "limit must be a whole number from 1 to 200.")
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
// finished job and answers 204. With deleteFiles=true the files go first:
// the output folder of a completed job, or the job folder of a failed one.
// If that fails the entry is still there (500), so the call can be
// repeated. Files that are not ours to delete are kept with a warning in
// the log and the entry is still removed, so it never gets stuck.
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
	h.historyMu.Lock()
	defer h.historyMu.Unlock()
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	job, err := h.deps.Store.Job(ctx, id)
	if err == nil && job.Position >= 0 {
		writeError(w, http.StatusConflict, msgJobInQueue)
		return
	}
	var entry store.HistoryEntry
	if err == nil {
		entry, err = h.deps.Store.HistoryEntry(ctx, id)
	}
	if err != nil {
		h.failHistory(w, r, err)
		return
	}
	if deleteFiles {
		if err := h.removeJobFiles(r, entry, job); err != nil {
			h.fail(w, r, err)
			return
		}
	}
	if _, _, err := h.deps.Store.DeleteHistory(ctx, id); err != nil {
		h.failHistory(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// failHistory answers the store errors of the history routes.
func (h *handlers) failHistory(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, errHistoryGone)
	case errors.Is(err, store.ErrConflict):
		writeError(w, http.StatusConflict, msgJobInQueue)
	default:
		h.fail(w, r, fmt.Errorf("delete history: %w", err))
	}
}

// removeJobFiles deletes the files of a finished job. The folders are the
// ones in effect (engine PathsInEffect): the saved paths, or the defaults
// under the data dir when none were saved. A path that is not inside the
// completed or incomplete folder in effect is left alone and logged: both
// values come from the database, not from the request, but a moved or
// edited path must never make us delete something else.
func (h *handlers) removeJobFiles(r *http.Request, entry store.HistoryEntry, job store.Job) error {
	paths, err := h.deps.Engine.PathsInEffect(r.Context())
	if err != nil {
		return fmt.Errorf("read paths: %w", err)
	}
	ctx := r.Context()
	keep := func(ctx context.Context, reason string) error {
		h.log.WarnContext(ctx, "history delete: files kept", "job", job.ID, "reason", reason)
		return nil
	}
	var target string
	if entry.Status == store.StateCompleted {
		target = entry.OutputPath
		if paths.Completed == "" || !inside(paths.Completed, target) {
			return keep(ctx, "the output path is empty or not inside the completed folder")
		}
	} else {
		// The engine writes a single path element (engine jobPath). Anything
		// else, such as "a/..", "a/../Other" or "link/x", could reach
		// another job's folder or follow a symlink out of the folder.
		if job.Dir == "" || job.Dir == "." || job.Dir == ".." || job.Dir != filepath.Base(job.Dir) {
			return keep(ctx, "the job folder name is not a single folder name")
		}
		if paths.Incomplete == "" {
			return keep(ctx, "the incomplete folder is not configured")
		}
		target = filepath.Join(paths.Incomplete, job.Dir)
		// IsLocal accepts "." and "a/..", which clean to the incomplete
		// folder itself and would delete every queued job.
		if !inside(paths.Incomplete, target) {
			return keep(ctx, "the job folder is not inside the incomplete folder")
		}
	}
	if _, err := os.Lstat(target); errors.Is(err, fs.ErrNotExist) {
		return keep(ctx, "the folder does not exist")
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
// not in its retryStages (engine.RetryStages); a download refused only
// because of damaged articles has its own message.
func (h *handlers) retryHistory(w http.ResponseWriter, r *http.Request) {
	var in retryInputDTO
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBytes)
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil && !errors.Is(err, io.EOF) {
		if isTooLarge(err) {
			writeError(w, http.StatusRequestEntityTooLarge, "The request body is too large.")
			return
		}
		writeError(w, http.StatusBadRequest, "The request body is not valid JSON for this route.")
		return
	}
	stage := engine.RetryDownload
	switch s := engine.RetryStage(in.Stage); s {
	case "":
	case engine.RetryDownload, engine.RetryRepair, engine.RetryExtract:
		stage = s
	default:
		writeError(w, http.StatusBadRequest, `stage must be "download", "repair" or "extract".`)
		return
	}
	h.historyMu.Lock()
	defer h.historyMu.Unlock()
	v, err := h.deps.Engine.RetryJob(r.Context(), chi.URLParam(r, "id"), stage)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, errHistoryGone)
		return
	}
	if errors.Is(err, engine.ErrJobDamaged) {
		writeError(w, http.StatusConflict, msgJobDamaged)
		return
	}
	if errors.Is(err, engine.ErrDownloadDamaged) {
		writeError(w, http.StatusConflict, msgDownloadDamaged)
		return
	}
	if errors.Is(err, engine.ErrInvalidState) {
		writeError(w, http.StatusConflict, msgCannotRetry)
		return
	}
	if err != nil {
		h.fail(w, r, fmt.Errorf("retry job: %w", err))
		return
	}
	writeJSON(w, http.StatusOK, jobToDTO(v))
}

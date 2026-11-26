package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"downstream/internal/engine"
	"downstream/internal/store"
)

// pathInfoDTO is one folder in the Paths response.
type pathInfoDTO struct {
	Path      string `json:"path"`
	FreeBytes *int64 `json:"freeBytes"`
	Writable  bool   `json:"writable"`
}

// pathsDTO is the Paths response; Watch is nil when the watch folder is off.
type pathsDTO struct {
	Incomplete pathInfoDTO  `json:"incomplete"`
	Completed  pathInfoDTO  `json:"completed"`
	Watch      *pathInfoDTO `json:"watch"`
}

func toPathInfoDTO(p engine.PathInfo) pathInfoDTO {
	dto := pathInfoDTO{Path: p.Path, Writable: p.Writable}
	if p.FreeBytes >= 0 {
		dto.FreeBytes = &p.FreeBytes
	}
	return dto
}

func toPathsDTO(p engine.PathsInfo) pathsDTO {
	dto := pathsDTO{Incomplete: toPathInfoDTO(p.Incomplete), Completed: toPathInfoDTO(p.Completed)}
	if p.Watch != nil {
		w := toPathInfoDTO(*p.Watch)
		dto.Watch = &w
	}
	return dto
}

// getPaths serves GET /api/settings/paths (docs/api.md, Settings): the
// stored folders (engine defaults under the data dir when unset) as Paths,
// each PathInfo with freeBytes (null when unknown) and writable; watch is
// null when the watch folder is off. It works while the engine is not
// running and creates nothing.
func (h *handlers) getPaths(w http.ResponseWriter, r *http.Request) {
	info, err := h.deps.Engine.Paths(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toPathsDTO(info))
}

// putPaths serves PUT /api/settings/paths with PathsInput: absolute paths
// only (400 otherwise), missing folders are created, completed and watch
// apply at once, incomplete only while the queue is empty (409 otherwise).
// incomplete and completed are required strings; watch null, missing or ""
// turns the watch folder off. Answers with the new Paths; 503 while the
// engine is starting or stopping.
func (h *handlers) putPaths(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Incomplete *string         `json:"incomplete"`
		Completed  *string         `json:"completed"`
		Watch      json.RawMessage `json:"watch"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	var watch *string
	if body.Incomplete == nil || body.Completed == nil ||
		(body.Watch != nil && json.Unmarshal(body.Watch, &watch) != nil) {
		writeError(w, http.StatusBadRequest, "Send incomplete and completed (absolute folder paths) and watch (an absolute folder path or null).")
		return
	}
	req := store.Paths{Incomplete: *body.Incomplete, Completed: *body.Completed}
	if watch != nil {
		req.Watch = *watch
	}

	info, err := h.deps.Engine.SetPaths(r.Context(), req)
	var pathErr *engine.PathError
	switch {
	case errors.As(err, &pathErr):
		writeError(w, http.StatusBadRequest, pathErr.Message)
	case errors.Is(err, engine.ErrQueueNotEmpty):
		writeError(w, http.StatusConflict, "Finish or remove the jobs in the queue before you move the incomplete folder.")
	case err != nil:
		h.fail(w, r, err)
	default:
		writeJSON(w, http.StatusOK, toPathsDTO(info))
	}
}

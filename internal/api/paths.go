package api

import "net/http"

// getPaths serves GET /api/settings/paths (docs/api.md, Settings): the
// stored folders (engine defaults under the data dir when unset) as Paths,
// each PathInfo with freeBytes (null when unknown) and writable; watch is
// null when the watch folder is off.
func (h *handlers) getPaths(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusNotImplemented, "not implemented")
}

// putPaths serves PUT /api/settings/paths with PathsInput: absolute paths
// only (400 otherwise), missing folders are created, completed and watch
// apply at once, incomplete only while the queue is empty (409 otherwise).
// Answers with the new Paths; 503 while the engine is starting or
// stopping.
func (h *handlers) putPaths(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusNotImplemented, "not implemented")
}

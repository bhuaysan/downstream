package api

import "net/http"

// getTools serves GET /api/tools: []toolStatusDTO, par2, unrar and 7z in
// that order.
func (h *handlers) getTools(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusNotImplemented, "not implemented")
}

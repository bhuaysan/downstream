package api

import "net/http"

// getStatus serves GET /api/status: statusDTO from Engine.Status.
func (h *handlers) getStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, statusToDTO(h.deps.Engine.Status()))
}

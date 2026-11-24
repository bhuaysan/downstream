package api

import "net/http"

// getStatus serves GET /api/status: statusDTO from Engine.Status.
func (h *handlers) getStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, statusToDTO(h.deps.Engine.Status()))
}

// putSpeedLimit serves PUT /api/settings/speed-limit {"bytesPerSecond":
// number|null}: Engine.SetSpeedLimit (null → 0), 204. Negative is 400.
func (h *handlers) putSpeedLimit(w http.ResponseWriter, r *http.Request) {
	var req speedLimitRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	var limit int64
	if req.BytesPerSecond != nil {
		limit = *req.BytesPerSecond
	}
	if limit < 0 {
		writeError(w, http.StatusBadRequest, "bytesPerSecond must not be negative.")
		return
	}
	if err := h.deps.Engine.SetSpeedLimit(r.Context(), limit); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

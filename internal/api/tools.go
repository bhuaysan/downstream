package api

import "net/http"

// getTools serves GET /api/tools: []toolStatusDTO in the order
// postproc.Tools.Status reports them (par2, unrar, 7z). The tools are
// looked up once at startup, so the list never changes while the daemon
// runs.
func (h *handlers) getTools(w http.ResponseWriter, _ *http.Request) {
	out := make([]toolStatusDTO, len(h.deps.Tools))
	for i, t := range h.deps.Tools {
		out[i] = toolStatusDTO{
			Name:      string(t.Name),
			Available: t.Available,
			Path:      stringPtr(t.Path),
			Version:   stringPtr(t.Version),
			Message:   stringPtr(t.Message),
		}
	}
	writeJSON(w, http.StatusOK, out)
}

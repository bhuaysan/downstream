package api

import (
	"errors"
	"net/http"
)

// errNotImplemented marks API stubs until they are implemented.
var errNotImplemented = errors.New("api: not implemented")

// getDownloadSettings serves GET /api/settings/downloads: the speed limit
// (Engine status / store; null when there is none) and the cleanup flag
// from the store.
func (h *handlers) getDownloadSettings(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusNotImplemented, errNotImplemented.Error())
}

// putDownloadSettings serves PUT /api/settings/downloads with a full
// DownloadSettings body: speedLimit null → no limit, a negative number →
// 400; it applies the limit with Engine.SetSpeedLimit (works only while the
// engine runs: 503 otherwise, as other commands), stores the cleanup flag,
// and answers 200 with the stored DownloadSettings. A missing field is 400.
func (h *handlers) putDownloadSettings(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusNotImplemented, errNotImplemented.Error())
}

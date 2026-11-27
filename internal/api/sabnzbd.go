package api

import (
	"errors"
	"net/http"
	"time"

	"downstream/internal/store"
)

// The SABnzbd API (docs/specs/sabnzbd.md, docs/api.md "SABnzbd API") lets
// Sonarr, Radarr, Lidarr and Prowlarr use Downstream as a "SABnzbd"
// download client. It is served at /api itself and dispatched on the
// "mode" query parameter. Unlike the REST routes it authenticates on its
// own (the apikey parameter against store.SabnzbdKey, never X-Api-Key or
// the session cookie), always answers HTTP 200 with JSON, and reports
// errors as sabnzbdError bodies.

// sabMsgNotImplemented answers an unknown mode or name, as SABnzbd does.
// The other texts are in docs/specs/sabnzbd.md and docs/api.md.
const sabMsgNotImplemented = "not implemented"

// sabnzbdError is the body of every SABnzbd API error. Response shapes are
// in docs/specs/sabnzbd.md; the implementation adds their types here.
type sabnzbdError struct {
	Status bool   `json:"status"`
	Error  string `json:"error"`
}

// sabnzbd serves GET and POST /api with a "mode" query parameter. It reads
// parameters from the query and, for POST, from the form too (multipart for
// addfile). Supported modes: version (no key needed), get_config, addfile,
// addurl, queue (list, name=delete) and history (list, name=delete). A
// missing or wrong key, an unknown mode or name, and every failure answer
// HTTP 200 with a sabnzbdError. A wrong key is logged at WARN; the query
// string is never logged.
func (h *handlers) sabnzbd(w http.ResponseWriter, r *http.Request) {
	_ = r
	writeJSON(w, http.StatusOK, sabnzbdError{Error: sabMsgNotImplemented})
}

// getSabnzbdSettings serves GET /api/settings/sabnzbd: SabnzbdSettings
// ({"apiKey"}, docs/api.md), the key created on first use.
func (h *handlers) getSabnzbdSettings(w http.ResponseWriter, r *http.Request) {
	h.fail(w, r, errors.New("sabnzbd settings: not implemented"))
}

// regenerateSabnzbdKey serves POST /api/settings/sabnzbd/key: a new
// SABnzbd key, answered as SabnzbdSettings.
func (h *handlers) regenerateSabnzbdKey(w http.ResponseWriter, r *http.Request) {
	h.fail(w, r, errors.New("sabnzbd key: not implemented"))
}

// sabnzbdStatus maps a job state to the status of a SABnzbd queue or
// history slot (docs/specs/sabnzbd.md, the mapping table under
// "mode=queue"; completed and failed map to Completed and Failed). It
// returns only names of Sonarr's SabnzbdDownloadStatus; an unknown state
// gives "Queued".
//
//nolint:unused // M7 stub: the tests call it; the implementation drops this directive
func sabnzbdStatus(s store.JobState) string {
	_ = s
	return ""
}

// sabnzbdTimeLeft formats an ETA as SABnzbd's timeleft: "H:MM:SS" below a
// day, "D:HH:MM:SS" from one day on, "0:00:00" for nil or a negative
// duration. Seconds are truncated.
//
//nolint:unused // M7 stub: the tests call it; the implementation drops this directive
func sabnzbdTimeLeft(eta *time.Duration) string {
	_ = eta
	return ""
}

// sabnzbdCategoryName is the name the SABnzbd API shows for a category:
// "*" for the Default category, otherwise the name in lower case.
//
//nolint:unused // M7 stub: the tests call it; the implementation drops this directive
func sabnzbdCategoryName(c store.Category) string {
	_ = c
	return ""
}

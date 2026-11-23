//nolint:unused,revive // Contract stub: the tests written next use it; the implementation removes this line.
package api

import (
	"errors"
	"log/slog"
	"net/http"
)

// errNotImplemented marks the API stubs until they are implemented.
var errNotImplemented = errors.New("api: not implemented")

// handlers holds the dependencies of the REST handlers.
type handlers struct {
	deps Deps
	log  *slog.Logger
}

// Error mapping shared by all handlers (docs/api.md "Conventions"): bad
// JSON or invalid input 400 with a plain message; engine.ErrNotFound and
// store.ErrNotFound 404; engine.ErrInvalidState 409; engine.ErrNotRunning
// 503 "Downstream is starting or stopping. Try again in a moment.";
// anything else 500 "internal error" with the error logged (never with
// passwords or URLs that carry apikey=). Request bodies are limited with
// http.MaxBytesReader: 1 MiB for JSON, maxUploadBytes for NZB uploads.
const (
	maxJSONBytes   = 1 << 20
	maxUploadBytes = 100 << 20
)

func notImplemented(w http.ResponseWriter) {
	writeError(w, http.StatusNotImplemented, errNotImplemented.Error())
}

// getStatus serves GET /api/status: statusDTO from Engine.Status.
func (h *handlers) getStatus(w http.ResponseWriter, r *http.Request) { notImplemented(w) }

// getQueue serves GET /api/queue: queueSnapshotDTO from Engine.Queue.
func (h *handlers) getQueue(w http.ResponseWriter, r *http.Request) { notImplemented(w) }

// patchQueue serves PATCH /api/queue {"paused": bool}: Engine.SetPaused,
// 204. A missing paused field is 400.
func (h *handlers) patchQueue(w http.ResponseWriter, r *http.Request) { notImplemented(w) }

// patchJob serves PATCH /api/queue/{id}: applies paused (PauseJob or
// ResumeJob), then category (SetJobCategory; unknown category is 400 with
// a message naming it), then position (MoveJob), and returns the updated
// jobDTO. An empty body is 400.
func (h *handlers) patchJob(w http.ResponseWriter, r *http.Request) { notImplemented(w) }

// deleteJob serves DELETE /api/queue/{id}?deleteFiles=true|false (default
// false; any other value is 400): Engine.DeleteJob, 204.
func (h *handlers) deleteJob(w http.ResponseWriter, r *http.Request) { notImplemented(w) }

// getJob serves GET /api/jobs/{id}: jobDetailDTO from Engine.Job, for
// queued and finished jobs.
func (h *handlers) getJob(w http.ResponseWriter, r *http.Request) { notImplemented(w) }

// addNZB serves POST /api/nzb. Multipart (fields: files repeated,
// category, paused) adds each file as its own job with the file name
// without .nzb/.nzb.gz as name and source "upload"; JSON {url, category,
// paused} fetches the URL with Deps.HTTPClient (http and https only, body
// capped at nzb.MaxSize, source "url", name from Content-Disposition or
// the last path element). One bad file does not stop the others: each
// gets an item with jobId or a plain error: "Not an NZB file" for parse
// errors, "The URL returned a web page, not an NZB. Check that the link
// includes your indexer key." for an HTML response, the HTTP status for
// other failed fetches. An unknown category is 400 for the whole request.
// The response is 200 with addNZBResultDTO. The URL is never logged with
// its query string.
func (h *handlers) addNZB(w http.ResponseWriter, r *http.Request) { notImplemented(w) }

// putSpeedLimit serves PUT /api/settings/speed-limit {"bytesPerSecond":
// number|null}: Engine.SetSpeedLimit (null → 0), 204. Negative is 400.
func (h *handlers) putSpeedLimit(w http.ResponseWriter, r *http.Request) { notImplemented(w) }

// listServers serves GET /api/servers: []serverDTO by priority.
func (h *handlers) listServers(w http.ResponseWriter, r *http.Request) { notImplemented(w) }

// createServer serves POST /api/servers: validates the input (name and
// host not empty, port 1–65535, connections 1–100, priority >= 0; 400
// with a message naming the field), stores it, calls
// Engine.ReloadServers (ErrNotRunning is ignored) and returns 201 with
// the serverDTO.
func (h *handlers) createServer(w http.ResponseWriter, r *http.Request) { notImplemented(w) }

// updateServer serves PUT /api/servers/{id}: like createServer, 200.
func (h *handlers) updateServer(w http.ResponseWriter, r *http.Request) { notImplemented(w) }

// deleteServer serves DELETE /api/servers/{id}: store, ReloadServers, 204.
func (h *handlers) deleteServer(w http.ResponseWriter, r *http.Request) { notImplemented(w) }

// testServer serves POST /api/servers/{id}/test: runs nntp.TestConnection
// on the stored server, saves the status (ok, login-failed or
// unreachable) with the test time, calls ReloadServers when the status
// changed, and returns 200 with serverTestResultDTO even when the test
// fails. Error codes: nntp.ErrAuthFailed and ErrInsecureAuth
// "login-rejected"; ErrTooManyConnections "too-many-connections"; TLS
// handshake and certificate errors "tls"; everything else "unreachable".
// The message is plain language for the UI and never contains the
// password.
func (h *handlers) testServer(w http.ResponseWriter, r *http.Request) { notImplemented(w) }

// testServerInput serves POST /api/servers/test with an unsaved
// serverInputDTO: validates it like createServer and tests it like
// testServer, without storing anything.
func (h *handlers) testServerInput(w http.ResponseWriter, r *http.Request) { notImplemented(w) }

// events serves GET /api/events as Server-Sent Events: Content-Type
// text/event-stream, Cache-Control no-cache. Each engine.Event becomes
// "event: <type>\ndata: <json DTO>\n\n" (status → statusDTO, job.updated →
// jobDTO, job.removed {"id"}, queue.paused {"paused"}, history.added →
// historyItemDTO) and is flushed at once. A ": ping" comment
// every 15 s keeps proxies from closing the stream. The stream ends when
// the request context ends or the engine closes the subscription (the
// browser then reconnects). No initial dump is sent.
func (h *handlers) events(w http.ResponseWriter, r *http.Request) { notImplemented(w) }

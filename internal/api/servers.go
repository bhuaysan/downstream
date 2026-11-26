package api

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"downstream/internal/engine"
	"downstream/internal/nntp"
	"downstream/internal/store"
)

const (
	errCodeUnreachable   = "unreachable"
	errCodeTLS           = "tls"
	errCodeLoginRejected = "login-rejected"
	errCodeTooManyConns  = "too-many-connections"
)

// listServers serves GET /api/servers: []serverDTO by priority.
func (h *handlers) listServers(w http.ResponseWriter, r *http.Request) {
	servers, err := h.deps.Store.ListServers(r.Context())
	if err != nil {
		h.fail(w, r, fmt.Errorf("list servers: %w", err))
		return
	}
	out := make([]serverDTO, len(servers))
	for i, s := range servers {
		out[i] = serverToDTO(s)
	}
	writeJSON(w, http.StatusOK, out)
}

// decodeServerInput reads and validates a serverInputDTO. When ok is false
// the request has been answered.
func decodeServerInput(w http.ResponseWriter, r *http.Request) (in serverInputDTO, ok bool) {
	if !decodeJSON(w, r, &in) {
		return in, false
	}
	if msg := validateServerInput(in); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return in, false
	}
	return in, true
}

// validateServerInput returns a message naming the first invalid field, or
// "" when the input is valid.
func validateServerInput(in serverInputDTO) string {
	switch {
	case in.Name == "":
		return "name must not be empty."
	case in.Host == "":
		return "host must not be empty."
	case in.Port < 1 || in.Port > 65535:
		return "port must be between 1 and 65535."
	case in.Connections < 1 || in.Connections > 100:
		return "connections must be between 1 and 100."
	case in.Priority < 0:
		return "priority must not be negative."
	}
	return ""
}

// reloadServers tells the engine about a server change. An engine that is
// not running reads the servers when it starts, so ErrNotRunning is fine.
func (h *handlers) reloadServers(r *http.Request) error {
	if err := h.deps.Engine.ReloadServers(r.Context()); err != nil && !errors.Is(err, engine.ErrNotRunning) {
		return fmt.Errorf("reload servers: %w", err)
	}
	return nil
}

// createServer serves POST /api/servers: validates the input (name and
// host not empty, port 1–65535, connections 1–100, priority >= 0; 400
// with a message naming the field), stores it, calls
// Engine.ReloadServers (ErrNotRunning is ignored) and returns 201 with
// the serverDTO.
func (h *handlers) createServer(w http.ResponseWriter, r *http.Request) {
	in, ok := decodeServerInput(w, r)
	if !ok {
		return
	}
	s, err := h.deps.Store.CreateServer(r.Context(), in.toStore())
	if err != nil {
		h.fail(w, r, fmt.Errorf("create server: %w", err))
		return
	}
	if err := h.reloadServers(r); err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, serverToDTO(s))
}

// updateServer serves PUT /api/servers/{id}: like createServer, 200.
func (h *handlers) updateServer(w http.ResponseWriter, r *http.Request) {
	in, ok := decodeServerInput(w, r)
	if !ok {
		return
	}
	s, err := h.deps.Store.UpdateServer(r.Context(), chi.URLParam(r, "id"), in.toStore())
	if err != nil {
		h.failGone(w, r, fmt.Errorf("update server: %w", err), msgServerGone)
		return
	}
	if err := h.reloadServers(r); err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, serverToDTO(s))
}

// deleteServer serves DELETE /api/servers/{id}: store, ReloadServers, 204.
func (h *handlers) deleteServer(w http.ResponseWriter, r *http.Request) {
	if err := h.deps.Store.DeleteServer(r.Context(), chi.URLParam(r, "id")); err != nil {
		h.failGone(w, r, fmt.Errorf("delete server: %w", err), msgServerGone)
		return
	}
	if err := h.reloadServers(r); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// msgServerBusyTest is the message of a saved-server test that found no
// free connection: Downstream itself may hold them all.
const msgServerBusyTest = "The server allows no more connections right now. Downstream or another news reader is using them, so this test could not open its own."

// testServer serves POST /api/servers/{id}/test: runs nntp.TestConnections
// with the server's connection count on the stored server; a passing test
// returns ok with the number of connections that opened and the message
// "Connected and logged in with N connections." (fewer than configured:
// "Connected and logged in, but only N of M connections opened." — still
// ok). It saves the status (ok, login-failed or
// unreachable) with the test time, calls ReloadServers when the status
// changed, and returns 200 with serverTestResultDTO even when the test
// fails. A "too-many-connections" result is the exception: the engine's own
// connections can fill the provider's limit (docs/ui-integration.md G6), so
// it says nothing about the server. Then the stored status and lastTestedAt
// stay unchanged, nothing is reloaded and the message is msgServerBusyTest.
// Error codes: nntp.ErrAuthFailed and ErrInsecureAuth "login-rejected";
// ErrTooManyConnections "too-many-connections"; TLS handshake and
// certificate errors "tls"; everything else "unreachable".
// The message is plain language for the UI and never contains the
// password.
func (h *handlers) testServer(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	srv, err := h.deps.Store.Server(r.Context(), id)
	if err != nil {
		h.failGone(w, r, fmt.Errorf("read server %s: %w", id, err), msgServerGone)
		return
	}
	res := h.testConnection(r, srv)
	if res.Error != nil && *res.Error == errCodeTooManyConns {
		res.Message = msgServerBusyTest
		writeJSON(w, http.StatusOK, res)
		return
	}

	status := store.ServerUnreachable
	switch {
	case res.OK:
		status = store.ServerOK
	case res.Error != nil && *res.Error == errCodeLoginRejected:
		status = store.ServerLoginFailed
	}
	if err := h.deps.Store.SetServerStatus(r.Context(), id, status, time.Now().UTC()); err != nil {
		h.fail(w, r, fmt.Errorf("save status of server %s: %w", id, err))
		return
	}
	if status != srv.Status {
		if err := h.reloadServers(r); err != nil {
			h.fail(w, r, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, res)
}

// testServerInput serves POST /api/servers/test with an unsaved
// serverInputDTO: validates it like createServer and tests it like
// testServer, without storing anything.
func (h *handlers) testServerInput(w http.ResponseWriter, r *http.Request) {
	in, ok := decodeServerInput(w, r)
	if !ok {
		return
	}
	srv := store.Server{
		Name:        in.Name,
		Host:        in.Host,
		Port:        in.Port,
		TLS:         in.TLS,
		Username:    in.Username,
		Connections: in.Connections,
	}
	if in.Password != nil {
		srv.Password = *in.Password
	}
	writeJSON(w, http.StatusOK, h.testConnection(r, srv))
}

// testConnection opens up to srv.Connections connections to srv with
// nntp.TestConnections and reports how many opened.
func (h *handlers) testConnection(r *http.Request, srv store.Server) serverTestResultDTO {
	ctx := r.Context()
	// Built like engine.poolConfig: the base TLS configuration is cloned
	// with ServerName set to the host.
	cfg := nntp.Config{
		Host:     srv.Host,
		Port:     srv.Port,
		TLS:      srv.TLS,
		Username: srv.Username,
		Password: srv.Password,
		MaxConns: srv.Connections,
	}
	if srv.TLS && h.deps.TLSConfig != nil {
		cfg.TLSConfig = h.deps.TLSConfig.Clone()
		cfg.TLSConfig.ServerName = srv.Host
	}

	opened, err := nntp.TestConnections(ctx, cfg, srv.Connections)
	if err == nil {
		msg := "Connected and logged in with " + plural(opened, "connection") + "."
		if opened < srv.Connections {
			msg = fmt.Sprintf("Connected and logged in, but only %d of %d connections opened.", opened, srv.Connections)
		}
		return serverTestResultDTO{OK: true, Connections: &opened, Message: msg}
	}
	// The error text can name the host and port but never the password:
	// nntp does not include credentials in its errors.
	h.log.InfoContext(ctx, "server test failed",
		"server", srv.Name, "host", srv.Host, "port", srv.Port, "error", err)
	code, msg := describeConnectionError(srv, err)
	return serverTestResultDTO{Error: &code, Message: msg}
}

// describeConnectionError maps a TestConnections error to the error code of
// docs/api.md and a message for the UI.
func describeConnectionError(srv store.Server, err error) (code, msg string) {
	switch {
	case errors.Is(err, nntp.ErrAuthFailed):
		return errCodeLoginRejected, "The server rejected the username or password."
	case errors.Is(err, nntp.ErrInsecureAuth):
		return errCodeLoginRejected, "A login needs a secure connection. Turn on TLS, or remove the username and password."
	case errors.Is(err, nntp.ErrTooManyConnections):
		return errCodeTooManyConns, "The server has no free connection for this account. Close other news readers and try again."
	case isTLSError(err):
		return errCodeTLS, "The secure connection to " + srv.Host + " failed. Check the port, and that the server's certificate is valid."
	default:
		return errCodeUnreachable, fmt.Sprintf("Could not connect to %s on port %d. Check the host and port.", srv.Host, srv.Port)
	}
}

// plural returns "1 connection" or "3 connections".
func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// isTLSError reports whether err is a TLS handshake or certificate error.
func isTLSError(err error) bool {
	var (
		recordHeader tls.RecordHeaderError
		recordHdrPtr *tls.RecordHeaderError
		certVerify   *tls.CertificateVerificationError
		alert        tls.AlertError
		unknownAuth  x509.UnknownAuthorityError
		hostname     x509.HostnameError
		certInvalid  x509.CertificateInvalidError
	)
	return errors.As(err, &recordHeader) ||
		errors.As(err, &recordHdrPtr) ||
		errors.As(err, &certVerify) ||
		errors.As(err, &alert) ||
		errors.As(err, &unknownAuth) ||
		errors.As(err, &hostname) ||
		errors.As(err, &certInvalid)
}

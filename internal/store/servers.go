package store

import (
	"context"
	"time"
)

// ServerStatus is the last known health of a server, shown in the UI.
type ServerStatus string

// Server statuses, as in docs/api.md.
const (
	ServerOK          ServerStatus = "ok"
	ServerLoginFailed ServerStatus = "login-failed"
	ServerUnreachable ServerStatus = "unreachable"
	ServerUntested    ServerStatus = "untested"
)

// Server is one news server. Password is for the daemon only; API
// responses carry HasPassword instead.
type Server struct {
	ID          string
	Name        string
	Host        string
	Port        int
	TLS         bool
	Username    string
	Password    string
	Connections int
	// Priority orders the servers: lowest number first. Servers with the
	// same number share the load.
	Priority int
	Enabled  bool
	Status   ServerStatus
	// LastTestedAt is the zero time when the server was never tested.
	LastTestedAt time.Time
}

// ServerInput is the editable part of a server. The store does not
// validate it; the API does.
type ServerInput struct {
	Name     string
	Host     string
	Port     int
	TLS      bool
	Username string
	// Password nil keeps the stored password on update and means "" on
	// create.
	Password    *string
	Connections int
	Priority    int
	Enabled     bool
}

// ListServers returns every server ordered by priority, then id.
func (s *Store) ListServers(ctx context.Context) ([]Server, error) {
	return nil, errNotImplemented
}

// Server returns one server, or ErrNotFound.
func (s *Store) Server(ctx context.Context, id string) (Server, error) {
	return Server{}, errNotImplemented
}

// CreateServer stores a new server with a generated id and status
// "untested".
func (s *Store) CreateServer(ctx context.Context, in ServerInput) (Server, error) {
	return Server{}, errNotImplemented
}

// UpdateServer replaces the editable fields of a server, keeping the stored
// password when in.Password is nil. A change to host, port, TLS, username
// or password resets the status to "untested". It returns ErrNotFound for
// an unknown id.
func (s *Store) UpdateServer(ctx context.Context, id string, in ServerInput) (Server, error) {
	return Server{}, errNotImplemented
}

// DeleteServer removes a server, or returns ErrNotFound. Per-job usage
// rows for it are kept.
func (s *Store) DeleteServer(ctx context.Context, id string) error {
	return errNotImplemented
}

// SetServerStatus records the result of a connection test or of the
// engine's health tracking. testedAt is stored as LastTestedAt unless it is
// the zero time, which keeps the previous value.
func (s *Store) SetServerStatus(ctx context.Context, id string, status ServerStatus, testedAt time.Time) error {
	return errNotImplemented
}

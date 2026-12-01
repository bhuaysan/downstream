package store

import (
	"context"
	"database/sql"
	"fmt"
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
	// ServerQuotaUsedUp is saved by the engine when the server's block is
	// used up and its runner stopped (docs/block-accounts.md).
	ServerQuotaUsedUp ServerStatus = "quota-used-up"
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
	// QuotaBytes is the size of the server's prepaid block, 0 for no
	// block. QuotaUsedBytes is how much of it is used: SaveProgress adds
	// the received bytes while QuotaBytes > 0, and the owner corrects it.
	// The block is used up when QuotaBytes > 0 and QuotaUsedBytes >=
	// QuotaBytes.
	QuotaBytes     int64
	QuotaUsedBytes int64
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
	// QuotaBytes and QuotaUsedBytes nil keep the stored values on update
	// and mean 0 on create. A value set on update replaces the stored one,
	// including bytes that checkpoints added since the caller read it.
	QuotaBytes     *int64
	QuotaUsedBytes *int64
}

const serverSelect = `SELECT id, name, host, port, tls, username, password, connections, priority, enabled, status, last_tested_at, quota_bytes, quota_used_bytes FROM servers`

func scanServer(r rowScanner) (Server, error) {
	var srv Server
	var tested sql.NullString
	err := r.Scan(&srv.ID, &srv.Name, &srv.Host, &srv.Port, &srv.TLS, &srv.Username, &srv.Password,
		&srv.Connections, &srv.Priority, &srv.Enabled, &srv.Status, &tested, &srv.QuotaBytes, &srv.QuotaUsedBytes)
	if err != nil {
		return Server{}, fmt.Errorf("scan server: %w", err)
	}
	srv.LastTestedAt, err = parseTime(tested)
	return srv, err
}

// affected returns ErrNotFound when a statement matched no row.
func affected(res sql.Result, what string) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	if n == 0 {
		return fmt.Errorf("%s: %w", what, ErrNotFound)
	}
	return nil
}

// ListServers returns every server ordered by priority, then id.
func (s *Store) ListServers(ctx context.Context) ([]Server, error) {
	rows, err := s.db.QueryContext(ctx, serverSelect+" ORDER BY priority, id")
	if err != nil {
		return nil, fmt.Errorf("list servers: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Server
	for rows.Next() {
		srv, err := scanServer(rows)
		if err != nil {
			return nil, fmt.Errorf("list servers: %w", err)
		}
		out = append(out, srv)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list servers: %w", err)
	}
	return out, nil
}

// Server returns one server, or ErrNotFound.
func (s *Store) Server(ctx context.Context, id string) (Server, error) {
	srv, err := scanServer(s.db.QueryRowContext(ctx, serverSelect+" WHERE id = ?", id))
	if err != nil {
		return Server{}, fmt.Errorf("get server %s: %w", id, notFound(err))
	}
	return srv, nil
}

// CreateServer stores a new server with a generated id and status
// "untested".
func (s *Store) CreateServer(ctx context.Context, in ServerInput) (Server, error) {
	id, err := newID()
	if err != nil {
		return Server{}, fmt.Errorf("create server: %w", err)
	}
	password := ""
	if in.Password != nil {
		password = *in.Password
	}
	var quota, used int64
	if in.QuotaBytes != nil {
		quota = *in.QuotaBytes
	}
	if in.QuotaUsedBytes != nil {
		used = *in.QuotaUsedBytes
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO servers (id, name, host, port, tls, username, password, connections, priority, enabled, status,
		                      quota_bytes, quota_used_bytes)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, in.Name, in.Host, in.Port, in.TLS, in.Username, password, in.Connections, in.Priority, in.Enabled, ServerUntested,
		quota, used)
	if err != nil {
		return Server{}, fmt.Errorf("create server: %w", err)
	}
	return s.Server(ctx, id)
}

// UpdateServer replaces the editable fields of a server, keeping the stored
// password when in.Password is nil. A change to host, port, TLS, username
// or password resets the status to "untested"; quota changes do not. Nil
// quota fields are kept in SQL, not through a stale read, so bytes added by
// a concurrent SaveProgress survive. It returns ErrNotFound for
// an unknown id.
func (s *Store) UpdateServer(ctx context.Context, id string, in ServerInput) (Server, error) {
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		cur, err := scanServer(tx.QueryRowContext(ctx, serverSelect+" WHERE id = ?", id))
		if err != nil {
			return notFound(err)
		}
		password := cur.Password
		if in.Password != nil {
			password = *in.Password
		}
		status := cur.Status
		if in.Host != cur.Host || in.Port != cur.Port || in.TLS != cur.TLS ||
			in.Username != cur.Username || password != cur.Password {
			status = ServerUntested
		}
		_, err = tx.ExecContext(ctx,
			`UPDATE servers SET name = ?, host = ?, port = ?, tls = ?, username = ?, password = ?,
			 connections = ?, priority = ?, enabled = ?, status = ?,
				 quota_bytes = COALESCE(?, quota_bytes), quota_used_bytes = COALESCE(?, quota_used_bytes)
				 WHERE id = ?`,
			in.Name, in.Host, in.Port, in.TLS, in.Username, password, in.Connections, in.Priority, in.Enabled, status,
			in.QuotaBytes, in.QuotaUsedBytes, id)
		if err != nil {
			return fmt.Errorf("update row: %w", err)
		}
		return nil
	})
	if err != nil {
		return Server{}, fmt.Errorf("update server %s: %w", id, err)
	}
	return s.Server(ctx, id)
}

// DeleteServer removes a server, or returns ErrNotFound. Per-job usage
// rows and its server_usage rows are kept: statistics outlive the server
// (0006_stats.sql), and ServerUsageTotals leaves it out.
func (s *Store) DeleteServer(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, "DELETE FROM servers WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("delete server %s: %w", id, err)
	}
	return affected(res, "delete server "+id)
}

// SetServerStatus records the result of a connection test or of the
// engine's health tracking. testedAt is stored as LastTestedAt unless it is
// the zero time, which keeps the previous value.
func (s *Store) SetServerStatus(ctx context.Context, id string, status ServerStatus, testedAt time.Time) error {
	res, err := s.db.ExecContext(ctx,
		"UPDATE servers SET status = ?, last_tested_at = COALESCE(?, last_tested_at) WHERE id = ?",
		status, nullTime(testedAt), id)
	if err != nil {
		return fmt.Errorf("set status of server %s: %w", id, err)
	}
	return affected(res, "set status of server "+id)
}

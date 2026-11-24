package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// Category maps downloads to an output folder.
type Category struct {
	ID   string
	Name string
	// Folder is relative to the completed path; "" means the completed
	// path itself.
	Folder string
	// IndexerCategories are the Newznab category ids that map here.
	IndexerCategories []int
	PostProcess       bool
	// IsDefault marks the Default category, which always exists.
	IsDefault bool
}

// Paths are the download folders. Empty strings mean "not set"; the
// engine then uses its defaults under the data dir. Watch "" disables the
// watch folder.
type Paths struct {
	Incomplete string
	Completed  string
	Watch      string
}

const (
	keySpeedLimit = "speed_limit"
	keyPaths      = "paths"

	keyCleanupAfterSuccess = "cleanup_after_success"
)

const categorySelect = `SELECT id, name, folder, indexer_categories, post_process, is_default FROM categories`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanCategory(r rowScanner) (Category, error) {
	var c Category
	var ic string
	if err := r.Scan(&c.ID, &c.Name, &c.Folder, &ic, &c.PostProcess, &c.IsDefault); err != nil {
		return Category{}, fmt.Errorf("scan category: %w", err)
	}
	if err := json.Unmarshal([]byte(ic), &c.IndexerCategories); err != nil {
		return Category{}, fmt.Errorf("decode indexer categories: %w", err)
	}
	return c, nil
}

// ListCategories returns every category, the Default category first, the
// rest by name.
func (s *Store) ListCategories(ctx context.Context) ([]Category, error) {
	rows, err := s.db.QueryContext(ctx, categorySelect+" ORDER BY is_default DESC, name")
	if err != nil {
		return nil, fmt.Errorf("list categories: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Category
	for rows.Next() {
		c, err := scanCategory(rows)
		if err != nil {
			return nil, fmt.Errorf("list categories: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list categories: %w", err)
	}
	return out, nil
}

// CategoryByName finds a category by its name, case-insensitively, or
// returns ErrNotFound.
func (s *Store) CategoryByName(ctx context.Context, name string) (Category, error) {
	c, err := scanCategory(s.db.QueryRowContext(ctx, categorySelect+" WHERE name = ? COLLATE NOCASE", name))
	if err != nil {
		return Category{}, fmt.Errorf("category %q: %w", name, notFound(err))
	}
	return c, nil
}

// DefaultCategory returns the Default category.
func (s *Store) DefaultCategory(ctx context.Context) (Category, error) {
	c, err := scanCategory(s.db.QueryRowContext(ctx, categorySelect+" WHERE is_default = 1"))
	if err != nil {
		return Category{}, fmt.Errorf("default category: %w", notFound(err))
	}
	return c, nil
}

// SpeedLimit returns the download limit in bytes per second; 0 means no
// limit, which is also the value when none was ever set.
func (s *Store) SpeedLimit(ctx context.Context) (int64, error) {
	var n int64
	if err := s.getSetting(ctx, keySpeedLimit, &n); err != nil {
		return 0, fmt.Errorf("get speed limit: %w", err)
	}
	return n, nil
}

// SetSpeedLimit stores the download limit; 0 means no limit. Negative
// values are stored as 0.
func (s *Store) SetSpeedLimit(ctx context.Context, bytesPerSecond int64) error {
	if err := s.putSetting(ctx, keySpeedLimit, max(bytesPerSecond, 0)); err != nil {
		return fmt.Errorf("set speed limit: %w", err)
	}
	return nil
}

// CleanupAfterSuccess reports whether par2 files and archives are deleted
// after a successful unpack (DownloadSettings.cleanupAfterSuccess in
// docs/api.md). It is true when never set.
func (s *Store) CleanupAfterSuccess(ctx context.Context) (bool, error) {
	on := true
	if err := s.getSetting(ctx, keyCleanupAfterSuccess, &on); err != nil {
		return false, fmt.Errorf("get cleanup after success: %w", err)
	}
	return on, nil
}

// SetCleanupAfterSuccess stores the cleanup setting.
func (s *Store) SetCleanupAfterSuccess(ctx context.Context, on bool) error {
	if err := s.putSetting(ctx, keyCleanupAfterSuccess, on); err != nil {
		return fmt.Errorf("set cleanup after success: %w", err)
	}
	return nil
}

// Paths returns the stored download folders, or zero Paths when none were
// set.
func (s *Store) Paths(ctx context.Context) (Paths, error) {
	var p Paths
	if err := s.getSetting(ctx, keyPaths, &p); err != nil {
		return Paths{}, fmt.Errorf("get paths: %w", err)
	}
	return p, nil
}

// SetPaths stores the download folders as given.
func (s *Store) SetPaths(ctx context.Context, p Paths) error {
	if err := s.putSetting(ctx, keyPaths, p); err != nil {
		return fmt.Errorf("set paths: %w", err)
	}
	return nil
}

// getSetting decodes the JSON value stored under key into v. A missing key
// leaves v untouched.
func (s *Store) getSetting(ctx context.Context, key string, v any) error {
	var raw string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = ?", key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read setting: %w", err)
	}
	if err := json.Unmarshal([]byte(raw), v); err != nil {
		return fmt.Errorf("decode setting %s: %w", key, err)
	}
	return nil
}

func (s *Store) putSetting(ctx context.Context, key string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("encode setting %s: %w", key, err)
	}
	_, err = s.db.ExecContext(ctx,
		"INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value",
		key, string(raw))
	if err != nil {
		return fmt.Errorf("write setting: %w", err)
	}
	return nil
}

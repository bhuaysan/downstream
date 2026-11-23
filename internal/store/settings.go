package store

import "context"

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

// ListCategories returns every category, the Default category first, the
// rest by name.
func (s *Store) ListCategories(ctx context.Context) ([]Category, error) {
	return nil, errNotImplemented
}

// CategoryByName finds a category by its name, case-insensitively, or
// returns ErrNotFound.
func (s *Store) CategoryByName(ctx context.Context, name string) (Category, error) {
	return Category{}, errNotImplemented
}

// DefaultCategory returns the Default category.
func (s *Store) DefaultCategory(ctx context.Context) (Category, error) {
	return Category{}, errNotImplemented
}

// SpeedLimit returns the download limit in bytes per second; 0 means no
// limit, which is also the value when none was ever set.
func (s *Store) SpeedLimit(ctx context.Context) (int64, error) {
	return 0, errNotImplemented
}

// SetSpeedLimit stores the download limit; 0 means no limit. Negative
// values are stored as 0.
func (s *Store) SetSpeedLimit(ctx context.Context, bytesPerSecond int64) error {
	return errNotImplemented
}

// Paths returns the stored download folders, or zero Paths when none were
// set.
func (s *Store) Paths(ctx context.Context) (Paths, error) {
	return Paths{}, errNotImplemented
}

// SetPaths stores the download folders as given.
func (s *Store) SetPaths(ctx context.Context, p Paths) error {
	return errNotImplemented
}

// Package store persists Downstream's state in SQLite (modernc.org/sqlite,
// pure Go): servers, categories, settings, jobs with their files and resume
// bitmaps, history and the per-job log.
//
// The schema lives in embedded SQL migrations (migrations/NNNN_name.sql),
// applied in order by Open. The applied version is PRAGMA user_version.
//
// Every write that belongs together runs in one transaction. Callers own
// the order of operations; in particular the engine fsyncs file data before
// it calls SaveProgress, so a bit in segments_done never points at data
// that is not on disk.
//
// Secrets (server passwords, indexer API keys) are stored as given. They
// are returned by the repository methods for the daemon's own use and must
// never reach logs or API responses.
package store

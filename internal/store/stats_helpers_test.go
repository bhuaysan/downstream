package store_test

// Helpers shared by the M13 statistics tests (stats_*_test.go).
//
// Time zone: every day in these tests is built with time.Local and compared
// as a local YYYY-MM-DD string, so the tests give the same result in any
// zone. Times are noon local, which stays clear of DST changes.

import (
	"database/sql"
	"errors"
	"math"
	"testing"
	"time"

	"downstream/internal/store"
)

// statsNow is the fixed "now" of the aggregation tests: Wednesday
// 2025-03-12, noon local. 2025-03-03 and 2025-03-10 are Mondays.
var statsNow = time.Date(2025, 3, 12, 12, 0, 0, 0, time.Local)

// noon returns noon local time of a calendar day.
func noon(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 12, 0, 0, 0, time.Local)
}

// noonOf returns noon local time of a YYYY-MM-DD day.
func noonOf(t *testing.T, day string) time.Time {
	t.Helper()
	d, err := time.ParseInLocation("2006-01-02", day, time.Local)
	if err != nil {
		t.Fatalf("bad day %q: %v", day, err)
	}
	return noon(d.Year(), d.Month(), d.Day())
}

// localDay is the local YYYY-MM-DD day of an instant.
func localDay(ts time.Time) string { return ts.In(time.Local).Format("2006-01-02") }

// statsOf runs Stats with the fixed statsNow and fails the test on error.
func statsOf(t *testing.T, st *store.Store, rng store.StatsRange, bucket store.StatsBucket) store.Stats {
	t.Helper()
	got, err := st.Stats(t.Context(), store.StatsQuery{Range: rng, Bucket: bucket, Now: statsNow})
	if err != nil {
		t.Fatalf("Stats(%s, %s): %v", rng, bucket, err)
	}
	return got
}

// jobStatSeed is one row of job_stats that a test writes directly, so the
// aggregation tests do not depend on the finish path.
type jobStatSeed struct {
	// ID "" generates "seed-N".
	ID string
	// Day is the local YYYY-MM-DD day; finished_at is noon of it.
	Day string
	// Status "" means completed; Source "" means upload.
	Status      string
	Category    string
	Source      string
	Indexer     string
	FailedStage string
	Size        int64
	Downloaded  int64
	Missing     int
	Total       int
	// Stage seconds; nil is NULL (the stage did not run).
	Download, Verify, Repair, Extract *float64
}

// secs returns a pointer to a number of seconds.
func secs(v float64) *float64 { return &v }

// seedJobStats inserts rows into job_stats through a raw connection.
func seedJobStats(t *testing.T, raw *sql.DB, rows ...jobStatSeed) {
	t.Helper()
	for _, r := range rows {
		if r.ID == "" {
			r.ID = "seed-" + string(rune('a'+rawCount(t, raw, "SELECT COUNT(*) FROM job_stats")))
		}
		if r.Status == "" {
			r.Status = "completed"
		}
		if r.Source == "" {
			r.Source = "upload"
		}
		finished := noonOf(t, r.Day).UTC().Format("2006-01-02T15:04:05.000000000Z07:00")
		rawExec(t, raw,
			`INSERT INTO job_stats (job_id, finished_at, day, status, category, source, indexer, size_bytes,
			 downloaded_bytes, missing_articles, total_articles, download_secs, verify_secs, repair_secs,
			 extract_secs, failed_stage) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			r.ID, finished, r.Day, r.Status, r.Category, r.Source, r.Indexer, r.Size, r.Downloaded,
			r.Missing, r.Total, nullFloat(r.Download), nullFloat(r.Verify), nullFloat(r.Repair),
			nullFloat(r.Extract), r.FailedStage)
	}
}

func nullFloat(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}

// seedIndexerUsage inserts one indexer_usage row through a raw connection.
func seedIndexerUsage(t *testing.T, raw *sql.DB, name, day string, searches, errs, latencySum, grabs int64) {
	t.Helper()
	rawExec(t, raw,
		`INSERT INTO indexer_usage (indexer_name, day, searches, errors, latency_ms_sum, grabs)
		 VALUES (?, ?, ?, ?, ?, ?)`, name, day, searches, errs, latencySum, grabs)
}

// bookUsage books bytes, articles and missing articles of a server on a
// local day through SaveProgress (noon local). The job does not exist, so
// only server_usage and the quota are written.
func bookUsage(t *testing.T, st *store.Store, serverID, day string, articles int, bytes, missing int64) {
	t.Helper()
	err := st.SaveProgress(t.Context(), store.Progress{
		At: noonOf(t, day),
		Servers: []store.ServerUsage{
			{JobID: "no-such-job", ServerID: serverID, Articles: articles, Bytes: bytes, Missing: missing},
		},
	})
	if err != nil {
		t.Fatalf("SaveProgress (usage of %s on %s): %v", serverID, day, err)
	}
}

// namedServer creates a server with the given name.
func namedServer(t *testing.T, st *store.Store, name string) store.Server {
	t.Helper()
	in := baseServerInput()
	in.Name = name
	srv, err := st.CreateServer(t.Context(), in)
	if err != nil {
		t.Fatalf("CreateServer(%q): %v", name, err)
	}
	return srv
}

// near reports whether a and b differ by less than 1e-9.
func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// wantFloatPtr fails the test unless got matches want (both nil, or both
// set and within 1e-9).
func wantFloatPtr(t *testing.T, what string, got, want *float64) {
	t.Helper()
	switch {
	case got == nil && want == nil:
	case got == nil || want == nil:
		t.Errorf("%s = %v, want %v", what, derefF(got), derefF(want))
	case !near(*got, *want):
		t.Errorf("%s = %v, want %v", what, *got, *want)
	}
}

func derefF(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}

// wantIntPtr fails the test unless got matches want (both nil or equal).
func wantIntPtr(t *testing.T, what string, got, want *int64) {
	t.Helper()
	switch {
	case got == nil && want == nil:
	case got == nil || want == nil:
		t.Errorf("%s = %v, want %v", what, derefI(got), derefI(want))
	case *got != *want:
		t.Errorf("%s = %d, want %d", what, *got, *want)
	}
}

func derefI(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

// jobStatRow is a job_stats row as the finish tests read it.
type jobStatRow struct {
	FinishedAt                        string
	Day, Status, Category, Source     string
	Indexer, FailedStage              string
	Size, Downloaded, Missing, Total  int64
	Download, Verify, Repair, Extract sql.NullFloat64
}

// readJobStat reads the job_stats row of a job; ok is false when there is
// none.
func readJobStat(t *testing.T, raw *sql.DB, jobID string) (row jobStatRow, ok bool) {
	t.Helper()
	err := raw.QueryRowContext(t.Context(),
		`SELECT finished_at, day, status, category, source, indexer, failed_stage, size_bytes,
		 downloaded_bytes, missing_articles, total_articles, download_secs, verify_secs, repair_secs,
		 extract_secs FROM job_stats WHERE job_id = ?`, jobID).
		Scan(&row.FinishedAt, &row.Day, &row.Status, &row.Category, &row.Source, &row.Indexer,
			&row.FailedStage, &row.Size, &row.Downloaded, &row.Missing, &row.Total,
			&row.Download, &row.Verify, &row.Repair, &row.Extract)
	if errors.Is(err, sql.ErrNoRows) {
		return jobStatRow{}, false
	}
	if err != nil {
		t.Fatalf("read job_stats of %s: %v", jobID, err)
	}
	return row, true
}

// wantNullSecs fails the test unless got is NULL (want nil) or within
// 10 ms of want.
func wantNullSecs(t *testing.T, what string, got sql.NullFloat64, want *float64) {
	t.Helper()
	switch {
	case want == nil && !got.Valid:
	case want == nil:
		t.Errorf("%s = %v, want NULL (the stage did not run)", what, got.Float64)
	case !got.Valid:
		t.Errorf("%s = NULL, want %v", what, *want)
	case math.Abs(got.Float64-*want) > 0.01:
		t.Errorf("%s = %v, want %v", what, got.Float64, *want)
	}
}

// wantFinishedAt fails the test unless the stored finished_at is the
// instant want.
func wantFinishedAt(t *testing.T, got string, want time.Time) {
	t.Helper()
	ts, err := time.Parse(time.RFC3339Nano, got)
	if err != nil {
		t.Errorf("finished_at = %q, want RFC 3339: %v", got, err)
		return
	}
	if !ts.Equal(want) {
		t.Errorf("finished_at = %s, want %s", ts.UTC().Format(time.RFC3339Nano), want.UTC().Format(time.RFC3339Nano))
	}
}

package store_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"downstream/internal/store"
)

// ixUsage is one row of indexer_usage without its key.
type ixUsage struct{ Searches, Errors, LatencyMsSum, Grabs int64 }

// indexerUsageRow reads the indexer_usage row of a name and day.
func indexerUsageRow(t *testing.T, raw *sql.DB, name, day string) (ixUsage, bool) {
	t.Helper()
	var u ixUsage
	err := raw.QueryRowContext(t.Context(),
		"SELECT searches, errors, latency_ms_sum, grabs FROM indexer_usage WHERE indexer_name = ? AND day = ?",
		name, day).Scan(&u.Searches, &u.Errors, &u.LatencyMsSum, &u.Grabs)
	if errors.Is(err, sql.ErrNoRows) {
		return ixUsage{}, false
	}
	if err != nil {
		t.Fatalf("read indexer_usage (%s, %s): %v", name, day, err)
	}
	return u, true
}

// RecordIndexerSearch and RecordIndexerGrab doc comments: counts add up
// per indexer name and local day; a failed search is still a search and
// its latency is booked; a grab-only day has zero searches.
func TestRecordIndexerSearchAndGrabAccumulate(t *testing.T) {
	st, path := openTestStorePath(t)
	raw := openRaw(t, path)
	ctx := t.Context()

	type call struct {
		name    string
		at      time.Time
		latency time.Duration
		failed  bool
		grab    bool
	}
	calls := []call{
		{name: "NZBgeek", at: at(1, 12, 0), latency: 100 * time.Millisecond},
		// Late evening and early morning, so the UTC date differs from the
		// local one in most zones: the local day decides.
		{name: "NZBgeek", at: at(1, 23, 30), latency: 250 * time.Millisecond, failed: true},
		{name: "NZBgeek", at: at(2, 0, 30), latency: 40 * time.Millisecond},
		{name: "Other", at: at(1, 12, 0), latency: 7 * time.Millisecond},
		{name: "NZBgeek", at: at(1, 13, 0), grab: true},
		{name: "NZBgeek", at: at(1, 14, 0), grab: true},
		{name: "OnlyGrabs", at: at(3, 9, 0), grab: true},
		// A failed search with zero latency is still booked.
		{name: "Slow", at: at(3, 9, 0), latency: 0, failed: true},
	}
	for i, c := range calls {
		var err error
		if c.grab {
			err = st.RecordIndexerGrab(ctx, c.name, c.at)
		} else {
			err = st.RecordIndexerSearch(ctx, c.name, c.at, c.latency, c.failed)
		}
		if err != nil {
			t.Fatalf("call %d (%+v): %v", i, c, err)
		}
	}

	want := []struct {
		name, day string
		u         ixUsage
	}{
		{"NZBgeek", "2025-03-01", ixUsage{Searches: 2, Errors: 1, LatencyMsSum: 350, Grabs: 2}},
		{"NZBgeek", "2025-03-02", ixUsage{Searches: 1, Errors: 0, LatencyMsSum: 40}},
		{"Other", "2025-03-01", ixUsage{Searches: 1, LatencyMsSum: 7}},
		{"OnlyGrabs", "2025-03-03", ixUsage{Grabs: 1}},
		{"Slow", "2025-03-03", ixUsage{Searches: 1, Errors: 1}},
	}
	for _, w := range want {
		got, ok := indexerUsageRow(t, raw, w.name, w.day)
		if !ok || got != w.u {
			t.Errorf("indexer_usage (%s, %s) = %+v (exists %v), want %+v", w.name, w.day, got, ok, w.u)
		}
	}
	if n := rawCount(t, raw, "SELECT COUNT(*) FROM indexer_usage"); n != len(want) {
		t.Errorf("indexer_usage has %d rows, want %d (one per name and day)", n, len(want))
	}
}

// A cancelled context books nothing and returns an error.
func TestRecordIndexerCancelledContext(t *testing.T) {
	st, path := openTestStorePath(t)
	raw := openRaw(t, path)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := st.RecordIndexerSearch(ctx, "NZBgeek", at(1, 12, 0), time.Millisecond, false); err == nil {
		t.Error("RecordIndexerSearch with a cancelled context returned nil, want an error")
	}
	if err := st.RecordIndexerGrab(ctx, "NZBgeek", at(1, 12, 0)); err == nil {
		t.Error("RecordIndexerGrab with a cancelled context returned nil, want an error")
	}
	if n := rawCount(t, raw, "SELECT COUNT(*) FROM indexer_usage"); n != 0 {
		t.Errorf("indexer_usage has %d rows after cancelled calls, want 0", n)
	}
}

// ResetStats doc comment: deletes job_stats, server_usage and
// indexer_usage; servers.quota_used_bytes, history, jobs, servers and
// indexers are not touched; Server.usage starts again at zero.
func TestResetStats(t *testing.T) {
	st, path := openTestStorePath(t)
	raw := openRaw(t, path)
	ctx := t.Context()

	srv := createQuotaServer(t, st, 1000, 0)
	ix := mustCreateIndexer(t, st, baseIndexerInput())
	job := createJob(t, st, "reset.me")
	if err := st.SaveProgress(ctx, store.Progress{
		At:      at(10, 12, 0),
		Servers: []store.ServerUsage{{JobID: job.ID, ServerID: srv.ID, Articles: 6, Bytes: 600, Missing: 2}},
	}); err != nil {
		t.Fatalf("SaveProgress: %v", err)
	}
	if err := st.FinishJob(ctx, finishInput(job, store.StateCompleted, at(10, 13, 0))); err != nil {
		t.Fatalf("FinishJob: %v", err)
	}
	if err := st.RecordIndexerSearch(ctx, ix.Name, at(10, 12, 0), 50*time.Millisecond, false); err != nil {
		t.Fatalf("RecordIndexerSearch: %v", err)
	}
	if err := st.RecordIndexerGrab(ctx, ix.Name, at(10, 12, 5)); err != nil {
		t.Fatalf("RecordIndexerGrab: %v", err)
	}
	for table, want := range map[string]int{"job_stats": 1, "server_usage": 1, "indexer_usage": 1} {
		if n := rawCount(t, raw, "SELECT COUNT(*) FROM "+table); n != want {
			t.Fatalf("%s has %d rows before the reset, want %d", table, n, want)
		}
	}

	if err := st.ResetStats(ctx); err != nil {
		t.Fatalf("ResetStats: %v", err)
	}

	for _, table := range []string{"job_stats", "server_usage", "indexer_usage"} {
		if n := rawCount(t, raw, "SELECT COUNT(*) FROM "+table); n != 0 {
			t.Errorf("%s has %d rows after the reset, want 0", table, n)
		}
	}
	// Block account: the used amount is the owner's, not a statistic.
	if got := quotaUsed(t, st, srv.ID); got != 600 {
		t.Errorf("QuotaUsedBytes after reset = %d, want 600 (not reset)", got)
	}
	totals, err := st.ServerUsageTotals(ctx, at(10, 12, 0))
	if err != nil {
		t.Fatalf("ServerUsageTotals: %v", err)
	}
	if len(totals) != 0 {
		t.Errorf("ServerUsageTotals after reset = %+v, want empty (Server.usage starts at zero)", totals)
	}
	// History, jobs, servers and indexers are not touched.
	if n := rawCount(t, raw, "SELECT COUNT(*) FROM history"); n != 1 {
		t.Errorf("history has %d rows after the reset, want 1", n)
	}
	if n := rawCount(t, raw, "SELECT COUNT(*) FROM jobs"); n != 1 {
		t.Errorf("jobs has %d rows after the reset, want 1", n)
	}
	if _, err := st.Server(ctx, srv.ID); err != nil {
		t.Errorf("Server after reset: %v", err)
	}
	if _, err := st.Indexer(ctx, ix.ID); err != nil {
		t.Errorf("Indexer after reset: %v", err)
	}

	got := statsOf(t, st, store.StatsRange30d, store.StatsBucketDay)
	if got.Since != "" || got.Totals.LifetimeBytes != 0 || got.Totals.JobsCompleted != 0 || len(got.Servers) != 0 || len(got.Indexers) != 0 {
		t.Errorf("Stats after reset = since %q, totals %+v, %d servers, %d indexers; want nothing recorded",
			got.Since, got.Totals, len(got.Servers), len(got.Indexers))
	}

	// Recording works again afterwards, and a reset of empty tables is fine.
	if err := st.SaveProgress(ctx, store.Progress{
		At:      at(11, 12, 0),
		Servers: []store.ServerUsage{{JobID: job.ID, ServerID: srv.ID, Articles: 1, Bytes: 5}},
	}); err != nil {
		t.Fatalf("SaveProgress after reset: %v", err)
	}
	if got := rawCount(t, raw, "SELECT COUNT(*) FROM server_usage"); got != 1 {
		t.Errorf("server_usage rows after a new booking = %d, want 1", got)
	}
	if err := st.ResetStats(ctx); err != nil {
		t.Fatalf("ResetStats: %v", err)
	}
	if err := st.ResetStats(ctx); err != nil {
		t.Errorf("ResetStats on empty tables: %v", err)
	}
}

package store_test

// Stats: totals, the servers and indexers tables, categories, failures and
// post-processing (docs/api.md "Statistics"). "now" is statsNow, so 7d is
// 2025-03-06 to 2025-03-12.

import (
	"slices"
	"testing"

	"downstream/internal/store"
)

func i64(v int64) *int64 { return &v }

func f64(v float64) *float64 { return &v }

// docs/api.md totals: successRate is completed / (completed + failed),
// nullable; avgSpeedBps is the sum of downloaded bytes divided by the sum
// of download seconds of the jobs in range that downloaded, rounded,
// nullable; a job outside the range does not count.
func TestStatsTotalsJobsRateAndSpeed(t *testing.T) {
	tests := []struct {
		name          string
		rows          []jobStatSeed
		wantCompleted int64
		wantFailed    int64
		wantRate      *float64
		wantSpeed     *int64
	}{
		{name: "no jobs"},
		{
			name: "three of four succeeded",
			rows: []jobStatSeed{
				{Day: "2025-03-10", Downloaded: 1000, Download: secs(10)},
				{Day: "2025-03-10", Downloaded: 1000, Download: secs(10)},
				{Day: "2025-03-11", Downloaded: 1000, Download: secs(10)},
				{Day: "2025-03-11", Status: "failed", FailedStage: "repairing", Downloaded: 1000, Download: secs(10)},
			},
			wantCompleted: 3, wantFailed: 1, wantRate: f64(0.75), wantSpeed: i64(100),
		},
		{
			name:          "only completed jobs is rate 1",
			rows:          []jobStatSeed{{Day: "2025-03-10"}, {Day: "2025-03-10"}},
			wantCompleted: 2, wantRate: f64(1),
		},
		{
			// A rate of 0 is a value, not "no data".
			name:       "only failed jobs is rate 0, not null",
			rows:       []jobStatSeed{{Day: "2025-03-10", Status: "failed", FailedStage: "downloading"}},
			wantFailed: 1, wantRate: f64(0),
		},
		{
			// "the jobs in range that downloaded (download_secs not NULL)"
			name: "speed ignores jobs without download seconds",
			rows: []jobStatSeed{
				{Day: "2025-03-10", Downloaded: 3000, Download: secs(10)},
				{Day: "2025-03-10", Downloaded: 999999},
			},
			wantCompleted: 2, wantRate: f64(1), wantSpeed: i64(300),
		},
		{
			// Sum of bytes over sum of seconds, not the mean of the ratios
			// (1000 and 111, mean 555).
			name: "speed is total bytes over total seconds",
			rows: []jobStatSeed{
				{Day: "2025-03-10", Downloaded: 1000, Download: secs(1)},
				{Day: "2025-03-10", Downloaded: 1000, Download: secs(9)},
			},
			wantCompleted: 2, wantRate: f64(1), wantSpeed: i64(200),
		},
		{
			name:          "speed rounds down",
			rows:          []jobStatSeed{{Day: "2025-03-10", Downloaded: 1000, Download: secs(3)}},
			wantCompleted: 1, wantRate: f64(1), wantSpeed: i64(333),
		},
		{
			name:          "speed rounds up",
			rows:          []jobStatSeed{{Day: "2025-03-10", Downloaded: 2000, Download: secs(3)}},
			wantCompleted: 1, wantRate: f64(1), wantSpeed: i64(667),
		},
		{
			name:          "speed is null when the download time is zero",
			rows:          []jobStatSeed{{Day: "2025-03-10", Downloaded: 100, Download: secs(0)}},
			wantCompleted: 1, wantRate: f64(1),
		},
		{
			name:          "speed is null when no job downloaded",
			rows:          []jobStatSeed{{Day: "2025-03-10", Downloaded: 100}},
			wantCompleted: 1, wantRate: f64(1),
		},
		{
			name: "a failed job that downloaded counts toward the speed",
			rows: []jobStatSeed{
				{Day: "2025-03-10", Downloaded: 1000, Download: secs(10)},
				{Day: "2025-03-10", Status: "failed", FailedStage: "repairing", Downloaded: 3000, Download: secs(10)},
			},
			wantCompleted: 1, wantFailed: 1, wantRate: f64(0.5), wantSpeed: i64(200),
		},
		{
			// 7d is 2025-03-06 to 2025-03-12, both ends included.
			name: "range edges",
			rows: []jobStatSeed{
				{Day: "2025-03-05", Status: "failed", FailedStage: "downloading"},
				{Day: "2025-03-06"},
				{Day: "2025-03-12"},
			},
			wantCompleted: 2, wantRate: f64(1),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st, path := openTestStorePath(t)
			seedJobStats(t, openRaw(t, path), tt.rows...)
			got := statsOf(t, st, store.StatsRange7d, store.StatsBucketDay).Totals
			if got.JobsCompleted != tt.wantCompleted || got.JobsFailed != tt.wantFailed {
				t.Errorf("JobsCompleted, JobsFailed = %d, %d; want %d, %d", got.JobsCompleted, got.JobsFailed, tt.wantCompleted, tt.wantFailed)
			}
			wantFloatPtr(t, "SuccessRate", got.SuccessRate, tt.wantRate)
			wantIntPtr(t, "AvgSpeedBps", got.AvgSpeedBps, tt.wantSpeed)
		})
	}
}

// docs/api.md totals: lifetimeBytes ignores the range; rangeBytes,
// articles and missingArticles are server_usage in range.
func TestStatsTotalsLifetimeVersusRange(t *testing.T) {
	st := openTestStore(t)
	a, b := namedServer(t, st, "A"), namedServer(t, st, "B")
	bookUsage(t, st, a.ID, "2023-06-01", 50, 5000, 7) // before every range except all (1y starts 2024-03-13)
	bookUsage(t, st, a.ID, "2025-03-05", 20, 200, 3)  // 30d, not 7d
	bookUsage(t, st, a.ID, "2025-03-06", 4, 40, 1)    // first day of 7d
	bookUsage(t, st, b.ID, "2025-03-12", 6, 60, 2)    // today

	tests := []struct {
		rng                                store.StatsRange
		lifetime, bytes, articles, missing int64
	}{
		{store.StatsRange7d, 5300, 100, 10, 3},
		{store.StatsRange30d, 5300, 300, 30, 6},
		{store.StatsRange90d, 5300, 300, 30, 6},
		{store.StatsRange1y, 5300, 300, 30, 6},
		{store.StatsRangeAll, 5300, 5300, 80, 13},
	}
	for _, tt := range tests {
		t.Run(string(tt.rng), func(t *testing.T) {
			got := statsOf(t, st, tt.rng, store.StatsBucketMonth).Totals
			if got.LifetimeBytes != tt.lifetime || got.RangeBytes != tt.bytes || got.Articles != tt.articles || got.MissingArticles != tt.missing {
				t.Errorf("Totals = lifetime %d, range %d, articles %d, missing %d; want %d, %d, %d, %d",
					got.LifetimeBytes, got.RangeBytes, got.Articles, got.MissingArticles,
					tt.lifetime, tt.bytes, tt.articles, tt.missing)
			}
		})
	}
}

// docs/api.md servers[]: bytes descending (ties by name), share of
// rangeBytes, usage grouped by server id, the current name of a live server,
// the last name of a deleted one with deleted: true.
func TestStatsServersTable(t *testing.T) {
	t.Run("bytes, articles, missing, share and order", func(t *testing.T) {
		st := openTestStore(t)
		a, b := namedServer(t, st, "Alpha"), namedServer(t, st, "Beta")
		bookUsage(t, st, a.ID, "2025-03-10", 3, 100, 1)
		bookUsage(t, st, a.ID, "2025-03-11", 2, 200, 0)
		bookUsage(t, st, b.ID, "2025-03-12", 7, 700, 4)
		bookUsage(t, st, a.ID, "2025-01-01", 99, 99999, 99) // outside 7d

		got := statsOf(t, st, store.StatsRange7d, store.StatsBucketDay)
		want := []store.ServerStats{
			{Name: "Beta", Bytes: 700, Articles: 7, Missing: 4, Share: 0.7},
			{Name: "Alpha", Bytes: 300, Articles: 5, Missing: 1, Share: 0.3},
		}
		wantServers(t, got.Servers, want)
		if got.Totals.RangeBytes != 1000 {
			t.Errorf("RangeBytes = %d, want 1000", got.Totals.RangeBytes)
		}
	})

	t.Run("equal bytes are ordered by name", func(t *testing.T) {
		st := openTestStore(t)
		z, m, a := namedServer(t, st, "Zed"), namedServer(t, st, "Mid"), namedServer(t, st, "Abe")
		for _, s := range []store.Server{z, m, a} {
			bookUsage(t, st, s.ID, "2025-03-10", 1, 100, 0)
		}
		got := statsOf(t, st, store.StatsRange7d, store.StatsBucketDay)
		var names []string
		for _, s := range got.Servers {
			names = append(names, s.Name)
		}
		if want := []string{"Abe", "Mid", "Zed"}; !slices.Equal(names, want) {
			t.Errorf("server order = %v, want %v", names, want)
		}
	})

	t.Run("a server with only missing articles has share 0", func(t *testing.T) {
		st := openTestStore(t)
		a, b := namedServer(t, st, "Alpha"), namedServer(t, st, "Beta")
		bookUsage(t, st, a.ID, "2025-03-10", 5, 500, 0)
		bookUsage(t, st, b.ID, "2025-03-10", 0, 0, 3)
		got := statsOf(t, st, store.StatsRange7d, store.StatsBucketDay)
		wantServers(t, got.Servers, []store.ServerStats{
			{Name: "Alpha", Bytes: 500, Articles: 5, Share: 1},
			{Name: "Beta", Missing: 3, Share: 0},
		})
	})

	t.Run("no bytes in range gives share 0, not NaN", func(t *testing.T) {
		st := openTestStore(t)
		b := namedServer(t, st, "Beta")
		bookUsage(t, st, b.ID, "2025-03-10", 0, 0, 3)
		got := statsOf(t, st, store.StatsRange7d, store.StatsBucketDay)
		wantServers(t, got.Servers, []store.ServerStats{{Name: "Beta", Missing: 3}})
	})

	t.Run("a deleted server keeps its usage and shows deleted", func(t *testing.T) {
		st := openTestStore(t)
		a, gone := namedServer(t, st, "Alpha"), namedServer(t, st, "Old")
		bookUsage(t, st, a.ID, "2025-03-10", 1, 300, 0)
		bookUsage(t, st, gone.ID, "2025-03-10", 1, 700, 2)
		if err := st.DeleteServer(t.Context(), gone.ID); err != nil {
			t.Fatalf("DeleteServer: %v", err)
		}
		got := statsOf(t, st, store.StatsRange7d, store.StatsBucketDay)
		wantServers(t, got.Servers, []store.ServerStats{
			{Name: "Old", Deleted: true, Bytes: 700, Articles: 1, Missing: 2, Share: 0.7},
			{Name: "Alpha", Bytes: 300, Articles: 1, Share: 0.3},
		})
		if got.Totals.RangeBytes != 1000 || got.Totals.LifetimeBytes != 1000 {
			t.Errorf("RangeBytes, LifetimeBytes = %d, %d; want 1000, 1000 (the deleted server still counts)",
				got.Totals.RangeBytes, got.Totals.LifetimeBytes)
		}
		// byServer uses the same names.
		var seen []string
		for _, p := range got.Series {
			for _, sb := range p.ByServer {
				seen = append(seen, sb.Server)
			}
		}
		slices.Sort(seen)
		if want := []string{"Alpha", "Old"}; !slices.Equal(seen, want) {
			t.Errorf("byServer names = %v, want %v", seen, want)
		}
	})

	t.Run("a deleted server shows the last name it had", func(t *testing.T) {
		st, path := openTestStorePath(t)
		raw := openRaw(t, path)
		// No such server exists any more: rows under two snapshot names.
		rawExec(t, raw, `INSERT INTO server_usage (server_id, server_name, day, articles, bytes, missing)
			VALUES ('ghost', 'First name', '2025-03-08', 1, 10, 0), ('ghost', 'Second name', '2025-03-11', 1, 10, 0)`)
		got := statsOf(t, st, store.StatsRange7d, store.StatsBucketDay)
		wantServers(t, got.Servers, []store.ServerStats{{Name: "Second name", Deleted: true, Bytes: 20, Articles: 2, Share: 1}})
	})

	t.Run("a renamed server is one entry under its current name", func(t *testing.T) {
		st := openTestStore(t)
		a := namedServer(t, st, "Before")
		bookUsage(t, st, a.ID, "2025-03-08", 1, 100, 0)
		in := baseServerInput()
		in.Name = "After"
		if _, err := st.UpdateServer(t.Context(), a.ID, in); err != nil {
			t.Fatalf("UpdateServer: %v", err)
		}
		// Rows booked before the rename keep the old snapshot, later ones
		// the new one; the table has one entry either way.
		bookUsage(t, st, a.ID, "2025-03-11", 1, 50, 0)
		got := statsOf(t, st, store.StatsRange7d, store.StatsBucketDay)
		wantServers(t, got.Servers, []store.ServerStats{{Name: "After", Bytes: 150, Articles: 2, Share: 1}})
		for _, p := range got.Series {
			for _, sb := range p.ByServer {
				if sb.Server != "After" {
					t.Errorf("bucket %s names the server %q, want After", p.Bucket, sb.Server)
				}
			}
		}
	})

	t.Run("a rename with no booking since shows the new name", func(t *testing.T) {
		st := openTestStore(t)
		a := namedServer(t, st, "Before")
		bookUsage(t, st, a.ID, "2025-03-08", 1, 100, 0)
		in := baseServerInput()
		in.Name = "After"
		if _, err := st.UpdateServer(t.Context(), a.ID, in); err != nil {
			t.Fatalf("UpdateServer: %v", err)
		}
		got := statsOf(t, st, store.StatsRange7d, store.StatsBucketDay)
		wantServers(t, got.Servers, []store.ServerStats{{Name: "After", Bytes: 100, Articles: 1, Share: 1}})
	})

	t.Run("two servers with the same name are two entries", func(t *testing.T) {
		st := openTestStore(t)
		a, b := namedServer(t, st, "Same"), namedServer(t, st, "Same")
		bookUsage(t, st, a.ID, "2025-03-10", 1, 300, 0)
		bookUsage(t, st, b.ID, "2025-03-10", 1, 100, 0)
		got := statsOf(t, st, store.StatsRange7d, store.StatsBucketDay)
		wantServers(t, got.Servers, []store.ServerStats{
			{Name: "Same", Bytes: 300, Articles: 1, Share: 0.75},
			{Name: "Same", Bytes: 100, Articles: 1, Share: 0.25},
		})
	})
}

func wantServers(t *testing.T, got, want []store.ServerStats) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("Servers = %+v, want %d entries %+v", got, len(want), want)
	}
	for i := range want {
		g, w := got[i], want[i]
		if g.Name != w.Name || g.Deleted != w.Deleted || g.Bytes != w.Bytes || g.Articles != w.Articles ||
			g.Missing != w.Missing || !near(g.Share, w.Share) {
			t.Errorf("Servers[%d] = %+v, want %+v", i, g, w)
		}
	}
}

// docs/api.md indexers[]: activity in range from indexer_usage, completed
// and failed from job_stats.indexer, searches descending (ties by name),
// avgLatencyMs null with zero searches, deleted when no indexer has the
// name, counted by name.
func TestStatsIndexersTable(t *testing.T) {
	st, path := openTestStorePath(t)
	raw := openRaw(t, path)
	in := baseIndexerInput()
	in.Name = "Alpha"
	mustCreateIndexer(t, st, in)
	in.Name = "Beta"
	mustCreateIndexer(t, st, in)
	in.Name = "Removed"
	removed := mustCreateIndexer(t, st, in)
	if err := st.DeleteIndexer(t.Context(), removed.ID); err != nil {
		t.Fatalf("DeleteIndexer: %v", err)
	}

	seedIndexerUsage(t, raw, "Alpha", "2025-03-10", 3, 1, 600, 2)
	seedIndexerUsage(t, raw, "Alpha", "2025-03-11", 1, 0, 200, 0)
	seedIndexerUsage(t, raw, "Alpha", "2025-03-01", 100, 100, 100000, 100) // outside 7d
	seedIndexerUsage(t, raw, "Beta", "2025-03-12", 0, 0, 0, 1)             // a grab, no search
	seedIndexerUsage(t, raw, "Gone", "2025-03-09", 3, 0, 2000, 0)          // never existed
	seedIndexerUsage(t, raw, "Removed", "2025-03-09", 1, 1, 10, 0)
	seedIndexerUsage(t, raw, "Delta", "2025-03-09", 1, 0, 10, 0)
	seedIndexerUsage(t, raw, "Echo", "2025-03-09", 1, 0, 11, 0)
	seedJobStats(t, raw,
		jobStatSeed{Day: "2025-03-10", Indexer: "Alpha"},
		jobStatSeed{Day: "2025-03-11", Indexer: "Alpha"},
		jobStatSeed{Day: "2025-03-11", Indexer: "Alpha", Status: "failed", FailedStage: "repairing"},
		jobStatSeed{Day: "2025-03-01", Indexer: "Alpha"}, // outside 7d
		jobStatSeed{Day: "2025-03-12", Indexer: "Beta"},
		jobStatSeed{Day: "2025-03-12", Indexer: ""}, // upload: no indexer
	)

	got := statsOf(t, st, store.StatsRange7d, store.StatsBucketDay)
	want := []store.IndexerStats{
		{Name: "Alpha", Searches: 4, Errors: 1, AvgLatencyMs: i64(200), Grabs: 2, Completed: 2, Failed: 1},
		{Name: "Gone", Deleted: true, Searches: 3, AvgLatencyMs: i64(667)},
		{Name: "Delta", Deleted: true, Searches: 1, AvgLatencyMs: i64(10)},
		{Name: "Echo", Deleted: true, Searches: 1, AvgLatencyMs: i64(11)},
		{Name: "Removed", Deleted: true, Searches: 1, Errors: 1, AvgLatencyMs: i64(10)},
		{Name: "Beta", Grabs: 1, Completed: 1},
	}
	if len(got.Indexers) != len(want) {
		t.Fatalf("Indexers = %+v, want %d entries", got.Indexers, len(want))
	}
	for i, w := range want {
		g := got.Indexers[i]
		if g.Name != w.Name || g.Deleted != w.Deleted || g.Searches != w.Searches || g.Errors != w.Errors ||
			g.Grabs != w.Grabs || g.Completed != w.Completed || g.Failed != w.Failed {
			t.Errorf("Indexers[%d] = %+v, want %+v", i, g, w)
		}
		wantIntPtr(t, "Indexers["+w.Name+"].AvgLatencyMs", g.AvgLatencyMs, w.AvgLatencyMs)
	}
}

// docs/api.md indexers[]: "every indexer with activity in range", and
// completed and failed count the finished jobs grabbed from that indexer.
// A job grabbed from an indexer that has no usage rows in range is activity
// too.
func TestStatsIndexerOnlyInJobStats(t *testing.T) {
	st, path := openTestStorePath(t)
	seedJobStats(t, openRaw(t, path), jobStatSeed{Day: "2025-03-10", Indexer: "Solo"})
	got := statsOf(t, st, store.StatsRange7d, store.StatsBucketDay)
	if len(got.Indexers) != 1 {
		t.Fatalf("Indexers = %+v, want one entry for Solo", got.Indexers)
	}
	g := got.Indexers[0]
	if g.Name != "Solo" || g.Searches != 0 || g.AvgLatencyMs != nil || g.Completed != 1 || !g.Deleted {
		t.Errorf("Indexers[0] = %+v, want Solo, 0 searches, null latency, 1 completed, deleted", g)
	}
}

// docs/api.md categories[]: finished jobs in range (completed and failed)
// with their downloaded bytes, bytes descending (ties by name), a job
// without a category is "Default".
func TestStatsCategories(t *testing.T) {
	st, path := openTestStorePath(t)
	seedJobStats(t, openRaw(t, path),
		jobStatSeed{Day: "2025-03-10", Category: "TV", Downloaded: 300},
		jobStatSeed{Day: "2025-03-11", Category: "TV", Downloaded: 100, Status: "failed", FailedStage: "verifying"},
		jobStatSeed{Day: "2025-03-10", Category: "Movies", Downloaded: 500},
		// Both spellings of the default category are one entry.
		jobStatSeed{Day: "2025-03-10", Category: "", Downloaded: 50},
		jobStatSeed{Day: "2025-03-11", Category: "Default", Downloaded: 50},
		// Equal bytes: by name.
		jobStatSeed{Day: "2025-03-11", Category: "Books", Downloaded: 150},
		jobStatSeed{Day: "2025-03-11", Category: "Audio", Downloaded: 150},
		// Outside 7d.
		jobStatSeed{Day: "2025-03-01", Category: "Movies", Downloaded: 99999},
	)
	got := statsOf(t, st, store.StatsRange7d, store.StatsBucketDay)
	want := []store.CategoryStats{
		{Name: "Movies", Jobs: 1, Bytes: 500},
		{Name: "TV", Jobs: 2, Bytes: 400},
		{Name: "Audio", Jobs: 1, Bytes: 150},
		{Name: "Books", Jobs: 1, Bytes: 150},
		{Name: "Default", Jobs: 2, Bytes: 100},
	}
	if !slices.Equal(got.Categories, want) {
		t.Errorf("Categories = %+v, want %+v", got.Categories, want)
	}
}

// docs/api.md failures[]: failed jobs in range by the stage they failed in,
// count descending; completed jobs are not failures.
func TestStatsFailures(t *testing.T) {
	st, path := openTestStorePath(t)
	failed := func(day, stage string) jobStatSeed {
		return jobStatSeed{Day: day, Status: "failed", FailedStage: stage}
	}
	seedJobStats(t, openRaw(t, path),
		failed("2025-03-10", "repairing"), failed("2025-03-10", "repairing"), failed("2025-03-12", "repairing"),
		failed("2025-03-11", "extracting"), failed("2025-03-11", "extracting"),
		failed("2025-03-11", "verifying"),
		failed("2025-03-01", "downloading"), // outside 7d
		jobStatSeed{Day: "2025-03-10"},      // completed
	)
	got := statsOf(t, st, store.StatsRange7d, store.StatsBucketDay)
	want := []store.FailureStats{
		{Stage: store.StateRepairing, Jobs: 3},
		{Stage: store.StateExtracting, Jobs: 2},
		{Stage: store.StateVerifying, Jobs: 1},
	}
	if !slices.Equal(got.Failures, want) {
		t.Errorf("Failures = %+v, want %+v", got.Failures, want)
	}
	if got := statsOf(t, st, store.StatsRange30d, store.StatsBucketDay); len(got.Failures) != 4 {
		t.Errorf("30d Failures = %+v, want 4 stages (downloading included)", got.Failures)
	}
}

// docs/api.md postproc: jobs finished in range; repaired is the jobs that
// ran a repair (repair seconds not NULL, 0 included); repairRate is
// repaired / jobs, nullable; each average is over the jobs that ran the
// stage, nullable.
func TestStatsPostProc(t *testing.T) {
	tests := []struct {
		name                string
		rows                []jobStatSeed
		jobs, repaired      int64
		rate                *float64
		verify, repair, ext *float64
	}{
		{name: "no jobs"},
		{
			name: "mixed jobs",
			rows: []jobStatSeed{
				{Day: "2025-03-10", Verify: secs(10), Repair: secs(20), Extract: secs(30)},
				{Day: "2025-03-10", Verify: secs(20), Extract: secs(10)},
				{Day: "2025-03-11", Verify: secs(30), Repair: secs(40)},
				// Failed while downloading: no post-processing stage ran.
				{Day: "2025-03-11", Status: "failed", FailedStage: "downloading", Download: secs(5)},
				// Out of range.
				{Day: "2025-03-01", Verify: secs(1000), Repair: secs(1000), Extract: secs(1000)},
			},
			jobs: 4, repaired: 2, rate: f64(0.5),
			verify: f64(20), repair: f64(30), ext: f64(20),
		},
		{
			name: "a repair of zero seconds ran",
			rows: []jobStatSeed{
				{Day: "2025-03-10", Verify: secs(1), Repair: secs(0)},
				{Day: "2025-03-10", Verify: secs(3)},
			},
			jobs: 2, repaired: 1, rate: f64(0.5),
			verify: f64(2), repair: f64(0),
		},
		{
			// A rate of 0 is a value; the averages stay null.
			name:   "jobs without any post-processing stage",
			rows:   []jobStatSeed{{Day: "2025-03-10", Download: secs(5)}, {Day: "2025-03-11", Download: secs(5)}},
			jobs:   2,
			rate:   f64(0),
			verify: nil, repair: nil, ext: nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st, path := openTestStorePath(t)
			seedJobStats(t, openRaw(t, path), tt.rows...)
			got := statsOf(t, st, store.StatsRange7d, store.StatsBucketDay).PostProc
			if got.Jobs != tt.jobs || got.Repaired != tt.repaired {
				t.Errorf("Jobs, Repaired = %d, %d; want %d, %d", got.Jobs, got.Repaired, tt.jobs, tt.repaired)
			}
			wantFloatPtr(t, "RepairRate", got.RepairRate, tt.rate)
			wantFloatPtr(t, "AvgVerifySecs", got.AvgVerifySecs, tt.verify)
			wantFloatPtr(t, "AvgRepairSecs", got.AvgRepairSecs, tt.repair)
			wantFloatPtr(t, "AvgExtractSecs", got.AvgExtractSecs, tt.ext)
		})
	}
}

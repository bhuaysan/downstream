package store_test

// docs/api.md "Statistics": "deleting history entries, jobs, servers or
// indexers does not shrink them; only DELETE /api/stats clears them."

import (
	"context"
	"reflect"
	"testing"
	"time"

	"downstream/internal/store"
)

// durableFixture is a store with two servers, two finished jobs (one
// completed in TV, one failed), indexer counts and the Stats of the 30d
// range before anything is deleted.
type durableFixture struct {
	st                *store.Store
	alpha, beta       store.Server
	done, failed      store.Job
	tv                store.Category
	indexer           store.Indexer
	statsBeforeDelete store.Stats
}

func newDurableFixture(t *testing.T) *durableFixture {
	t.Helper()
	st := openTestStore(t)
	ctx := t.Context()
	f := &durableFixture{st: st}
	f.alpha, f.beta = namedServer(t, st, "Alpha"), namedServer(t, st, "Beta")
	f.tv = mustCategory(t, st, store.CategoryInput{Name: "TV", Folder: "TV"})
	in := baseIndexerInput()
	in.Name = "NZBgeek"
	f.indexer = mustCreateIndexer(t, st, in)

	mk := func(name string, status store.JobState, day int, a, b int64) store.Job {
		ni := newJobInput(name)
		ni.Category = "TV"
		ni.Source = store.SourceSearch
		ni.Indexer = "NZBgeek"
		job, err := st.CreateJob(ctx, ni)
		if err != nil {
			t.Fatalf("CreateJob(%s): %v", name, err)
		}
		if err := st.SaveProgress(ctx, store.Progress{
			At: at(day, 10, 0),
			Servers: []store.ServerUsage{
				{JobID: job.ID, ServerID: f.alpha.ID, Articles: 2, Bytes: a},
				{JobID: job.ID, ServerID: f.beta.ID, Articles: 1, Bytes: b, Missing: 1},
			},
		}); err != nil {
			t.Fatalf("SaveProgress(%s): %v", name, err)
		}
		if err := st.StartStage(ctx, job.ID, store.StateDownloading, at(day, 10, 0)); err != nil {
			t.Fatalf("StartStage: %v", err)
		}
		if err := st.StartStage(ctx, job.ID, store.StateVerifying, at(day, 10, 10)); err != nil {
			t.Fatalf("StartStage: %v", err)
		}
		h := finishInput(job, status, at(day, 10, 20))
		if status == store.StateFailed {
			h.OutputPath, h.FailureReason, h.FailedStage = "", "verify failed", store.StateVerifying
		}
		if err := st.FinishJob(ctx, h); err != nil {
			t.Fatalf("FinishJob(%s): %v", name, err)
		}
		return job
	}
	f.done = mk("durable.done", store.StateCompleted, 10, 600, 400)
	f.failed = mk("durable.failed", store.StateFailed, 11, 90, 10)
	for _, c := range []func() error{
		func() error { return st.RecordIndexerSearch(ctx, "NZBgeek", at(10, 9, 0), 120*time.Millisecond, false) },
		func() error { return st.RecordIndexerGrab(ctx, "NZBgeek", at(10, 9, 1)) },
	} {
		if err := c(); err != nil {
			t.Fatalf("record indexer usage: %v", err)
		}
	}
	f.statsBeforeDelete = statsOf(t, st, store.StatsRange30d, store.StatsBucketDay)
	return f
}

// checkSame fails the test unless the numbers that must survive are
// unchanged.
func (f *durableFixture) checkSame(t *testing.T) store.Stats {
	t.Helper()
	before, after := f.statsBeforeDelete, statsOf(t, f.st, store.StatsRange30d, store.StatsBucketDay)
	if before.Totals.JobsCompleted != 1 || before.Totals.JobsFailed != 1 || before.Totals.LifetimeBytes != 1100 {
		t.Fatalf("fixture totals before = %+v, want 1 completed, 1 failed, 1100 bytes", before.Totals)
	}
	if !reflect.DeepEqual(after.Totals, before.Totals) {
		t.Errorf("Totals changed: before %+v, after %+v", before.Totals, after.Totals)
	}
	if !reflect.DeepEqual(after.PostProc, before.PostProc) {
		t.Errorf("PostProc changed: before %+v, after %+v", before.PostProc, after.PostProc)
	}
	if after.Since != before.Since {
		t.Errorf("Since changed from %q to %q", before.Since, after.Since)
	}
	if len(after.Series) != len(before.Series) {
		t.Fatalf("series length changed from %d to %d", len(before.Series), len(after.Series))
	}
	for i := range before.Series {
		if after.Series[i].Bucket != before.Series[i].Bucket || after.Series[i].Bytes != before.Series[i].Bytes {
			t.Errorf("series[%d] changed: before %+v, after %+v", i, before.Series[i], after.Series[i])
		}
	}
	if len(after.Failures) != 1 || after.Failures[0] != (store.FailureStats{Stage: store.StateVerifying, Jobs: 1}) {
		t.Errorf("Failures = %+v, want one verifying failure", after.Failures)
	}
	return after
}

// Durability: the totals, the series, the failures and the post-processing
// block do not change when a history entry, a job, a server, an indexer or
// a category is deleted, or when a failed job is requeued for a retry.
func TestStatsSurviveDeletes(t *testing.T) {
	tests := []struct {
		name string
		do   func(ctx context.Context, f *durableFixture) error
		// check looks at what may change besides the invariant numbers.
		check func(t *testing.T, got store.Stats)
	}{
		{"DeleteHistory of the completed job", func(ctx context.Context, f *durableFixture) error {
			_, _, err := f.st.DeleteHistory(ctx, f.done.ID)
			return err
		}, nil},
		{"DeleteHistory of the failed job", func(ctx context.Context, f *durableFixture) error {
			_, _, err := f.st.DeleteHistory(ctx, f.failed.ID)
			return err
		}, nil},
		{"DeleteJob of a finished job", func(ctx context.Context, f *durableFixture) error {
			return f.st.DeleteJob(ctx, f.done.ID)
		}, nil},
		{"RequeueJob removes the history row of the failed job", func(ctx context.Context, f *durableFixture) error {
			_, err := f.st.RequeueJob(ctx, f.failed.ID, store.StateVerifying)
			return err
		}, nil},
		{"DeleteServer", func(ctx context.Context, f *durableFixture) error {
			return f.st.DeleteServer(ctx, f.alpha.ID)
		}, func(t *testing.T, got store.Stats) {
			var found bool
			for _, s := range got.Servers {
				if s.Name == "Alpha" {
					found = true
					if !s.Deleted || s.Bytes != 690 {
						t.Errorf("Alpha = %+v, want deleted with 690 bytes", s)
					}
				}
				if s.Name == "Beta" && s.Deleted {
					t.Errorf("Beta is marked deleted: %+v", s)
				}
			}
			if !found {
				t.Errorf("Servers = %+v, want the deleted server Alpha to stay", got.Servers)
			}
		}},
		{"DeleteIndexer", func(ctx context.Context, f *durableFixture) error {
			return f.st.DeleteIndexer(ctx, f.indexer.ID)
		}, func(t *testing.T, got store.Stats) {
			if len(got.Indexers) != 1 || got.Indexers[0].Name != "NZBgeek" || !got.Indexers[0].Deleted ||
				got.Indexers[0].Searches != 1 || got.Indexers[0].Grabs != 1 ||
				got.Indexers[0].Completed != 1 || got.Indexers[0].Failed != 1 {
				t.Errorf("Indexers = %+v, want NZBgeek, deleted, 1 search, 1 grab, 1 completed, 1 failed", got.Indexers)
			}
		}},
		{
			// job_stats keeps the category name at finish.
			name: "DeleteCategory",
			do: func(ctx context.Context, f *durableFixture) error {
				return f.st.DeleteCategory(ctx, f.tv.ID)
			},
			check: func(t *testing.T, got store.Stats) {
				if len(got.Categories) != 1 || got.Categories[0].Name != "TV" || got.Categories[0].Jobs != 2 {
					t.Errorf("Categories = %+v, want TV with 2 jobs (the name at finish)", got.Categories)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newDurableFixture(t)
			if err := tt.do(t.Context(), f); err != nil {
				t.Fatalf("operation: %v", err)
			}
			got := f.checkSame(t)
			if tt.check != nil {
				tt.check(t, got)
			}
		})
	}
}

// Every delete at once, then a reset: only the reset clears.
func TestStatsOnlyResetClears(t *testing.T) {
	f := newDurableFixture(t)
	ctx := t.Context()
	if _, _, err := f.st.DeleteHistory(ctx, f.done.ID); err != nil {
		t.Fatalf("DeleteHistory: %v", err)
	}
	if err := f.st.DeleteJob(ctx, f.failed.ID); err != nil {
		t.Fatalf("DeleteJob: %v", err)
	}
	if err := f.st.DeleteServer(ctx, f.alpha.ID); err != nil {
		t.Fatalf("DeleteServer: %v", err)
	}
	if err := f.st.DeleteServer(ctx, f.beta.ID); err != nil {
		t.Fatalf("DeleteServer: %v", err)
	}
	if err := f.st.DeleteIndexer(ctx, f.indexer.ID); err != nil {
		t.Fatalf("DeleteIndexer: %v", err)
	}
	f.checkSame(t)

	if err := f.st.ResetStats(ctx); err != nil {
		t.Fatalf("ResetStats: %v", err)
	}
	got := statsOf(t, f.st, store.StatsRange30d, store.StatsBucketDay)
	if got.Totals != (store.StatsTotals{}) || len(got.Servers) != 0 || len(got.Indexers) != 0 ||
		len(got.Categories) != 0 || len(got.Failures) != 0 || got.PostProc != (store.PostProcStats{}) || got.Since != "" {
		t.Errorf("Stats after the reset = %+v, want nothing recorded", got)
	}
}

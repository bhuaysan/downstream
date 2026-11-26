package engine_test

// M5 T3, C4 (docs/ui-integration.md "Contract gaps", docs/api.md "History"):
// engine.RetryStages decides which retries can help a finished job, and
// RetryJob refuses every stage it does not list.

import (
	"errors"
	"slices"
	"testing"

	"downstream/internal/engine"
	"downstream/internal/store"
)

// m5RetryStages calls engine.RetryStages. The stub panics; this turns the
// panic into a failure of the one test, so the other tests of the package
// still run.
func m5RetryStages(t *testing.T, h store.HistoryEntry) (got []engine.RetryStage) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("engine.RetryStages(%+v) panicked: %v", h, r)
		}
	}()
	return engine.RetryStages(h)
}

// docs/api.md "History": "`retryStages` lists the retries that can help, in
// order (download, repair, extract); empty for completed jobs. `download` is
// left out when the job has damaged articles and failed before extracting";
// docs/postproc.md "Retry": repair needs a failure in {verifying, repairing,
// extracting, cleaning}, extract one in {extracting, cleaning}.
func TestRetryStages(t *testing.T) {
	d, r, x := engine.RetryDownload, engine.RetryRepair, engine.RetryExtract
	tests := []struct {
		name    string
		status  store.JobState
		failed  store.JobState
		damaged bool
		want    []engine.RetryStage
	}{
		// A completed job has nothing to retry, damaged or not.
		{name: "completed", status: store.StateCompleted, want: nil},
		{name: "completed with damaged segments", status: store.StateCompleted, damaged: true, want: nil},

		// A failure without a recorded stage (a job from an older
		// version) counts as "before extracting".
		{name: "failed, no stage recorded, not damaged", status: store.StateFailed, failed: "", want: []engine.RetryStage{d}},
		{name: "failed, no stage recorded, damaged", status: store.StateFailed, failed: "", damaged: true, want: nil},

		{name: "downloading, not damaged", status: store.StateFailed, failed: store.StateDownloading, want: []engine.RetryStage{d}},
		{name: "downloading, damaged", status: store.StateFailed, failed: store.StateDownloading, damaged: true, want: nil},

		{name: "verifying, not damaged", status: store.StateFailed, failed: store.StateVerifying, want: []engine.RetryStage{d, r}},
		{name: "verifying, damaged", status: store.StateFailed, failed: store.StateVerifying, damaged: true, want: []engine.RetryStage{r}},

		{name: "repairing, not damaged", status: store.StateFailed, failed: store.StateRepairing, want: []engine.RetryStage{d, r}},
		{name: "repairing, damaged", status: store.StateFailed, failed: store.StateRepairing, damaged: true, want: []engine.RetryStage{r}},

		// From extracting on, a download retry is allowed again: the
		// damaged articles were repaired by then.
		{name: "extracting, not damaged", status: store.StateFailed, failed: store.StateExtracting, want: []engine.RetryStage{d, r, x}},
		{name: "extracting, damaged", status: store.StateFailed, failed: store.StateExtracting, damaged: true, want: []engine.RetryStage{d, r, x}},

		{name: "cleaning, not damaged", status: store.StateFailed, failed: store.StateCleaning, want: []engine.RetryStage{d, r, x}},
		{name: "cleaning, damaged", status: store.StateFailed, failed: store.StateCleaning, damaged: true, want: []engine.RetryStage{d, r, x}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := store.HistoryEntry{
				JobID:       "job",
				Name:        "Release",
				Status:      tt.status,
				FailedStage: tt.failed,
				Damaged:     tt.damaged,
			}
			if got := m5RetryStages(t, h); !slices.Equal(got, tt.want) {
				t.Errorf("RetryStages = %v, want %v", got, tt.want)
			}
		})
	}
}

// m5RetryCase is one failed job and the retry that is tried on it.
type m5RetryCase struct {
	name string
	// damage is the list of damaged segments of data.bin (wrong pcrc32).
	damage []int
	// missing, with failAt empty, makes the engine fail the job itself in
	// downloading (no par2 file); otherwise the fake post-processor fails
	// it in failAt.
	missing []int
	failAt  store.JobState
	stage   engine.RetryStage
	// wantErr: the retry is refused with ErrInvalidState.
	wantErr bool
}

// engine/post.go RetryStages: "RetryJob refuses every stage not listed." A
// refused retry changes nothing: the history entry stays, the job is not
// queued and post-processing is not called again.
func TestRetryJobRefusesStagesOutsideRetryStages(t *testing.T) {
	tests := []m5RetryCase{
		// The setup the task names: damaged articles, failed in
		// verifying or repairing.
		{name: "damaged, failed in verifying: download refused", damage: []int{1}, failAt: store.StateVerifying, stage: engine.RetryDownload, wantErr: true},
		{name: "damaged, failed in repairing: download refused", damage: []int{1}, failAt: store.StateRepairing, stage: engine.RetryDownload, wantErr: true},
		{name: "damaged, failed in verifying: repair accepted", damage: []int{1}, failAt: store.StateVerifying, stage: engine.RetryRepair},
		{name: "damaged, failed in repairing: repair accepted", damage: []int{1}, failAt: store.StateRepairing, stage: engine.RetryRepair},
		// A damaged job that failed in extracting may be downloaded
		// again.
		{name: "damaged, failed in extracting: download accepted", damage: []int{2}, failAt: store.StateExtracting, stage: engine.RetryDownload},
		{name: "damaged, failed in extracting: extract accepted", damage: []int{2}, failAt: store.StateExtracting, stage: engine.RetryExtract},
		// Control: without damage a download retry is fine.
		{name: "not damaged, failed in verifying: download accepted", failAt: store.StateVerifying, stage: engine.RetryDownload},
		// The engine itself fails a job in downloading when an article
		// is missing everywhere and there is no par2 file. With damaged
		// articles that job has no retry either.
		{name: "damaged and missing, failed in downloading: download refused", damage: []int{1}, missing: []int{3}, stage: engine.RetryDownload, wantErr: true},
		{name: "missing only, failed in downloading: download accepted", missing: []int{3}, stage: engine.RetryDownload},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			data := e2eNewFile("data.bin", 40_000, 8_000, 951)
			srv := dmgServer(t, []e2eFile{data}, map[string][]int{data.Name: tt.damage}, map[string][]int{data.Name: tt.missing})
			env.addServer(t, srv, "Primary", 0, 2)

			// Without a post-processor the engine ends the job itself, and
			// fails it in downloading when an article is missing everywhere
			// and there is no par2 file (finish.go historyOf).
			var fk *ppFake
			var r *e2eRun
			if tt.failAt != "" {
				fk = newPPFake(t, env)
				fk.scripts = []ppFunc{fk.failAt(tt.failAt, "It failed.")}
				r = ppStart(t, env, fk)
			} else {
				r = env.start(t)
			}
			id := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Retry Stages", data)}).ID
			ppWaitFailed(t, env, r, id)

			entry, err := env.st.HistoryEntry(t.Context(), id)
			if err != nil {
				t.Fatalf("store.HistoryEntry: %v", err)
			}
			if want := len(tt.damage) > 0; entry.Damaged != want {
				t.Fatalf("setup: HistoryEntry.Damaged = %v, want %v", entry.Damaged, want)
			}
			if tt.failAt == "" && entry.FailedStage != store.StateDownloading {
				t.Fatalf("setup: the job failed in %q, want downloading", entry.FailedStage)
			}
			calls := 0
			if fk != nil {
				calls = fk.count()
			}

			var v engine.JobView
			retryErr := e2eDo(t, r, func() error {
				var err error
				v, err = r.eng.RetryJob(t.Context(), id, tt.stage)
				return err
			})
			if tt.wantErr {
				if !errors.Is(retryErr, engine.ErrInvalidState) {
					t.Fatalf("RetryJob(%s) = %v, want ErrInvalidState", tt.stage, retryErr)
				}
				if _, err := env.st.HistoryEntry(t.Context(), id); err != nil {
					t.Errorf("history entry after a refused retry: %v, want it unchanged", err)
				}
				if j := env.job(t, id); j.State != store.StateFailed || j.Position != -1 {
					t.Errorf("job after a refused retry: state %q position %d, want failed and out of the queue", j.State, j.Position)
				}
				if q := e2eQueue(t, r); len(q.Jobs) != 0 {
					t.Errorf("queue after a refused retry has %d jobs, want 0", len(q.Jobs))
				}
				if fk != nil {
					ppNoMoreCalls(t, fk, calls, "a refused retry must not post-process the job")
				}
				return
			}
			if retryErr != nil {
				t.Fatalf("RetryJob(%s) = %v, want it accepted", tt.stage, retryErr)
			}
			if v.ID != id {
				t.Errorf("RetryJob returned job %q, want %q", v.ID, id)
			}
			if tt.failAt != "" {
				// The second call of the fake completes the job.
				env.waitCompleted(t, r, id)
			}
		})
	}
}

// docs/api.md "History": a job that downloaded damaged articles and failed in
// verifying keeps working after a refused download retry: the repair retry
// that RetryStages offers runs from verifying and the job completes.
func TestRetryJobDamagedJobRepairRetryCompletes(t *testing.T) {
	env := e2eNewEnv(t)
	data := e2eNewFile("data.bin", 40_000, 8_000, 961)
	srv := dmgServer(t, []e2eFile{data}, map[string][]int{data.Name: {2}}, nil)
	env.addServer(t, srv, "Primary", 0, 2)

	fk := newPPFake(t, env)
	fk.scripts = []ppFunc{fk.failAt(store.StateVerifying, "Damaged articles.")}
	r := ppStart(t, env, fk)
	id := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Damaged Repair", data)}).ID
	ppWaitFailed(t, env, r, id)

	if _, err := r.eng.RetryJob(t.Context(), id, engine.RetryDownload); !errors.Is(err, engine.ErrInvalidState) {
		t.Fatalf("RetryJob(download) = %v, want ErrInvalidState", err)
	}
	e2eMust(t, r, "RetryJob(repair)", func() error {
		_, err := r.eng.RetryJob(t.Context(), id, engine.RetryRepair)
		return err
	})
	ppWaitCalls(t, env, r, fk, id, 2)
	if got := fk.call(1).Job.Start; got != store.StateVerifying {
		t.Errorf("Process after the repair retry started at %q, want verifying", got)
	}
	env.waitCompleted(t, r, id)
}

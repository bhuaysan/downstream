package engine_test

// M5 T3, G1-G3 (docs/ui-integration.md "Contract gaps", docs/api.md "Health
// and status"): Status().JobsActive counts the jobs in an active state
// (downloading through cleaning), QueueLeftBytes is what is left to
// download of every job in the queue (paused ones included), and
// CurrentStage is the state of the first job in queue order that is in an
// active state, "" when none is.

import (
	"context"
	"testing"

	"downstream/internal/engine"
	"downstream/internal/nntp/nntptest"
	"downstream/internal/postproc"
	"downstream/internal/store"
)

// m5StatusJob is one job of a status scenario.
type m5StatusJob struct {
	file   e2eFile
	paused bool
	// wantState is the state the job must reach before Status is read;
	// "" does not wait.
	wantState store.JobState
}

// m5Scenario starts an engine and adds the jobs in order. withServer
// serves every file of every job, but each BODY answer stalls: a job whose
// first article was requested is "downloading" and stays so without
// finishing a segment.
func m5Scenario(t *testing.T, withServer bool, conns int, jobs []m5StatusJob) (*e2eRun, []string) {
	t.Helper()
	env := e2eNewEnv(t)
	if withServer {
		var files []e2eFile
		for _, j := range jobs {
			files = append(files, j.file)
		}
		srv := e2eFakeServer(t, nntptest.Config{}, files...)
		srv.StallNext(1_000_000)
		env.addServer(t, srv, "Stalled", 0, conns)
	}
	r := env.start(t)
	r.waitRunning(t)
	ids := make([]string, len(jobs))
	for i, j := range jobs {
		ids[i] = e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Job "+j.file.Name, j.file), Paused: j.paused}).ID
	}
	for i, j := range jobs {
		if j.wantState != "" {
			env.waitState(t, r, ids[i], j.wantState, e2eWaitTimeout)
		}
	}
	return r, ids
}

// docs/api.md "Health and status" and ui-integration.md G1-G3: the cases of
// the brief. wantLeft lists the jobs whose whole size is left to download
// (nothing is finished in these scenarios).
func TestStatusCountsActiveJobsOnly(t *testing.T) {
	small := func(name string, seed uint64) e2eFile { return e2eNewFile(name, 20_000, 4_000, seed) }
	// A job with so many segments that the one connection of the scenario
	// never gets to the next job.
	big := func(name string, seed uint64) e2eFile { return e2eNewFile(name, 240_000, 2_000, seed) }
	tests := []struct {
		name       string
		withServer bool
		conns      int
		jobs       []m5StatusJob
		wantActive int
		wantLeft   []int
		wantStage  store.JobState
	}{
		{name: "empty queue", withServer: false, wantActive: 0, wantLeft: nil, wantStage: ""},
		{
			name:       "one queued job",
			jobs:       []m5StatusJob{{file: small("a.bin", 1001), wantState: store.StateQueued}},
			wantActive: 0, wantLeft: []int{0}, wantStage: "",
		},
		{
			name:       "one paused job",
			jobs:       []m5StatusJob{{file: small("a.bin", 1002), paused: true, wantState: store.StatePaused}},
			wantActive: 0, wantLeft: []int{0}, wantStage: "",
		},
		{
			name: "queued top job and paused second job",
			jobs: []m5StatusJob{
				{file: small("a.bin", 1003), wantState: store.StateQueued},
				{file: small("b.bin", 1004), paused: true, wantState: store.StatePaused},
			},
			wantActive: 0, wantLeft: []int{0, 1}, wantStage: "",
		},
		{
			name: "paused top job and downloading second job",
			jobs: []m5StatusJob{
				{file: small("a.bin", 1005), paused: true, wantState: store.StatePaused},
				{file: small("b.bin", 1006), wantState: store.StateDownloading},
			},
			withServer: true, conns: 2,
			wantActive: 1, wantLeft: []int{0, 1}, wantStage: store.StateDownloading,
		},
		{
			name: "downloading top job and queued second job",
			jobs: []m5StatusJob{
				{file: big("a.bin", 1007), wantState: store.StateDownloading},
				{file: small("b.bin", 1008), wantState: store.StateQueued},
			},
			withServer: true, conns: 1,
			wantActive: 1, wantLeft: []int{0, 1}, wantStage: store.StateDownloading,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, _ := m5Scenario(t, tt.withServer, tt.conns, tt.jobs)
			var wantLeft int64
			for _, i := range tt.wantLeft {
				wantLeft += tt.jobs[i].file.nzbBytes()
			}
			s := r.eng.Status()
			if s.JobsActive != tt.wantActive {
				t.Errorf("JobsActive = %d, want %d", s.JobsActive, tt.wantActive)
			}
			if s.QueueLeftBytes != wantLeft {
				t.Errorf("QueueLeftBytes = %d, want %d", s.QueueLeftBytes, wantLeft)
			}
			if s.CurrentStage != tt.wantStage {
				t.Errorf("CurrentStage = %q, want %q", s.CurrentStage, tt.wantStage)
			}
		})
	}
}

// ui-integration.md G1 and G3: every state from verifying through cleaning
// is active. Job A is held in the stage; job B behind it is paused, so it is
// neither active nor the current stage, and its bytes are left to download
// (G2).
func TestStatusPostProcessingStatesAreActive(t *testing.T) {
	for _, stage := range []store.JobState{
		store.StateVerifying, store.StateRepairing, store.StateExtracting, store.StateCleaning,
	} {
		t.Run(string(stage), func(t *testing.T) {
			env := e2eNewEnv(t)
			a := e2eNewFile("a.bin", 20_000, 4_000, 1101)
			b := e2eNewFile("b.bin", 20_000, 4_000, 1102)
			srv := e2eFakeServer(t, nntptest.Config{}, a)
			env.addServer(t, srv, "Primary", 0, 2)

			fk := newPPFake(t, env)
			g := fk.gate()
			fk.scripts = []ppFunc{func(ctx context.Context, j postproc.Job, r postproc.Reporter) postproc.Outcome {
				if !ppStages(ctx, r, j.ID, ppPath(stage)...) {
					return postproc.Outcome{}
				}
				g.wait(ctx)
				return postproc.Outcome{}
			}}
			r := ppStart(t, env, fk)
			idA := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "A", a)}).ID
			e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "B", b), Paused: true})
			ppAwait(t, env, r, idA, g, "the "+string(stage)+" stage")
			env.waitState(t, r, idA, stage, e2eWaitTimeout)

			s := r.eng.Status()
			if s.JobsActive != 1 {
				t.Errorf("JobsActive = %d while job A is %s, want 1 (job B is paused)", s.JobsActive, stage)
			}
			if s.CurrentStage != stage {
				t.Errorf("CurrentStage = %q, want %q", s.CurrentStage, stage)
			}
			if s.QueueLeftBytes != b.nzbBytes() {
				t.Errorf("QueueLeftBytes = %d, want %d (the paused job B; job A has nothing left to download)", s.QueueLeftBytes, b.nzbBytes())
			}
		})
	}
}

// G1-G3: the user pauses the only job while it downloads. The status must
// follow at once: nothing is active, there is no current stage, and the
// paused job's bytes are still left to download.
func TestStatusFollowsPauseOfDownloadingJob(t *testing.T) {
	env := e2eNewEnv(t)
	a := e2eNewFile("a.bin", 240_000, 2_000, 1201)
	srv := e2eFakeServer(t, nntptest.Config{}, a)
	srv.StallNext(1_000_000)
	env.addServer(t, srv, "Stalled", 0, 1)
	r := env.start(t)
	id := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "A", a)}).ID
	env.waitState(t, r, id, store.StateDownloading, e2eWaitTimeout)

	if s := r.eng.Status(); s.JobsActive != 1 || s.CurrentStage != store.StateDownloading {
		t.Fatalf("downloading job: JobsActive %d, CurrentStage %q; want 1 and downloading", s.JobsActive, s.CurrentStage)
	}
	e2eMust(t, r, "PauseJob", func() error { return r.eng.PauseJob(t.Context(), id) })
	s := r.eng.Status()
	if s.JobsActive != 0 || s.CurrentStage != "" {
		t.Errorf("paused job: JobsActive %d, CurrentStage %q; want 0 and empty", s.JobsActive, s.CurrentStage)
	}
	if s.QueueLeftBytes != a.nzbBytes() {
		t.Errorf("paused job: QueueLeftBytes = %d, want %d (a paused job's bytes are left to download)", s.QueueLeftBytes, a.nzbBytes())
	}
}

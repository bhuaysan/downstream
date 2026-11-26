package engine_test

// The damaged flag of a finished job has one source: the store. The
// history.added event, store.HistoryEntry (GET /api/history, JobDetail) and
// RetryJob must agree on it, also when no periodic checkpoint ran between
// the delivery of a damaged article and the end of the job (FlushInterval of
// an hour, so the only writes are the ones the engine does on its own: the
// checkpoints at the end of a file and of a download, and FinishJob).

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"downstream/internal/engine"
	"downstream/internal/nntp/nntptest"
	"downstream/internal/store"
)

// dsrcFlush keeps the periodic checkpoint out of the test.
const dsrcFlush = time.Hour

// dsrcCase is one way a job with a damaged article ends failed.
type dsrcCase struct {
	name string
	// run adds the job and returns the run and its id once the job failed.
	run func(t *testing.T, env *e2eEnv) (*e2eRun, *e2eEvents, string)
}

// dsrcCreateFailure: data.bin has a damaged first segment and a last
// segment that only a stalling backup has, so data.bin never completes and
// no end-of-file checkpoint saves its damaged counter. blocked.bin, the next
// file in NZB order, cannot be created (a directory has its name), which
// fails the job (doc.go "End of a download") without a checkpoint.
//
// The primary has one connection: its pipelined answers come in command
// order, and blocked.bin's first segment is handed out only after the 15
// segments before it, so the damaged segment is booked long before.
func dsrcCreateFailure(t *testing.T, env *e2eEnv) (*e2eRun, *e2eEvents, string) {
	t.Helper()
	data := e2eNewFile("data.bin", 32_000, 2_000, 971)
	blocked := e2eNewFile("blocked.bin", 4_000, 2_000, 972)
	last := data.segments() - 1

	primary := nntptest.Start(t, nntptest.Config{})
	for i, a := range data.Post.Articles {
		switch i {
		case 0:
			primary.AddArticle(a.MessageID, e2eBreakCRC(t, a.Body))
		case last:
			// Only on the stalling backup.
		default:
			primary.AddArticle(a.MessageID, a.Body)
		}
	}
	primary.AddPost(blocked.Post)
	stall := nntptest.Start(t, nntptest.Config{})
	stall.AddArticle(data.Post.Articles[last].MessageID, data.Post.Articles[last].Body)
	stall.StallNext(1_000_000)
	env.addServer(t, primary, "Primary", 0, 1)
	env.addServer(t, stall, "Stalling", 1, 1)

	eng := env.newEngine(func(d *engine.Deps) { d.FlushInterval = dsrcFlush })
	evs := e2eSubscribe(t, eng, nil)
	id := e2eAdd(t, eng, engine.AddRequest{Data: e2eNZB(t, "Damaged Then Blocked", data, blocked)}).ID
	if err := os.MkdirAll(filepath.Join(env.jobDir(t, id), blocked.Name), 0o750); err != nil {
		t.Fatalf("create the blocking directory: %v", err)
	}
	r := e2eRunEngine(t, eng)
	ppWaitFailed(t, env, r, id)
	return r, evs, id
}

// dsrcMissing: a damaged and a missing article, no par2 file: the engine
// fails the job in downloading at the end of the download.
func dsrcMissing(t *testing.T, env *e2eEnv) (*e2eRun, *e2eEvents, string) {
	t.Helper()
	data := e2eNewFile("data.bin", 40_000, 8_000, 973)
	srv := dmgServer(t, []e2eFile{data}, map[string][]int{data.Name: {1}}, map[string][]int{data.Name: {3}})
	env.addServer(t, srv, "Primary", 0, 2)
	r := e2eRunEngine(t, env.newEngine(func(d *engine.Deps) { d.FlushInterval = dsrcFlush }))
	evs := e2eSubscribe(t, r.eng, nil)
	id := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Damaged And Missing", data)}).ID
	ppWaitFailed(t, env, r, id)
	return r, evs, id
}

// dsrcVerifying: a damaged article, and post-processing fails the job in
// verifying.
func dsrcVerifying(t *testing.T, env *e2eEnv) (*e2eRun, *e2eEvents, string) {
	t.Helper()
	data := e2eNewFile("data.bin", 40_000, 8_000, 974)
	srv := dmgServer(t, []e2eFile{data}, map[string][]int{data.Name: {2}}, nil)
	env.addServer(t, srv, "Primary", 0, 2)
	fk := newPPFake(t, env)
	fk.scripts = []ppFunc{fk.failAt(store.StateVerifying, "Damaged articles.")}
	r := e2eRunEngine(t, env.newEngine(func(d *engine.Deps) {
		d.PostProc = fk
		d.FlushInterval = dsrcFlush
	}))
	t.Cleanup(fk.openAll)
	evs := e2eSubscribe(t, r.eng, nil)
	id := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Damaged Verifying", data)}).ID
	ppWaitFailed(t, env, r, id)
	return r, evs, id
}

// store/history.go HistoryEntry.Damaged: "a delivered segment of the job was
// damaged"; docs/api.md "History": "`download` is left out when the job has
// damaged articles and failed before extracting"; engine/post.go RetryJob:
// a download retry refused only because of damaged segments is
// ErrDownloadDamaged. The event the engine publishes when the job ends and
// the stored entry the API and RetryJob read must say the same, whether or
// not a checkpoint ran before the end.
func TestDamagedFlagHasOneSource(t *testing.T) {
	tests := []dsrcCase{
		// The case the bug report names: the job ends before any
		// checkpoint saved the damaged counter.
		{name: "file create failure before any checkpoint", run: dsrcCreateFailure},
		// The end-of-download checkpoint runs before these finish; they
		// guard the fix against a regression.
		{name: "missing article, no par2, failed in downloading", run: dsrcMissing},
		{name: "post-processing failed in verifying", run: dsrcVerifying},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			r, evs, id := tt.run(t, env)

			ev := evs.waitFor(t, r, "history.added of "+id, e2eHistoryAdded(id, store.StateFailed))
			published, ok := ev.Data.(store.HistoryEntry)
			if !ok {
				t.Fatalf("history.added data is %T, want store.HistoryEntry", ev.Data)
			}
			if !published.Damaged {
				t.Fatal("setup: the history.added event says the job is not damaged; the damaged article was not delivered before the job failed")
			}

			stored, err := env.st.HistoryEntry(t.Context(), id)
			if err != nil {
				t.Fatalf("store.HistoryEntry: %v", err)
			}
			if !stored.Damaged {
				t.Errorf("store.HistoryEntry.Damaged = false, but history.added said true (failed stage %q, reason %q)",
					stored.FailedStage, stored.FailureReason)
			}
			if got, want := engine.RetryStages(stored), engine.RetryStages(published); !slices.Equal(got, want) {
				t.Errorf("RetryStages of the stored entry = %v, of the published one = %v; they must agree", got, want)
			}

			retryErr := e2eDo(t, r, func() error {
				_, err := r.eng.RetryJob(t.Context(), id, engine.RetryDownload)
				return err
			})
			if !errors.Is(retryErr, engine.ErrDownloadDamaged) || !errors.Is(retryErr, engine.ErrInvalidState) {
				t.Errorf("RetryJob(download) = %v, want ErrDownloadDamaged wrapped with ErrInvalidState", retryErr)
			}
			if retryErr == nil {
				return // the job is queued again; the checks below assume a refusal
			}
			if _, err := env.st.HistoryEntry(t.Context(), id); err != nil {
				t.Errorf("history entry after the refused retry: %v, want it unchanged", err)
			}
			if j := env.job(t, id); j.State != store.StateFailed || j.Position != -1 {
				t.Errorf("job after the refused retry: state %q position %d, want failed and out of the queue", j.State, j.Position)
			}
		})
	}
}

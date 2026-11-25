package engine_test

// Harness for the post-processing tests (docs/postproc.md): a scripted fake
// engine.PostProcessor and gates that let a test hold the fake in a stage
// and release it again.

import (
	"context"
	"encoding/xml"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"downstream/internal/engine"
	"downstream/internal/postproc"
	"downstream/internal/store"
)

const (
	// ppQuiet is how long a test watches that something does NOT happen.
	ppQuiet = 300 * time.Millisecond
	// ppAwaitTimeout bounds every wait for the fake.
	ppAwaitTimeout = 15 * time.Second
	ppTick         = 10 * time.Millisecond
)

// ppFunc is one scripted call of the fake.
type ppFunc func(ctx context.Context, j postproc.Job, r postproc.Reporter) postproc.Outcome

// ppCall is one call the engine made.
type ppCall struct {
	Job postproc.Job
	// Ctx is the context Process was called with; tests check whether the
	// engine cancelled it.
	Ctx context.Context //nolint:containedctx // the test inspects the engine's context
}

// ppFake implements engine.PostProcessor. It records every call and runs
// scripts[n] for call n (counted from 0, over all jobs), or def when there
// is no script for n.
type ppFake struct {
	t         *testing.T
	completed string
	scripts   []ppFunc
	def       ppFunc

	mu     sync.Mutex
	calls  []ppCall
	active int
	gates  []*ppGate
}

var _ engine.PostProcessor = (*ppFake)(nil)

// newPPFake returns a fake whose default script completes a job through
// verifying, extracting and cleaning, with an output path under the env's
// completed folder.
func newPPFake(t *testing.T, env *e2eEnv) *ppFake {
	t.Helper()
	f := &ppFake{t: t, completed: env.paths.Completed}
	f.def = f.complete
	return f
}

// Process implements engine.PostProcessor.
func (f *ppFake) Process(ctx context.Context, j postproc.Job, r postproc.Reporter) postproc.Outcome {
	f.mu.Lock()
	n := len(f.calls)
	f.calls = append(f.calls, ppCall{Job: j, Ctx: ctx})
	f.active++
	overlap := f.active > 1
	fn := f.def
	if n < len(f.scripts) && f.scripts[n] != nil {
		fn = f.scripts[n]
	}
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.active--
		f.mu.Unlock()
	}()
	if overlap {
		// docs/postproc.md "Who owns what": one post-processing goroutine,
		// one job at a time.
		f.t.Errorf("Process call %d started while another call was still running", n)
	}
	return fn(ctx, j, r)
}

// snapshot returns the calls so far.
func (f *ppFake) snapshot() []ppCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

func (f *ppFake) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// call returns call n; the test fails when there is none.
func (f *ppFake) call(n int) ppCall {
	f.t.Helper()
	calls := f.snapshot()
	if n >= len(calls) {
		f.t.Fatalf("Process was called %d times, want a call %d", len(calls), n)
	}
	return calls[n]
}

// complete is the default script: all stages, then completed.
func (f *ppFake) complete(ctx context.Context, j postproc.Job, r postproc.Reporter) postproc.Outcome {
	if !ppStages(ctx, r, j.ID, store.StateVerifying, store.StateExtracting, store.StateCleaning) {
		return postproc.Outcome{}
	}
	return f.done(j)
}

// done is the completed outcome of j.
func (f *ppFake) done(j postproc.Job) postproc.Outcome {
	return postproc.Outcome{Status: store.StateCompleted, OutputPath: filepath.Join(f.completed, j.Name)}
}

// failAt returns a script that walks the stages up to stage and fails the
// job there with reason.
func (f *ppFake) failAt(stage store.JobState, reason string) ppFunc {
	return func(ctx context.Context, j postproc.Job, r postproc.Reporter) postproc.Outcome {
		if !ppStages(ctx, r, j.ID, ppPath(stage)...) {
			return postproc.Outcome{}
		}
		return postproc.Outcome{Status: store.StateFailed, FailedStage: stage, FailureReason: reason}
	}
}

// failFirstThenComplete fails the first call for each job at stage and
// completes every later call for the same job.
func (f *ppFake) failFirstThenComplete(stage store.JobState, reason string) ppFunc {
	var mu sync.Mutex
	seen := map[string]bool{}
	fail := f.failAt(stage, reason)
	return func(ctx context.Context, j postproc.Job, r postproc.Reporter) postproc.Outcome {
		mu.Lock()
		again := seen[j.ID]
		seen[j.ID] = true
		mu.Unlock()
		if again {
			return f.complete(ctx, j, r)
		}
		return fail(ctx, j, r)
	}
}

// ppPath returns the stages a job passes on its way to stage.
func ppPath(stage store.JobState) []store.JobState {
	switch stage {
	case store.StateVerifying:
		return []store.JobState{store.StateVerifying}
	case store.StateRepairing:
		return []store.JobState{store.StateVerifying, store.StateRepairing}
	case store.StateExtracting:
		return []store.JobState{store.StateVerifying, store.StateExtracting}
	default:
		return []store.JobState{store.StateVerifying, store.StateExtracting, store.StateCleaning}
	}
}

// ppStages calls r.Stage for each stage and reports whether all succeeded.
func ppStages(ctx context.Context, r postproc.Reporter, id string, stages ...store.JobState) bool {
	for _, s := range stages {
		if err := r.Stage(ctx, id, s); err != nil {
			return false
		}
	}
	return true
}

// ---------------------------------------------------------------------------
// Gates.

// ppGate lets a test hold the fake at a point of a script. The fake calls
// wait or waitNoCtx; the test calls await to learn that it arrived and open
// to let it go on.
type ppGate struct {
	entered chan struct{}
	release chan struct{}
	enter   sync.Once
	opened  sync.Once
}

// gate returns a new gate. Every gate is opened when the test ends, so a
// failed test never leaves the engine waiting for a script.
func (f *ppFake) gate() *ppGate {
	g := &ppGate{entered: make(chan struct{}), release: make(chan struct{})}
	f.mu.Lock()
	f.gates = append(f.gates, g)
	f.mu.Unlock()
	return g
}

// openAll opens every gate; it is registered as a cleanup by ppStart.
func (f *ppFake) openAll() {
	f.mu.Lock()
	gates := slices.Clone(f.gates)
	f.mu.Unlock()
	for _, g := range gates {
		g.open()
	}
}

func (g *ppGate) signal() { g.enter.Do(func() { close(g.entered) }) }

// wait signals the gate and blocks until it is opened or ctx is done. It
// reports whether the gate was opened.
func (g *ppGate) wait(ctx context.Context) bool {
	g.signal()
	select {
	case <-g.release:
		return true
	case <-ctx.Done():
		return false
	}
}

// waitNoCtx signals the gate and blocks until it is opened, whatever
// happens to the context.
func (g *ppGate) waitNoCtx() {
	g.signal()
	<-g.release
}

// open lets the fake go on.
func (g *ppGate) open() { g.opened.Do(func() { close(g.release) }) }

// ---------------------------------------------------------------------------
// Test side.

// ppStart runs an engine with fk as its post-processor. The gates of fk are
// opened before the engine is stopped at the end of the test.
func ppStart(t *testing.T, env *e2eEnv, fk *ppFake) *e2eRun {
	t.Helper()
	r := e2eRunEngine(t, env.newEngine(func(d *engine.Deps) { d.PostProc = fk }))
	t.Cleanup(fk.openAll)
	return r
}

// ppAwait waits until the fake reached g. It fails at once when the job
// ended without that, so a missing post-processing step is a quick failure.
func ppAwait(t *testing.T, env *e2eEnv, r *e2eRun, id string, g *ppGate, what string) {
	t.Helper()
	deadline := time.After(ppAwaitTimeout)
	tick := time.NewTicker(ppTick)
	defer tick.Stop()
	for {
		select {
		case <-g.entered:
			return
		case <-deadline:
			t.Fatalf("timed out after %v waiting for the post-processor to reach %s", ppAwaitTimeout, what)
		case <-tick.C:
			r.check(t)
			if j := env.job(t, id); e2eTerminal(j.State) {
				// The gate may have been reached before the job ended:
				// look again after reading the state.
				select {
				case <-g.entered:
					return
				default:
				}
				t.Fatalf("job %s ended %q (%q) before the post-processor reached %s", id, j.State, j.FailureReason, what)
			}
		}
	}
}

// ppWaitCalls waits until Process was called n times. It fails at once when
// the job is in a final state and there are fewer calls.
func ppWaitCalls(t *testing.T, env *e2eEnv, r *e2eRun, fk *ppFake, id string, n int) {
	t.Helper()
	e2eWait(t, r, ppAwaitTimeout, "Process call "+strconv.Itoa(n), func() (bool, string) {
		if fk.count() >= n {
			return true, ""
		}
		if j := env.job(t, id); e2eTerminal(j.State) {
			// Count again after reading the state: the last call may have
			// ended the job between the two reads.
			if got := fk.count(); got < n {
				t.Fatalf("job %s ended %q (%q) after %d Process calls, want %d", id, j.State, j.FailureReason, got, n)
			}
			return true, ""
		}
		return false, strconv.Itoa(fk.count()) + " calls"
	})
}

// ppWaitFailed waits for the job to end failed and returns its stored job.
func ppWaitFailed(t *testing.T, env *e2eEnv, r *e2eRun, id string) store.Job {
	t.Helper()
	return env.waitState(t, r, id, store.StateFailed, e2eWaitTimeout)
}

// ppNoMoreCalls fails the test when Process is called again within ppQuiet.
func ppNoMoreCalls(t *testing.T, fk *ppFake, want int, why string) {
	t.Helper()
	time.Sleep(ppQuiet)
	if got := fk.count(); got != want {
		t.Errorf("Process was called %d times, want %d: %s", got, want, why)
	}
}

// ppStatesOfEnded waits until evs recorded the history.added event of a
// job that ended with status (published after all its job.updated
// events), then returns ppStatesOf: the subscriber may lag behind the
// engine.
func ppStatesOfEnded(t *testing.T, r *e2eRun, evs *e2eEvents, id string, status store.JobState) []store.JobState {
	t.Helper()
	evs.waitFor(t, r, "history.added of "+id, e2eHistoryAdded(id, status))
	return ppStatesOf(evs, id)
}

// ppStatesOf returns the states of the job.updated events of one job, with
// repeats collapsed.
func ppStatesOf(evs *e2eEvents, id string) []store.JobState {
	var out []store.JobState
	for _, ev := range evs.snapshot() {
		if ev.Type != engine.EventJobUpdated {
			continue
		}
		v, ok := ev.Data.(engine.JobView)
		if !ok || v.ID != id {
			continue
		}
		if len(out) == 0 || out[len(out)-1] != v.State {
			out = append(out, v.State)
		}
	}
	return out
}

// ppHasSubsequence reports whether want appears in got in order, not
// necessarily next to each other.
func ppHasSubsequence(got []store.JobState, want ...store.JobState) bool {
	i := 0
	for _, s := range got {
		if i < len(want) && s == want[i] {
			i++
		}
	}
	return i == len(want)
}

// ppNZB is e2eNZB with a title and an archive password in its head.
func ppNZB(t *testing.T, title, password string, files ...e2eFile) []byte {
	t.Helper()
	var doc e2eXMLNZB
	if err := xml.Unmarshal(e2eNZB(t, title, files...), &doc); err != nil {
		t.Fatalf("parse NZB: %v", err)
	}
	doc.Head = &e2eXMLHead{Meta: []e2eXMLMeta{{Type: "title", Value: title}}}
	if password != "" {
		doc.Head.Meta = append(doc.Head.Meta, e2eXMLMeta{Type: "password", Value: password})
	}
	out, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatalf("marshal NZB: %v", err)
	}
	return append([]byte(xml.Header), out...)
}

// ppDefaultCategory returns the name of the default category.
func ppDefaultCategory(t *testing.T, env *e2eEnv) string {
	t.Helper()
	c, err := env.st.DefaultCategory(t.Context())
	if err != nil {
		t.Fatalf("store.DefaultCategory: %v", err)
	}
	return c.Name
}

// ppFileNames returns the names of the files of a Process call.
func ppFileNames(j postproc.Job) []string {
	out := make([]string, len(j.Files))
	for i, f := range j.Files {
		out[i] = f.Name
	}
	return out
}

// ppHeld returns the names of the held-back files of a Process call.
func ppHeld(j postproc.Job) []string {
	var out []string
	for _, f := range j.Files {
		if f.HeldBack {
			out = append(out, f.Name)
		}
	}
	return out
}

package engine_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"downstream/internal/engine"
	"downstream/internal/nntp/nntptest"
	"downstream/internal/nzb"
	"downstream/internal/store"
)

// e2eNeedsRun lists the commands that need a running engine.
func e2eNeedsRun(eng *engine.Engine, id string) []struct {
	name string
	call func(ctx context.Context) error
} {
	return []struct {
		name string
		call func(ctx context.Context) error
	}{
		{"PauseJob", func(ctx context.Context) error { return eng.PauseJob(ctx, id) }},
		{"ResumeJob", func(ctx context.Context) error { return eng.ResumeJob(ctx, id) }},
		{"MoveJob", func(ctx context.Context) error { return eng.MoveJob(ctx, id, 0) }},
		{"SetJobCategory", func(ctx context.Context) error { return eng.SetJobCategory(ctx, id, "Default") }},
		{"DeleteJob", func(ctx context.Context) error { return eng.DeleteJob(ctx, id, false) }},
		{"SetPaused", func(ctx context.Context) error { return eng.SetPaused(ctx, true) }},
		{"SetSpeedLimit", func(ctx context.Context) error { return eng.SetSpeedLimit(ctx, 1000) }},
		{"ReloadServers", func(ctx context.Context) error { return eng.ReloadServers(ctx) }},
		{"ReleaseRecovery", func(ctx context.Context) error { _, err := eng.ReleaseRecovery(ctx, id, 1); return err }},
	}
}

// engine.go ErrNotRunning: AddNZB, Queue, Job, Status and Subscribe work
// without a running engine; every other command returns ErrNotRunning
// before Run and after Run returned. events.go Subscribe: works before Run
// starts, ends when Run returns, and the returned function is safe to call
// more than once and after the channel was closed.
func TestE2ECommandsWithoutRun(t *testing.T) {
	env := e2eNewEnv(t)
	tiny := e2eNewFile("tiny.bin", 1_000, 10_000, 219)
	eng := env.newEngine(nil)

	early, unsubEarly := eng.Subscribe()
	if early == nil {
		t.Fatal("Subscribe before Run returned a nil channel")
	}
	v := e2eAdd(t, eng, engine.AddRequest{Data: e2eNZB(t, "before", tiny), Paused: true})
	q, err := eng.Queue(t.Context())
	if err != nil || len(q.Jobs) != 1 || q.Jobs[0].ID != v.ID {
		t.Errorf("Queue before Run = %+v, %v; want the added job", q.Jobs, err)
	}
	if d, err := eng.Job(t.Context(), v.ID); err != nil || d.Job.ID != v.ID {
		t.Errorf("Job before Run = %+v, %v; want the added job", d.Job, err)
	}
	_ = eng.Status() // must not panic or block

	for _, c := range e2eNeedsRun(eng, v.ID) {
		if err := c.call(t.Context()); !errors.Is(err, engine.ErrNotRunning) {
			t.Errorf("%s before Run = %v, want ErrNotRunning", c.name, err)
		}
	}

	r := e2eRunEngine(t, eng)
	// The early subscription is live once Run runs.
	e2eMust(t, r, "ResumeJob", func() error { return eng.ResumeJob(t.Context(), v.ID) })
	select {
	case _, ok := <-early:
		if !ok {
			t.Fatal("subscription made before Run was closed when Run started")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no event on the subscription made before Run")
	}
	r.stop(t)

	closed := time.After(5 * time.Second)
	for open := true; open; {
		select {
		case _, ok := <-early:
			open = ok
		case <-closed:
			t.Fatal("subscription made before Run still open after Run returned")
		}
	}
	unsubEarly()
	unsubEarly()

	for _, c := range e2eNeedsRun(eng, v.ID) {
		if err := c.call(t.Context()); !errors.Is(err, engine.ErrNotRunning) {
			t.Errorf("%s after Run returned = %v, want ErrNotRunning", c.name, err)
		}
	}
	if _, err := eng.Queue(t.Context()); err != nil {
		t.Errorf("Queue after Run returned: %v, want it to work", err)
	}
}

// commands.go AddNZB: "AddNZB works before Run: the job is then picked up
// when Run starts."
func TestE2EQueueAddBeforeRun(t *testing.T) {
	env := e2eNewEnv(t)
	a := e2eNewFile("data.bin", 100_000, 10_000, 201)
	srv := e2eFakeServer(t, nntptest.Config{}, a)
	env.addServer(t, srv, "Primary", 0, 2)

	eng := env.newEngine(nil)
	v := e2eAdd(t, eng, engine.AddRequest{Data: e2eNZB(t, "early", a)})
	if v.State != store.StateQueued || v.Position != 0 {
		t.Errorf("AddNZB before Run = state %q position %d, want queued at 0", v.State, v.Position)
	}
	if j := env.job(t, v.ID); j.State != store.StateQueued {
		t.Errorf("stored state %q, want queued", j.State)
	}

	r := e2eRunEngine(t, eng)
	env.waitCompleted(t, r, v.ID)
	env.assertFile(t, v.ID, a)
}

// commands.go AddRequest.Paused; ResumeJob puts a paused job back to
// "queued".
func TestE2EQueueAddPaused(t *testing.T) {
	env := e2eNewEnv(t)
	a := e2eNewFile("data.bin", 100_000, 10_000, 202)
	srv := e2eFakeServer(t, nntptest.Config{}, a)
	env.addServer(t, srv, "Primary", 0, 2)

	r := env.start(t)
	v := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "paused", a), Paused: true})
	if v.State != store.StatePaused {
		t.Errorf("AddNZB(Paused) state = %q, want paused", v.State)
	}
	time.Sleep(500 * time.Millisecond)
	if got := e2eBodies(srv); got != 0 {
		t.Errorf("server received %d BODY commands for a paused job, want 0", got)
	}
	if j := env.job(t, v.ID); j.State != store.StatePaused {
		t.Errorf("stored state %q, want paused", j.State)
	}

	e2eMust(t, r, "ResumeJob", func() error { return r.eng.ResumeJob(t.Context(), v.ID) })
	if j := env.job(t, v.ID); j.State != store.StateQueued && j.State != store.StateDownloading && j.State != store.StateCompleted {
		t.Errorf("stored state after ResumeJob = %q, want queued (or already further)", j.State)
	}
	env.waitCompleted(t, r, v.ID)
	env.assertFile(t, v.ID, a)
}

// commands.go PauseJob: no new segments are handed out for the job,
// fetches in flight finish and are written, a checkpoint is saved.
func TestE2EQueuePauseResumeJob(t *testing.T) {
	if testing.Short() {
		t.Skip("takes about 3 s")
	}
	env := e2eNewEnv(t)
	a := e2eNewFile("data.bin", 480_000, 8_000, 203)
	srv := e2eFakeServer(t, nntptest.Config{Delay: 30 * time.Millisecond}, a)
	env.addServer(t, srv, "Primary", 0, 2)

	r := env.start(t)
	v := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "pausejob", a)})
	e2eWaitBodies(t, r, srv, 6)
	e2eMust(t, r, "PauseJob", func() error { return r.eng.PauseJob(t.Context(), v.ID) })
	// The state change is saved before the command returns.
	if j := env.job(t, v.ID); j.State != store.StatePaused {
		t.Errorf("stored state right after PauseJob = %q, want paused", j.State)
	}

	paused := e2eWaitStable(t, r, srv, 500*time.Millisecond)
	time.Sleep(500 * time.Millisecond)
	if got := e2eBodies(srv); got != paused {
		t.Errorf("BODY count grew from %d to %d while the job was paused", paused, got)
	}
	if paused >= a.segments() {
		t.Fatalf("all %d segments fetched before the pause took effect", a.segments())
	}
	// Fetches that were in flight were written and saved.
	e2eWait(t, r, 3*time.Second, "the done bits to match the fetched bodies", func() (bool, string) {
		n := env.doneBits(t, v.ID)
		return n == paused, fmt.Sprintf("%d done bits, %d bodies fetched", n, paused)
	})
	q := e2eQueue(t, r)
	if len(q.Jobs) != 1 || q.Jobs[0].State != store.StatePaused {
		t.Errorf("Queue() = %+v, want the one job paused", q.Jobs)
	}

	e2eMust(t, r, "ResumeJob", func() error { return r.eng.ResumeJob(t.Context(), v.ID) })
	env.waitCompleted(t, r, v.ID)
	env.assertFile(t, v.ID, a)
	if got := e2eBodies(srv); got != a.segments() {
		t.Errorf("server received %d BODY commands, want %d (pausing must not cause refetches)", got, a.segments())
	}
}

// commands.go PauseJob / ResumeJob: no-ops for the matching states,
// ErrInvalidState otherwise.
func TestE2EQueueInvalidState(t *testing.T) {
	env := e2eNewEnv(t)
	a := e2eNewFile("data.bin", 50_000, 10_000, 204)
	srv := e2eFakeServer(t, nntptest.Config{}, a)
	env.addServer(t, srv, "Primary", 0, 2)

	r := env.start(t)
	done := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "done", a)})
	env.waitCompleted(t, r, done.ID)

	if err := e2eDo(t, r, func() error { return r.eng.PauseJob(t.Context(), done.ID) }); !errors.Is(err, engine.ErrInvalidState) {
		t.Errorf("PauseJob(completed) = %v, want ErrInvalidState", err)
	}
	if err := e2eDo(t, r, func() error { return r.eng.ResumeJob(t.Context(), done.ID) }); !errors.Is(err, engine.ErrInvalidState) {
		t.Errorf("ResumeJob(completed) = %v, want ErrInvalidState", err)
	}

	e2eMust(t, r, "SetPaused(true)", func() error { return r.eng.SetPaused(t.Context(), true) })
	q := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "queued", a)})
	if err := e2eDo(t, r, func() error { return r.eng.ResumeJob(t.Context(), q.ID) }); err != nil {
		t.Errorf("ResumeJob(queued) = %v, want nil (no-op)", err)
	}
	if j := env.job(t, q.ID); j.State != store.StateQueued {
		t.Errorf("state after ResumeJob(queued) = %q, want queued", j.State)
	}
	e2eMust(t, r, "PauseJob", func() error { return r.eng.PauseJob(t.Context(), q.ID) })
	if err := e2eDo(t, r, func() error { return r.eng.PauseJob(t.Context(), q.ID) }); err != nil {
		t.Errorf("PauseJob(paused) = %v, want nil (no-op)", err)
	}
	if j := env.job(t, q.ID); j.State != store.StatePaused {
		t.Errorf("state after pausing twice = %q, want paused", j.State)
	}
}

// commands.go MoveJob: segments are handed out in the new order from then
// on. sched.go: the next job's segments follow when the first has nothing
// left to hand out.
func TestE2EQueueMoveJobOrder(t *testing.T) {
	env := e2eNewEnv(t)
	a := e2eNewFile("a.bin", 160_000, 8_000, 205)
	b := e2eNewFile("b.bin", 160_000, 8_000, 206)
	srv := e2eFakeServer(t, nntptest.Config{Delay: 10 * time.Millisecond}, a, b)
	env.addServer(t, srv, "Primary", 0, 1)

	r := env.start(t)
	evs := e2eSubscribe(t, r.eng, nil)
	e2eMust(t, r, "SetPaused(true)", func() error { return r.eng.SetPaused(t.Context(), true) })
	ja := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "A", a)})
	jb := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "B", b)})
	e2eMust(t, r, "MoveJob", func() error { return r.eng.MoveJob(t.Context(), jb.ID, 0) })
	e2eAssertQueue(t, env, r, jb.ID, ja.ID)

	e2eMust(t, r, "SetPaused(false)", func() error { return r.eng.SetPaused(t.Context(), false) })
	env.waitCompleted(t, r, ja.ID)
	env.waitCompleted(t, r, jb.ID)
	evs.waitFor(t, r, "history.added for A", e2eHistoryAdded(ja.ID, store.StateCompleted))
	evs.waitFor(t, r, "history.added for B", e2eHistoryAdded(jb.ID, store.StateCompleted))

	list := evs.snapshot()
	ia := slices.IndexFunc(list, e2eHistoryAdded(ja.ID, store.StateCompleted))
	ib := slices.IndexFunc(list, e2eHistoryAdded(jb.ID, store.StateCompleted))
	if ib > ia {
		t.Error("job A finished before job B although B was moved to the front")
	}
	env.assertFile(t, ja.ID, a)
	env.assertFile(t, jb.ID, b)
}

// e2eAssertQueue checks that Engine.Queue and store.Queue list the jobs in
// order with positions 0..n-1 (docs/api.md: the others close the gap).
func e2eAssertQueue(t *testing.T, env *e2eEnv, r *e2eRun, ids ...string) {
	t.Helper()
	q := e2eQueue(t, r)
	var got []string
	for i, j := range q.Jobs {
		got = append(got, j.ID)
		if j.Position != i {
			t.Errorf("Queue() job %s at index %d has Position %d", j.ID, i, j.Position)
		}
	}
	if !slices.Equal(got, ids) {
		t.Errorf("Queue() order = %v, want %v", got, ids)
	}
	stored, err := env.st.Queue(t.Context())
	if err != nil {
		t.Fatalf("store.Queue: %v", err)
	}
	got = got[:0]
	for i, j := range stored {
		got = append(got, j.ID)
		if j.Position != i {
			t.Errorf("store.Queue job %s at index %d has Position %d", j.ID, i, j.Position)
		}
	}
	if !slices.Equal(got, ids) {
		t.Errorf("store.Queue order = %v, want %v", got, ids)
	}
}

// commands.go MoveJob (clamped, publishes job.updated for every job whose
// position changed) and DeleteJob; docs/api.md positions are 0..n-1.
func TestE2EQueuePositions(t *testing.T) {
	env := e2eNewEnv(t)
	tiny := e2eNewFile("tiny.bin", 1_000, 10_000, 207)

	r := env.start(t)
	evs := e2eSubscribe(t, r.eng, nil)
	e2eMust(t, r, "SetPaused(true)", func() error { return r.eng.SetPaused(t.Context(), true) })
	var ids []string
	for i := range 4 {
		v := e2eAdd(t, r.eng, engine.AddRequest{Name: fmt.Sprintf("J%d", i), Data: e2eNZB(t, "", tiny)})
		if v.Position != i {
			t.Errorf("job %d added at position %d, want %d", i, v.Position, i)
		}
		ids = append(ids, v.ID)
	}
	j0, j1, j2, j3 := ids[0], ids[1], ids[2], ids[3]
	at := func(id string, pos int) func(engine.Event) bool {
		return func(ev engine.Event) bool {
			v, ok := ev.Data.(engine.JobView)
			return ok && ev.Type == engine.EventJobUpdated && v.ID == id && v.Position == pos
		}
	}
	move := func(id string, pos int) {
		t.Helper()
		e2eMust(t, r, fmt.Sprintf("MoveJob(%s, %d)", id, pos), func() error { return r.eng.MoveJob(t.Context(), id, pos) })
	}

	move(j3, 0)
	e2eAssertQueue(t, env, r, j3, j0, j1, j2)
	for pos, id := range []string{j3, j0, j1, j2} {
		evs.waitFor(t, r, fmt.Sprintf("job.updated for %s at position %d", id, pos), at(id, pos))
	}

	move(j0, 99) // clamped to the end
	e2eAssertQueue(t, env, r, j3, j1, j2, j0)
	move(j1, -5) // clamped to the front
	e2eAssertQueue(t, env, r, j1, j3, j2, j0)

	e2eMust(t, r, "DeleteJob", func() error { return r.eng.DeleteJob(t.Context(), j3, true) })
	e2eAssertQueue(t, env, r, j1, j2, j0)
	evs.waitFor(t, r, "job.removed for the deleted job", e2eJobRemoved(j3))
}

// commands.go DeleteJob: cancels the job's fetches, closes its files,
// deletes the job directory when deleteFiles is set, deletes the job from
// the store and publishes job.removed.
func TestE2EQueueDeleteJob(t *testing.T) {
	for _, deleteFiles := range []bool{true, false} {
		t.Run(fmt.Sprintf("deleteFiles=%v", deleteFiles), func(t *testing.T) {
			env := e2eNewEnv(t)
			a := e2eNewFile("data.bin", 480_000, 8_000, 208)
			c := e2eNewFile("next.bin", 40_000, 8_000, 209)
			srv := e2eFakeServer(t, nntptest.Config{Delay: 20 * time.Millisecond}, a, c)
			env.addServer(t, srv, "Primary", 0, 2)

			r := env.start(t)
			evs := e2eSubscribe(t, r.eng, nil)
			v := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "victim", a)})
			e2eWait(t, r, e2eWaitTimeout, "some segments of the job to be saved", func() (bool, string) {
				n := env.doneBits(t, v.ID)
				return n >= 4, fmt.Sprintf("%d done bits", n)
			})
			dir := env.jobDir(t, v.ID)
			if _, err := os.Stat(dir); err != nil {
				t.Fatalf("job dir before delete: %v", err)
			}

			e2eMust(t, r, "DeleteJob", func() error { return r.eng.DeleteJob(t.Context(), v.ID, deleteFiles) })

			_, err := env.st.Job(t.Context(), v.ID)
			if !errors.Is(err, store.ErrNotFound) {
				t.Errorf("store.Job after DeleteJob = %v, want store.ErrNotFound", err)
			}
			err = e2eDo(t, r, func() error { _, err := r.eng.Job(t.Context(), v.ID); return err })
			if !errors.Is(err, engine.ErrNotFound) || !errors.Is(err, store.ErrNotFound) {
				t.Errorf("Engine.Job after DeleteJob = %v, want engine.ErrNotFound (wrapping store.ErrNotFound)", err)
			}
			_, statErr := os.Stat(dir)
			if deleteFiles && !errors.Is(statErr, os.ErrNotExist) {
				t.Errorf("job dir after DeleteJob(deleteFiles=true): stat error %v, want it gone", statErr)
			}
			if !deleteFiles {
				if _, err := os.Stat(filepath.Join(dir, a.Name)); err != nil {
					t.Errorf("file after DeleteJob(deleteFiles=false): %v, want it kept", err)
				}
			}
			evs.waitFor(t, r, "job.removed", e2eJobRemoved(v.ID))
			for _, j := range e2eQueue(t, r).Jobs {
				if j.ID == v.ID {
					t.Error("deleted job still in Queue()")
				}
			}

			// Nothing more is fetched for the deleted job, and the engine
			// goes on with the next one.
			before := e2eWaitStable(t, r, srv, 300*time.Millisecond)
			next := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "next", c)})
			env.waitCompleted(t, r, next.ID)
			env.assertFile(t, next.ID, c)
			if got := e2eBodies(srv) - before; got != c.segments() {
				t.Errorf("next job took %d BODY commands, want %d", got, c.segments())
			}
			if n := evs.count(e2eHistoryAdded(v.ID, store.StateCompleted)) + evs.count(e2eHistoryAdded(v.ID, store.StateFailed)); n != 0 {
				t.Errorf("deleted job got %d history.added events, want 0", n)
			}
		})
	}
}

// engine.go ErrNotFound: no job with the given id; it wraps
// store.ErrNotFound.
func TestE2EQueueUnknownJob(t *testing.T) {
	env := e2eNewEnv(t)
	r := env.start(t)
	const id = "no-such-job"
	tests := []struct {
		name string
		call func(ctx context.Context) error
	}{
		{"Job", func(ctx context.Context) error { _, err := r.eng.Job(ctx, id); return err }},
		{"PauseJob", func(ctx context.Context) error { return r.eng.PauseJob(ctx, id) }},
		{"ResumeJob", func(ctx context.Context) error { return r.eng.ResumeJob(ctx, id) }},
		{"MoveJob", func(ctx context.Context) error { return r.eng.MoveJob(ctx, id, 0) }},
		{"SetJobCategory", func(ctx context.Context) error { return r.eng.SetJobCategory(ctx, id, "Default") }},
		{"DeleteJob", func(ctx context.Context) error { return r.eng.DeleteJob(ctx, id, true) }},
		{"ReleaseRecovery", func(ctx context.Context) error { _, err := r.eng.ReleaseRecovery(ctx, id, 1); return err }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := e2eDo(t, r, func() error { return tc.call(t.Context()) })
			if !errors.Is(err, engine.ErrNotFound) || !errors.Is(err, store.ErrNotFound) {
				t.Errorf("%s(unknown id) = %v, want engine.ErrNotFound (wrapping store.ErrNotFound)", tc.name, err)
			}
		})
	}
}

// commands.go SetJobCategory; store.SetJobCategory returns ErrNotFound for
// an unknown category.
func TestE2EQueueSetJobCategory(t *testing.T) {
	env := e2eNewEnv(t)
	tiny := e2eNewFile("tiny.bin", 1_000, 10_000, 210)
	r := env.start(t)
	v := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "cat", tiny), Paused: true})

	err := e2eDo(t, r, func() error { return r.eng.SetJobCategory(t.Context(), v.ID, "No Such Category") })
	if !errors.Is(err, store.ErrNotFound) {
		t.Errorf("SetJobCategory(unknown category) = %v, want an error matching store.ErrNotFound", err)
	}
	e2eMust(t, r, "SetJobCategory(Default)", func() error { return r.eng.SetJobCategory(t.Context(), v.ID, "Default") })
	if j := env.job(t, v.ID); j.Category != "Default" {
		t.Errorf("category = %q, want Default", j.Category)
	}
}

// commands.go SetPaused: no segments are handed out while paused; it
// publishes queue.paused; the flag shows in Queue and Status.
func TestE2EQueueGlobalPause(t *testing.T) {
	env := e2eNewEnv(t)
	a := e2eNewFile("data.bin", 100_000, 10_000, 211)
	srv := e2eFakeServer(t, nntptest.Config{}, a)
	env.addServer(t, srv, "Primary", 0, 2)

	r := env.start(t)
	evs := e2eSubscribe(t, r.eng, nil)
	e2eMust(t, r, "SetPaused(true)", func() error { return r.eng.SetPaused(t.Context(), true) })
	evs.waitFor(t, r, "queue.paused true", e2eQueuePaused(true))
	if !e2eQueue(t, r).Paused {
		t.Error("Queue().Paused = false after SetPaused(true)")
	}
	if !r.eng.Status().Paused {
		t.Error("Status().Paused = false after SetPaused(true)")
	}

	v := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "global", a)})
	time.Sleep(500 * time.Millisecond)
	if got := e2eBodies(srv); got != 0 {
		t.Errorf("server received %d BODY commands while paused, want 0", got)
	}
	if j := env.job(t, v.ID); j.State != store.StateQueued {
		t.Errorf("job state while globally paused = %q, want queued", j.State)
	}

	e2eMust(t, r, "SetPaused(false)", func() error { return r.eng.SetPaused(t.Context(), false) })
	evs.waitFor(t, r, "queue.paused false", e2eQueuePaused(false))
	env.waitCompleted(t, r, v.ID)
	env.assertFile(t, v.ID, a)
	if e2eQueue(t, r).Paused || r.eng.Status().Paused {
		t.Error("still paused after SetPaused(false)")
	}
}

// commands.go AddNZB: parse errors are returned wrapped; an unknown
// category returns ErrNotFound. Nothing is stored for a rejected NZB.
func TestE2EQueueAddNZBErrors(t *testing.T) {
	env := e2eNewEnv(t)
	tiny := e2eNewFile("tiny.bin", 1_000, 10_000, 212)
	noSegments := []byte(`<?xml version="1.0" encoding="utf-8"?>
<nzb xmlns="http://www.newzbin.com/DTD/2003/nzb">
  <file poster="p" date="1700000000" subject="&quot;empty.bin&quot; yEnc (1/1)">
    <groups><group>alt.binaries.test</group></groups>
    <segments></segments>
  </file>
</nzb>`)
	tests := []struct {
		name     string
		data     []byte
		category string
		want     error
	}{
		{name: "not xml", data: []byte("hello, this is not an NZB"), want: nzb.ErrInvalid},
		{name: "html page", data: []byte("<html><body>Please log in</body></html>"), want: nzb.ErrInvalid},
		{name: "no files with segments", data: noSegments, want: nzb.ErrNoFiles},
		{name: "unknown category", data: e2eNZB(t, "cat", tiny), category: "No Such Category", want: engine.ErrNotFound},
	}
	eng := env.newEngine(nil)
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := eng.AddNZB(t.Context(), engine.AddRequest{Data: tc.data, Category: tc.category, Source: store.SourceUpload})
			if !errors.Is(err, tc.want) {
				t.Errorf("AddNZB = %v, want an error matching %v", err, tc.want)
			}
		})
	}
	if q, err := env.st.Queue(t.Context()); err != nil || len(q) != 0 {
		t.Errorf("store.Queue = %d jobs, %v; want none stored for rejected NZBs", len(q), err)
	}
}

// commands.go AddRequest.Name: "" uses the NZB title meta value, then the
// first file name (AddRequest has no upload file name field); the result
// is sanitized for the job dir <name>.<first 8 characters of the id>.
func TestE2EQueueAddNZBNames(t *testing.T) {
	env := e2eNewEnv(t)
	first := e2eNewFile("first.bin", 1_000, 10_000, 213)
	second := e2eNewFile("second.bin", 1_000, 10_000, 214)
	tests := []struct {
		name     string
		req      engine.AddRequest
		wantName string
		wantDir  string // without the ".<id8>" suffix
	}{
		{
			name:     "explicit name wins over the title",
			req:      engine.AddRequest{Name: "My Name", Data: e2eNZB(t, "Title", first, second)},
			wantName: "My Name", wantDir: "My Name",
		},
		{
			name:     "title meta",
			req:      engine.AddRequest{Data: e2eNZB(t, "Some.Release-GRP", first, second)},
			wantName: "Some.Release-GRP", wantDir: "Some.Release-GRP",
		},
		{
			name:     "first file name without a title",
			req:      engine.AddRequest{Data: e2eNZB(t, "", first, second)},
			wantName: "first.bin", wantDir: "first.bin",
		},
		{
			name:     "gzip compressed",
			req:      engine.AddRequest{Data: e2eGzip(t, e2eNZB(t, "Packed", first, second))},
			wantName: "Packed", wantDir: "Packed",
		},
		{
			// CLAUDE.md "Don'ts": reject path traversal.
			name:     "traversal in the name is sanitized for the dir",
			req:      engine.AddRequest{Name: "../../evil", Data: e2eNZB(t, "", first, second)},
			wantName: "../../evil", wantDir: "evil",
		},
	}
	eng := env.newEngine(nil)
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			v := e2eAdd(t, eng, tc.req)
			if v.Name != tc.wantName {
				t.Errorf("Name = %q, want %q", v.Name, tc.wantName)
			}
			j := env.job(t, v.ID)
			if want := tc.wantDir + "." + v.ID[:min(8, len(v.ID))]; j.Dir != want {
				t.Errorf("Dir = %q, want %q", j.Dir, want)
			}
			if strings.ContainsAny(j.Dir, `/\`) {
				t.Errorf("Dir %q contains a path separator", j.Dir)
			}
			if files := env.jobFiles(t, v.ID); len(files) != 2 {
				t.Errorf("stored %d files, want 2", len(files))
			}
		})
	}
}

// e2eStateRank orders the states a job passes through without pauses.
func e2eStateRank(s store.JobState) int {
	switch s {
	case store.StateQueued:
		return 0
	case store.StateDownloading:
		return 1
	case store.StateCompleted, store.StateFailed:
		return 2
	default:
		return -1
	}
}

// CLAUDE.md "Job states": every state change is saved to the store and
// published on SSE; commands.go / doc.go: saved before published.
// docs/api.md: the UI drops a job on job.removed, so no job.updated may
// follow it.
func TestE2EEventsStateSavedBeforePublish(t *testing.T) {
	env := e2eNewEnv(t)
	a := e2eNewFile("a.bin", 120_000, 8_000, 215)
	b := e2eNewFile("b.bin", 120_000, 8_000, 216)
	srv := e2eFakeServer(t, nntptest.Config{Delay: 5 * time.Millisecond}, a, b)
	env.addServer(t, srv, "Primary", 0, 2)

	r := env.start(t)
	removed := map[string]bool{}
	hook := func(ev engine.Event) {
		switch ev.Type {
		case engine.EventJobUpdated:
			v, ok := ev.Data.(engine.JobView)
			if !ok {
				t.Errorf("job.updated carries %T, want engine.JobView", ev.Data)
				return
			}
			if removed[v.ID] {
				t.Errorf("job.updated (state %q) for job %s after its job.removed", v.State, v.ID)
			}
			j, err := env.st.Job(context.Background(), v.ID)
			if err != nil {
				t.Errorf("store.Job(%s) while handling job.updated: %v", v.ID, err)
				return
			}
			if e2eStateRank(v.State) < 0 {
				t.Errorf("job.updated with unexpected state %q", v.State)
				return
			}
			if e2eStateRank(j.State) < e2eStateRank(v.State) || (e2eTerminal(v.State) && j.State != v.State) {
				t.Errorf("job.updated with state %q published while the store shows %q", v.State, j.State)
			}
		case engine.EventJobRemoved:
			v, ok := ev.Data.(engine.JobRemoved)
			if !ok {
				t.Errorf("job.removed carries %T, want engine.JobRemoved", ev.Data)
				return
			}
			removed[v.ID] = true
			if j, err := env.st.Job(context.Background(), v.ID); err != nil || j.Position != -1 {
				t.Errorf("job.removed for %s published while the store shows position %d (err %v)", v.ID, j.Position, err)
			}
		case engine.EventHistoryAdded:
			h, ok := ev.Data.(store.HistoryEntry)
			if !ok {
				t.Errorf("history.added carries %T, want store.HistoryEntry", ev.Data)
				return
			}
			if j, err := env.st.Job(context.Background(), h.JobID); err != nil || j.State != h.Status || j.Position != -1 {
				t.Errorf("history.added %q for %s published while the store shows state %q position %d (err %v)",
					h.Status, h.JobID, j.State, j.Position, err)
			}
		case engine.EventStatus:
			if _, ok := ev.Data.(engine.StatusView); !ok {
				t.Errorf("status carries %T, want engine.StatusView", ev.Data)
			}
		}
	}
	evs := e2eSubscribe(t, r.eng, hook)

	ja := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "A", a)})
	jb := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "B", b)})
	for _, id := range []string{ja.ID, jb.ID} {
		env.waitCompleted(t, r, id)
		evs.waitFor(t, r, "job.updated queued (new job)", e2eJobUpdated(id, store.StateQueued))
		evs.waitFor(t, r, "job.updated downloading", e2eJobUpdated(id, store.StateDownloading))
		evs.waitFor(t, r, "history.added", e2eHistoryAdded(id, store.StateCompleted))
		evs.waitFor(t, r, "job.removed", e2eJobRemoved(id))
	}
	// Give the once-a-second reporter time to publish a stale update.
	time.Sleep(1500 * time.Millisecond)
	if n := evs.count(func(ev engine.Event) bool { return ev.Type == engine.EventStatus }); n == 0 {
		t.Error("no status event published")
	}
}

// events.go Subscribe: a subscriber that falls more than 256 events behind
// is dropped and its channel closed; the engine never blocks on it.
func TestE2EEventsSlowSubscriber(t *testing.T) {
	env := e2eNewEnv(t)
	tiny := e2eNewFile("tiny.bin", 1_000, 10_000, 217)
	a := e2eNewFile("data.bin", 100_000, 10_000, 218)
	srv := e2eFakeServer(t, nntptest.Config{}, a)
	env.addServer(t, srv, "Primary", 0, 2)

	r := env.start(t)
	fast := e2eSubscribe(t, r.eng, nil)
	slow, unsubSlow := r.eng.Subscribe()
	if slow == nil {
		t.Fatal("Subscribe returned a nil channel")
	}

	const jobs = 300
	doc := e2eNZB(t, "", tiny)
	added := map[string]bool{}
	for i := range jobs {
		v := e2eAdd(t, r.eng, engine.AddRequest{Name: fmt.Sprintf("p%03d", i), Data: doc, Paused: true})
		added[v.ID] = true
	}

	// The slow subscriber is dropped: it gets at most what was buffered,
	// then the channel is closed.
	got := 0
	deadline := time.After(5 * time.Second)
	for open := true; open; {
		select {
		case _, ok := <-slow:
			if ok {
				got++
			}
			open = ok
		case <-deadline:
			t.Fatalf("slow subscriber's channel still open after %d events were read; want it dropped after %d job.updated events", got, jobs)
		}
	}
	if got >= jobs {
		t.Errorf("slow subscriber received %d events before it was dropped, want fewer than %d", got, jobs)
	}
	// Ending a dropped subscription must be safe (the SSE handler defers
	// it).
	unsubSlow()

	// The fast subscriber still got a job.updated for every new job.
	e2eWait(t, r, 10*time.Second, "job.updated for every added job on the fast subscriber", func() (bool, string) {
		seen := map[string]bool{}
		for _, ev := range fast.snapshot() {
			if v, ok := ev.Data.(engine.JobView); ok && ev.Type == engine.EventJobUpdated && added[v.ID] {
				seen[v.ID] = true
			}
		}
		return len(seen) == jobs, fmt.Sprintf("%d of %d jobs seen, closed %v", len(seen), jobs, fast.isClosed())
	})

	// The engine was not blocked: a download still completes.
	v := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "after", a)})
	env.waitCompleted(t, r, v.ID)
	env.assertFile(t, v.ID, a)
}

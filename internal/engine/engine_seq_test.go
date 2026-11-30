package engine_test

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"downstream/internal/engine"
	"downstream/internal/store"
)

// seqBulkJobEvents mirrors the unexported engine.bulkJobEvents (events.go): the
// most job.updated events one command publishes; above it the command
// publishes one queue.changed instead.
const seqBulkJobEvents = 32

// seqAdd queues n small paused jobs of the given category ("" is the
// default category) and returns their ids in queue order.
func seqAdd(t *testing.T, eng *engine.Engine, prefix, category string, n int) []string {
	t.Helper()
	file := e2eNewFile("seq.bin", 2_000, 2_000, 601)
	ids := make([]string, n)
	for i := range n {
		v := e2eAdd(t, eng, engine.AddRequest{
			Data:     e2eNZB(t, fmt.Sprintf("%s-%03d", prefix, i), file),
			Category: category,
			Paused:   true,
		})
		ids[i] = v.ID
	}
	return ids
}

// seqDrain returns what a subscriber holds right now, without blocking, and
// whether its channel is still open.
func seqDrain(ch <-chan engine.Event) (events []engine.Event, open bool) {
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				return events, false
			}
			events = append(events, ev)
		default:
			return events, true
		}
	}
}

// seqCount returns how many events have the given type.
func seqCount(events []engine.Event, typ engine.EventType) int {
	n := 0
	for _, ev := range events {
		if ev.Type == typ {
			n++
		}
	}
	return n
}

// seqWaitEvent reads ch until an event of type typ arrives.
func seqWaitEvent(t *testing.T, ch <-chan engine.Event, typ engine.EventType) engine.Event {
	t.Helper()
	timeout := time.After(10 * time.Second)
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				t.Fatalf("subscription closed while waiting for %s", typ)
			}
			if ev.Type == typ {
				return ev
			}
		case <-timeout:
			t.Fatalf("no %s event within 10s", typ)
		}
	}
}

// seqStable waits until no event was recorded for a window and returns the
// recorded events.
func seqStable(t *testing.T, r *e2eRun, evs *e2eEvents) []engine.Event {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		r.check(t)
		n := len(evs.snapshot())
		time.Sleep(150 * time.Millisecond)
		if got := evs.snapshot(); len(got) == n && n > 0 {
			return got
		}
		if time.Now().After(deadline) {
			t.Fatal("the event stream did not become quiet within 10s")
		}
	}
}

// checkConsecutive fails unless the Seq of events grows by exactly one from
// event to event and the first one is not 0.
func checkConsecutive(t *testing.T, what string, events []engine.Event) {
	t.Helper()
	if len(events) == 0 {
		t.Errorf("%s: no events", what)
		return
	}
	if events[0].Seq == 0 {
		t.Errorf("%s: first event %s has Seq 0, want Seq >= 1", what, events[0].Type)
	}
	for i := 1; i < len(events); i++ {
		if events[i].Seq != events[i-1].Seq+1 {
			t.Errorf("%s: event %d (%s) has Seq %d after Seq %d (%s), want +1",
				what, i, events[i].Type, events[i].Seq, events[i-1].Seq, events[i-1].Type)
			return
		}
	}
}

// events.go broker.publish: "every publish (any event type) increments the
// counter under the broker mutex and stamps Event.Seq (first event = 1)".
// Before Run, AddNZB publishes job.updated and then status, so a fresh
// engine numbers them 1 and 2; Queue (store path) reports the number of the
// last event, 2 and then 4.
func TestSeqStartsAtOneAndQueueFollowsWithoutRun(t *testing.T) {
	env := e2eNewEnv(t)
	eng := env.newEngine(nil)
	ch, unsub := eng.Subscribe()
	defer unsub()

	q, err := eng.Queue(t.Context())
	if err != nil {
		t.Fatalf("Queue: %v", err)
	}
	if q.Seq != 0 {
		t.Errorf("Queue().Seq before any event = %d, want 0", q.Seq)
	}

	file := e2eNewFile("one.bin", 1_000, 1_000, 602)
	e2eAdd(t, eng, engine.AddRequest{Data: e2eNZB(t, "first", file), Paused: true})
	events, open := seqDrain(ch)
	if !open || len(events) != 2 {
		t.Fatalf("after one AddNZB: %d events, channel open %v; want 2 (job.updated, status)", len(events), open)
	}
	for i, want := range []struct {
		typ engine.EventType
		seq uint64
	}{{engine.EventJobUpdated, 1}, {engine.EventStatus, 2}} {
		if events[i].Type != want.typ || events[i].Seq != want.seq {
			t.Errorf("event %d = %s Seq %d, want %s Seq %d", i, events[i].Type, events[i].Seq, want.typ, want.seq)
		}
	}
	// engine.go Queue: not running, the number is read before the store.
	if q, err = eng.Queue(t.Context()); err != nil || q.Seq != 2 {
		t.Errorf("Queue().Seq after one AddNZB = %d, %v; want 2", q.Seq, err)
	}

	e2eAdd(t, eng, engine.AddRequest{Data: e2eNZB(t, "second", file), Paused: true})
	if q, err = eng.Queue(t.Context()); err != nil || q.Seq != 4 {
		t.Errorf("Queue().Seq after two AddNZB = %d, %v; want 4", q.Seq, err)
	}
	events, _ = seqDrain(ch)
	checkConsecutive(t, "second AddNZB", events)
	if len(events) != 2 || events[0].Seq != 3 {
		t.Errorf("second AddNZB events = %+v, want 2 events starting at Seq 3", events)
	}
}

// events.go: "One subscriber that is not dropped sees Seq 1,2,3,...
// consecutively - strictly +1 between consecutive events it receives." The
// counter is the broker's, not the subscriber's: two subscribers see the
// same Seq for the same event.
func TestSeqConsecutiveAcrossMixedEvents(t *testing.T) {
	env := e2eNewEnv(t)
	r := env.start(t)
	r.waitRunning(t)
	one := e2eSubscribe(t, r.eng, nil)
	two := e2eSubscribe(t, r.eng, nil)

	ctx := t.Context()
	ids := seqAdd(t, r.eng, "mixed", "", 3)
	e2eMust(t, r, "ResumeJob", func() error { return r.eng.ResumeJob(ctx, ids[0]) })
	e2eMust(t, r, "PauseJob", func() error { return r.eng.PauseJob(ctx, ids[0]) })
	e2eMust(t, r, "SetPaused(true)", func() error { return r.eng.SetPaused(ctx, true) })
	e2eMust(t, r, "SetPaused(false)", func() error { return r.eng.SetPaused(ctx, false) })
	e2eMust(t, r, "MoveJob", func() error { return r.eng.MoveJob(ctx, ids[2], 0) })
	e2eMust(t, r, "SetSpeedLimit", func() error { return r.eng.SetSpeedLimit(ctx, 5_000_000) })
	e2eMust(t, r, "DeleteJob", func() error { return r.eng.DeleteJob(ctx, ids[1], false) })

	got := seqStable(t, r, one)
	checkConsecutive(t, "first subscriber", got)
	for _, typ := range []engine.EventType{engine.EventJobUpdated, engine.EventJobRemoved, engine.EventQueuePaused, engine.EventStatus} {
		if seqCount(got, typ) == 0 {
			t.Errorf("no %s event among %d events", typ, len(got))
		}
	}
	if len(got) < 10 {
		t.Errorf("%d events for the commands, want at least 10", len(got))
	}

	other := seqStable(t, r, two)
	checkConsecutive(t, "second subscriber", other)
	bySeq := map[uint64]engine.EventType{}
	for _, ev := range got {
		bySeq[ev.Seq] = ev.Type
	}
	shared := 0
	for _, ev := range other {
		if typ, ok := bySeq[ev.Seq]; ok {
			shared++
			if typ != ev.Type {
				t.Errorf("Seq %d is %s for one subscriber and %s for the other", ev.Seq, typ, ev.Type)
			}
		}
	}
	if shared == 0 {
		t.Error("the two subscribers share no Seq")
	}
}

// views.go QueueView.Seq: "the Event.Seq of the last event published before
// the snapshot was taken". After a quiet period it equals the Seq of the
// last event a subscriber received.
func TestSeqQueueMatchesLastEvent(t *testing.T) {
	env := e2eNewEnv(t)
	r := env.start(t)
	r.waitRunning(t)
	evs := e2eSubscribe(t, r.eng, nil)

	ctx := t.Context()
	ids := seqAdd(t, r.eng, "last", "", 3)
	e2eMust(t, r, "MoveJob", func() error { return r.eng.MoveJob(ctx, ids[2], 0) })
	e2eMust(t, r, "SetPaused", func() error { return r.eng.SetPaused(ctx, true) })
	e2eMust(t, r, "ResumeJob", func() error { return r.eng.ResumeJob(ctx, ids[1]) })

	var q engine.QueueView
	var got []engine.Event
	for attempt := 0; ; attempt++ {
		got = seqStable(t, r, evs)
		q = e2eQueue(t, r)
		if len(evs.snapshot()) == len(got) {
			break
		}
		if attempt == 5 {
			t.Fatal("events kept arriving while the queue was read")
		}
	}
	last := got[len(got)-1]
	if q.Seq == 0 || q.Seq != last.Seq {
		t.Errorf("Queue().Seq = %d, want the Seq of the last event (%d, %s)", q.Seq, last.Seq, last.Type)
	}
	if !q.Paused {
		t.Error("Queue().Paused = false after SetPaused(true)")
	}
}

// commands.go Queue: on a running engine the jobs and the number are read
// together under e.mu, and every job/queue event is published under e.mu.
// So for a snapshot with Seq S, replaying the job.updated, job.removed and
// queue.paused events with Seq <= S onto an earlier snapshot gives the
// state, position and pause flag of the snapshot.
func TestSeqSnapshotMatchesReplayedEvents(t *testing.T) {
	env := e2eNewEnv(t)
	r := env.start(t)
	r.waitRunning(t)
	ctx := t.Context()

	ids := make([]string, 0, 8)
	ids = append(ids, seqAdd(t, r.eng, "atomic", "", 5)...)
	for _, id := range ids {
		e2eMust(t, r, "ResumeJob", func() error { return r.eng.ResumeJob(ctx, id) })
	}
	evs := e2eSubscribe(t, r.eng, nil)
	initial := e2eQueue(t, r)

	const rounds = 60
	addData := e2eNZB(t, "atomic-add", e2eNewFile("atomic.bin", 1_000, 1_000, 603))
	var (
		wg    sync.WaitGroup
		done  = make(chan struct{})
		snaps []engine.QueueView
	)
	wg.Add(1)
	go func() {
		defer close(done)
		defer wg.Done()
		for i := range rounds {
			n := len(ids)
			steps := []struct {
				name string
				call func() error
			}{
				{"PauseJob", func() error { return r.eng.PauseJob(ctx, ids[i%n]) }},
				{"MoveJob", func() error { return r.eng.MoveJob(ctx, ids[(i*3)%n], i%n) }},
				{"ResumeJob", func() error { return r.eng.ResumeJob(ctx, ids[i%n]) }},
			}
			if i%7 == 3 {
				steps = append(steps, struct {
					name string
					call func() error
				}{"SetPaused", func() error { return r.eng.SetPaused(ctx, i%2 == 1) }})
			}
			if i%20 == 10 {
				steps = append(steps, struct {
					name string
					call func() error
				}{"AddNZB", func() error {
					v, err := r.eng.AddNZB(ctx, engine.AddRequest{Data: addData, Source: store.SourceUpload})
					if err == nil {
						ids = append(ids, v.ID)
					}
					return err
				}})
			}
			for _, s := range steps {
				if err := s.call(); err != nil {
					t.Errorf("round %d %s: %v", i, s.name, err)
					return
				}
			}
		}
	}()
	for running := true; running; {
		select {
		case <-done:
			running = false
		default:
		}
		q, err := r.eng.Queue(ctx)
		if err != nil {
			t.Fatalf("Queue: %v", err)
		}
		if len(snaps) < 3000 {
			snaps = append(snaps, q)
		}
		time.Sleep(50 * time.Microsecond)
	}
	wg.Wait()
	snaps = append(snaps, e2eQueue(t, r))

	last := snaps[len(snaps)-1].Seq
	if last <= initial.Seq {
		t.Fatalf("Queue().Seq = %d after the commands, want more than %d (the Seq before them)", last, initial.Seq)
	}
	e2eWait(t, r, 10*time.Second, "the event with the Seq of the last snapshot", func() (bool, string) {
		got := evs.snapshot()
		return len(got) > 0 && got[len(got)-1].Seq >= last, fmt.Sprintf("%d events, closed %v", len(got), evs.isClosed())
	})
	if evs.isClosed() {
		t.Fatal("the subscription was dropped; the events are incomplete")
	}
	events := evs.snapshot()
	checkConsecutive(t, "recorded events", events)

	type jobState struct {
		State    store.JobState
		Position int
	}
	state := map[string]jobState{}
	for _, j := range initial.Jobs {
		state[j.ID] = jobState{j.State, j.Position}
	}
	paused := initial.Paused
	applied := initial.Seq
	next := 0
	bad := 0
	for _, snap := range snaps {
		if snap.Seq < applied {
			t.Fatalf("Queue().Seq went back from %d to %d", applied, snap.Seq)
		}
		for ; next < len(events) && events[next].Seq <= snap.Seq; next++ {
			ev := events[next]
			if ev.Seq <= initial.Seq {
				continue
			}
			switch d := ev.Data.(type) {
			case engine.JobView:
				if ev.Type == engine.EventJobUpdated {
					state[d.ID] = jobState{d.State, d.Position}
				}
			case engine.JobRemoved:
				delete(state, d.ID)
			case engine.QueuePaused:
				paused = d.Paused
			}
		}
		applied = snap.Seq
		var problem string
		switch {
		case snap.Paused != paused:
			problem = fmt.Sprintf("Paused = %v, replayed %v", snap.Paused, paused)
		case len(snap.Jobs) != len(state):
			problem = fmt.Sprintf("%d jobs, replayed %d", len(snap.Jobs), len(state))
		default:
			for _, j := range snap.Jobs {
				if got, ok := state[j.ID]; !ok || got.State != j.State || got.Position != j.Position {
					problem = fmt.Sprintf("job %s is %s at %d, replayed %+v (known %v)", j.ID, j.State, j.Position, got, ok)
					break
				}
			}
		}
		if problem != "" {
			t.Errorf("snapshot with Seq %d does not match the events up to it: %s", snap.Seq, problem)
			if bad++; bad >= 5 {
				return
			}
		}
	}
	if len(snaps) < 20 {
		t.Errorf("only %d snapshots were taken during the commands", len(snaps))
	}
}

// events.go bulkJobEvents: MoveJob publishes one job.updated per job whose
// position changed while that count is <= bulkJobEvents, and one
// queue.changed instead above it (no job.updated for those jobs). It still
// publishes the status afterwards. The count is the number of changed jobs,
// not the queue length.
func TestSeqMoveJobBulkBoundary(t *testing.T) {
	tests := []struct {
		name        string
		jobs        int
		wantUpdated int // job.updated events
		wantChanged int // queue.changed events
	}{
		{"two jobs swap", 2, 2, 0},
		{"changed jobs = bulkJobEvents", seqBulkJobEvents, seqBulkJobEvents, 0},
		{"changed jobs = bulkJobEvents+1", seqBulkJobEvents + 1, 0, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			r := env.start(t)
			r.waitRunning(t)
			ids := seqAdd(t, r.eng, "move", "", tt.jobs)
			ch, unsub := r.eng.Subscribe()
			defer unsub()

			// Moving the last job to the front shifts every job.
			e2eMust(t, r, "MoveJob", func() error { return r.eng.MoveJob(t.Context(), ids[len(ids)-1], 0) })
			events, open := seqDrain(ch)
			if !open {
				t.Fatal("the subscription was dropped")
			}
			checkConsecutive(t, "move events", events)
			if got := seqCount(events, engine.EventJobUpdated); got != tt.wantUpdated {
				t.Errorf("%d job.updated events, want %d", got, tt.wantUpdated)
			}
			if got := seqCount(events, engine.EventQueueChanged); got != tt.wantChanged {
				t.Errorf("%d queue.changed events, want %d", got, tt.wantChanged)
			}
			if tt.wantChanged == 0 {
				seen := map[string]bool{}
				for _, ev := range events {
					if v, ok := ev.Data.(engine.JobView); ok && ev.Type == engine.EventJobUpdated {
						seen[v.ID] = true
					}
				}
				if len(seen) != tt.wantUpdated {
					t.Errorf("job.updated events cover %d distinct jobs, want %d", len(seen), tt.wantUpdated)
				}
			}
			for _, ev := range events {
				if ev.Type == engine.EventQueueChanged {
					if _, ok := ev.Data.(engine.QueueChanged); !ok {
						t.Errorf("queue.changed data is %T, want engine.QueueChanged", ev.Data)
					}
				}
			}
			// commands.go MoveJob: the status follows the job events.
			if n := len(events); n == 0 || events[n-1].Type != engine.EventStatus {
				t.Errorf("the last event of MoveJob is %+v, want the status", events)
			}
		})
	}
}

// A bulk command counts the jobs that changed, not the jobs in the queue: in
// a queue of 40 jobs (more than bulkJobEvents), moving the second job to the front changes two
// positions and publishes two job.updated.
func TestSeqMoveJobFewChangesInLargeQueue(t *testing.T) {
	env := e2eNewEnv(t)
	r := env.start(t)
	r.waitRunning(t)
	ids := seqAdd(t, r.eng, "large", "", seqBulkJobEvents+8)
	ch, unsub := r.eng.Subscribe()
	defer unsub()

	e2eMust(t, r, "MoveJob", func() error { return r.eng.MoveJob(t.Context(), ids[1], 0) })
	events, open := seqDrain(ch)
	if !open {
		t.Fatal("the subscription was dropped")
	}
	if got := seqCount(events, engine.EventJobUpdated); got != 2 {
		t.Errorf("%d job.updated events for a move that changed two positions, want 2", got)
	}
	if got := seqCount(events, engine.EventQueueChanged); got != 0 {
		t.Errorf("%d queue.changed events, want 0", got)
	}
}

// events.go subscriberBuffer / bulkJobEvents: a subscriber that does not
// read while a command changes 300 jobs must not be dropped. It holds one
// queue.changed and no job.updated for the changed jobs, and later events
// still arrive.
func TestSeqMoveJobFloodKeepsSubscriber(t *testing.T) {
	env := e2eNewEnv(t)
	r := env.start(t)
	r.waitRunning(t)
	ids := seqAdd(t, r.eng, "flood", "", 300)
	ch, unsub := r.eng.Subscribe()
	defer unsub()

	e2eMust(t, r, "MoveJob", func() error { return r.eng.MoveJob(t.Context(), ids[len(ids)-1], 0) })

	events, open := seqDrain(ch)
	if !open {
		t.Fatalf("the subscriber was dropped (it held %d events when its channel closed)", len(events))
	}
	checkConsecutive(t, "flood events", events)
	if got := seqCount(events, engine.EventQueueChanged); got != 1 {
		t.Errorf("%d queue.changed events, want exactly 1", got)
	}
	if got := seqCount(events, engine.EventJobUpdated); got != 0 {
		t.Errorf("%d job.updated events for the moved jobs, want none", got)
	}
	q := e2eQueue(t, r)
	if q.Jobs[0].ID != ids[len(ids)-1] {
		t.Errorf("first job after the move is %s, want %s", q.Jobs[0].ID, ids[len(ids)-1])
	}

	// A later event still arrives, with a higher Seq than queue.changed.
	var changedSeq uint64
	for _, ev := range events {
		if ev.Type == engine.EventQueueChanged {
			changedSeq = ev.Seq
		}
	}
	e2eMust(t, r, "SetPaused", func() error { return r.eng.SetPaused(t.Context(), true) })
	ev := seqWaitEvent(t, ch, engine.EventQueuePaused)
	if ev.Seq <= changedSeq {
		t.Errorf("queue.paused has Seq %d, want more than the Seq of queue.changed (%d)", ev.Seq, changedSeq)
	}
	if q := e2eQueue(t, r); q.Seq < ev.Seq {
		t.Errorf("Queue().Seq = %d, want at least %d", q.Seq, ev.Seq)
	}
}

// post.go CategoriesChanged: job.updated per job whose category changed
// while their count is <= bulkJobEvents; above it one queue.changed and no
// job.updated for those jobs. A subscriber that does not read is never
// dropped by it.
func TestSeqCategoriesChangedBulk(t *testing.T) {
	tests := []struct {
		name        string
		renamed     int // jobs in the renamed category
		other       int // jobs in the default category
		wantUpdated int
		wantChanged int
	}{
		{"few changed jobs in a large queue", 3, 40, 3, 0},
		{"changed jobs = bulkJobEvents", seqBulkJobEvents, 0, seqBulkJobEvents, 0},
		{"changed jobs = bulkJobEvents+1", seqBulkJobEvents + 1, 0, 0, 1},
		{"300 changed jobs", 300, 0, 0, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			r := env.start(t)
			r.waitRunning(t) // CategoriesChanged does nothing before Run started
			ctx := t.Context()
			cat, err := env.st.CreateCategory(ctx, store.CategoryInput{Name: "Movies"})
			if err != nil {
				t.Fatalf("CreateCategory: %v", err)
			}
			seqAdd(t, r.eng, "cat", "Movies", tt.renamed)
			seqAdd(t, r.eng, "plain", "", tt.other)
			ch, unsub := r.eng.Subscribe()
			defer unsub()

			if _, err := env.st.UpdateCategory(ctx, cat.ID, store.CategoryInput{Name: "Films"}); err != nil {
				t.Fatalf("UpdateCategory: %v", err)
			}
			e2eMust(t, r, "CategoriesChanged", func() error { return r.eng.CategoriesChanged(ctx) })

			events, open := seqDrain(ch)
			if !open {
				t.Fatalf("the subscriber was dropped (it held %d events when its channel closed)", len(events))
			}
			checkConsecutive(t, "category events", events)
			if got := seqCount(events, engine.EventJobUpdated); got != tt.wantUpdated {
				t.Errorf("%d job.updated events, want %d", got, tt.wantUpdated)
			}
			if got := seqCount(events, engine.EventQueueChanged); got != tt.wantChanged {
				t.Errorf("%d queue.changed events, want %d", got, tt.wantChanged)
			}
			q := e2eQueue(t, r)
			films := 0
			for _, j := range q.Jobs {
				if j.Category == "Films" {
					films++
				}
			}
			if films != tt.renamed {
				t.Errorf("%d jobs in category Films after the rename, want %d", films, tt.renamed)
			}
			if n := len(events); n > 0 && q.Seq < events[n-1].Seq {
				t.Errorf("Queue().Seq = %d, want at least %d", q.Seq, events[n-1].Seq)
			}

			e2eMust(t, r, "SetPaused", func() error { return r.eng.SetPaused(ctx, true) })
			seqWaitEvent(t, ch, engine.EventQueuePaused)
		})
	}
}

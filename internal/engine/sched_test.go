package engine

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"testing"
	"time"
)

// sched.go (sched doc): fresh segments go out in queue order: jobs by
// position skipping paused jobs, files in NZB order skipping held-back
// files, segments by index skipping done, missing and in-flight ones.
func TestSchedNextQueueOrder(t *testing.T) {
	s := newTestSched(t, srv("a", 0))

	a := schedJob{ID: "A", Files: []schedFile{newFile(3), newFile(2), newFile(2), newFile(1)}}
	a.Files[0].Done.Set(1)     // done segment
	a.Files[1].HeldBack = true // held-back file
	a.Files[2].Missing.Set(0)  // missing segment
	a.Files[3].Done.Set(0)     // completely done file
	b := newJob("B", 2)        // paused job
	b.Paused = true
	c := newJob("C", 1)
	s.addJob(a)
	s.addJob(b)
	s.addJob(c)

	want := []segRef{
		{"A", 0, 0},
		{"A", 0, 2},
		{"A", 2, 1},
		{"C", 0, 0},
	}
	for _, w := range want {
		// Every task stays in flight, so in-flight segments are skipped
		// as well.
		wantNext(t, s, "a", w)
	}
	assertBlocked(t, s, "a")
}

// sched.go (sched doc): "When the first job has nothing left to hand out,
// the next job's segments follow, so there is no gap between two jobs."
func TestSchedNextOverlapsJobs(t *testing.T) {
	s := newTestSched(t, srv("a", 0))
	s.addJob(newJob("A", 1))
	s.addJob(newJob("B", 2))

	wantNext(t, s, "a", segRef{"A", 0, 0})
	// A's only segment is in flight; the next worker gets B's first.
	wantNext(t, s, "a", segRef{"B", 0, 0})
	wantNext(t, s, "a", segRef{"B", 0, 1})
	assertBlocked(t, s, "a")
}

// sched.go (task.FirstOfJob): set on the first task handed out for a job
// since it was added or resumed.
func TestSchedFirstOfJob(t *testing.T) {
	s := newTestSched(t, srv("a", 0))
	s.addJob(newJob("A", 3))
	s.addJob(newJob("B", 1))

	steps := []struct {
		before func()
		want   segRef
		first  bool
	}{
		{want: segRef{"A", 0, 0}, first: true},
		{want: segRef{"A", 0, 1}, first: false},
		{before: func() { s.setJobPaused("A", true) }, want: segRef{"B", 0, 0}, first: true},
		{before: func() { s.setJobPaused("A", false) }, want: segRef{"A", 0, 2}, first: true},
	}
	for i, st := range steps {
		if st.before != nil {
			st.before()
		}
		tk := wantNext(t, s, "a", st.want)
		if tk.FirstOfJob != st.first {
			t.Fatalf("step %d: %+v FirstOfJob = %v, want %v", i, st.want, tk.FirstOfJob, st.first)
		}
	}
}

// downStates are the two server states that take a server out of the
// hand-out. They differ in whether the server stays a candidate.
var downStates = []struct {
	name  string
	state serverState
}{
	{"unreachable", serverUnreachable},
	{"failed", serverFailed},
}

// doc.go "Failover": servers with the same priority share a tier; a
// segment starts in the best tier that has a usable server. sched.go:
// workers of lower tiers only get failover segments; next: "only usable
// servers get tasks".
func TestSchedTiers(t *testing.T) {
	t.Run("servers of one tier share fresh segments", func(t *testing.T) {
		s := newTestSched(t, srv("a", 0), srv("b", 0), srv("c", 1))
		s.addJob(newJob("J", 3))
		wantNext(t, s, "a", segRef{"J", 0, 0})
		wantNext(t, s, "b", segRef{"J", 0, 1})
		wantNext(t, s, "a", segRef{"J", 0, 2})
	})

	t.Run("lower tier gets no fresh segments", func(t *testing.T) {
		s := newTestSched(t, srv("a", 0), srv("c", 1))
		s.addJob(newJob("J", 3))
		assertBlocked(t, s, "c")
		wantNext(t, s, "a", segRef{"J", 0, 0})
		assertBlocked(t, s, "c")
	})

	t.Run("lower tier gets failover segments only", func(t *testing.T) {
		s := newTestSched(t, srv("a", 0), srv("c", 1))
		s.addJob(newJob("J", 3))
		tk := wantNext(t, s, "a", segRef{"J", 0, 0})
		s.miss(tk, "a")
		wantNext(t, s, "c", segRef{"J", 0, 0})
		assertBlocked(t, s, "c")
	})

	for _, ds := range downStates {
		t.Run("best tier "+ds.name+" gives fresh segments to the next tier", func(t *testing.T) {
			s := newTestSched(t, srv("a", 0), srv("c", 1))
			s.addJob(newJob("J", 3))
			s.setServerState("a", ds.state)
			wantNext(t, s, "c", segRef{"J", 0, 0})
			// Usable again: fresh segments go to the best tier again.
			s.setServerState("a", serverUsable)
			wantNext(t, s, "a", segRef{"J", 0, 1})
			assertBlocked(t, s, "c")
		})

		t.Run("fresh segments skip a "+ds.name+" best tier", func(t *testing.T) {
			s := newTestSched(t, srv("a", 0), srv("b", 1), srv("c", 2))
			s.addJob(newJob("J", 3))
			s.setServerState("a", ds.state)
			assertBlocked(t, s, "c")
			wantNext(t, s, "b", segRef{"J", 0, 0})
		})

		t.Run("tier with one usable server keeps fresh segments, other "+ds.name, func(t *testing.T) {
			s := newTestSched(t, srv("a", 0), srv("b", 0), srv("c", 1))
			s.addJob(newJob("J", 3))
			s.setServerState("a", ds.state)
			assertBlocked(t, s, "c")
			wantNext(t, s, "b", segRef{"J", 0, 0})
		})

		t.Run(ds.name+" server gets nothing", func(t *testing.T) {
			s := newTestSched(t, srv("a", 0), srv("b", 0))
			s.addJob(newJob("J", 3))
			s.setServerState("a", ds.state)
			assertBlocked(t, s, "a")
			wantNext(t, s, "b", segRef{"J", 0, 0})
		})

		// sched.go setServerState: "While no server is usable or
		// unreachable nothing is marked missing and next blocks for every
		// server."
		t.Run("all servers "+ds.name+" blocks everyone", func(t *testing.T) {
			s := newTestSched(t, srv("a", 0), srv("c", 1))
			s.addJob(newJob("J", 3))
			s.setServerState("a", ds.state)
			s.setServerState("c", ds.state)
			assertBlocked(t, s, "a")
			assertBlocked(t, s, "c")
		})
	}

	// sched.go setServerState: "Unknown ids are ignored."
	t.Run("unknown server id is ignored", func(t *testing.T) {
		s := newTestSched(t, srv("a", 0))
		s.addJob(newJob("J", 1))
		if m := s.setServerState("nope", serverFailed); len(m) != 0 {
			t.Fatalf("setServerState(unknown) = %+v, want nothing", m)
		}
		wantNext(t, s, "a", segRef{"J", 0, 0})
	})
}

// doc.go "Failover": on 430 the segment moves to another candidate of the
// same tier, then to the next tier with a candidate; it is missing only
// when no candidate is left.
func TestSchedMissFailover(t *testing.T) {
	s := newTestSched(t, srv("a", 0), srv("b", 0), srv("c", 1))
	s.addJob(newJob("J", 1))
	ref := segRef{"J", 0, 0}

	tk := wantNext(t, s, "a", ref)
	if r := s.miss(tk, "a"); r != (result{}) {
		t.Fatalf("miss by a = %+v, want zero result (b is untried)", r)
	}
	assertBlocked(t, s, "a") // a already missed it
	assertBlocked(t, s, "c") // b of the same tier comes first

	tk = wantNext(t, s, "b", ref)
	if r := s.miss(tk, "b"); r != (result{}) {
		t.Fatalf("miss by b = %+v, want zero result (c is untried)", r)
	}
	assertBlocked(t, s, "a")
	assertBlocked(t, s, "b")

	tk = wantNext(t, s, "c", ref)
	want := result{Missing: true, FileDone: true, JobDone: true}
	if r := s.miss(tk, "c"); r != want {
		t.Fatalf("miss by c = %+v, want %+v", r, want)
	}
	assertBlocked(t, s, "c")

	fp, ok := findProgress(s.snapshot(), "J", 0)
	if !ok || !fp.Missing.Has(0) || fp.Done.Has(0) {
		t.Fatalf("snapshot = %+v (found %v), want J/0 with missing bit 0 and no done bit", fp, ok)
	}
}

// sched.go miss: the tried set belongs to the segment; a miss on one
// segment does not keep a server away from another.
func TestSchedTriedSetIsPerSegment(t *testing.T) {
	s := newTestSched(t, srv("a", 0), srv("b", 0))
	s.addJob(newJob("J", 2))

	t0 := wantNext(t, s, "a", segRef{"J", 0, 0})
	t1 := wantNext(t, s, "b", segRef{"J", 0, 1})
	if r := s.miss(t0, "a"); r != (result{}) {
		t.Fatalf("miss seg 0 by a = %+v, want zero result", r)
	}
	if r := s.miss(t1, "b"); r != (result{}) {
		t.Fatalf("miss seg 1 by b = %+v, want zero result", r)
	}

	// The failover queue holds [seg0 tried{a}, seg1 tried{b}]: a takes
	// the first entry it has not tried, which is seg 1.
	t1 = wantNext(t, s, "a", segRef{"J", 0, 1})
	t0 = wantNext(t, s, "b", segRef{"J", 0, 0})

	if r := s.miss(t1, "a"); r != (result{Missing: true}) {
		t.Fatalf("miss seg 1 by a = %+v, want Missing only", r)
	}
	want := result{Missing: true, FileDone: true, JobDone: true}
	if r := s.miss(t0, "b"); r != want {
		t.Fatalf("miss seg 0 by b = %+v, want %+v", r, want)
	}
}

// sched.go (sched doc): "A failover queue is FIFO, and a worker takes the
// first segment whose tried set does not contain its server."
func TestSchedFailoverQueueFIFO(t *testing.T) {
	s := newTestSched(t, srv("a", 0), srv("b", 1))
	s.addJob(newJob("J", 3))
	t0 := wantNext(t, s, "a", segRef{"J", 0, 0})
	t1 := wantNext(t, s, "a", segRef{"J", 0, 1})
	t2 := wantNext(t, s, "a", segRef{"J", 0, 2})
	s.miss(t1, "a")
	s.miss(t0, "a")
	s.miss(t2, "a")
	for _, seg := range []int{1, 0, 2} {
		wantNext(t, s, "b", segRef{"J", 0, seg})
	}
	assertBlocked(t, s, "b")
}

// doc.go "Failover": an unreachable server "is still a candidate for every
// segment it has not tried, so segments wait for it"; a failed server "is
// no longer a candidate".
func TestSchedMissWithDownBackup(t *testing.T) {
	t.Run("unreachable backup: the segment waits for it", func(t *testing.T) {
		s := newTestSched(t, srv("a", 0), srv("b", 1))
		s.addJob(newJob("J", 1))
		s.setServerState("b", serverUnreachable)
		tk := wantNext(t, s, "a", segRef{"J", 0, 0})
		if r := s.miss(tk, "a"); r != (result{}) {
			t.Fatalf("miss by a with b unreachable = %+v, want zero result", r)
		}
		if fp, ok := findProgress(s.snapshot(), "J", 0); ok && fp.Missing.Has(0) {
			t.Fatal("segment marked missing although unreachable b has not tried it")
		}
		assertBlocked(t, s, "a")

		ch := goNext(t, s, "b")
		assertWaiting(t, ch) // unreachable servers get nothing
		if m := s.setServerState("b", serverUsable); len(m) != 0 {
			t.Fatalf("setServerState(b, usable) = %+v, want nothing", m)
		}
		tk = awaitTask(t, ch, segRef{"J", 0, 0})
		want := result{Missing: true, FileDone: true, JobDone: true}
		if r := s.miss(tk, "b"); r != want {
			t.Fatalf("miss by b = %+v, want %+v", r, want)
		}
	})

	t.Run("failed backup: missing at once", func(t *testing.T) {
		s := newTestSched(t, srv("a", 0), srv("b", 1))
		s.addJob(newJob("J", 1))
		s.setServerState("b", serverFailed)
		tk := wantNext(t, s, "a", segRef{"J", 0, 0})
		want := result{Missing: true, FileDone: true, JobDone: true}
		if r := s.miss(tk, "a"); r != want {
			t.Fatalf("miss by a with b failed = %+v, want %+v", r, want)
		}
	})

	// Interpretation: miss queues for the first tier, from the server's
	// own, with a usable candidate, as setServerState does; an unreachable
	// candidate in the same tier does not hold the segment back while a
	// later tier has a usable one.
	t.Run("unreachable candidate in the tier, usable one in the next", func(t *testing.T) {
		s := newTestSched(t, srv("a", 0), srv("b", 0), srv("c", 1))
		s.addJob(newJob("J", 1))
		s.setServerState("b", serverUnreachable)
		tk := wantNext(t, s, "a", segRef{"J", 0, 0})
		if r := s.miss(tk, "a"); r != (result{}) {
			t.Fatalf("miss by a = %+v, want zero result", r)
		}
		tk = wantNext(t, s, "c", segRef{"J", 0, 0})
		// b is unreachable and untried: still a candidate, so c's miss
		// leaves the segment waiting for b.
		if r := s.miss(tk, "c"); r != (result{}) {
			t.Fatalf("miss by c with b unreachable = %+v, want zero result", r)
		}
		s.setServerState("b", serverUsable)
		tk = wantNext(t, s, "b", segRef{"J", 0, 0})
		want := result{Missing: true, FileDone: true, JobDone: true}
		if r := s.miss(tk, "b"); r != want {
			t.Fatalf("miss by b = %+v, want %+v", r, want)
		}
	})

	// sched.go miss: missing "unless no server is usable or unreachable at
	// all"; here a itself is unreachable, so that exception does not hold.
	t.Run("reporting server unreachable, backup failed", func(t *testing.T) {
		s := newTestSched(t, srv("a", 0), srv("b", 1))
		s.addJob(newJob("J", 1))
		s.setServerState("b", serverFailed)
		tk := wantNext(t, s, "a", segRef{"J", 0, 0})
		s.setServerState("a", serverUnreachable)
		want := result{Missing: true, FileDone: true, JobDone: true}
		if r := s.miss(tk, "a"); r != want {
			t.Fatalf("miss by unreachable a with b failed = %+v, want %+v", r, want)
		}
	})
}

// sched.go miss: "unless no server is usable or unreachable at all: then
// the segment waits and the result is zero"; doc.go "Failover": the
// engine waits instead of marking the queue missing.
func TestSchedMissWithAllServersFailedWaits(t *testing.T) {
	s := newTestSched(t, srv("a", 0), srv("b", 1))
	s.addJob(newJob("J", 1))
	if m := s.setServerState("b", serverFailed); len(m) != 0 {
		t.Fatalf("setServerState(b, failed) = %+v, want nothing (no segment waits)", m)
	}
	tk := wantNext(t, s, "a", segRef{"J", 0, 0})
	// a fails while the fetch is in flight; the in-flight segment is not
	// a waiting segment, so nothing is returned.
	if m := s.setServerState("a", serverFailed); len(m) != 0 {
		t.Fatalf("setServerState(a, failed) = %+v, want nothing", m)
	}
	if r := s.miss(tk, "a"); r != (result{}) {
		t.Fatalf("miss with every server failed = %+v, want zero result", r)
	}
	if fp, ok := findProgress(s.snapshot(), "J", 0); ok && fp.Missing.Has(0) {
		t.Fatal("segment marked missing although no server was usable or unreachable")
	}

	ch := goNext(t, s, "b")
	assertWaiting(t, ch)
	if m := s.setServerState("b", serverUsable); len(m) != 0 {
		t.Fatalf("setServerState(b, usable) = %+v, want nothing", m)
	}
	tk = awaitTask(t, ch, segRef{"J", 0, 0})
	want := result{Missing: true, FileDone: true, JobDone: true}
	if r := s.miss(tk, "b"); r != want {
		t.Fatalf("miss by b = %+v, want %+v", r, want)
	}
}

// sched.go setServerState: "While no server is usable or unreachable
// nothing is marked missing"; "Any change returns the waiting segments
// that are left without a candidate while at least one server is usable
// or unreachable, already marked missing: ... also when a server comes
// back after all servers had failed and the only returning servers
// already tried those segments."
func TestSchedSetServerStateAfterAllFailed(t *testing.T) {
	// allFailed returns a scheduler where J/0/0 was missed by a and waits
	// although a and b have both failed.
	allFailed := func(t *testing.T) *sched {
		t.Helper()
		s := newTestSched(t, srv("a", 0), srv("b", 1))
		s.addJob(newJob("J", 1))
		tk := wantNext(t, s, "a", segRef{"J", 0, 0})
		s.miss(tk, "a") // waits for b
		if m := s.setServerState("a", serverFailed); len(m) != 0 {
			t.Fatalf("setServerState(a, failed) = %+v, want nothing (b is still a candidate)", m)
		}
		if m := s.setServerState("b", serverFailed); len(m) != 0 {
			t.Fatalf("setServerState(b, failed) with every server failed = %+v, want nothing", m)
		}
		if fp, ok := findProgress(s.snapshot(), "J", 0); ok && fp.Missing.Has(0) {
			t.Fatal("segment marked missing although every server failed")
		}
		return s
	}

	for _, st := range []struct {
		name  string
		state serverState
	}{{"unreachable", serverUnreachable}, {"usable", serverUsable}} {
		t.Run("server that tried it returns "+st.name, func(t *testing.T) {
			s := allFailed(t)
			m := s.setServerState("a", st.state)
			want := result{Missing: true, FileDone: true, JobDone: true}
			if len(m) != 1 || refOf(m[0].Task) != (segRef{"J", 0, 0}) || m[0].Result != want {
				t.Fatalf("setServerState(a, %s) = %+v, want J/0/0 with %+v", st.name, m, want)
			}
			fp, ok := findProgress(s.snapshot(), "J", 0)
			if !ok || !fp.Missing.Has(0) {
				t.Fatalf("snapshot = %+v (found %v), want the missing bit set", fp, ok)
			}
			// Nothing is left waiting.
			for _, id := range []string{"a", "b"} {
				if m := s.setServerState(id, serverUsable); len(m) != 0 {
					t.Fatalf("setServerState(%s, usable) = %+v, want nothing", id, m)
				}
			}
			assertBlocked(t, s, "a")
			assertBlocked(t, s, "b")
		})
	}

	t.Run("untried server returns unreachable", func(t *testing.T) {
		s := allFailed(t)
		if m := s.setServerState("b", serverUnreachable); len(m) != 0 {
			t.Fatalf("setServerState(b, unreachable) = %+v, want nothing (b is a candidate)", m)
		}
		if fp, ok := findProgress(s.snapshot(), "J", 0); ok && fp.Missing.Has(0) {
			t.Fatal("segment marked missing although unreachable b has not tried it")
		}
		s.setServerState("b", serverUsable)
		wantNext(t, s, "b", segRef{"J", 0, 0})
	})

	t.Run("untried server returns usable", func(t *testing.T) {
		s := allFailed(t)
		if m := s.setServerState("b", serverUsable); len(m) != 0 {
			t.Fatalf("setServerState(b, usable) = %+v, want nothing (b is a candidate)", m)
		}
		wantNext(t, s, "b", segRef{"J", 0, 0})
	})
}

// sched.go setServerState: "Queued failover segments whose tier has no
// usable candidate left move on to the next tier that has one".
func TestSchedSetServerStateMovesFailoverToNextTier(t *testing.T) {
	for _, ds := range downStates {
		t.Run(ds.name, func(t *testing.T) {
			s := newTestSched(t, srv("a", 0), srv("b", 0), srv("c", 1))
			s.addJob(newJob("J", 1))
			tk := wantNext(t, s, "a", segRef{"J", 0, 0})
			s.miss(tk, "a") // queued in tier 0 for b
			assertBlocked(t, s, "c")

			if m := s.setServerState("b", ds.state); len(m) != 0 {
				t.Fatalf("setServerState(b, %s) = %+v, want nothing (c is a candidate)", ds.name, m)
			}
			tk = wantNext(t, s, "c", segRef{"J", 0, 0})
			r := s.miss(tk, "c")
			if ds.state == serverUnreachable {
				// b is untried and unreachable: still a candidate.
				if r != (result{}) {
					t.Fatalf("miss by c with b unreachable = %+v, want zero result", r)
				}
				return
			}
			want := result{Missing: true, FileDone: true, JobDone: true}
			if r != want {
				t.Fatalf("miss by c with b failed = %+v, want %+v", r, want)
			}
		})
	}
}

// sched.go setServerState: segments whose remaining candidates are all
// unreachable wait in place; "A change to serverFailed returns the waiting
// segments it left without a candidate, already marked missing."
func TestSchedSetServerStateWaitingSegment(t *testing.T) {
	t.Run("unreachable: waits and goes out when usable", func(t *testing.T) {
		s := newTestSched(t, srv("a", 0), srv("b", 1))
		s.addJob(newJob("J", 1))
		tk := wantNext(t, s, "a", segRef{"J", 0, 0})
		if r := s.miss(tk, "a"); r != (result{}) {
			t.Fatalf("miss by a = %+v, want zero result (b is untried)", r)
		}
		if m := s.setServerState("b", serverUnreachable); len(m) != 0 {
			t.Fatalf("setServerState(b, unreachable) = %+v, want nothing", m)
		}
		if fp, ok := findProgress(s.snapshot(), "J", 0); ok && fp.Missing.Has(0) {
			t.Fatal("segment marked missing because its only candidate became unreachable")
		}
		assertBlocked(t, s, "a")

		ch := goNext(t, s, "b")
		assertWaiting(t, ch)
		if m := s.setServerState("b", serverUsable); len(m) != 0 {
			t.Fatalf("setServerState(b, usable) = %+v, want nothing", m)
		}
		tk = awaitTask(t, ch, segRef{"J", 0, 0})
		want := result{FileDone: true, JobDone: true}
		if r := s.complete(tk); r != want {
			t.Fatalf("complete = %+v, want %+v", r, want)
		}
	})

	t.Run("failed: returned as missed", func(t *testing.T) {
		s := newTestSched(t, srv("a", 0), srv("b", 1))
		s.addJob(newJob("J", 1))
		tk := wantNext(t, s, "a", segRef{"J", 0, 0})
		s.miss(tk, "a") // waits for b
		m := s.setServerState("b", serverFailed)
		if len(m) != 1 {
			t.Fatalf("setServerState(b, failed) returned %d missed segments, want 1: %+v", len(m), m)
		}
		want := result{Missing: true, FileDone: true, JobDone: true}
		if got := refOf(m[0].Task); got != (segRef{"J", 0, 0}) || m[0].Result != want {
			t.Fatalf("missed = %+v / %+v, want J/0/0 with %+v", got, m[0].Result, want)
		}
		fp, ok := findProgress(s.snapshot(), "J", 0)
		if !ok || !fp.Missing.Has(0) {
			t.Fatalf("snapshot = %+v (found %v), want the missing bit set", fp, ok)
		}
		assertBlocked(t, s, "a")
		assertBlocked(t, s, "b")
	})

	t.Run("failed after unreachable: returned as missed", func(t *testing.T) {
		s := newTestSched(t, srv("a", 0), srv("b", 1))
		s.addJob(newJob("J", 1))
		tk := wantNext(t, s, "a", segRef{"J", 0, 0})
		s.miss(tk, "a")
		s.setServerState("b", serverUnreachable)
		m := s.setServerState("b", serverFailed)
		if len(m) != 1 || refOf(m[0].Task) != (segRef{"J", 0, 0}) || !m[0].Result.Missing {
			t.Fatalf("setServerState(b, failed) = %+v, want J/0/0 missing", m)
		}
	})

	t.Run("failed: several segments, the last one finishes the job", func(t *testing.T) {
		s := newTestSched(t, srv("a", 0), srv("b", 1))
		s.addJob(newJob("J", 2))
		t0 := wantNext(t, s, "a", segRef{"J", 0, 0})
		t1 := wantNext(t, s, "a", segRef{"J", 0, 1})
		s.miss(t0, "a")
		s.miss(t1, "a")
		m := s.setServerState("b", serverFailed)
		if len(m) != 2 {
			t.Fatalf("setServerState(b, failed) returned %d missed segments, want 2: %+v", len(m), m)
		}
		seen := map[segRef]bool{}
		finished := 0
		for _, x := range m {
			seen[refOf(x.Task)] = true
			if !x.Result.Missing {
				t.Errorf("missed %+v has Missing unset", refOf(x.Task))
			}
			if x.Result.FileDone != x.Result.JobDone {
				t.Errorf("missed %+v: FileDone %v, JobDone %v; want equal for a one-file job", refOf(x.Task), x.Result.FileDone, x.Result.JobDone)
			}
			if x.Result.JobDone {
				finished++
			}
		}
		if !seen[segRef{"J", 0, 0}] || !seen[segRef{"J", 0, 1}] || finished != 1 {
			t.Fatalf("missed = %+v, want J/0/0 and J/0/1 with exactly one JobDone", m)
		}
	})

	t.Run("failed with a task of the job in flight", func(t *testing.T) {
		s := newTestSched(t, srv("a", 0), srv("b", 1))
		s.addJob(newJob("J", 2))
		t0 := wantNext(t, s, "a", segRef{"J", 0, 0})
		t1 := wantNext(t, s, "a", segRef{"J", 0, 1})
		s.miss(t0, "a")
		m := s.setServerState("b", serverFailed)
		want := result{Missing: true}
		if len(m) != 1 || refOf(m[0].Task) != (segRef{"J", 0, 0}) || m[0].Result != want {
			t.Fatalf("setServerState(b, failed) = %+v, want J/0/0 with %+v", m, want)
		}
		if r := s.complete(t1); r != (result{FileDone: true, JobDone: true}) {
			t.Fatalf("complete of the task in flight = %+v, want FileDone and JobDone", r)
		}
	})

	// A server coming back that already tried the segment is no candidate;
	// the unreachable one still is, so the segment keeps waiting.
	t.Run("server that tried it comes back, candidate still unreachable", func(t *testing.T) {
		s := newTestSched(t, srv("a", 0), srv("b", 1))
		s.addJob(newJob("J", 1))
		tk := wantNext(t, s, "a", segRef{"J", 0, 0})
		s.setServerState("b", serverUnreachable)
		if r := s.miss(tk, "a"); r != (result{}) {
			t.Fatalf("miss by a = %+v, want zero result (b is unreachable)", r)
		}
		for _, st := range []serverState{serverUnreachable, serverUsable} {
			if m := s.setServerState("a", st); len(m) != 0 {
				t.Fatalf("setServerState(a, %d) = %+v, want nothing", st, m)
			}
		}
		assertBlocked(t, s, "a")
		if fp, ok := findProgress(s.snapshot(), "J", 0); ok && fp.Missing.Has(0) {
			t.Fatal("segment marked missing although unreachable b has not tried it")
		}
		s.setServerState("b", serverUsable)
		wantNext(t, s, "b", segRef{"J", 0, 0})
	})

	t.Run("flapping while a candidate remains returns nothing", func(t *testing.T) {
		s := newTestSched(t, srv("a", 0), srv("b", 1))
		s.addJob(newJob("J", 1))
		tk := wantNext(t, s, "a", segRef{"J", 0, 0})
		s.miss(tk, "a")
		for _, st := range []serverState{serverUnreachable, serverUsable, serverUnreachable} {
			for _, id := range []string{"a", "b"} {
				if m := s.setServerState(id, st); len(m) != 0 {
					t.Fatalf("setServerState(%s, %d) = %+v, want nothing", id, st, m)
				}
			}
		}
	})
}

// sched.go setServers: "Removed servers are no longer candidates; tried
// sets may keep naming them. It returns the waiting segments that the
// change left without a candidate, already marked missing."
func TestSchedSetServers(t *testing.T) {
	t.Run("removed server no longer counts", func(t *testing.T) {
		s := newTestSched(t, srv("a", 0), srv("b", 0))
		s.addJob(newJob("J", 1))
		tk := wantNext(t, s, "a", segRef{"J", 0, 0})
		s.miss(tk, "a") // queued for b

		if m := s.setServers([]schedServer{srv("a", 0), srv("c", 0)}); len(m) != 0 {
			t.Fatalf("setServers = %+v, want nothing (c is a candidate)", m)
		}
		assertBlocked(t, s, "a")
		tk = wantNext(t, s, "c", segRef{"J", 0, 0})
		want := result{Missing: true, FileDone: true, JobDone: true}
		if r := s.miss(tk, "c"); r != want {
			t.Fatalf("miss by c after b was removed = %+v, want %+v", r, want)
		}
	})

	for _, ds := range []struct {
		name  string
		state serverState
	}{{"usable", serverUsable}, {"unreachable", serverUnreachable}} {
		t.Run("removing the last candidate ("+ds.name+") returns missed", func(t *testing.T) {
			s := newTestSched(t, srv("a", 0), srv("b", 1))
			s.addJob(newJob("J", 1))
			tk := wantNext(t, s, "a", segRef{"J", 0, 0})
			s.miss(tk, "a") // waits for b
			s.setServerState("b", ds.state)
			m := s.setServers([]schedServer{srv("a", 0)})
			want := result{Missing: true, FileDone: true, JobDone: true}
			if len(m) != 1 || refOf(m[0].Task) != (segRef{"J", 0, 0}) || m[0].Result != want {
				t.Fatalf("setServers = %+v, want J/0/0 with %+v", m, want)
			}
			fp, ok := findProgress(s.snapshot(), "J", 0)
			if !ok || !fp.Missing.Has(0) {
				t.Fatalf("snapshot = %+v (found %v), want the missing bit set", fp, ok)
			}
		})
	}

	t.Run("staying servers keep their state, new ones start usable", func(t *testing.T) {
		s := newTestSched(t, srv("a", 0), srv("b", 0))
		s.addJob(newJob("J", 3))
		s.setServerState("a", serverFailed)
		s.setServerState("b", serverUnreachable)
		s.setServers([]schedServer{srv("a", 0), srv("b", 0), srv("c", 0)})
		assertBlocked(t, s, "a")
		assertBlocked(t, s, "b")
		wantNext(t, s, "c", segRef{"J", 0, 0})
	})
}

// sched.go requeue: "returns a segment unchanged, without a tried mark, to
// the front of the failover queue of the tier it was handed out in"; if
// that tier has no usable candidate left it moves on like after a miss.
func TestSchedRequeue(t *testing.T) {
	t.Run("front of the failover queue", func(t *testing.T) {
		s := newTestSched(t, srv("a", 0), srv("b", 0))
		s.addJob(newJob("J", 3))
		t0 := wantNext(t, s, "a", segRef{"J", 0, 0})
		t1 := wantNext(t, s, "a", segRef{"J", 0, 1})
		s.miss(t1, "a") // queue: [seg1]
		s.requeue(t0)   // queue: [seg0, seg1]
		wantNext(t, s, "b", segRef{"J", 0, 0})
		wantNext(t, s, "b", segRef{"J", 0, 1})
		wantNext(t, s, "a", segRef{"J", 0, 2})
	})

	t.Run("no tried mark", func(t *testing.T) {
		s := newTestSched(t, srv("a", 0), srv("b", 1))
		s.addJob(newJob("J", 1))
		tk := wantNext(t, s, "a", segRef{"J", 0, 0})
		s.requeue(tk)
		assertBlocked(t, s, "b")
		tk = wantNext(t, s, "a", segRef{"J", 0, 0})
		if r := s.complete(tk); r != (result{FileDone: true, JobDone: true}) {
			t.Fatalf("complete after requeue = %+v, want FileDone and JobDone", r)
		}
	})

	t.Run("stays in the tier it was handed out in", func(t *testing.T) {
		s := newTestSched(t, srv("a", 0), srv("b", 1))
		s.addJob(newJob("J", 1))
		tk := wantNext(t, s, "a", segRef{"J", 0, 0})
		s.miss(tk, "a")
		tk = wantNext(t, s, "b", segRef{"J", 0, 0})
		s.requeue(tk)
		assertBlocked(t, s, "a")
		wantNext(t, s, "b", segRef{"J", 0, 0})
	})

	// sched.go requeue: "If that tier has no usable candidate left (its
	// server went unreachable meanwhile), the segment moves on like after
	// a miss, still without a tried mark."
	t.Run("tier with another usable server keeps it", func(t *testing.T) {
		s := newTestSched(t, srv("a", 0), srv("b", 0), srv("c", 1))
		s.addJob(newJob("J", 1))
		tk := wantNext(t, s, "a", segRef{"J", 0, 0})
		s.setServerState("a", serverUnreachable)
		s.requeue(tk)
		assertBlocked(t, s, "c")
		wantNext(t, s, "b", segRef{"J", 0, 0})
	})

	t.Run("server unreachable: moves on without a tried mark", func(t *testing.T) {
		s := newTestSched(t, srv("a", 0), srv("c", 1))
		s.addJob(newJob("J", 1))
		tk := wantNext(t, s, "a", segRef{"J", 0, 0})
		s.setServerState("a", serverUnreachable)
		s.requeue(tk)
		tk = wantNext(t, s, "c", segRef{"J", 0, 0})
		// a never missed it and is unreachable: still a candidate, so c's
		// miss leaves the segment waiting for a.
		if r := s.miss(tk, "c"); r != (result{}) {
			t.Fatalf("miss by c = %+v, want zero result (a is an untried candidate)", r)
		}
		s.setServerState("a", serverUsable)
		tk = wantNext(t, s, "a", segRef{"J", 0, 0})
		want := result{Missing: true, FileDone: true, JobDone: true}
		if r := s.miss(tk, "a"); r != want {
			t.Fatalf("miss by a = %+v, want %+v", r, want)
		}
	})

	t.Run("server failed: moves on, failed server no candidate", func(t *testing.T) {
		s := newTestSched(t, srv("a", 0), srv("c", 1))
		s.addJob(newJob("J", 1))
		tk := wantNext(t, s, "a", segRef{"J", 0, 0})
		s.setServerState("a", serverFailed)
		s.requeue(tk)
		tk = wantNext(t, s, "c", segRef{"J", 0, 0})
		want := result{Missing: true, FileDone: true, JobDone: true}
		if r := s.miss(tk, "c"); r != want {
			t.Fatalf("miss by c with a failed = %+v, want %+v", r, want)
		}
	})

	t.Run("no usable candidate anywhere: waits for the unreachable server", func(t *testing.T) {
		s := newTestSched(t, srv("a", 0))
		s.addJob(newJob("J", 1))
		tk := wantNext(t, s, "a", segRef{"J", 0, 0})
		s.setServerState("a", serverUnreachable)
		s.requeue(tk)
		if fp, ok := findProgress(s.snapshot(), "J", 0); ok && fp.Missing.Has(0) {
			t.Fatal("requeued segment marked missing")
		}
		ch := goNext(t, s, "a")
		assertWaiting(t, ch)
		s.setServerState("a", serverUsable)
		tk = awaitTask(t, ch, segRef{"J", 0, 0})
		if r := s.complete(tk); r != (result{FileDone: true, JobDone: true}) {
			t.Fatalf("complete = %+v, want FileDone and JobDone", r)
		}
	})

	t.Run("paused job is dropped and handed out again on resume", func(t *testing.T) {
		s := newTestSched(t, srv("a", 0))
		s.addJob(newJob("J", 2))
		tk := wantNext(t, s, "a", segRef{"J", 0, 0})
		s.setJobPaused("J", true)
		s.requeue(tk)
		assertBlocked(t, s, "a")
		s.setJobPaused("J", false)
		// The done bit of seg 0 is unset, so it comes back fresh; had the
		// requeue been kept, it would come out a second time.
		wantNext(t, s, "a", segRef{"J", 0, 0})
		wantNext(t, s, "a", segRef{"J", 0, 1})
		assertBlocked(t, s, "a")
	})

	t.Run("removed job is dropped", func(t *testing.T) {
		s := newTestSched(t, srv("a", 0))
		s.addJob(newJob("J", 2))
		tk := wantNext(t, s, "a", segRef{"J", 0, 0})
		s.removeJob("J")
		s.requeue(tk)
		assertBlocked(t, s, "a")
		s.addJob(newJob("K", 1))
		wantNext(t, s, "a", segRef{"K", 0, 0})
		assertBlocked(t, s, "a")
	})
}

// sched.go complete and result; doc.go "End of a download": a job is done
// when every file that is not held back is complete and nothing is in
// flight.
func TestSchedCompleteResults(t *testing.T) {
	t.Run("file and job done", func(t *testing.T) {
		s := newTestSched(t, srv("a", 0))
		s.addJob(newJob("J", 2, 1))
		t00 := wantNext(t, s, "a", segRef{"J", 0, 0})
		t01 := wantNext(t, s, "a", segRef{"J", 0, 1})
		t10 := wantNext(t, s, "a", segRef{"J", 1, 0})

		steps := []struct {
			name string
			tk   task
			want result
		}{
			{"first of two segments", t00, result{}},
			{"other file complete, J/0/1 in flight", t10, result{FileDone: true}},
			{"last segment", t01, result{FileDone: true, JobDone: true}},
		}
		for _, st := range steps {
			if r := s.complete(st.tk); r != st.want {
				t.Fatalf("%s: complete = %+v, want %+v", st.name, r, st.want)
			}
		}
	})

	t.Run("two tasks of one file in flight", func(t *testing.T) {
		s := newTestSched(t, srv("a", 0))
		s.addJob(newJob("J", 2))
		t0 := wantNext(t, s, "a", segRef{"J", 0, 0})
		t1 := wantNext(t, s, "a", segRef{"J", 0, 1})
		if r := s.complete(t1); r != (result{}) {
			t.Fatalf("complete with a task in flight = %+v, want zero result", r)
		}
		if r := s.complete(t0); r != (result{FileDone: true, JobDone: true}) {
			t.Fatalf("complete of the last task = %+v, want FileDone and JobDone", r)
		}
	})

	t.Run("missing segments count toward FileDone", func(t *testing.T) {
		s := newTestSched(t, srv("a", 0))
		j := newJob("J", 3)
		j.Files[0].Missing.Set(1)
		j.Files[0].Done.Set(2)
		s.addJob(j)
		tk := wantNext(t, s, "a", segRef{"J", 0, 0})
		if r := s.complete(tk); r != (result{FileDone: true, JobDone: true}) {
			t.Fatalf("complete = %+v, want FileDone and JobDone", r)
		}
	})

	t.Run("done bit in snapshot", func(t *testing.T) {
		s := newTestSched(t, srv("a", 0))
		s.addJob(newJob("J", 2))
		s.snapshot()
		tk := wantNext(t, s, "a", segRef{"J", 0, 0})
		s.complete(tk)
		fp, ok := findProgress(s.snapshot(), "J", 0)
		if !ok || !fp.Done.Has(0) || fp.Done.Has(1) || fp.Missing.Count() != 0 {
			t.Fatalf("snapshot = %+v (found %v), want J/0 with done bit 0 only", fp, ok)
		}
	})
}

// sched.go release and result.JobDone: held-back files do not count until
// released; a released file must complete before the job is done again.
func TestSchedHeldBackRelease(t *testing.T) {
	s := newTestSched(t, srv("a", 0))
	j := newJob("J", 1, 2)
	j.Files[1].HeldBack = true
	s.addJob(j)

	tk := wantNext(t, s, "a", segRef{"J", 0, 0})
	assertBlocked(t, s, "a")
	if r := s.complete(tk); r != (result{FileDone: true, JobDone: true}) {
		t.Fatalf("complete of the last non-held-back segment = %+v, want FileDone and JobDone", r)
	}

	s.release("J", 1)
	t0 := wantNext(t, s, "a", segRef{"J", 1, 0})
	t1 := wantNext(t, s, "a", segRef{"J", 1, 1})
	if r := s.complete(t0); r != (result{}) {
		t.Fatalf("complete of the first released segment = %+v, want zero result", r)
	}
	if r := s.complete(t1); r != (result{FileDone: true, JobDone: true}) {
		t.Fatalf("complete of the last released segment = %+v, want FileDone and JobDone", r)
	}

	// Releasing something unknown must not panic.
	s.release("J", 7)
	s.release("nope", 0)
}

// sched.go removeJob: "Results reported later for its tasks are ignored
// and return a zero result"; its failover segments and bitmaps are dropped.
func TestSchedRemoveJob(t *testing.T) {
	s := newTestSched(t, srv("a", 0), srv("b", 0))
	s.addJob(newJob("A", 4))
	s.addJob(newJob("B", 1))

	t0 := wantNext(t, s, "a", segRef{"A", 0, 0})
	t1 := wantNext(t, s, "a", segRef{"A", 0, 1})
	t2 := wantNext(t, s, "a", segRef{"A", 0, 2})
	t3 := wantNext(t, s, "a", segRef{"A", 0, 3})
	s.complete(t0)  // A/0 is dirty
	s.miss(t3, "a") // queued for b

	s.removeJob("A")
	if r := s.complete(t1); r != (result{}) {
		t.Fatalf("complete after removeJob = %+v, want zero result", r)
	}
	if r := s.miss(t2, "a"); r != (result{}) {
		t.Fatalf("miss after removeJob = %+v, want zero result", r)
	}

	// The queued failover segment of A is gone: b gets B, then nothing.
	wantNext(t, s, "b", segRef{"B", 0, 0})
	assertBlocked(t, s, "b")
	assertBlocked(t, s, "a")

	for _, fp := range s.snapshot() {
		if fp.Job == "A" {
			t.Fatalf("snapshot holds removed job A: %+v", fp)
		}
	}

	s.removeJob("A")    // twice
	s.removeJob("nope") // unknown
}

// sched.go moveJob: "moves a job to position pos in the queue order
// (clamped)"; api.md: "position 0 is next".
func TestSchedMoveJob(t *testing.T) {
	s := newTestSched(t, srv("a", 0))
	s.addJob(newJob("A", 2))
	s.addJob(newJob("B", 2))
	s.addJob(newJob("C", 2))

	s.moveJob("C", 0) // C A B
	wantNext(t, s, "a", segRef{"C", 0, 0})
	s.moveJob("A", -1) // clamped: A C B
	wantNext(t, s, "a", segRef{"A", 0, 0})
	s.moveJob("A", 99) // clamped: C B A
	wantNext(t, s, "a", segRef{"C", 0, 1})
	s.moveJob("A", 1) // C A B
	wantNext(t, s, "a", segRef{"A", 0, 1})
	wantNext(t, s, "a", segRef{"B", 0, 0})
	wantNext(t, s, "a", segRef{"B", 0, 1})
	assertBlocked(t, s, "a")

	s.moveJob("nope", 0) // unknown: no panic
}

// sched.go setJobPaused: pausing drops the job's failover segments, tasks
// in flight still report normally; resuming hands out from the bitmaps.
func TestSchedJobPause(t *testing.T) {
	t.Run("paused job is skipped and resumed", func(t *testing.T) {
		s := newTestSched(t, srv("a", 0))
		s.addJob(newJob("A", 3))
		s.addJob(newJob("B", 1))
		t0 := wantNext(t, s, "a", segRef{"A", 0, 0})
		s.setJobPaused("A", true)
		wantNext(t, s, "a", segRef{"B", 0, 0})
		assertBlocked(t, s, "a")

		if r := s.complete(t0); r != (result{}) {
			t.Fatalf("complete of a paused job's task = %+v, want zero result", r)
		}
		if fp, ok := findProgress(s.snapshot(), "A", 0); !ok || !fp.Done.Has(0) {
			t.Fatalf("done bit of a paused job's task not recorded: %+v (found %v)", fp, ok)
		}

		ch := goNext(t, s, "a")
		assertWaiting(t, ch)
		s.setJobPaused("A", false)
		tk := awaitTask(t, ch, segRef{"A", 0, 1})
		if !tk.FirstOfJob {
			t.Fatal("first task after resume has FirstOfJob unset")
		}
	})

	t.Run("pause drops failover segments", func(t *testing.T) {
		s := newTestSched(t, srv("a", 0), srv("b", 0))
		s.addJob(newJob("A", 2))
		tk := wantNext(t, s, "a", segRef{"A", 0, 0})
		s.miss(tk, "a") // queued for b
		s.setJobPaused("A", true)
		assertBlocked(t, s, "b")
		s.setJobPaused("A", false)
		wantNext(t, s, "b", segRef{"A", 0, 0})
		wantNext(t, s, "b", segRef{"A", 0, 1})
		assertBlocked(t, s, "b")
	})

	t.Run("pause and resume of unknown job", func(t *testing.T) {
		s := newTestSched(t, srv("a", 0))
		s.setJobPaused("nope", true)
		s.setJobPaused("nope", false)
	})
}

// sched.go setPaused: pauses all hand-outs, failover included; tasks in
// flight still report normally.
func TestSchedGlobalPause(t *testing.T) {
	s := newTestSched(t, srv("a", 0), srv("b", 0))
	s.addJob(newJob("J", 3))
	t0 := wantNext(t, s, "a", segRef{"J", 0, 0})
	t1 := wantNext(t, s, "b", segRef{"J", 0, 1})

	s.setPaused(true)
	ch := goNext(t, s, "a")
	assertWaiting(t, ch)

	if r := s.complete(t0); r != (result{}) {
		t.Fatalf("complete while paused = %+v, want zero result", r)
	}
	if r := s.miss(t1, "b"); r != (result{}) {
		t.Fatalf("miss while paused = %+v, want zero result", r)
	}
	// The failover segment for a is queued, but the pause holds it.
	assertWaiting(t, ch)

	s.setPaused(false)
	awaitTask(t, ch, segRef{"J", 0, 1})
	wantNext(t, s, "a", segRef{"J", 0, 2})
}

// sched.go next: "It returns ctx.Err() when ctx is done".
func TestSchedNextContext(t *testing.T) {
	t.Run("cancelled before the call", func(t *testing.T) {
		s := newTestSched(t, srv("a", 0))
		s.addJob(newJob("J", 1))
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if tk, err := s.next(ctx, "a"); !errors.Is(err, context.Canceled) {
			t.Fatalf("next with a cancelled context = (%+v, %v), want context.Canceled", refOf(tk), err)
		}
		// The segment was not handed out.
		wantNext(t, s, "a", segRef{"J", 0, 0})
	})

	t.Run("cancelled while blocked", func(t *testing.T) {
		s := newTestSched(t, srv("a", 0))
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		ch := goNextCtx(ctx, s, "a")
		assertWaiting(t, ch)
		cancel()
		r := awaitNext(t, ch, wakeLimit)
		if !errors.Is(r.err, context.Canceled) {
			t.Fatalf("next after cancel = %v, want context.Canceled", r.err)
		}
	})

	t.Run("deadline while blocked", func(t *testing.T) {
		s := newTestSched(t, srv("a", 0))
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		r := awaitNext(t, goNextCtx(ctx, s, "a"), wakeLimit)
		if !errors.Is(r.err, context.DeadlineExceeded) {
			t.Fatalf("next after the deadline = %v, want context.DeadlineExceeded", r.err)
		}
	})
}

// sched.go close: "wakes every waiting worker; next returns errSchedClosed
// from then on."
func TestSchedClose(t *testing.T) {
	s := newSched()
	s.setServers([]schedServer{srv("a", 0), srv("b", 1)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	waiting := []<-chan nextResult{goNextCtx(ctx, s, "a"), goNextCtx(ctx, s, "b")}
	for _, ch := range waiting {
		assertWaiting(t, ch)
	}
	s.close()
	for i, ch := range waiting {
		if r := awaitNext(t, ch, wakeLimit); !errors.Is(r.err, errSchedClosed) {
			t.Fatalf("waiter %d after close = %v, want errSchedClosed", i, r.err)
		}
	}

	s.addJob(newJob("J", 1))
	if tk, err := s.next(ctx, "a"); !errors.Is(err, errSchedClosed) {
		t.Fatalf("next after close with work queued = (%+v, %v), want errSchedClosed", refOf(tk), err)
	}
}

// sched.go next: "It never polls: complete, miss, requeue, and every
// change of servers, jobs or pause state wake the waiting workers."
func TestSchedWakesWaitingWorker(t *testing.T) {
	tests := []struct {
		name    string
		servers []schedServer
		waiter  string
		// setup prepares the scheduler before the waiter blocks and
		// returns the task it took, if any.
		setup func(t *testing.T, s *sched) task
		// trigger makes J/0/0 available for the waiter.
		trigger func(s *sched, tk task)
	}{
		{
			name:    "addJob",
			servers: []schedServer{srv("a", 0)},
			waiter:  "a",
			setup:   func(*testing.T, *sched) task { return task{} },
			trigger: func(s *sched, _ task) { s.addJob(newJob("J", 1)) },
		},
		{
			name:    "miss by another server of the tier",
			servers: []schedServer{srv("a", 0), srv("b", 0)},
			waiter:  "b",
			setup: func(t *testing.T, s *sched) task {
				s.addJob(newJob("J", 1))
				return mustNext(t, s, "a")
			},
			trigger: func(s *sched, tk task) { s.miss(tk, "a") },
		},
		{
			name:    "miss by the best tier",
			servers: []schedServer{srv("a", 0), srv("c", 1)},
			waiter:  "c",
			setup: func(t *testing.T, s *sched) task {
				s.addJob(newJob("J", 1))
				return mustNext(t, s, "a")
			},
			trigger: func(s *sched, tk task) { s.miss(tk, "a") },
		},
		{
			name:    "requeue",
			servers: []schedServer{srv("a", 0)},
			waiter:  "a",
			setup: func(t *testing.T, s *sched) task {
				s.addJob(newJob("J", 1))
				return mustNext(t, s, "a")
			},
			trigger: func(s *sched, tk task) { s.requeue(tk) },
		},
		{
			name:    "best tier unreachable",
			servers: []schedServer{srv("a", 0), srv("c", 1)},
			waiter:  "c",
			setup: func(_ *testing.T, s *sched) task {
				s.addJob(newJob("J", 1))
				return task{}
			},
			trigger: func(s *sched, _ task) { s.setServerState("a", serverUnreachable) },
		},
		{
			name:    "best tier failed",
			servers: []schedServer{srv("a", 0), srv("c", 1)},
			waiter:  "c",
			setup: func(_ *testing.T, s *sched) task {
				s.addJob(newJob("J", 1))
				return task{}
			},
			trigger: func(s *sched, _ task) { s.setServerState("a", serverFailed) },
		},
		{
			name:    "unreachable server usable again",
			servers: []schedServer{srv("a", 0)},
			waiter:  "a",
			setup: func(_ *testing.T, s *sched) task {
				s.addJob(newJob("J", 1))
				s.setServerState("a", serverUnreachable)
				return task{}
			},
			trigger: func(s *sched, _ task) { s.setServerState("a", serverUsable) },
		},
		{
			name:    "failed server usable again",
			servers: []schedServer{srv("a", 0)},
			waiter:  "a",
			setup: func(_ *testing.T, s *sched) task {
				s.addJob(newJob("J", 1))
				s.setServerState("a", serverFailed)
				return task{}
			},
			trigger: func(s *sched, _ task) { s.setServerState("a", serverUsable) },
		},
		{
			name:    "waiting segment's unreachable candidate usable again",
			servers: []schedServer{srv("a", 0), srv("b", 1)},
			waiter:  "b",
			setup: func(t *testing.T, s *sched) task {
				s.addJob(newJob("J", 1))
				s.setServerState("b", serverUnreachable)
				s.miss(mustNext(t, s, "a"), "a")
				return task{}
			},
			trigger: func(s *sched, _ task) { s.setServerState("b", serverUsable) },
		},
		{
			name:    "same-tier candidate unreachable moves failover on",
			servers: []schedServer{srv("a", 0), srv("b", 0), srv("c", 1)},
			waiter:  "c",
			setup: func(t *testing.T, s *sched) task {
				s.addJob(newJob("J", 1))
				s.miss(mustNext(t, s, "a"), "a")
				return task{}
			},
			trigger: func(s *sched, _ task) { s.setServerState("b", serverUnreachable) },
		},
		{
			name:    "setServers removes the best tier",
			servers: []schedServer{srv("a", 0), srv("c", 1)},
			waiter:  "c",
			setup: func(_ *testing.T, s *sched) task {
				s.addJob(newJob("J", 1))
				return task{}
			},
			trigger: func(s *sched, _ task) { s.setServers([]schedServer{srv("c", 1)}) },
		},
		{
			name:    "release",
			servers: []schedServer{srv("a", 0)},
			waiter:  "a",
			setup: func(_ *testing.T, s *sched) task {
				j := newJob("J", 1)
				j.Files[0].HeldBack = true
				s.addJob(j)
				return task{}
			},
			trigger: func(s *sched, _ task) { s.release("J", 0) },
		},
		{
			name:    "setJobPaused false",
			servers: []schedServer{srv("a", 0)},
			waiter:  "a",
			setup: func(_ *testing.T, s *sched) task {
				j := newJob("J", 1)
				j.Paused = true
				s.addJob(j)
				return task{}
			},
			trigger: func(s *sched, _ task) { s.setJobPaused("J", false) },
		},
		{
			name:    "setPaused false",
			servers: []schedServer{srv("a", 0)},
			waiter:  "a",
			setup: func(_ *testing.T, s *sched) task {
				s.setPaused(true)
				s.addJob(newJob("J", 1))
				return task{}
			},
			trigger: func(s *sched, _ task) { s.setPaused(false) },
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := newTestSched(t, tc.servers...)
			tk := tc.setup(t, s)
			ch := goNext(t, s, tc.waiter)
			assertWaiting(t, ch)
			tc.trigger(s, tk)
			awaitTask(t, ch, segRef{"J", 0, 0})
		})
	}
}

// sched.go snapshot: copies of the bitmaps of every file that changed
// since the last snapshot; markDirty brings a failed snapshot back.
func TestSchedSnapshot(t *testing.T) {
	s := newTestSched(t, srv("a", 0))
	s.addJob(newJob("J", 2, 1))
	s.snapshot() // whether addJob marks files dirty is not specified

	t00 := wantNext(t, s, "a", segRef{"J", 0, 0})
	t01 := wantNext(t, s, "a", segRef{"J", 0, 1})
	t10 := wantNext(t, s, "a", segRef{"J", 1, 0})
	s.complete(t00)
	s.miss(t10, "a") // a is the only server: missing

	snapA := s.snapshot()
	if len(snapA) != 2 {
		t.Fatalf("snapshot has %d entries, want 2: %+v", len(snapA), snapA)
	}
	f0, ok0 := findProgress(snapA, "J", 0)
	f1, ok1 := findProgress(snapA, "J", 1)
	if !ok0 || !f0.Done.Has(0) || f0.Done.Has(1) || f0.Missing.Count() != 0 {
		t.Fatalf("J/0 = %+v (found %v), want done bit 0 only", f0, ok0)
	}
	if !ok1 || !f1.Missing.Has(0) || f1.Done.Count() != 0 {
		t.Fatalf("J/1 = %+v (found %v), want missing bit 0 only", f1, ok1)
	}

	if again := s.snapshot(); len(again) != 0 {
		t.Fatalf("second snapshot without changes = %+v, want empty", again)
	}

	// The returned bitmaps are copies in both directions.
	s.complete(t01)
	if f0.Done.Has(1) {
		t.Fatal("a later complete changed a bitmap returned by snapshot")
	}
	f0.Done.Clear(0)
	f0.Missing.Set(1)

	snapB := s.snapshot()
	if len(snapB) != 1 {
		t.Fatalf("snapshot has %d entries, want 1 (J/0): %+v", len(snapB), snapB)
	}
	g0, ok := findProgress(snapB, "J", 0)
	if !ok || !g0.Done.Has(0) || !g0.Done.Has(1) || g0.Missing.Count() != 0 {
		t.Fatalf("J/0 = %+v (found %v), want done bits 0 and 1 and no missing bit", g0, ok)
	}
}

// sched.go markDirty: "marks the files of a failed snapshot dirty again"
// so the next checkpoint retries them with the scheduler's bitmaps.
func TestSchedMarkDirty(t *testing.T) {
	s := newTestSched(t, srv("a", 0))
	s.addJob(newJob("J", 2))
	s.addJob(newJob("K", 1))
	s.snapshot()
	s.complete(wantNext(t, s, "a", segRef{"J", 0, 0}))
	s.complete(wantNext(t, s, "a", segRef{"J", 0, 1}))
	s.complete(wantNext(t, s, "a", segRef{"K", 0, 0}))

	failed := s.snapshot()
	if len(failed) != 2 {
		t.Fatalf("snapshot has %d entries, want 2: %+v", len(failed), failed)
	}
	if again := s.snapshot(); len(again) != 0 {
		t.Fatalf("second snapshot = %+v, want empty", again)
	}

	// Damage the caller's copy: the retry must still carry the
	// scheduler's bits.
	for _, fp := range failed {
		fp.Done.Clear(0)
	}
	s.markDirty(failed)
	retry := s.snapshot()
	if len(retry) != 2 {
		t.Fatalf("snapshot after markDirty has %d entries, want 2: %+v", len(retry), retry)
	}
	if fp, ok := findProgress(retry, "J", 0); !ok || fp.Done.Count() != 2 {
		t.Fatalf("J/0 after markDirty = %+v (found %v), want both done bits", fp, ok)
	}
	if fp, ok := findProgress(retry, "K", 0); !ok || !fp.Done.Has(0) {
		t.Fatalf("K/0 after markDirty = %+v (found %v), want done bit 0", fp, ok)
	}

	// Files of a removed job are ignored.
	s.removeJob("K")
	s.markDirty(retry)
	final := s.snapshot()
	if len(final) != 1 {
		t.Fatalf("snapshot after markDirty with removed job = %+v, want J/0 only", final)
	}
	if _, ok := findProgress(final, "K", 0); ok {
		t.Fatal("snapshot holds removed job K")
	}
}

// stressFate is the deterministic behaviour of the fake servers for one
// segment.
type stressFate struct {
	missA, missB, missC bool
	// flaky: the first fetch on each server fails transiently (requeue).
	flaky bool
}

func (f stressFate) misses(server string) bool {
	switch server {
	case "a":
		return f.missA
	case "b":
		return f.missB
	default:
		return f.missC
	}
}

func (f stressFate) missing() bool { return f.missA && f.missB && f.missC }

// mix is a small integer hash for deterministic pseudo-random fates.
func mix(x uint32) uint32 {
	x ^= x >> 16
	x *= 0x7feb352d
	x ^= x >> 15
	x *= 0x846ca68b
	x ^= x >> 16
	return x
}

// doc.go "Failover" and sched.go under concurrency: 3 servers in 2 tiers,
// 4 workers each. Some segments are missing on tier 0 only, some
// everywhere, some fail transiently, and server b keeps flapping between
// unreachable and usable. Every segment must end done exactly
// once or missing exactly once, never be in flight twice, and never go to
// a server that already missed it.
func TestSchedStress(t *testing.T) {
	const (
		jobs    = 4
		files   = 3
		segs    = 40
		workers = 4
	)
	servers := []schedServer{srv("a", 0), srv("b", 0), srv("c", 1)}
	s := newTestSched(t, servers...)

	fates := map[segRef]stressFate{}
	var nMissing, nFailover, nFlaky int
	for j := range jobs {
		job := schedJob{ID: fmt.Sprintf("job%d", j)}
		for f := range files {
			job.Files = append(job.Files, newFile(segs))
			for g := range segs {
				h := mix(uint32(j*1_000_003 + f*10_007 + g))
				all := h%11 == 0
				fate := stressFate{
					missA: all || h%3 == 0,
					missB: all || h%4 == 0,
					missC: all,
					flaky: (h>>8)%7 == 0,
				}
				fates[segRef{job.ID, f, g}] = fate
				switch {
				case fate.missing():
					nMissing++
				case fate.missA && fate.missB:
					nFailover++
				}
				if fate.flaky {
					nFlaky++
				}
			}
		}
		s.addJob(job)
	}
	if nMissing == 0 || nFailover == 0 || nFlaky == 0 {
		t.Fatalf("fixture lacks variety: %d missing, %d tier-1 only, %d flaky", nMissing, nFailover, nFlaky)
	}

	var (
		mu        sync.Mutex
		inFlight  = map[segRef]string{}
		attempts  = map[string]int{}
		missedBy  = map[segRef]map[string]bool{}
		completes = map[segRef]int{}
		missings  = map[segRef]int{}
		jobDone   = map[string]int{}
		problems  []string
	)
	allDone := make(chan struct{})
	var doneOnce sync.Once
	record := func(r result, ref segRef) {
		if r.Missing {
			missings[ref]++
		}
		if r.JobDone {
			jobDone[ref.Job]++
			if len(jobDone) == jobs {
				doneOnce.Do(func() { close(allDone) })
			}
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var wg sync.WaitGroup
	for _, sv := range servers {
		for range workers {
			wg.Add(1)
			go func(id string) {
				defer wg.Done()
				for {
					tk, err := s.next(ctx, id)
					if err != nil {
						if ctx.Err() == nil {
							mu.Lock()
							problems = append(problems, fmt.Sprintf("next(%s): %v", id, err))
							mu.Unlock()
						}
						return
					}
					ref := refOf(tk)
					fate, known := fates[ref]
					mu.Lock()
					if !known {
						problems = append(problems, fmt.Sprintf("unknown segment %+v", ref))
					}
					if other, busy := inFlight[ref]; busy {
						problems = append(problems, fmt.Sprintf("%+v handed to %s while in flight on %s", ref, id, other))
					}
					if missedBy[ref][id] {
						problems = append(problems, fmt.Sprintf("%+v handed to %s, which already missed it", ref, id))
					}
					inFlight[ref] = id
					key := fmt.Sprintf("%v/%s", ref, id)
					attempts[key]++
					n := attempts[key]
					mu.Unlock()

					runtime.Gosched()

					mu.Lock()
					delete(inFlight, ref)
					switch {
					case fate.flaky && n == 1:
						mu.Unlock()
						s.requeue(tk)
					case fate.misses(id):
						if missedBy[ref] == nil {
							missedBy[ref] = map[string]bool{}
						}
						missedBy[ref][id] = true
						mu.Unlock()
						r := s.miss(tk, id)
						mu.Lock()
						record(r, ref)
						mu.Unlock()
					default:
						completes[ref]++
						mu.Unlock()
						r := s.complete(tk)
						mu.Lock()
						if r.Missing {
							problems = append(problems, fmt.Sprintf("complete(%+v) reported Missing", ref))
						}
						record(r, ref)
						mu.Unlock()
					}
				}
			}(sv.ID)
		}
	}
	// b flaps between unreachable and usable while the workers run. It
	// stays a candidate throughout, so the expected outcomes do not change
	// and no change may return missed segments.
	toggled := make(chan struct{})
	go func() {
		defer close(toggled)
		for range 25 {
			select {
			case <-allDone:
				return
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Millisecond):
			}
			m := s.setServerState("b", serverUnreachable)
			time.Sleep(time.Millisecond)
			m = append(m, s.setServerState("b", serverUsable)...)
			if len(m) != 0 {
				mu.Lock()
				problems = append(problems, fmt.Sprintf("unreachable/usable flap returned missed segments: %+v", m))
				mu.Unlock()
			}
		}
	}()
	exited := make(chan struct{})
	go func() {
		wg.Wait()
		close(exited)
	}()

	select {
	case <-allDone:
	case <-exited:
	case <-time.After(15 * time.Second):
		t.Error("jobs not done within 15 s")
	}
	cancel()
	select {
	case <-exited:
	case <-time.After(testTimeout):
		t.Fatal("workers did not stop after cancel")
	}
	<-toggled

	mu.Lock()
	defer mu.Unlock()
	for _, p := range problems {
		t.Error(p)
	}
	if t.Failed() {
		return
	}
	for ref, fate := range fates {
		wantDone, wantMissing := 1, 0
		if fate.missing() {
			wantDone, wantMissing = 0, 1
		}
		if completes[ref] != wantDone || missings[ref] != wantMissing {
			t.Errorf("%+v: done %d times, missing %d times; want %d and %d", ref, completes[ref], missings[ref], wantDone, wantMissing)
		}
	}
	for j := range jobs {
		id := fmt.Sprintf("job%d", j)
		if jobDone[id] != 1 {
			t.Errorf("JobDone for %s reported %d times, want 1", id, jobDone[id])
		}
	}

	snap := s.snapshot()
	for j := range jobs {
		id := fmt.Sprintf("job%d", j)
		for f := range files {
			fp, ok := findProgress(snap, id, f)
			if !ok {
				t.Errorf("snapshot lacks %s/%d", id, f)
				continue
			}
			for g := range segs {
				miss := fates[segRef{id, f, g}].missing()
				if fp.Done.Has(g) == miss || fp.Missing.Has(g) != miss {
					t.Errorf("%s/%d/%d: done bit %v, missing bit %v; want missing=%v", id, f, g, fp.Done.Has(g), fp.Missing.Has(g), miss)
				}
			}
		}
	}
	for _, sv := range servers {
		assertBlocked(t, s, sv.ID)
	}
}

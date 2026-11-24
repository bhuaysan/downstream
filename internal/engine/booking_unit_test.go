package engine

// White-box tests for booking a scheduler result (finish.go account): the
// scheduler call and the booking happen under one hold of Engine.mu, so a
// result that finishes the job is never booked, and the job never handed
// to post-processing, before an earlier damaged or missing segment of the
// same job is counted.

import (
	"testing"
	"time"
)

const threeSegmentNZB = `<?xml version="1.0" encoding="UTF-8"?>
<nzb xmlns="http://www.newzbin.com/DTD/2003/nzb">
  <file poster="p@example.com" date="1700000000" subject="&quot;a.bin&quot; yEnc (1/3)">
    <groups><group>alt.binaries.test</group></groups>
    <segments>
      <segment bytes="1000" number="1">a1@test.example</segment>
      <segment bytes="1000" number="2">a2@test.example</segment>
      <segment bytes="1000" number="3">a3@test.example</segment>
    </segments>
  </file>
</nzb>
`

// TestAccountReportsUnderEngineLock: the report func of account and settle
// runs while e.mu is held, so the scheduler result and its booking cannot
// be separated by another result of the same job.
func TestAccountReportsUnderEngineLock(t *testing.T) {
	for _, tc := range []struct {
		name string
		call func(e *Engine, tk task, report func() result)
	}{
		{"account", func(e *Engine, tk task, report func() result) {
			e.account(tk, report, &delivery{server: "fake", bytes: 10})
		}},
		{"settle", func(e *Engine, tk task, report func() result) {
			e.settle(t.Context(), tk, report, &delivery{server: "fake", bytes: 10})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, _ := unitEngineWith(t, time.Hour)
			_, tasks := unitTasks(t, e, threeSegmentNZB, 3)
			called := 0
			tc.call(e, tasks[0], func() result {
				called++
				if e.mu.TryLock() {
					e.mu.Unlock()
					t.Error("report ran without e.mu held")
				}
				return e.sched.complete(tasks[0])
			})
			if called != 1 {
				t.Errorf("report called %d times, want 1", called)
			}
			// The lock is released again afterwards.
			if !e.mu.TryLock() {
				t.Fatal("e.mu still held after the booking")
			}
			e.mu.Unlock()
		})
	}
}

// TestAccountCountsEarlierDamageBeforeJobDone: the last two segments k and
// m of a file are leased; k is damaged or missing, m finishes the file and
// the job. When the booking that carries JobDone returns, k's damage is
// already counted, and the next checkpoint stores it. It books k and m
// one after the other, so it documents the ordering; the regression guard
// against booking outside e.mu is TestAccountReportsUnderEngineLock.
func TestAccountCountsEarlierDamageBeforeJobDone(t *testing.T) {
	for _, tc := range []struct {
		name        string
		missing     bool
		wantDamaged int
		wantMissing int
	}{
		{"damaged segment", false, 1, 0},
		{"missing segment", true, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, st := unitEngineWith(t, time.Hour)
			j, tasks := unitTasks(t, e, threeSegmentNZB, 3)
			ctx := t.Context()

			e.account(tasks[0], func() result { return e.sched.complete(tasks[0]) }, &delivery{server: "fake", bytes: 1000})

			k, m := tasks[1], tasks[2]
			if tc.missing {
				e.account(k, func() result { return e.sched.miss(k, "fake") }, nil)
			} else {
				e.account(k, func() result { return e.sched.complete(k) }, &delivery{server: "fake", bytes: 1000, damaged: true})
			}
			last := e.account(m, func() result { return e.sched.complete(m) }, &delivery{server: "fake", bytes: 1000})
			if !last.fileDone || !last.finish {
				t.Fatalf("booking of the last segment = %+v, want the file and the job done", last)
			}

			e.mu.Lock()
			damaged, missing := j.damagedSegments(), j.rec.MissingArticles
			e.mu.Unlock()
			if damaged != tc.wantDamaged || missing != tc.wantMissing {
				t.Errorf("at JobDone: damaged %d, missing %d; want %d, %d", damaged, missing, tc.wantDamaged, tc.wantMissing)
			}

			if err := e.checkpoint(ctx); err != nil {
				t.Fatalf("checkpoint: %v", err)
			}
			if f := storedFile(t, st, j.rec.ID, "a.bin"); f.Damaged != tc.wantDamaged {
				t.Errorf("stored Damaged = %d, want %d", f.Damaged, tc.wantDamaged)
			}
		})
	}
}

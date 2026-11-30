package api

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"downstream/internal/engine"
)

// checkEventJobShape checks the data of an SSE job.updated: every field of
// a Job plus "seq" (docs/api.md "Events"; the Job of a REST response has no
// seq).
func checkEventJobShape(t *testing.T, what string, data map[string]any) {
	t.Helper()
	if _, ok := data["seq"].(float64); !ok {
		t.Errorf("%s: seq = %#v, want a number (have keys %v)", what, data["seq"], keysOf(data))
	}
	job := make(map[string]any, len(data))
	for k, v := range data {
		if k != "seq" {
			job[k] = v
		}
	}
	checkJobShape(t, what, job)
}

// decodeObject decodes a JSON object.
func decodeObject(t *testing.T, b []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil || m == nil {
		t.Fatalf("not a JSON object: %v: %s", err, b)
	}
	return m
}

// seqOf returns the "seq" of a decoded object and fails when it is not a
// number.
func seqOf(t *testing.T, what string, m map[string]any) float64 {
	t.Helper()
	v, ok := m["seq"].(float64)
	if !ok {
		t.Fatalf("%s: seq = %#v, want a number (have keys %v)", what, m["seq"], keysOf(m))
	}
	return v
}

// queueSeq returns the "seq" of GET /api/queue.
func (e *testEnv) queueSeq(t *testing.T) float64 {
	t.Helper()
	q := e.get(t, "/api/queue").want(t, http.StatusOK).object(t)
	return seqOf(t, "queue", q)
}

// docs/api.md "Queue": GET /api/queue carries "seq", the number of the last
// event the snapshot reflects (QueueView.Seq). A client drops events up to
// it. Every published event raises it.
func TestQueueSnapshotHasSeq(t *testing.T) {
	env := newEnv(t, envOpts{})
	id := env.addJobs(t, 1)[0]

	first := env.queueSeq(t)
	if first < 1 {
		t.Errorf("seq after adding a job = %v, want >= 1 (job.updated and status were published)", first)
	}
	if again := env.queueSeq(t); again != first {
		t.Errorf("seq changed from %v to %v with no event in between", first, again)
	}

	env.send(t, http.MethodPatch, "/api/queue/"+id, `{"paused":true}`).want(t, http.StatusOK)
	second := env.queueSeq(t)
	if second <= first {
		t.Errorf("seq after pausing a job = %v, want more than %v", second, first)
	}

	env.send(t, http.MethodPatch, "/api/queue", `{"paused":true}`).wantNoContent(t)
	if third := env.queueSeq(t); third <= second {
		t.Errorf("seq after the global pause = %v, want more than %v", third, second)
	}
}

// docs/api.md "Queue": the seq of GET /api/queue is the seq of an event the
// stream carried: an event the client sees after the snapshot and with a
// seq <= snapshot.seq is already part of the snapshot.
func TestQueueSeqMatchesStreamedEvents(t *testing.T) {
	env := newEnv(t, envOpts{})
	id := env.addJobs(t, 1)[0]
	c := env.openSSE(t)

	env.send(t, http.MethodPatch, "/api/queue/"+id, `{"paused":true}`).want(t, http.StatusOK)
	frame := c.next(t, "job.updated with state paused", 10*time.Second, func(f sseFrame) bool {
		return event("job.updated", id)(f) && f.object(t)["state"] == "paused"
	})
	jobSeq := seqOf(t, "job.updated", frame.object(t))
	// The status that follows the job event has the next number and carries
	// none itself.
	c.next(t, "status", 10*time.Second, func(f sseFrame) bool { return f.Event == "status" })
	if got := env.queueSeq(t); got != jobSeq+1 {
		t.Errorf("queue seq = %v after job.updated %v and its status, want %v", got, jobSeq, jobSeq+1)
	}
}

// docs/api.md "Events": job.updated carries all Job fields plus "seq", and
// seq grows between frames.
func TestEventsJobUpdatedHasSeq(t *testing.T) {
	env := newEnv(t, envOpts{})
	id := env.addJobs(t, 1)[0]
	c := env.openSSE(t)

	env.send(t, http.MethodPatch, "/api/queue/"+id, `{"paused":true}`).want(t, http.StatusOK)
	paused := c.next(t, "job.updated paused", 10*time.Second, func(f sseFrame) bool {
		return event("job.updated", id)(f) && f.object(t)["state"] == "paused"
	}).object(t)
	checkEventJobShape(t, "job.updated paused", paused)
	if got := str(t, "job.updated", paused, "id"); got != id {
		t.Errorf("id = %q, want %q", got, id)
	}

	env.send(t, http.MethodPatch, "/api/queue/"+id, `{"paused":false}`).want(t, http.StatusOK)
	resumed := c.next(t, "job.updated resumed", 10*time.Second, func(f sseFrame) bool {
		return event("job.updated", id)(f) && f.object(t)["state"] != "paused"
	}).object(t)
	checkEventJobShape(t, "job.updated resumed", resumed)
	if a, b := seqOf(t, "paused", paused), seqOf(t, "resumed", resumed); b <= a {
		t.Errorf("seq of the second job.updated = %v, want more than %v", b, a)
	}
	c.assertWellFormed(t)
}

// docs/api.md "Events": job.removed is {"id","seq"}, queue.paused is
// {"paused","seq"}; seq grows from frame to frame.
func TestEventsRemovedAndPausedHaveSeq(t *testing.T) {
	env := newEnv(t, envOpts{})
	id := env.addJobs(t, 1)[0]
	c := env.openSSE(t)

	env.send(t, http.MethodPatch, "/api/queue", `{"paused":true}`).wantNoContent(t)
	paused := c.next(t, "queue.paused", 10*time.Second, event("queue.paused", "")).object(t)
	assertKeys(t, "queue.paused data", paused, "paused", "seq")
	if !boolean(t, "queue.paused data", paused, "paused") {
		t.Error("paused = false, want true")
	}

	env.do(t, http.MethodDelete, "/api/queue/"+id, nil, nil).wantNoContent(t)
	removed := c.next(t, "job.removed", 10*time.Second, event("job.removed", id)).object(t)
	assertKeys(t, "job.removed data", removed, "id", "seq")
	if got := str(t, "job.removed data", removed, "id"); got != id {
		t.Errorf("id = %q, want %q", got, id)
	}
	if a, b := seqOf(t, "queue.paused", paused), seqOf(t, "job.removed", removed); b <= a {
		t.Errorf("seq of job.removed = %v, want more than the seq of the earlier queue.paused (%v)", b, a)
	}
}

// docs/api.md "Events": status, history.added and search.snapshot carry no
// seq (unchanged).
func TestEventsStatusHasNoSeq(t *testing.T) {
	env := newEnv(t, envOpts{})
	c := env.openSSE(t)

	env.send(t, http.MethodPatch, "/api/queue", `{"paused":true}`).wantNoContent(t)
	status := c.next(t, "status", 10*time.Second, func(f sseFrame) bool { return f.Event == "status" }).object(t)
	if _, ok := status["seq"]; ok {
		t.Errorf("status data has a seq (%v), want none", status["seq"])
	}
	assertKeys(t, "status data", status, statusKeys...)
}

// events.go eventData: queue.changed is a known data type; its wire form is
// {"seq":N}. The other mapped types carry their seq too, status does not.
func TestEventDataSeq(t *testing.T) {
	tests := []struct {
		name string
		ev   engine.Event
		want string
	}{
		{"queue.changed", engine.Event{Type: engine.EventQueueChanged, Data: engine.QueueChanged{}, Seq: 7}, `{"seq":7}`},
		{"queue.paused", engine.Event{Type: engine.EventQueuePaused, Data: engine.QueuePaused{Paused: true}, Seq: 8}, `{"paused":true,"seq":8}`},
		{"job.removed", engine.Event{Type: engine.EventJobRemoved, Data: engine.JobRemoved{ID: "abc"}, Seq: 9}, `{"id":"abc","seq":9}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := eventData(tt.ev)
			if err != nil {
				t.Fatalf("eventData: %v", err)
			}
			if string(got) != tt.want {
				t.Errorf("eventData = %s, want %s", got, tt.want)
			}
		})
	}

	t.Run("job.updated", func(t *testing.T) {
		got, err := eventData(engine.Event{
			Type: engine.EventJobUpdated,
			Data: engine.JobView{ID: "job-1", Name: "n", State: "queued", Position: 2, AddedAt: time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)},
			Seq:  11,
		})
		if err != nil {
			t.Fatalf("eventData: %v", err)
		}
		m := decodeObject(t, got)
		checkEventJobShape(t, "job.updated", m)
		if m["id"] != "job-1" || m["seq"] != float64(11) || m["position"] != float64(2) {
			t.Errorf("job.updated data = %s, want id job-1, position 2, seq 11", got)
		}
	})

	t.Run("status has no seq", func(t *testing.T) {
		got, err := eventData(engine.Event{Type: engine.EventStatus, Data: engine.StatusView{}, Seq: 12})
		if err != nil {
			t.Fatalf("eventData: %v", err)
		}
		if m := decodeObject(t, got); m["seq"] != nil {
			t.Errorf("status data has seq %v, want none", m["seq"])
		}
	})
}

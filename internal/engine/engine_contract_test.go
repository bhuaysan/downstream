package engine_test

// Tests that pin parts of the docs/api.md contract the engine implements:
// the job naming order (commands.go AddRequest), the state of a
// downloading job while the whole queue is paused, and the data of
// job.updated events.

import (
	"encoding/xml"
	"fmt"
	"strings"
	"testing"
	"time"

	"downstream/internal/engine"
	"downstream/internal/nntp/nntptest"
	"downstream/internal/nzb"
	"downstream/internal/store"
)

// e2eNZBWithMeta is e2eNZB with the given <meta type="..."> entries in
// the head, in order.
func e2eNZBWithMeta(t *testing.T, meta [][2]string, files ...e2eFile) []byte {
	t.Helper()
	var doc e2eXMLNZB
	if err := xml.Unmarshal(e2eNZB(t, "", files...), &doc); err != nil {
		t.Fatalf("parse merged NZB: %v", err)
	}
	doc.Xmlns = e2eNamespace
	if len(meta) > 0 {
		doc.Head = &e2eXMLHead{}
		for _, m := range meta {
			doc.Head.Meta = append(doc.Head.Meta, e2eXMLMeta{Type: m[0], Value: m[1]})
		}
	}
	out, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatalf("marshal NZB: %v", err)
	}
	return append([]byte(xml.Header), out...)
}

// commands.go AddRequest.Name and docs/api.md "Queue": an explicit Name
// wins; else <meta type="name">, else FileName, else <meta type="title">,
// else the first file name. The job dir starts with the sanitized name.
func TestE2EJobNamingOrder(t *testing.T) {
	env := e2eNewEnv(t)
	first := e2eNewFile("first.bin", 1_000, 10_000, 801)
	second := e2eNewFile("second.bin", 1_000, 10_000, 802)
	both := [][2]string{{"title", "Meta Title"}, {"name", "Meta Name"}}
	tests := []struct {
		name     string
		meta     [][2]string
		req      engine.AddRequest
		wantName string
	}{
		{
			name:     "explicit name wins over everything",
			meta:     both,
			req:      engine.AddRequest{Name: "Explicit", FileName: "From.File"},
			wantName: "Explicit",
		},
		{
			name:     "meta name before the file name",
			meta:     both,
			req:      engine.AddRequest{FileName: "From.File"},
			wantName: "Meta Name",
		},
		{
			name:     "file name before the title",
			meta:     [][2]string{{"title", "Meta Title"}},
			req:      engine.AddRequest{FileName: "From.File"},
			wantName: "From.File",
		},
		{
			name:     "title without a file name",
			meta:     [][2]string{{"title", "Meta Title"}},
			wantName: "Meta Title",
		},
		{
			name:     "first file name without any of them",
			wantName: "first.bin",
		},
		{
			name:     "meta name is sanitized for the dir",
			meta:     [][2]string{{"name", "../Up/Name"}},
			req:      engine.AddRequest{FileName: "From.File"},
			wantName: "../Up/Name",
		},
	}
	eng := env.newEngine(nil)
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := tc.req
			req.Data = e2eNZBWithMeta(t, tc.meta, first, second)
			v := e2eAdd(t, eng, req)
			if v.Name != tc.wantName {
				t.Errorf("Name = %q, want %q", v.Name, tc.wantName)
			}
			j := env.job(t, v.ID)
			if j.Name != tc.wantName {
				t.Errorf("stored Name = %q, want %q", j.Name, tc.wantName)
			}
			if prefix := nzb.SanitizeFileName(tc.wantName) + "."; !strings.HasPrefix(j.Dir, prefix) {
				t.Errorf("Dir = %q, want it to start with %q", j.Dir, prefix)
			}
		})
	}
}

// docs/api.md "Queue": while the whole queue is paused, a job that was
// downloading keeps state "downloading" with speed 0 (the UI shows
// "Waiting"), in Queue() and in job.updated events.
func TestE2EGlobalPauseKeepsDownloadingState(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for the speed to drop to 0")
	}
	env := e2eNewEnv(t)
	a := e2eNewFile("data.bin", 480_000, 8_000, 811)
	srv := e2eFakeServer(t, nntptest.Config{Delay: 20 * time.Millisecond}, a)
	env.addServer(t, srv, "Primary", 0, 2)

	r := env.start(t)
	evs := e2eSubscribe(t, r.eng, nil)
	v := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "waiting", a)})
	env.waitState(t, r, v.ID, store.StateDownloading, e2eWaitTimeout)
	e2eWaitBodies(t, r, srv, 10)

	e2eMust(t, r, "SetPaused(true)", func() error { return r.eng.SetPaused(t.Context(), true) })
	pausedAt := len(evs.snapshot())
	e2eWaitStable(t, r, srv, 500*time.Millisecond)

	queued := func() engine.JobView {
		t.Helper()
		for _, j := range e2eQueue(t, r).Jobs {
			if j.ID == v.ID {
				return j
			}
		}
		t.Fatalf("job %s is not in Queue()", v.ID)
		return engine.JobView{}
	}
	e2eWait(t, r, 10*time.Second, "the paused job's speed to drop to 0", func() (bool, string) {
		j := queued()
		if j.State != store.StateDownloading {
			t.Fatalf("Queue() shows state %q while the queue is paused, want downloading", j.State)
		}
		return j.Speed == 0, fmt.Sprintf("speed %d", j.Speed)
	})
	if j := env.job(t, v.ID); j.State != store.StateDownloading {
		t.Errorf("stored state while the queue is paused = %q, want downloading", j.State)
	}

	// The events published since the pause agree, and one shows speed 0.
	e2eWait(t, r, 5*time.Second, "a job.updated with speed 0 after the pause", func() (bool, string) {
		found := false
		for _, ev := range evs.snapshot()[pausedAt:] {
			jv, ok := ev.Data.(engine.JobView)
			if ev.Type != engine.EventJobUpdated || !ok || jv.ID != v.ID {
				continue
			}
			if jv.State != store.StateDownloading {
				t.Fatalf("job.updated with state %q while the queue is paused, want downloading", jv.State)
			}
			found = found || jv.Speed == 0
		}
		return found, "no job.updated with speed 0 yet"
	})

	e2eMust(t, r, "SetPaused(false)", func() error { return r.eng.SetPaused(t.Context(), false) })
	env.waitCompleted(t, r, v.ID)
	env.assertFile(t, v.ID, a)
}

// docs/api.md "Events": job.updated carries the Job only; in the engine
// that is always an engine.JobView value.
func TestE2EJobUpdatedCarriesJobView(t *testing.T) {
	env := e2eNewEnv(t)
	a := e2eNewFile("a.bin", 120_000, 8_000, 821)
	b := e2eNewFile("b.bin", 40_000, 8_000, 822)
	srv := e2eFakeServer(t, nntptest.Config{Delay: 5 * time.Millisecond}, a, b)
	env.addServer(t, srv, "Primary", 0, 2)

	r := env.start(t)
	evs := e2eSubscribe(t, r.eng, func(ev engine.Event) {
		if ev.Type != engine.EventJobUpdated {
			return
		}
		if _, ok := ev.Data.(engine.JobView); !ok {
			t.Errorf("job.updated carries %T, want engine.JobView", ev.Data)
		}
	})
	// New jobs, a move, a category change, pause and resume, progress
	// and the end of both downloads.
	e2eMust(t, r, "SetPaused(true)", func() error { return r.eng.SetPaused(t.Context(), true) })
	ja := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "A", a)})
	jb := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "B", b)})
	e2eMust(t, r, "MoveJob", func() error { return r.eng.MoveJob(t.Context(), jb.ID, 0) })
	e2eMust(t, r, "SetJobCategory", func() error { return r.eng.SetJobCategory(t.Context(), ja.ID, "Default") })
	e2eMust(t, r, "PauseJob", func() error { return r.eng.PauseJob(t.Context(), ja.ID) })
	e2eMust(t, r, "ResumeJob", func() error { return r.eng.ResumeJob(t.Context(), ja.ID) })
	e2eMust(t, r, "SetPaused(false)", func() error { return r.eng.SetPaused(t.Context(), false) })
	env.waitCompleted(t, r, ja.ID)
	env.waitCompleted(t, r, jb.ID)
	evs.waitFor(t, r, "job.removed for A", e2eJobRemoved(ja.ID))
	evs.waitFor(t, r, "job.removed for B", e2eJobRemoved(jb.ID))
	if n := evs.count(func(ev engine.Event) bool { return ev.Type == engine.EventJobUpdated }); n == 0 {
		t.Error("no job.updated event was published")
	}
}

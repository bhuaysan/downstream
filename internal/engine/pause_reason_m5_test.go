package engine_test

// M5 T3, C3 (docs/ui-integration.md "Contract gaps", docs/api.md "Health and
// status", "Queue"): when the engine pauses a job itself because its files
// changed on disk (recovery.go distrust), the job gets a PausedReason and
// Status().Warnings gets one WarnJobPaused warning for it. Resuming or
// removing the job clears both. A job the user paused has neither.

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"downstream/internal/engine"
	"downstream/internal/nntp/nntptest"
	"downstream/internal/store"
)

const (
	// m5FolderReason is JobView.PausedReason of a job whose folder was
	// removed while it was downloading.
	m5FolderReason = "The folder of this job was removed from the disk."
)

func m5FolderWarning(name string) string {
	return name + " was paused: its folder was removed from the disk."
}

func m5FilesWarning(name string) string {
	return name + " was paused: its files on disk changed or could not be saved."
}

// m5JobPausedWarnings returns the job-paused warnings of a status.
func m5JobPausedWarnings(s engine.StatusView) []engine.Warning {
	var out []engine.Warning
	for _, w := range s.Warnings {
		if w.Kind == engine.WarnJobPaused {
			out = append(out, w)
		}
	}
	return out
}

// m5PausedJob is a job that is downloading slowly from a server with a
// delay, so a test can change its files while it is in flight.
type m5PausedJob struct {
	id    string
	name  string
	first e2eFile
}

// m5AddSlowJob adds a job of one big file and waits until the file exists
// on disk and the job still has most of its segments to fetch.
func m5AddSlowJob(t *testing.T, env *e2eEnv, r *e2eRun, title string, first e2eFile) m5PausedJob {
	t.Helper()
	added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, title, first)})
	if added.Name == "" {
		t.Fatalf("AddNZB returned a job without a name")
	}
	path := env.filePath(t, added.ID, first.Name)
	e2eWait(t, r, e2eWaitTimeout, "the file of "+title+" to be created", func() (bool, string) {
		_, err := os.Stat(path)
		return err == nil, fmt.Sprintf("stat: %v", err)
	})
	if j := env.job(t, added.ID); e2eTerminal(j.State) {
		t.Fatalf("job %s ended %q before its files could be changed; the test needs it in flight", title, j.State)
	}
	return m5PausedJob{id: added.ID, name: added.Name, first: first}
}

// m5Events waits for events that happened after index from.
type m5Events struct {
	*e2eEvents
}

// after returns the events recorded from index from on.
func (e m5Events) after(from int) []engine.Event {
	list := e.snapshot()
	if from > len(list) {
		return nil
	}
	return list[from:]
}

// waitAfter waits for an event from index from on that matches pred.
func (e m5Events) waitAfter(t *testing.T, r *e2eRun, from int, what string, pred func(engine.Event) bool) engine.Event {
	t.Helper()
	var found engine.Event
	e2eWait(t, r, 10*time.Second, "event "+what, func() (bool, string) {
		list := e.after(from)
		for _, ev := range list {
			if pred(ev) {
				found = ev
				return true, ""
			}
		}
		return false, fmt.Sprintf("%d events since the mark", len(list))
	})
	return found
}

func m5JobUpdated(id string, pred func(engine.JobView) bool) func(engine.Event) bool {
	return func(ev engine.Event) bool {
		v, ok := ev.Data.(engine.JobView)
		return ev.Type == engine.EventJobUpdated && ok && v.ID == id && pred(v)
	}
}

func m5Status(pred func(engine.StatusView) bool) func(engine.Event) bool {
	return func(ev engine.Event) bool {
		v, ok := ev.Data.(engine.StatusView)
		return ev.Type == engine.EventStatus && ok && pred(v)
	}
}

func m5HasJobWarning(s engine.StatusView, id string) bool {
	return slices.ContainsFunc(s.Warnings, func(w engine.Warning) bool {
		return w.Kind == engine.WarnJobPaused && w.JobID == id
	})
}

// m5Reason returns the PausedReason of a job in the engine's queue view.
func m5Reason(t *testing.T, r *e2eRun, id string) string {
	t.Helper()
	for _, j := range e2eQueue(t, r).Jobs {
		if j.ID == id {
			return j.PausedReason
		}
	}
	t.Fatalf("job %s is not in the queue", id)
	return ""
}

// recovery.go distrust: a job whose folder was removed while it downloads
// is paused with PausedReason and one job-paused warning (message
// "<name> was paused: its folder was removed from the disk."). The events
// carry both. ResumeJob clears both, and the job completes.
func TestE2EFolderRemovedSetsPausedReasonAndWarning(t *testing.T) {
	env := e2eNewEnv(t)
	first := e2eNewFile("first.bin", 400_000, 8_000, 1301)
	srv := e2eFakeServer(t, nntptest.Config{Delay: 15 * time.Millisecond}, first)
	env.addServer(t, srv, "Primary", 0, 2)
	r := env.start(t)
	evs := m5Events{e2eSubscribe(t, r.eng, nil)}

	job := m5AddSlowJob(t, env, r, "vanishing", first)
	if e2eBodies(srv) >= first.segments() {
		t.Fatal("the file was finished before the folder could be removed; the test needs it in progress")
	}
	if err := os.RemoveAll(env.jobDir(t, job.id)); err != nil {
		t.Fatalf("remove the job folder: %v", err)
	}
	env.waitState(t, r, job.id, store.StatePaused, e2eWaitTimeout)

	// Events: job.updated carries the reason, status carries the warning.
	pausedEv := evs.waitFor(t, r, "job.updated of the paused job with its reason",
		m5JobUpdated(job.id, func(v engine.JobView) bool { return v.State == store.StatePaused && v.PausedReason != "" }))
	if got := pausedEv.Data.(engine.JobView).PausedReason; got != m5FolderReason {
		t.Errorf("job.updated PausedReason = %q, want %q", got, m5FolderReason)
	}
	evs.waitFor(t, r, "status with the job-paused warning", m5Status(func(s engine.StatusView) bool { return m5HasJobWarning(s, job.id) }))

	// Queue and detail views.
	if got := m5Reason(t, r, job.id); got != m5FolderReason {
		t.Errorf("Queue PausedReason = %q, want %q", got, m5FolderReason)
	}
	if got := e2eDetail(t, r, job.id).Job.PausedReason; got != m5FolderReason {
		t.Errorf("Job detail PausedReason = %q, want %q", got, m5FolderReason)
	}
	// Status: exactly one warning for the job.
	warns := m5JobPausedWarnings(r.eng.Status())
	if len(warns) != 1 {
		t.Fatalf("job-paused warnings = %+v, want exactly one", warns)
	}
	if w := warns[0]; w.JobID != job.id || w.Message != m5FolderWarning(job.name) || w.ServerID != "" {
		t.Errorf("warning = %+v, want JobID %s, ServerID empty, message %q", w, job.id, m5FolderWarning(job.name))
	}

	// ResumeJob clears the reason and the warning, in the views and in the
	// events.
	mark := len(evs.snapshot())
	e2eResume(t, r, job.id)
	if got := m5Reason(t, r, job.id); got != "" {
		t.Errorf("Queue PausedReason after ResumeJob = %q, want empty", got)
	}
	if got := e2eDetail(t, r, job.id).Job.PausedReason; got != "" {
		t.Errorf("Job detail PausedReason after ResumeJob = %q, want empty", got)
	}
	if warns := m5JobPausedWarnings(r.eng.Status()); len(warns) != 0 {
		t.Errorf("job-paused warnings after ResumeJob = %+v, want none", warns)
	}
	evs.waitAfter(t, r, mark, "job.updated without a reason after the resume",
		m5JobUpdated(job.id, func(v engine.JobView) bool { return v.PausedReason == "" }))
	evs.waitAfter(t, r, mark, "status without the warning after the resume",
		m5Status(func(s engine.StatusView) bool { return !m5HasJobWarning(s, job.id) }))
	for _, ev := range evs.after(mark) {
		if v, ok := ev.Data.(engine.JobView); ok && ev.Type == engine.EventJobUpdated && v.ID == job.id && v.PausedReason != "" {
			t.Errorf("job.updated after ResumeJob still has PausedReason %q (state %q)", v.PausedReason, v.State)
		}
		if s, ok := ev.Data.(engine.StatusView); ok && ev.Type == engine.EventStatus && m5HasJobWarning(s, job.id) {
			t.Errorf("status event after ResumeJob still has the job-paused warning")
		}
	}

	env.waitCompleted(t, r, job.id)
	env.assertFile(t, job.id, first)
	if warns := m5JobPausedWarnings(r.eng.Status()); len(warns) != 0 {
		t.Errorf("job-paused warnings after the job completed = %+v, want none", warns)
	}
}

// recovery.go distrust: every other cause (here one file of the job is
// removed while the folder stays) gives the sentence the engine logs as the
// PausedReason, and the generic warning text.
func TestE2EFileRemovedSetsPausedReasonAndWarning(t *testing.T) {
	env := e2eNewEnv(t)
	first := e2eNewFile("first.bin", 400_000, 8_000, 1311)
	srv := e2eFakeServer(t, nntptest.Config{Delay: 15 * time.Millisecond}, first)
	env.addServer(t, srv, "Primary", 0, 2)
	r := env.start(t)

	job := m5AddSlowJob(t, env, r, "lost-file", first)
	if err := os.Remove(env.filePath(t, job.id, first.Name)); err != nil {
		t.Fatalf("remove the file: %v", err)
	}
	e2eWaitPausedForReset(t, env, r, job.id)

	reason := m5Reason(t, r, job.id)
	switch {
	case reason == "":
		t.Fatal("PausedReason is empty for a job the engine paused")
	case reason == m5FolderReason:
		t.Errorf("PausedReason = %q although the folder still exists", reason)
	case !strings.HasSuffix(reason, "."):
		t.Errorf("PausedReason = %q, want a sentence that ends with a full stop", reason)
	}
	// The reason is the sentence the engine writes to the job log.
	var logged bool
	for _, l := range e2eDetail(t, r, job.id).Log {
		if l.Level == "warn" && strings.Contains(l.Message, reason) {
			logged = true
		}
	}
	if !logged {
		t.Errorf("no warning in the job log contains the PausedReason %q: %+v", reason, e2eDetail(t, r, job.id).Log)
	}
	if got := e2eDetail(t, r, job.id).Job.PausedReason; got != reason {
		t.Errorf("Job detail PausedReason = %q, want %q", got, reason)
	}
	warns := m5JobPausedWarnings(r.eng.Status())
	if len(warns) != 1 {
		t.Fatalf("job-paused warnings = %+v, want exactly one", warns)
	}
	if w := warns[0]; w.JobID != job.id || w.Message != m5FilesWarning(job.name) {
		t.Errorf("warning = %+v, want JobID %s and message %q", w, job.id, m5FilesWarning(job.name))
	}

	e2eResume(t, r, job.id)
	if got := m5Reason(t, r, job.id); got != "" {
		t.Errorf("PausedReason after ResumeJob = %q, want empty", got)
	}
	if warns := m5JobPausedWarnings(r.eng.Status()); len(warns) != 0 {
		t.Errorf("job-paused warnings after ResumeJob = %+v, want none", warns)
	}
	env.waitCompleted(t, r, job.id)
	env.assertFile(t, job.id, first)
}

// docs/api.md "Status": one job-paused warning per job the engine paused.
// Two jobs lose their folders; each has its own warning and reason, and
// resuming one leaves the other's.
func TestE2EOneWarningPerPausedJob(t *testing.T) {
	env := e2eNewEnv(t)
	fa := e2eNewFile("a.bin", 400_000, 8_000, 1321)
	fb := e2eNewFile("b.bin", 400_000, 8_000, 1322)
	srv := e2eFakeServer(t, nntptest.Config{Delay: 15 * time.Millisecond}, fa, fb)
	env.addServer(t, srv, "Primary", 0, 2)
	r := env.start(t)

	a := m5AddSlowJob(t, env, r, "first-job", fa)
	if err := os.RemoveAll(env.jobDir(t, a.id)); err != nil {
		t.Fatalf("remove the folder of A: %v", err)
	}
	env.waitState(t, r, a.id, store.StatePaused, e2eWaitTimeout)
	// The queue goes on with B.
	b := m5AddSlowJob(t, env, r, "second-job", fb)
	if err := os.RemoveAll(env.jobDir(t, b.id)); err != nil {
		t.Fatalf("remove the folder of B: %v", err)
	}
	env.waitState(t, r, b.id, store.StatePaused, e2eWaitTimeout)

	warns := m5JobPausedWarnings(r.eng.Status())
	got := map[string]string{}
	for _, w := range warns {
		got[w.JobID] = w.Message
	}
	want := map[string]string{a.id: m5FolderWarning(a.name), b.id: m5FolderWarning(b.name)}
	if len(warns) != 2 || got[a.id] != want[a.id] || got[b.id] != want[b.id] {
		t.Errorf("job-paused warnings = %+v, want one per job: %v", warns, want)
	}
	for _, id := range []string{a.id, b.id} {
		if reason := m5Reason(t, r, id); reason != m5FolderReason {
			t.Errorf("PausedReason of %s = %q, want %q", id, reason, m5FolderReason)
		}
	}

	e2eResume(t, r, a.id)
	warns = m5JobPausedWarnings(r.eng.Status())
	if len(warns) != 1 || warns[0].JobID != b.id {
		t.Errorf("job-paused warnings after resuming A = %+v, want only B's", warns)
	}
	if got := m5Reason(t, r, a.id); got != "" {
		t.Errorf("PausedReason of A after ResumeJob = %q, want empty", got)
	}
	if got := m5Reason(t, r, b.id); got != m5FolderReason {
		t.Errorf("PausedReason of B after A was resumed = %q, want %q", got, m5FolderReason)
	}
}

// docs/api.md "Status": "Removing the job removes the warning."
func TestE2EDeleteJobRemovesPausedWarning(t *testing.T) {
	env := e2eNewEnv(t)
	first := e2eNewFile("first.bin", 400_000, 8_000, 1331)
	srv := e2eFakeServer(t, nntptest.Config{Delay: 15 * time.Millisecond}, first)
	env.addServer(t, srv, "Primary", 0, 2)
	r := env.start(t)
	evs := m5Events{e2eSubscribe(t, r.eng, nil)}

	job := m5AddSlowJob(t, env, r, "to-delete", first)
	if err := os.RemoveAll(env.jobDir(t, job.id)); err != nil {
		t.Fatalf("remove the job folder: %v", err)
	}
	env.waitState(t, r, job.id, store.StatePaused, e2eWaitTimeout)
	if warns := m5JobPausedWarnings(r.eng.Status()); len(warns) != 1 {
		t.Fatalf("job-paused warnings = %+v, want one before the delete", warns)
	}

	mark := len(evs.snapshot())
	e2eMust(t, r, "DeleteJob", func() error { return r.eng.DeleteJob(t.Context(), job.id, false) })
	if warns := m5JobPausedWarnings(r.eng.Status()); len(warns) != 0 {
		t.Errorf("job-paused warnings after DeleteJob = %+v, want none", warns)
	}
	// The status bar learns of it: a status event without the warning.
	evs.waitAfter(t, r, mark, "status without the warning after the delete",
		m5Status(func(s engine.StatusView) bool { return !m5HasJobWarning(s, job.id) }))
}

// docs/api.md "Status": a job the user paused has no reason and no
// job-paused warning, whether the user paused the job or the whole queue.
func TestE2EUserPauseHasNoReasonAndNoWarning(t *testing.T) {
	env := e2eNewEnv(t)
	a := e2eNewFile("a.bin", 20_000, 4_000, 1341)
	b := e2eNewFile("b.bin", 20_000, 4_000, 1342)
	r := env.start(t)
	idA := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "added-paused", a), Paused: true}).ID
	idB := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "paused-later", b)}).ID
	e2eMust(t, r, "PauseJob", func() error { return r.eng.PauseJob(t.Context(), idB) })
	e2eMust(t, r, "SetPaused", func() error { return r.eng.SetPaused(t.Context(), true) })

	for _, id := range []string{idA, idB} {
		if got := m5Reason(t, r, id); got != "" {
			t.Errorf("PausedReason of user-paused job %s = %q, want empty", id, got)
		}
		if got := e2eDetail(t, r, id).Job.PausedReason; got != "" {
			t.Errorf("Job detail PausedReason of user-paused job %s = %q, want empty", id, got)
		}
	}
	if warns := m5JobPausedWarnings(r.eng.Status()); len(warns) != 0 {
		t.Errorf("job-paused warnings for user-paused jobs = %+v, want none", warns)
	}
	e2eResume(t, r, idA)
	if got := m5Reason(t, r, idA); got != "" {
		t.Errorf("PausedReason after resuming a user-paused job = %q, want empty", got)
	}
}

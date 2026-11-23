package store_test

import (
	"testing"
)

// jobs.go: NewJob.ID "" lets CreateJob generate one; a non-empty ID is used
// as given (the engine sets it because the job dir contains it).
func TestCreateJobGivenID(t *testing.T) {
	st := openTestStore(t)
	const id = "abc123def456abc123def456abc123de"

	in := newJobInput("with-id")
	in.ID = id
	got, err := st.CreateJob(t.Context(), in)
	if err != nil {
		t.Fatalf("CreateJob: %v", err)
	}
	if got.ID != id {
		t.Fatalf("CreateJob returned ID %q, want %q", got.ID, id)
	}
	if stored := mustJob(t, st, id); stored.Name != "with-id" || stored.ID != id {
		t.Errorf("Job(%q) = %+v", id, stored)
	}
	q, err := st.Queue(t.Context())
	if err != nil {
		t.Fatalf("Queue: %v", err)
	}
	if len(q) != 1 || q[0].ID != id {
		t.Errorf("Queue() = %+v, want the job with ID %q", q, id)
	}
	if files := jobFiles(t, st, id); len(files) != len(in.Files) {
		t.Errorf("JobFiles(%q) returned %d files, want %d", id, len(files), len(in.Files))
	}
	if nzb, err := st.JobNZB(t.Context(), id); err != nil || string(nzb) != string(in.NZB) {
		t.Errorf("JobNZB(%q) = %q, %v; want the stored NZB", id, nzb, err)
	}
}

func TestCreateJobEmptyIDGenerates(t *testing.T) {
	st := openTestStore(t)
	seen := map[string]bool{}
	for range 10 {
		in := newJobInput("generated")
		in.ID = ""
		j, err := st.CreateJob(t.Context(), in)
		if err != nil {
			t.Fatalf("CreateJob: %v", err)
		}
		if j.ID == "" || seen[j.ID] {
			t.Fatalf("generated id %q is empty or reused", j.ID)
		}
		seen[j.ID] = true
	}
}

func TestCreateJobDuplicateIDFails(t *testing.T) {
	st, path := openTestStorePath(t)
	raw := openRaw(t, path)

	first := newJobInput("first")
	first.ID = "dup-id"
	if _, err := st.CreateJob(t.Context(), first); err != nil {
		t.Fatalf("first CreateJob: %v", err)
	}
	second := newJobInput("second")
	second.ID = "dup-id"
	if _, err := st.CreateJob(t.Context(), second); err == nil {
		t.Fatal("CreateJob with an existing ID succeeded, want an error")
	}

	// Nothing of the failed call is stored.
	for table, want := range map[string]int{"jobs": 1, "job_files": 2, "segments_done": 2} {
		if n := rawCount(t, raw, "SELECT COUNT(*) FROM "+table); n != want {
			t.Errorf("%s has %d rows after the failed CreateJob, want %d", table, n, want)
		}
	}
	wantNames(t, st, "first")
	if got := mustJob(t, st, "dup-id"); got.Name != "first" {
		t.Errorf("job dup-id was changed: %+v", got)
	}

	// The failed call did not use up a queue position.
	if j := createJob(t, st, "third"); j.Position != 1 {
		t.Errorf("Position of the next job = %d, want 1", j.Position)
	}
}

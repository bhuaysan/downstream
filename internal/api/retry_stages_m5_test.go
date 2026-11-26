package api

// M5 T3, C4 (docs/api.md "History", docs/ui-integration.md C4): every
// HistoryItem and JobDetail carries retryStages, computed by the daemon; a
// retry with a stage that is not listed is 409 and changes nothing.

import (
	"bytes"
	"net/http"
	"slices"
	"testing"

	"downstream/internal/nntp/nntptest"
	"downstream/internal/store"
)

// m5Stages returns the strings of the retryStages array of m. null or a
// missing key is reported (an empty list is [], never null) and gives nil.
func m5Stages(t *testing.T, what string, m map[string]any) []string {
	t.Helper()
	raw, ok := m["retryStages"].([]any)
	if !ok {
		t.Errorf("%s.retryStages = %#v, want an array (an empty array, not null)", what, m["retryStages"])
		return nil
	}
	out := []string{}
	for _, v := range raw {
		s, ok := v.(string)
		if !ok {
			t.Errorf("%s.retryStages has the non-string value %#v", what, v)
			return nil
		}
		out = append(out, s)
	}
	return out
}

// m5Seed creates a job through the store and finishes it. A failed job
// fails in failedStage; damaged sets the damaged counter of its file.
// seedHistory cannot do either, so the job is built here.
func (e *testEnv) m5Seed(t *testing.T, name string, status, failedStage store.JobState, damaged bool) store.Job {
	t.Helper()
	j, err := e.st.CreateJob(t.Context(), store.NewJob{
		Name: name, Dir: name + ".dir", Source: store.SourceUpload,
		NZB:   []byte("<nzb>" + name + "</nzb>"),
		Files: []store.NewJobFile{{Name: "a.rar", Kind: "rar", Segments: 4, SizeBytes: 4000}},
	})
	if err != nil {
		t.Fatalf("store.CreateJob(%q): %v", name, err)
	}
	if damaged {
		files, err := e.st.JobFiles(t.Context(), j.ID)
		if err != nil || len(files) != 1 {
			t.Fatalf("store.JobFiles(%q) = %v, %v", name, files, err)
		}
		f := files[0]
		if err := e.st.SaveProgress(t.Context(), store.Progress{Files: []store.FileProgress{{
			FileID: f.ID, FileSize: f.FileSize, Done: f.Done, Missing: f.Missing, Damaged: 2, Complete: f.Complete,
		}}}); err != nil {
			t.Fatalf("store.SaveProgress(%q): %v", name, err)
		}
	}
	h := store.HistoryEntry{
		JobID: j.ID, Name: j.Name, Category: j.Category, Status: status,
		SizeBytes: 4000, FinishedAt: histBase, Duration: 0,
	}
	if status == store.StateFailed {
		h.FailureReason = "It failed."
		h.FailedStage = failedStage
	} else {
		h.OutputPath = "/data/complete/" + name
	}
	if err := e.st.FinishJob(t.Context(), h); err != nil {
		t.Fatalf("store.FinishJob(%q): %v", name, err)
	}
	return j
}

// docs/api.md "History": "`retryStages` lists the retries that can help, in
// order (download, repair, extract); empty for completed jobs. `download` is
// left out when the job has damaged articles and failed before extracting."
// The same value is on GET /api/history and GET /api/jobs/{id}.
func TestRetryStagesOnHistoryAndJobDetail(t *testing.T) {
	d, r, x := "download", "repair", "extract"
	tests := []struct {
		name    string
		status  store.JobState
		failed  store.JobState
		damaged bool
		want    []string
	}{
		{name: "completed", status: store.StateCompleted, want: []string{}},
		{name: "completed with damaged articles", status: store.StateCompleted, damaged: true, want: []string{}},
		{name: "failed, no stage recorded", status: store.StateFailed, failed: "", want: []string{d}},
		{name: "failed in downloading", status: store.StateFailed, failed: store.StateDownloading, want: []string{d}},
		{name: "damaged, failed in downloading", status: store.StateFailed, failed: store.StateDownloading, damaged: true, want: []string{}},
		{name: "failed in verifying", status: store.StateFailed, failed: store.StateVerifying, want: []string{d, r}},
		{name: "damaged, failed in verifying", status: store.StateFailed, failed: store.StateVerifying, damaged: true, want: []string{r}},
		{name: "failed in repairing", status: store.StateFailed, failed: store.StateRepairing, want: []string{d, r}},
		{name: "damaged, failed in repairing", status: store.StateFailed, failed: store.StateRepairing, damaged: true, want: []string{r}},
		{name: "failed in extracting", status: store.StateFailed, failed: store.StateExtracting, want: []string{d, r, x}},
		{name: "damaged, failed in extracting", status: store.StateFailed, failed: store.StateExtracting, damaged: true, want: []string{d, r, x}},
		{name: "failed in cleaning", status: store.StateFailed, failed: store.StateCleaning, want: []string{d, r, x}},
		{name: "damaged, failed in cleaning", status: store.StateFailed, failed: store.StateCleaning, damaged: true, want: []string{d, r, x}},
	}
	env := newEnv(t, envOpts{notRunning: true})
	ids := make([]string, len(tests))
	for i, tt := range tests {
		ids[i] = env.m5Seed(t, "job-"+string(rune('a'+i)), tt.status, tt.failed, tt.damaged).ID
	}
	page := env.history(t, "limit=200")
	byID := map[string]map[string]any{}
	for _, it := range page.Items {
		byID[it["id"].(string)] = it
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			item := byID[ids[i]]
			if item == nil {
				t.Fatalf("job %s is not in GET /api/history", ids[i])
			}
			if got := m5Stages(t, "history item", item); !slices.Equal(got, tt.want) {
				t.Errorf("history item retryStages = %v, want %v", got, tt.want)
			}
		})
	}
	for i, tt := range tests {
		t.Run("detail: "+tt.name, func(t *testing.T) {
			d := env.get(t, "/api/jobs/"+ids[i]).want(t, http.StatusOK).object(t)
			if got := m5Stages(t, "job detail", d); !slices.Equal(got, tt.want) {
				t.Errorf("job detail retryStages = %v, want %v", got, tt.want)
			}
		})
	}
}

// docs/api.md "History": a job that is not finished has no retries: the
// detail of a queued or paused job has retryStages [] (an empty array).
func TestRetryStagesOfQueuedJobIsEmptyArray(t *testing.T) {
	env := newEnv(t, envOpts{})
	queued := env.addJob(t, "queued", mustNZB(t, "queued", 91), false).ID
	paused := env.addJob(t, "paused", mustNZB(t, "paused", 92), true).ID
	for _, id := range []string{queued, paused} {
		d := env.get(t, "/api/jobs/"+id).want(t, http.StatusOK).object(t)
		if got := m5Stages(t, "job detail", d); len(got) != 0 {
			t.Errorf("retryStages of queued job %s = %v, want []", id, got)
		}
		if bytes.Contains(env.get(t, "/api/jobs/"+id).Body, []byte(`"retryStages":null`)) {
			t.Errorf("retryStages of job %s is null, want []", id)
		}
	}
}

// docs/api.md "Events": history.added carries a HistoryItem, so it carries
// retryStages as well: [] for a completed job, ["download"] for a job the
// engine failed in downloading (no article delivered).
func TestHistoryAddedEventCarriesRetryStages(t *testing.T) {
	tests := []struct {
		name  string
		serve bool
		want  []string
	}{
		{name: "completed", serve: true, want: []string{}},
		{name: "failed in downloading", serve: false, want: []string{"download"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{})
			f := newTestFile("event.bin", 8192, 2048, 93)
			env.fakeServer(t, "Primary", tt.serve, f)
			c := env.openSSE(t)
			id := env.addJob(t, "Event.Release", buildNZB(t, "", f), false).ID

			h := c.next(t, "history.added", waitTimeout, event("history.added", id)).object(t)
			if got := m5Stages(t, "history.added", h); !slices.Equal(got, tt.want) {
				t.Errorf("history.added retryStages = %v, want %v", got, tt.want)
			}
		})
	}
}

// m5BreakCRC returns body with its pcrc32 value changed, so the engine
// writes the part and counts it as damaged (yenc.md "Validation").
func m5BreakCRC(t *testing.T, body []byte) []byte {
	t.Helper()
	const key = "pcrc32="
	i := bytes.LastIndex(body, []byte(key))
	if i < 0 || i+len(key)+8 > len(body) {
		t.Fatalf("no pcrc32 in the article body")
	}
	out := bytes.Clone(body)
	v := out[i+len(key) : i+len(key)+8]
	for j := range v {
		if v[j] == '0' {
			v[j] = '1'
		} else {
			v[j] = '0'
		}
	}
	return out
}

// m5RetryJob is one job of TestRetryOfDamagedJobs.
type m5RetryJob struct {
	name    string
	failAt  store.JobState
	damaged bool
	// wantStages is retryStages of the failed job.
	wantStages []string
	// refused are the request bodies that must give 409.
	refused []any
	// accepted is the body of the retry that works, and the state the
	// retried job is in right after it.
	accepted      any
	acceptedState string
	acceptedStart store.JobState
}

// docs/api.md "History": a job with damaged articles that failed before
// extracting has no "download" retry (it would fetch nothing and fail again),
// and the request is 409 without changing anything. The damaged articles are
// served with a wrong pcrc32 by an nntptest server, the engine downloads and
// counts them, and the fake post-processor fails the job in the given stage.
func TestRetryOfDamagedJobs(t *testing.T) {
	dl := map[string]string{"stage": "download"}
	repair := map[string]string{"stage": "repair"}
	tests := []m5RetryJob{
		{
			name: "Dmg-verifying", failAt: store.StateVerifying, damaged: true,
			wantStages: []string{"repair"}, refused: []any{nil, dl, `{}`, map[string]string{"stage": "extract"}},
			accepted: repair, acceptedState: "verifying", acceptedStart: store.StateVerifying,
		},
		{
			name: "Dmg-repairing", failAt: store.StateRepairing, damaged: true,
			wantStages: []string{"repair"}, refused: []any{nil, dl},
			accepted: repair, acceptedState: "verifying", acceptedStart: store.StateVerifying,
		},
		{
			// From extracting on, the damaged articles were repaired.
			name: "Dmg-extracting", failAt: store.StateExtracting, damaged: true,
			wantStages: []string{"download", "repair", "extract"},
			accepted:   dl, acceptedState: "queued", acceptedStart: store.StateVerifying,
		},
		{
			name: "Clean-verifying", failAt: store.StateVerifying,
			wantStages: []string{"download", "repair"}, refused: []any{map[string]string{"stage": "extract"}},
			accepted: nil, acceptedState: "queued", acceptedStart: store.StateVerifying,
		},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// One daemon per job: a refused retry that is wrongly accepted
			// would otherwise leave the post-processor held and block the
			// next job.
			//
			// The retried run waits in its first stage, so the job stays
			// in the queue while the test looks at it.
			post := newFakePost(map[string]store.JobState{tt.name: tt.failAt}, 2)
			t.Cleanup(post.open)
			env := newEnv(t, envOpts{postProc: post})
			h := &retryHarness{env: env, post: post, nzbs: map[string][]byte{}}
			srv := nntptest.Start(t, nntptest.Config{})
			f := newTestFile(tt.name+".bin", 8192, 2048, uint64(200+i))
			for n, a := range f.Post.Articles {
				body := a.Body
				if tt.damaged && n == 1 {
					body = m5BreakCRC(t, body)
				}
				srv.AddArticle(a.MessageID, body)
			}
			h.nzbs[tt.name] = buildNZB(t, "", f)
			env.storeServer(t, store.ServerInput{Name: "news", Host: srv.Host(), Port: srv.Port(), Connections: 2, Enabled: true})

			id := h.failedJob(t, tt.name)

			it := env.historyItem(t, id)
			if got := m5Stages(t, "history item", it); !slices.Equal(got, tt.wantStages) {
				t.Errorf("history item retryStages = %v, want %v", got, tt.wantStages)
			}
			d := env.get(t, "/api/jobs/"+id).want(t, http.StatusOK).object(t)
			if got := m5Stages(t, "job detail", d); !slices.Equal(got, tt.wantStages) {
				t.Errorf("job detail retryStages = %v, want %v", got, tt.wantStages)
			}

			for _, body := range tt.refused {
				historyBefore := env.historySnapshot(t)
				queueBefore := env.queueIDs(t)
				callsBefore := post.totalCalls()
				env.retry(t, id, body).wantError(t, http.StatusConflict)
				if got := env.historySnapshot(t); got != historyBefore {
					t.Errorf("body %v: the history changed after a refused retry:\nbefore %s\nafter  %s", body, historyBefore, got)
				}
				if got := env.queueIDs(t); !slices.Equal(got, queueBefore) {
					t.Errorf("body %v: the queue changed after a refused retry: %v, was %v", body, got, queueBefore)
				}
				if got := post.totalCalls(); got != callsBefore {
					t.Errorf("body %v: post-processing ran %d more time(s) after a refused retry", body, got-callsBefore)
				}
			}

			res := env.retry(t, id, tt.accepted)
			wantRetried(t, res, id, tt.name, tt.acceptedState)
			post.open()
			h.finishRetried(t, id, tt.acceptedStart)
		})
	}
}

package store_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"downstream/internal/store"
)

// recent is one AddRecentSearch call.
type recent struct {
	query string
	at    time.Time
}

// minute returns baseTime plus n minutes.
func minute(n int) time.Time { return baseTime.Add(time.Duration(n) * time.Minute) }

func TestRecentSearchesEmpty(t *testing.T) {
	st := openTestStore(t)
	got, err := st.RecentSearches(t.Context())
	if err != nil {
		t.Fatalf("RecentSearches: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("RecentSearches on a new database = %+v, want none", got)
	}
}

// distinctAdds returns n adds "q0".."q<n-1>", one minute apart, oldest first.
func distinctAdds(n int) []recent {
	adds := make([]recent, n)
	for i := range n {
		adds[i] = recent{fmt.Sprintf("q%d", i), minute(i)}
	}
	return adds
}

// newestFirst turns adds into the RecentSearch list they should produce
// when every query is distinct and times rise: reversed.
func newestFirst(adds []recent) []store.RecentSearch {
	out := make([]store.RecentSearch, len(adds))
	for i, a := range adds {
		out[len(adds)-1-i] = store.RecentSearch{Query: a.query, At: a.at}
	}
	return out
}

// search.go: "AddRecentSearch records query at time at. A query that is
// already in the history moves to the top with the new time. Only the
// RecentSearchLimit newest entries are kept." and "RecentSearches returns
// the search history, newest first."
// search.md, "Store": "AddRecentSearch upserts the query with the current
// time and deletes all but the 10 newest".
func TestAddRecentSearch(t *testing.T) {
	tests := []struct {
		name string
		adds []recent
		want []store.RecentSearch
	}{
		{
			name: "single search",
			adds: []recent{{"dune 2160p", minute(0)}},
			want: []store.RecentSearch{{"dune 2160p", minute(0)}},
		},
		{
			name: "newest first",
			adds: []recent{{"a", minute(0)}, {"b", minute(1)}, {"c", minute(2)}},
			want: []store.RecentSearch{{"c", minute(2)}, {"b", minute(1)}, {"a", minute(0)}},
		},
		{
			name: "re-adding moves the query to the top with the new time",
			adds: []recent{{"a", minute(0)}, {"b", minute(1)}, {"c", minute(2)}, {"a", minute(3)}},
			want: []store.RecentSearch{{"a", minute(3)}, {"c", minute(2)}, {"b", minute(1)}},
		},
		{
			name: "re-adding the newest query only updates its time",
			adds: []recent{{"a", minute(0)}, {"b", minute(1)}, {"b", minute(5)}},
			want: []store.RecentSearch{{"b", minute(5)}, {"a", minute(0)}},
		},
		{
			name: "re-adding the same query many times keeps one entry",
			adds: []recent{{"a", minute(0)}, {"a", minute(1)}, {"a", minute(2)}, {"a", minute(3)}},
			want: []store.RecentSearch{{"a", minute(3)}},
		},
		{
			// The query is the key as given; the doc names no
			// normalization, so different spellings are different entries.
			name: "queries differing only in case are separate entries",
			adds: []recent{{"Dune", minute(0)}, {"dune", minute(1)}},
			want: []store.RecentSearch{{"dune", minute(1)}, {"Dune", minute(0)}},
		},
		{
			// "newest" is by the recorded time (search_history_at index on
			// at DESC), not by call order.
			name: "order follows the time, not the call order",
			adds: []recent{{"late", minute(10)}, {"early", minute(1)}, {"middle", minute(5)}},
			want: []store.RecentSearch{{"late", minute(10)}, {"middle", minute(5)}, {"early", minute(1)}},
		},
		{
			name: "exactly the limit keeps everything",
			adds: distinctAdds(store.RecentSearchLimit),
			want: newestFirst(distinctAdds(store.RecentSearchLimit)),
		},
		{
			name: "one over the limit drops the oldest",
			adds: distinctAdds(store.RecentSearchLimit + 1),
			want: newestFirst(distinctAdds(store.RecentSearchLimit + 1)[1:]),
		},
		{
			name: "many over the limit keeps the newest ten",
			adds: distinctAdds(3 * store.RecentSearchLimit),
			want: newestFirst(distinctAdds(3 * store.RecentSearchLimit)[2*store.RecentSearchLimit:]),
		},
		{
			// A full history plus a re-add of its oldest entry: the entry
			// moves to the top and nothing is dropped.
			name: "re-adding the oldest of a full history drops nothing",
			adds: append(distinctAdds(store.RecentSearchLimit), recent{"q0", minute(100)}),
			want: append([]store.RecentSearch{{"q0", minute(100)}},
				newestFirst(distinctAdds(store.RecentSearchLimit)[1:])...),
		},
		{
			// An evicted query comes back as a new entry when searched
			// again, and then the oldest remaining one is dropped.
			name: "an evicted query can come back",
			adds: append(distinctAdds(store.RecentSearchLimit+1), recent{"q0", minute(100)}),
			want: append([]store.RecentSearch{{"q0", minute(100)}},
				newestFirst(distinctAdds(store.RecentSearchLimit + 1)[2:])...),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := openTestStore(t)
			for _, a := range tt.adds {
				if err := st.AddRecentSearch(t.Context(), a.query, a.at); err != nil {
					t.Fatalf("AddRecentSearch(%q, %v): %v", a.query, a.at, err)
				}
			}
			got, err := st.RecentSearches(t.Context())
			if err != nil {
				t.Fatalf("RecentSearches: %v", err)
			}
			if !sameRecent(got, tt.want) {
				t.Errorf("RecentSearches =\n  %v\nwant\n  %v", got, tt.want)
			}
		})
	}
}

// A time in a non-UTC zone comes back as the same instant.
func TestAddRecentSearchNonUTCTime(t *testing.T) {
	st := openTestStore(t)
	at := time.Date(2025, 3, 1, 14, 0, 0, 0, time.FixedZone("CEST", 2*3600))
	if err := st.AddRecentSearch(t.Context(), "dune", at); err != nil {
		t.Fatalf("AddRecentSearch: %v", err)
	}
	got, err := st.RecentSearches(t.Context())
	if err != nil {
		t.Fatalf("RecentSearches: %v", err)
	}
	if want := []store.RecentSearch{{"dune", at}}; !sameRecent(got, want) {
		t.Errorf("RecentSearches = %v, want %v", got, want)
	}
}

// sameRecent compares two search lists, using Equal for the times.
func sameRecent(a, b []store.RecentSearch) bool {
	return slices.EqualFunc(a, b, func(x, y store.RecentSearch) bool {
		return x.Query == y.Query && x.At.Equal(y.At)
	})
}

// sorted returns a sorted copy of s; nil and empty both become empty.
func sorted(s []string) []string {
	out := append([]string{}, s...)
	slices.Sort(out)
	return out
}

// search.go: ReleaseNames "returns the names of queued jobs and completed
// history entries, in no particular order". Queued: "the names of jobs
// still in the queue"; Completed: "the names of history entries with status
// completed".
// search.md, "Library flags": inQueue matches "a job still in the queue
// (`position` not null)"; alreadyDownloaded a "completed history entry".
func TestReleaseNames(t *testing.T) {
	tests := []struct {
		name          string
		setup         func(t *testing.T, st *store.Store)
		wantQueued    []string
		wantCompleted []string
	}{
		{
			name:  "empty database",
			setup: func(*testing.T, *store.Store) {},
		},
		{
			name: "queued job",
			setup: func(t *testing.T, st *store.Store) {
				createJob(t, st, "The.Expanse.S02E05.1080p-NTb")
			},
			wantQueued: []string{"The.Expanse.S02E05.1080p-NTb"},
		},
		{
			// Every state with a position is still in the queue
			// (TestQueueIncludesEveryStateButFinished).
			name: "jobs in every queue state",
			setup: func(t *testing.T, st *store.Store) {
				createJob(t, st, "queued.job")
				for name, state := range map[string]store.JobState{
					"downloading.job": store.StateDownloading,
					"paused.job":      store.StatePaused,
					"verifying.job":   store.StateVerifying,
					"extracting.job":  store.StateExtracting,
				} {
					j := createJob(t, st, name)
					if err := st.SetJobState(t.Context(), j.ID, state, ""); err != nil {
						t.Fatalf("SetJobState(%s, %s): %v", name, state, err)
					}
				}
			},
			wantQueued: []string{"queued.job", "downloading.job", "paused.job", "verifying.job", "extracting.job"},
		},
		{
			name: "paused on create",
			setup: func(t *testing.T, st *store.Store) {
				in := newJobInput("paused.on.add")
				in.Paused = true
				if _, err := st.CreateJob(t.Context(), in); err != nil {
					t.Fatalf("CreateJob: %v", err)
				}
			},
			wantQueued: []string{"paused.on.add"},
		},
		{
			// A finished job left the queue, so it is not in Queued.
			name: "completed history entry",
			setup: func(t *testing.T, st *store.Store) {
				createFinished(t, st, finishSpec{name: "Dune.2021.2160p.WEB-DL", at: baseTime})
			},
			wantCompleted: []string{"Dune.2021.2160p.WEB-DL"},
		},
		{
			name: "failed history entry is in neither",
			setup: func(t *testing.T, st *store.Store) {
				createFinished(t, st, finishSpec{name: "Broken.Release", status: store.StateFailed, at: baseTime})
			},
		},
		{
			// Completed lists history entries, so the name comes from the
			// history row (HistoryEntry.Name), not from the job.
			name: "completed name is the history entry's name",
			setup: func(t *testing.T, st *store.Store) {
				createFinished(t, st, finishSpec{name: "job.name", at: baseTime, mutate: func(h *store.HistoryEntry) {
					h.Name = "history.name"
				}})
			},
			wantCompleted: []string{"history.name"},
		},
		{
			// RequeueJob deletes the history row and gives the job a
			// position again.
			name: "failed job retried is queued again",
			setup: func(t *testing.T, st *store.Store) {
				j := createFinished(t, st, finishSpec{name: "Retried.Release", status: store.StateFailed, at: baseTime})
				if _, err := st.RequeueJob(t.Context(), j.ID, store.StateQueued); err != nil {
					t.Fatalf("RequeueJob: %v", err)
				}
			},
			wantQueued: []string{"Retried.Release"},
		},
		{
			name: "deleted history entry is gone",
			setup: func(t *testing.T, st *store.Store) {
				j := createFinished(t, st, finishSpec{name: "Deleted.Release", at: baseTime})
				if _, _, err := st.DeleteHistory(t.Context(), j.ID); err != nil {
					t.Fatalf("DeleteHistory: %v", err)
				}
			},
		},
		{
			name: "deleted queued job is gone",
			setup: func(t *testing.T, st *store.Store) {
				j := createJob(t, st, "Removed.Job")
				if err := st.DeleteJob(t.Context(), j.ID); err != nil {
					t.Fatalf("DeleteJob: %v", err)
				}
			},
		},
		{
			name: "mixed queue and history",
			setup: func(t *testing.T, st *store.Store) {
				createJob(t, st, "queue.one")
				createFinished(t, st, finishSpec{name: "done.one", at: baseTime})
				createJob(t, st, "queue.two")
				createFinished(t, st, finishSpec{name: "failed.one", status: store.StateFailed, at: baseTime.Add(time.Minute)})
				createFinished(t, st, finishSpec{name: "done.two", at: baseTime.Add(2 * time.Minute)})
				j := createJob(t, st, "queue.three")
				if err := st.SetJobState(t.Context(), j.ID, store.StatePaused, ""); err != nil {
					t.Fatalf("SetJobState: %v", err)
				}
			},
			wantQueued:    []string{"queue.one", "queue.two", "queue.three"},
			wantCompleted: []string{"done.one", "done.two"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := openTestStore(t)
			tt.setup(t, st)
			got, err := st.ReleaseNames(t.Context())
			if err != nil {
				t.Fatalf("ReleaseNames: %v", err)
			}
			if g, w := sorted(got.Queued), sorted(tt.wantQueued); !slices.Equal(g, w) {
				t.Errorf("Queued = %q, want %q (any order)", g, w)
			}
			if g, w := sorted(got.Completed), sorted(tt.wantCompleted); !slices.Equal(g, w) {
				t.Errorf("Completed = %q, want %q (any order)", g, w)
			}
		})
	}
}

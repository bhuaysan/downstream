package search

import (
	"testing"

	"downstream/internal/store"
)

// docs/search.md "Library flags on reads" and "Library flags": the flags are
// recomputed on every read. POST /api/search (Service.Search) that reuses a
// live run is a read too (the UI POSTs each time the Search page opens), so
// it must return flags from the current ReleaseNames, like Snapshot does.
func TestServiceRepeatSearchRecomputesLibraryFlags(t *testing.T) {
	const title = "Dune.2021.1080p.WEB-DL.x264-GRP"
	items := []svcItem{
		{Title: title, GUID: "g1", Size: 4 << 30, Grabs: 1, Cat: 2000},
		{Title: "Dune.Messiah.2026.720p.HDTV.x264-OTHER", GUID: "g3", Size: 2 << 30, Grabs: 1, Cat: 2000},
	}
	queued := store.ReleaseNames{Queued: []string{title}}
	completed := store.ReleaseNames{Completed: []string{title}}

	type flags struct{ downloaded, inQueue bool }
	tests := []struct {
		name string
		// first and second are the release names at the first and at the
		// repeated Search.
		first, second store.ReleaseNames
		wantFirst     flags
		wantSecond    flags
		// wantBump is whether the repeat changes the revision (by one).
		wantBump bool
	}{
		{
			// The reported bug: grabbed (queued), then completed.
			name:  "queued then completed",
			first: queued, second: completed,
			wantFirst: flags{false, true}, wantSecond: flags{true, false}, wantBump: true,
		},
		{
			name:  "nothing then queued",
			first: store.ReleaseNames{}, second: queued,
			wantFirst: flags{false, false}, wantSecond: flags{false, true}, wantBump: true,
		},
		{
			name:  "completed then cleared",
			first: completed, second: store.ReleaseNames{},
			wantFirst: flags{true, false}, wantSecond: flags{false, false}, wantBump: true,
		},
		{
			// Same as Snapshot: no change, no new revision.
			name:  "unchanged",
			first: queued, second: queued,
			wantFirst: flags{false, true}, wantSecond: flags{false, true}, wantBump: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newSvcRig(t, 0)
			r.addIndexer("Alpha", newSvcNewznab(t, items...))
			r.st.setNames(tt.first)
			w := r.watch()
			r.start()

			s1 := r.mustSearch("dune", SortRelevance)
			final := w.waitDone(s1.ID)
			res := svcFindResult(t, final, title)
			if got := (flags{res.AlreadyDownloaded, res.InQueue}); got != tt.wantFirst {
				t.Fatalf("flags of the finished run = %+v, want %+v", got, tt.wantFirst)
			}

			r.st.setNames(tt.second)
			s2 := r.mustSearch("dune", SortRelevance)
			if s2.ID != s1.ID {
				t.Fatalf("repeat returned run %q, want the live run %q", s2.ID, s1.ID)
			}
			res = svcFindResult(t, s2, title)
			if got := (flags{res.AlreadyDownloaded, res.InQueue}); got != tt.wantSecond {
				t.Errorf("flags after the repeated Search = %+v, want %+v (alreadyDownloaded, inQueue)", got, tt.wantSecond)
			}
			// The other release is never flagged.
			other := svcFindResult(t, s2, items[1].Title)
			if other.AlreadyDownloaded || other.InQueue {
				t.Errorf("unrelated release flagged: %+v", other)
			}

			wantRev := final.Revision
			if tt.wantBump {
				wantRev++
			}
			if s2.Revision != wantRev {
				t.Errorf("revision after the repeated Search = %d, want %d", s2.Revision, wantRev)
			}
			if tt.wantBump && s2.Revision == wantRev {
				// Like Snapshot, the change is published to subscribers.
				published := w.waitRevision(s1.ID, wantRev)
				pr := svcFindResult(t, published, title)
				if got := (flags{pr.AlreadyDownloaded, pr.InQueue}); got != tt.wantSecond {
					t.Errorf("published flags = %+v, want %+v", got, tt.wantSecond)
				}
			}

			// A GET agrees with the POST and adds no revision.
			if got := r.mustSnapshot(s1.ID); got.Revision != wantRev {
				t.Errorf("Snapshot after the repeated Search: revision %d, want %d", got.Revision, wantRev)
			}
			svcAssertRevisions(t, w.of(s1.ID))
		})
	}
}

package store_test

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"downstream/internal/store"
)

// sameIndexer compares two indexers, using Equal for the times and
// bytes.Equal for the caps. A nil and a non-nil Caps differ: indexers.go
// says Caps is nil when never fetched or cleared.
func sameIndexer(a, b store.Indexer) bool {
	return a.ID == b.ID && a.Name == b.Name && a.URL == b.URL && a.APIKey == b.APIKey &&
		a.Enabled == b.Enabled && a.Status == b.Status &&
		a.LastSearchAt.Equal(b.LastSearchAt) &&
		(a.Caps == nil) == (b.Caps == nil) && bytes.Equal(a.Caps, b.Caps) &&
		a.CapsFetchedAt.Equal(b.CapsFetchedAt)
}

func baseIndexerInput() store.IndexerInput {
	return store.IndexerInput{
		Name:    "NZBgeek",
		URL:     "https://api.example.org/api",
		APIKey:  ptr("secret-key"),
		Enabled: true,
	}
}

// capsJSON stands for a cached t=caps answer. The store does not look
// inside, so the exact shape does not matter; it carries non-ASCII text
// and a newline to show the bytes come back unchanged.
var capsJSON = []byte(`{"searching":{"search":true,"tvSearch":true,"movieSearch":false},
"categories":[{"id":2000,"name":"Movies"},{"id":5000,"name":"TV – Séries"}]}`)

// otherCapsJSON is a second caps answer for overwrite tests.
var otherCapsJSON = []byte(`{"searching":{"search":true},"categories":[]}`)

// mustCreateIndexer creates an indexer and fails the test on error.
func mustCreateIndexer(t *testing.T, st *store.Store, in store.IndexerInput) store.Indexer {
	t.Helper()
	ix, err := st.CreateIndexer(t.Context(), in)
	if err != nil {
		t.Fatalf("CreateIndexer: %v", err)
	}
	return ix
}

// mustIndexer reads an indexer and fails the test on error.
func mustIndexer(t *testing.T, st *store.Store, id string) store.Indexer {
	t.Helper()
	ix, err := st.Indexer(t.Context(), id)
	if err != nil {
		t.Fatalf("Indexer(%q): %v", id, err)
	}
	return ix
}

// indexers.go: "CreateIndexer stores a new indexer with a generated id,
// status "untested" and no caps."
func TestCreateIndexer(t *testing.T) {
	tests := []struct {
		name       string
		mutate     func(*store.IndexerInput)
		wantAPIKey string
	}{
		{"all fields set", func(*store.IndexerInput) {}, "secret-key"},
		// indexers.go: "APIKey nil ... means "" on create."
		{"nil key becomes empty", func(in *store.IndexerInput) { in.APIKey = nil }, ""},
		{"explicit empty key", func(in *store.IndexerInput) { in.APIKey = ptr("") }, ""},
		{"disabled", func(in *store.IndexerInput) { in.Enabled = false }, "secret-key"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := openTestStore(t)
			in := baseIndexerInput()
			tt.mutate(&in)

			got, err := st.CreateIndexer(t.Context(), in)
			if err != nil {
				t.Fatalf("CreateIndexer: %v", err)
			}
			if got.ID == "" {
				t.Error("ID is empty")
			}
			want := store.Indexer{
				ID: got.ID, Name: in.Name, URL: in.URL, APIKey: tt.wantAPIKey,
				Enabled: in.Enabled, Status: store.IndexerUntested,
			}
			if !sameIndexer(got, want) {
				t.Errorf("created indexer = %+v, want %+v", got, want)
			}
			// indexers.go: LastSearchAt "is the zero time when the indexer
			// never answered a search"; Caps "nil when never fetched";
			// CapsFetchedAt "is the zero time when Caps is nil".
			if !got.LastSearchAt.IsZero() {
				t.Errorf("LastSearchAt = %v, want the zero time", got.LastSearchAt)
			}
			if got.Caps != nil {
				t.Errorf("Caps = %q, want nil", got.Caps)
			}
			if !got.CapsFetchedAt.IsZero() {
				t.Errorf("CapsFetchedAt = %v, want the zero time", got.CapsFetchedAt)
			}

			stored := mustIndexer(t, st, got.ID)
			if !sameIndexer(stored, got) {
				t.Errorf("Indexer() = %+v, want %+v", stored, got)
			}
		})
	}
}

func TestCreateIndexerGeneratesUniqueIDs(t *testing.T) {
	st := openTestStore(t)
	seen := map[string]bool{}
	for range 20 {
		ix := mustCreateIndexer(t, st, baseIndexerInput())
		if ix.ID == "" || seen[ix.ID] {
			t.Fatalf("id %q is empty or was handed out twice", ix.ID)
		}
		seen[ix.ID] = true
	}
}

// indexers.go: "ListIndexers returns every indexer ordered by name, then id."
func TestListIndexersOrder(t *testing.T) {
	st := openTestStore(t)

	empty, err := st.ListIndexers(t.Context())
	if err != nil {
		t.Fatalf("ListIndexers (empty): %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("ListIndexers on a new database = %d indexers, want 0", len(empty))
	}

	// Lowercase only: the doc does not say how case is collated.
	names := []string{"nzbgeek", "drunkenslug", "nzbgeek", "althub", "drunkenslug", "nzbgeek"}
	created := map[string]store.Indexer{}
	for _, n := range names {
		in := baseIndexerInput()
		in.Name = n
		ix := mustCreateIndexer(t, st, in)
		created[ix.ID] = ix
	}

	got, err := st.ListIndexers(t.Context())
	if err != nil {
		t.Fatalf("ListIndexers: %v", err)
	}
	if len(got) != len(names) {
		t.Fatalf("ListIndexers returned %d indexers, want %d", len(got), len(names))
	}
	for i := 1; i < len(got); i++ {
		prev, cur := got[i-1], got[i]
		if prev.Name > cur.Name || (prev.Name == cur.Name && prev.ID >= cur.ID) {
			t.Errorf("indexers %d and %d out of order: (%s, id %s) before (%s, id %s)",
				i-1, i, prev.Name, prev.ID, cur.Name, cur.ID)
		}
	}
	for _, ix := range got {
		want, ok := created[ix.ID]
		if !ok {
			t.Errorf("ListIndexers returned unknown indexer %+v", ix)
			continue
		}
		if !sameIndexer(ix, want) {
			t.Errorf("listed indexer = %+v, want %+v", ix, want)
		}
	}
}

// ListIndexers returns []Indexer, so a listed indexer carries the same
// status, last search time and caps as Indexer() does.
func TestListIndexersCarriesStatusAndCaps(t *testing.T) {
	st := openTestStore(t)
	ix := mustCreateIndexer(t, st, baseIndexerInput())
	if err := st.SetIndexerStatus(t.Context(), ix.ID, store.IndexerOK, baseTime); err != nil {
		t.Fatalf("SetIndexerStatus: %v", err)
	}
	if err := st.SetIndexerCaps(t.Context(), ix.ID, capsJSON, baseTime.Add(time.Minute)); err != nil {
		t.Fatalf("SetIndexerCaps: %v", err)
	}
	got, err := st.ListIndexers(t.Context())
	if err != nil {
		t.Fatalf("ListIndexers: %v", err)
	}
	want := mustIndexer(t, st, ix.ID)
	if len(got) != 1 || !sameIndexer(got[0], want) {
		t.Errorf("ListIndexers = %+v, want [%+v]", got, want)
	}
}

func TestIndexerNotFound(t *testing.T) {
	st := openTestStore(t)
	ctx := t.Context()
	tests := []struct {
		name string
		call func() error
	}{
		{"Indexer", func() error { _, err := st.Indexer(ctx, "nope"); return err }},
		{"UpdateIndexer", func() error { _, err := st.UpdateIndexer(ctx, "nope", baseIndexerInput()); return err }},
		{"DeleteIndexer", func() error { return st.DeleteIndexer(ctx, "nope") }},
		{"SetIndexerStatus", func() error { return st.SetIndexerStatus(ctx, "nope", store.IndexerOK, baseTime) }},
		{"SetIndexerCaps", func() error { return st.SetIndexerCaps(ctx, "nope", capsJSON, baseTime) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.call(); !errors.Is(err, store.ErrNotFound) {
				t.Errorf("error = %v, want ErrNotFound", err)
			}
		})
	}
	if list, err := st.ListIndexers(ctx); err != nil || len(list) != 0 {
		t.Errorf("ListIndexers after failed calls = %v, %v; want no indexers (nothing may be created)", list, err)
	}
}

func TestDeleteIndexer(t *testing.T) {
	st := openTestStore(t)
	a := mustCreateIndexer(t, st, baseIndexerInput())
	b := mustCreateIndexer(t, st, baseIndexerInput())
	if err := st.DeleteIndexer(t.Context(), a.ID); err != nil {
		t.Fatalf("DeleteIndexer: %v", err)
	}
	if _, err := st.Indexer(t.Context(), a.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("Indexer after delete: error = %v, want ErrNotFound", err)
	}
	if err := st.DeleteIndexer(t.Context(), a.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("second DeleteIndexer: error = %v, want ErrNotFound", err)
	}
	list, err := st.ListIndexers(t.Context())
	if err != nil {
		t.Fatalf("ListIndexers: %v", err)
	}
	if len(list) != 1 || list[0].ID != b.ID {
		t.Errorf("ListIndexers = %+v, want only indexer %s", list, b.ID)
	}
}

// indexers.go: "UpdateIndexer replaces the editable fields of an indexer,
// keeping the stored key when in.APIKey is nil. A change to the URL or the
// key resets the status to "untested" and clears the caps."
// search.md, "Caps cache": "UpdateIndexer clears the caps when the URL or
// key changes."
func TestUpdateIndexer(t *testing.T) {
	capsAt := baseTime.Add(time.Minute)
	tests := []struct {
		name       string
		mutate     func(*store.IndexerInput)
		wantAPIKey string
		// wantReset: status "untested", Caps nil, CapsFetchedAt zero.
		// Otherwise the status and caps set up below stay.
		wantReset bool
	}{
		{"unchanged input keeps status and caps", func(*store.IndexerInput) {}, "secret-key", false},
		{"name only keeps status and caps", func(in *store.IndexerInput) { in.Name = "Renamed" }, "secret-key", false},
		{"enabled only keeps status and caps", func(in *store.IndexerInput) { in.Enabled = false }, "secret-key", false},
		{"name and enabled keep status and caps", func(in *store.IndexerInput) { in.Name = "X"; in.Enabled = false }, "secret-key", false},
		{"nil key keeps the key", func(in *store.IndexerInput) { in.APIKey = nil }, "secret-key", false},
		{"nil key with name change keeps both", func(in *store.IndexerInput) { in.APIKey = nil; in.Name = "X" }, "secret-key", false},
		// A key equal to the stored one is not a change.
		{"same key set explicitly keeps status and caps", func(in *store.IndexerInput) { in.APIKey = ptr("secret-key") }, "secret-key", false},
		{"url change resets", func(in *store.IndexerInput) { in.URL = "https://other.example.org/api" }, "secret-key", true},
		{"url change with nil key resets and keeps the key", func(in *store.IndexerInput) {
			in.URL = "https://other.example.org/api"
			in.APIKey = nil
		}, "secret-key", true},
		// The store does not validate or normalize URLs (indexers.go,
		// IndexerInput), so any different string is a change.
		{"trailing slash is a url change", func(in *store.IndexerInput) { in.URL = "https://api.example.org/api/" }, "secret-key", true},
		{"key change resets", func(in *store.IndexerInput) { in.APIKey = ptr("new-key") }, "new-key", true},
		// A non-nil APIKey replaces the stored one, so a pointer to ""
		// clears it, and that is a key change.
		{"empty key clears it and resets", func(in *store.IndexerInput) { in.APIKey = ptr("") }, "", true},
		{"url and key change reset", func(in *store.IndexerInput) {
			in.URL = "https://other.example.org/api"
			in.APIKey = ptr("new-key")
		}, "new-key", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := openTestStore(t)
			created := mustCreateIndexer(t, st, baseIndexerInput())
			if err := st.SetIndexerStatus(t.Context(), created.ID, store.IndexerOK, baseTime); err != nil {
				t.Fatalf("SetIndexerStatus: %v", err)
			}
			if err := st.SetIndexerCaps(t.Context(), created.ID, capsJSON, capsAt); err != nil {
				t.Fatalf("SetIndexerCaps: %v", err)
			}

			in := baseIndexerInput()
			tt.mutate(&in)
			updated, err := st.UpdateIndexer(t.Context(), created.ID, in)
			if err != nil {
				t.Fatalf("UpdateIndexer: %v", err)
			}
			if updated.ID != created.ID {
				t.Errorf("ID changed from %s to %s", created.ID, updated.ID)
			}
			if updated.Name != in.Name || updated.URL != in.URL || updated.Enabled != in.Enabled {
				t.Errorf("updated indexer %+v does not carry input %+v", updated, in)
			}
			if updated.APIKey != tt.wantAPIKey {
				t.Errorf("APIKey = %q, want %q", updated.APIKey, tt.wantAPIKey)
			}
			if tt.wantReset {
				if updated.Status != store.IndexerUntested {
					t.Errorf("Status = %q, want %q", updated.Status, store.IndexerUntested)
				}
				if updated.Caps != nil {
					t.Errorf("Caps = %q, want nil", updated.Caps)
				}
				if !updated.CapsFetchedAt.IsZero() {
					t.Errorf("CapsFetchedAt = %v, want the zero time", updated.CapsFetchedAt)
				}
			} else {
				if updated.Status != store.IndexerOK {
					t.Errorf("Status = %q, want %q", updated.Status, store.IndexerOK)
				}
				if !bytes.Equal(updated.Caps, capsJSON) {
					t.Errorf("Caps = %q, want %q", updated.Caps, capsJSON)
				}
				if !updated.CapsFetchedAt.Equal(capsAt) {
					t.Errorf("CapsFetchedAt = %v, want %v", updated.CapsFetchedAt, capsAt)
				}
			}
			// The reset covers status and caps only; LastSearchAt is not
			// named, so it stays.
			if !updated.LastSearchAt.Equal(baseTime) {
				t.Errorf("LastSearchAt = %v, want %v", updated.LastSearchAt, baseTime)
			}

			stored := mustIndexer(t, st, created.ID)
			if !sameIndexer(stored, updated) {
				t.Errorf("Indexer() = %+v, want what UpdateIndexer returned: %+v", stored, updated)
			}
		})
	}
}

// indexers.go: "A non-zero searchedAt also sets LastSearchAt; the zero
// time keeps it."
func TestSetIndexerStatus(t *testing.T) {
	st := openTestStore(t)
	id := mustCreateIndexer(t, st, baseIndexerInput()).ID
	capsAt := baseTime.Add(-time.Hour)
	if err := st.SetIndexerCaps(t.Context(), id, capsJSON, capsAt); err != nil {
		t.Fatalf("SetIndexerCaps: %v", err)
	}

	// A time in a non-UTC zone must come back as the same instant.
	zone := time.FixedZone("CEST", 2*3600)
	first := time.Date(2025, 3, 1, 14, 0, 0, 0, zone)

	steps := []struct {
		name         string
		status       store.IndexerStatus
		searchedAt   time.Time
		wantStatus   store.IndexerStatus
		wantSearched time.Time
	}{
		{"first search sets status and time", store.IndexerOK, first, store.IndexerOK, first},
		{"zero time keeps the previous time", store.IndexerUnreachable, time.Time{}, store.IndexerUnreachable, first},
		{"later search replaces the time", store.IndexerKeyRejected, baseTime.Add(time.Hour), store.IndexerKeyRejected, baseTime.Add(time.Hour)},
		{"back to untested with zero time", store.IndexerUntested, time.Time{}, store.IndexerUntested, baseTime.Add(time.Hour)},
		{"ok again with a later time", store.IndexerOK, baseTime.Add(2 * time.Hour), store.IndexerOK, baseTime.Add(2 * time.Hour)},
	}
	for _, s := range steps {
		if err := st.SetIndexerStatus(t.Context(), id, s.status, s.searchedAt); err != nil {
			t.Fatalf("%s: SetIndexerStatus: %v", s.name, err)
		}
		got := mustIndexer(t, st, id)
		if got.Status != s.wantStatus {
			t.Errorf("%s: Status = %q, want %q", s.name, got.Status, s.wantStatus)
		}
		if !got.LastSearchAt.Equal(s.wantSearched) {
			t.Errorf("%s: LastSearchAt = %v, want %v", s.name, got.LastSearchAt, s.wantSearched)
		}
		// SetIndexerStatus saves the status only; the caps stay.
		if !bytes.Equal(got.Caps, capsJSON) || !got.CapsFetchedAt.Equal(capsAt) {
			t.Errorf("%s: caps = %q at %v, want %q at %v", s.name, got.Caps, got.CapsFetchedAt, capsJSON, capsAt)
		}
	}
}

func TestSetIndexerStatusZeroTimeOnNeverSearchedIndexer(t *testing.T) {
	st := openTestStore(t)
	id := mustCreateIndexer(t, st, baseIndexerInput()).ID
	if err := st.SetIndexerStatus(t.Context(), id, store.IndexerUnreachable, time.Time{}); err != nil {
		t.Fatalf("SetIndexerStatus: %v", err)
	}
	got := mustIndexer(t, st, id)
	if got.Status != store.IndexerUnreachable {
		t.Errorf("Status = %q, want %q", got.Status, store.IndexerUnreachable)
	}
	if !got.LastSearchAt.IsZero() {
		t.Errorf("LastSearchAt = %v, want the zero time", got.LastSearchAt)
	}
}

// indexers.go: "SetIndexerCaps saves the caps JSON of an indexer and the
// time it was fetched."
func TestSetIndexerCaps(t *testing.T) {
	st := openTestStore(t)
	id := mustCreateIndexer(t, st, baseIndexerInput()).ID
	if err := st.SetIndexerStatus(t.Context(), id, store.IndexerKeyRejected, baseTime); err != nil {
		t.Fatalf("SetIndexerStatus: %v", err)
	}

	zone := time.FixedZone("EST", -5*3600)
	steps := []struct {
		name      string
		caps      []byte
		fetchedAt time.Time
	}{
		{"first fetch", capsJSON, baseTime.Add(time.Minute)},
		{"overwrite with other caps", otherCapsJSON, baseTime.Add(25 * time.Hour)},
		{"overwrite with a non-UTC time", capsJSON, time.Date(2025, 3, 3, 7, 30, 0, 0, zone)},
	}
	for _, s := range steps {
		if err := st.SetIndexerCaps(t.Context(), id, s.caps, s.fetchedAt); err != nil {
			t.Fatalf("%s: SetIndexerCaps: %v", s.name, err)
		}
		got := mustIndexer(t, st, id)
		if !bytes.Equal(got.Caps, s.caps) {
			t.Errorf("%s: Caps = %q, want %q", s.name, got.Caps, s.caps)
		}
		if !got.CapsFetchedAt.Equal(s.fetchedAt) {
			t.Errorf("%s: CapsFetchedAt = %v, want %v", s.name, got.CapsFetchedAt, s.fetchedAt)
		}
		// SetIndexerCaps saves the caps only; status and last search stay.
		if got.Status != store.IndexerKeyRejected {
			t.Errorf("%s: Status = %q, want %q", s.name, got.Status, store.IndexerKeyRejected)
		}
		if !got.LastSearchAt.Equal(baseTime) {
			t.Errorf("%s: LastSearchAt = %v, want %v", s.name, got.LastSearchAt, baseTime)
		}
	}
}

// The caps are per indexer: setting them on one leaves the other alone.
func TestSetIndexerCapsIsPerIndexer(t *testing.T) {
	st := openTestStore(t)
	a := mustCreateIndexer(t, st, baseIndexerInput())
	b := mustCreateIndexer(t, st, baseIndexerInput())
	if err := st.SetIndexerCaps(t.Context(), a.ID, capsJSON, baseTime); err != nil {
		t.Fatalf("SetIndexerCaps: %v", err)
	}
	if got := mustIndexer(t, st, b.ID); !sameIndexer(got, b) {
		t.Errorf("other indexer = %+v, want it unchanged: %+v", got, b)
	}
}

package api

import (
	"net/http"
	"testing"

	"downstream/internal/search"
)

// jobs.indexer (M13 T3, ROADMAP M13 "Decisions"): the grab handler passes
// the name of the indexer that delivered the NZB (search.Grabbed
// .IndexerName) to the engine, so the stored job records where it came
// from. Uploads and URLs have no indexer.
func TestGrabStoresIndexerName(t *testing.T) {
	for _, name := range []string{"Alpha", "Drunken Slug (EU)"} {
		t.Run(name, func(t *testing.T) {
			fake := newFakeSearcher()
			data, _ := smallNZB(t, "grab-indexer", 72)
			fake.setGrab(search.Grabbed{Title: grabTitle, SuggestedCategory: "TV", IndexerName: name, NZB: data}, nil)
			env := newEnv(t, envOpts{search: fake})

			res := env.send(t, http.MethodPost, "/api/search/grab", map[string]any{"resultId": "r-1"}).want(t, http.StatusOK)
			id := str(t, "job", res.object(t), "id")
			if got := env.storedJob(t, id).Indexer; got != name {
				t.Errorf("stored Indexer = %q, want %q", got, name)
			}
		})
	}
}

func TestUploadAndURLStoreNoIndexer(t *testing.T) {
	env := newEnv(t, envOpts{})

	data, _ := smallNZB(t, "upload-indexer", 73)
	items := addItems(t, env.postUpload(t, nil, []upload{{Name: "Uploaded.nzb", Data: data}}))
	if len(items) != 1 {
		t.Fatalf("upload: got %d items, want 1", len(items))
	}
	id := wantAdded(t, "upload", items[0])
	if got := env.storedJob(t, id); got.Indexer != "" {
		t.Errorf("uploaded job Indexer = %q, want empty", got.Indexer)
	}

	urlData, _ := smallNZB(t, "url-indexer", 74)
	up := newUpstream(t, serveNZB(urlData, nil))
	items = addItems(t, env.postURL(t, map[string]any{"url": up.srv.URL + "/get/abc"}))
	if len(items) != 1 {
		t.Fatalf("url: got %d items, want 1", len(items))
	}
	id = wantAdded(t, "url", items[0])
	if got := env.storedJob(t, id); got.Indexer != "" {
		t.Errorf("job added by URL has Indexer = %q, want empty", got.Indexer)
	}
}

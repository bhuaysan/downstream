package engine_test

// jobs.indexer (M13 T3, ROADMAP M13 "Decisions"): a job added from a search
// grab records the name of the indexer it came from, any other job none.

import (
	"testing"

	"downstream/internal/engine"
	"downstream/internal/store"
)

func TestAddNZBStoresIndexer(t *testing.T) {
	tests := []struct {
		name string
		req  engine.AddRequest
		want string
	}{
		{name: "search grab", req: engine.AddRequest{Source: store.SourceSearch, Indexer: "NZBgeek"}, want: "NZBgeek"},
		{name: "search grab, name with spaces and brackets", req: engine.AddRequest{Source: store.SourceSearch, Indexer: "Drunken Slug (EU)"}, want: "Drunken Slug (EU)"},
		{name: "upload has none", req: engine.AddRequest{Source: store.SourceUpload}, want: ""},
		{name: "url has none", req: engine.AddRequest{Source: store.SourceURL}, want: ""},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			f := e2eNewFile("a.bin", 8_000, 4_000, uint64(1400+i))
			tt.req.Data = e2eNZB(t, "indexer", f)
			tt.req.Paused = true
			// Not started: AddNZB works before Run (commands.go), and a
			// paused job never touches a server.
			eng := env.newEngine(nil)
			v, err := eng.AddNZB(t.Context(), tt.req)
			if err != nil {
				t.Fatalf("AddNZB: %v", err)
			}
			if got := env.job(t, v.ID).Indexer; got != tt.want {
				t.Errorf("stored Indexer = %q, want %q", got, tt.want)
			}
		})
	}
}

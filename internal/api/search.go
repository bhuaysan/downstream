package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"downstream/internal/engine"
	"downstream/internal/search"
	"downstream/internal/store"
)

// Search routes (docs/api.md "Search", docs/search.md "API handlers" and
// "Grab").

const (
	msgEmptyQuery    = "Type something to search for."
	msgNoIndexer     = "Add an indexer in Settings to search."
	msgSearchExpired = "This search has expired. Run it again."
)

// startSearch serves POST /api/search with searchRequestDTO. Empty or
// whitespace-only query 400 msgEmptyQuery; sort other than "",
// relevance, age, size, grabs 400. It records the trimmed query with
// Store.AddRecentSearch (a store error is logged, the search still
// runs), then calls Search.Search: 200 with the searchSnapshotDTO;
// search.ErrNoIndexers 409 msgNoIndexer; search.ErrNotRunning 503.
func (h *handlers) startSearch(w http.ResponseWriter, r *http.Request) {
	var req searchRequestDTO
	if !decodeJSON(w, r, &req) {
		return
	}
	query := strings.TrimSpace(req.Query)
	if query == "" {
		writeError(w, http.StatusBadRequest, msgEmptyQuery)
		return
	}
	sort := search.Sort(req.Sort)
	switch sort {
	case "":
		sort = search.SortRelevance
	case search.SortRelevance, search.SortAge, search.SortSize, search.SortGrabs:
	default:
		writeError(w, http.StatusBadRequest, "sort must be relevance, age, size or grabs.")
		return
	}

	ctx := r.Context()
	if err := h.deps.Store.AddRecentSearch(ctx, query, time.Now().UTC()); err != nil {
		// The history is a convenience; the search itself does not need it.
		h.log.ErrorContext(ctx, "record recent search", "error", err)
	}
	snap, err := h.deps.Search.Search(ctx, query, sort)
	if errors.Is(err, search.ErrNoIndexers) {
		writeError(w, http.StatusConflict, msgNoIndexer)
		return
	}
	if err != nil {
		h.failSearch(w, r, fmt.Errorf("search: %w", err))
		return
	}
	writeJSON(w, http.StatusOK, snapshotToDTO(snap))
}

// getSearch serves GET /api/search/{id}: Search.Snapshot; ErrNotFound 404
// msgSearchExpired; ErrNotRunning 503.
func (h *handlers) getSearch(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	snap, err := h.deps.Search.Snapshot(r.Context(), id)
	if err != nil {
		h.failSearch(w, r, fmt.Errorf("snapshot of search %s: %w", id, err))
		return
	}
	writeJSON(w, http.StatusOK, snapshotToDTO(snap))
}

// retrySearch serves POST /api/search/{id}/indexers/{indexerId}/retry:
// Search.Retry; errors as getSearch.
func (h *handlers) retrySearch(w http.ResponseWriter, r *http.Request) {
	id, indexerID := chi.URLParam(r, "id"), chi.URLParam(r, "indexerId")
	snap, err := h.deps.Search.Retry(r.Context(), id, indexerID)
	if err != nil {
		h.failSearch(w, r, fmt.Errorf("retry indexer %s in search %s: %w", indexerID, id, err))
		return
	}
	writeJSON(w, http.StatusOK, snapshotToDTO(snap))
}

// failSearch answers a search service error: search.ErrNotFound 404
// msgSearchExpired, search.ErrNotRunning 503, everything else as fail.
func (h *handlers) failSearch(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, search.ErrNotFound):
		writeError(w, http.StatusNotFound, msgSearchExpired)
	case errors.Is(err, search.ErrNotRunning):
		writeError(w, http.StatusServiceUnavailable, msgEngineNotRunning)
	default:
		h.fail(w, r, err)
	}
}

// grab serves POST /api/search/grab with grabRequestDTO. Empty resultId
// 400. A non-empty category is checked first (unknown 400, as POST
// /api/nzb). Search.Grab: search.ErrGrabFailed 502 with the error text;
// ErrNotFound 404 msgSearchExpired; ErrNotRunning 503. Then the category
// is the request's, else the result's suggested category (unknown 400),
// and Engine.AddNZB runs with Name and FileName = the result title,
// Source store.SourceSearch and Paused: 200 with the jobDTO;
// engine.ErrNotRunning 503; any other engine error 500 (logged).
func (h *handlers) grab(w http.ResponseWriter, r *http.Request) {
	var req grabRequestDTO
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.ResultID == "" {
		writeError(w, http.StatusBadRequest, "resultId must not be empty.")
		return
	}
	// Check the category first so a bad name does not fetch an NZB.
	if req.Category != "" {
		if _, ok := h.category(w, r, req.Category); !ok {
			return
		}
	}

	ctx := r.Context()
	g, err := h.deps.Search.Grab(ctx, req.ResultID)
	if errors.Is(err, search.ErrGrabFailed) {
		// The text is the plain message of the last failed source.
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	if err != nil {
		h.failSearch(w, r, fmt.Errorf("grab %s: %w", req.ResultID, err))
		return
	}

	name := req.Category
	if name == "" {
		name = g.SuggestedCategory
	}
	cat, ok := h.category(w, r, name)
	if !ok {
		return
	}
	v, err := h.deps.Engine.AddNZB(ctx, engine.AddRequest{
		Name:     g.Title,
		FileName: g.Title,
		Data:     g.NZB,
		Category: cat.Name,
		Paused:   req.Paused,
		Source:   store.SourceSearch,
		Indexer:  g.IndexerName,
	})
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, jobToDTO(v))
	case errors.Is(err, engine.ErrNotRunning):
		writeError(w, http.StatusServiceUnavailable, msgEngineNotRunning)
	default:
		h.log.ErrorContext(ctx, "add grabbed nzb",
			"result", req.ResultID, "indexer", g.IndexerName, "error", err)
		writeError(w, http.StatusInternalServerError, msgInternal)
	}
}

// recentSearches serves GET /api/search/recent: []recentSearchDTO from
// Store.RecentSearches, newest first, [] when none.
func (h *handlers) recentSearches(w http.ResponseWriter, r *http.Request) {
	all, err := h.deps.Store.RecentSearches(r.Context())
	if err != nil {
		h.fail(w, r, fmt.Errorf("recent searches: %w", err))
		return
	}
	out := make([]recentSearchDTO, len(all))
	for i, rs := range all {
		out[i] = recentSearchDTO{Query: rs.Query, At: formatTime(rs.At)}
	}
	writeJSON(w, http.StatusOK, out)
}

// savedSearches serves GET /api/search/saved: always [] (docs/search.md,
// "Store").
func (h *handlers) savedSearches(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, []savedSearchDTO{})
}

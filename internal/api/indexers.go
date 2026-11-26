package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"

	"downstream/internal/indexer"
	"downstream/internal/search"
	"downstream/internal/store"
)

// Indexer routes (docs/api.md "Settings", docs/search.md "API handlers").
// Patterns as in servers.go. Indexer API keys are never returned, logged
// or put into an error message.

// Test error codes of IndexerTestResult.
const (
	errCodeKeyRejected = "key-rejected"
	errCodeNotNewznab  = "not-newznab"
)

// listIndexers serves GET /api/indexers: []indexerDTO in store order (by
// name, then id).
func (h *handlers) listIndexers(w http.ResponseWriter, r *http.Request) {
	all, err := h.deps.Store.ListIndexers(r.Context())
	if err != nil {
		h.fail(w, r, fmt.Errorf("list indexers: %w", err))
		return
	}
	out := make([]indexerDTO, len(all))
	for i, ix := range all {
		out[i] = indexerToDTO(ix)
	}
	writeJSON(w, http.StatusOK, out)
}

// decodeIndexerInput reads and validates an indexerInputDTO and moves an
// apikey query parameter out of the URL (see createIndexer). When ok is
// false the request has been answered.
func decodeIndexerInput(w http.ResponseWriter, r *http.Request) (in store.IndexerInput, ok bool) {
	var dto indexerInputDTO
	if !decodeJSON(w, r, &dto) {
		return in, false
	}
	name := strings.TrimSpace(dto.Name)
	if name == "" {
		writeError(w, http.StatusBadRequest, "name must not be empty.")
		return in, false
	}
	rawURL := strings.TrimSpace(dto.URL)
	u, err := url.Parse(rawURL)
	// The parse error would quote the URL and its key, so it is not passed on.
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		writeError(w, http.StatusBadRequest, "url must be an http or https URL with a host.")
		return in, false
	}
	// User info is a credential and would come back in GET /api/indexers;
	// a ";" in the query could hide an apikey from removeAPIKey.
	if u.User != nil || strings.Contains(u.RawQuery, ";") {
		writeError(w, http.StatusBadRequest, "url must not contain a user name, password or \";\". Put the API key in its own field.")
		return in, false
	}
	// An empty key means "keep the stored one", as in the UI's mock.
	key := dto.APIKey
	if key != nil && *key == "" {
		key = nil
	}
	if urlKey, found := removeAPIKey(u); found {
		rawURL = u.String()
		if key == nil && urlKey != "" {
			key = &urlKey
		}
	}
	return store.IndexerInput{Name: name, URL: rawURL, APIKey: key, Enabled: dto.Enabled}, true
}

// removeAPIKey removes every apikey query parameter (any case) from u,
// keeping the other parameters in their order. It returns the value of the
// first one and whether there was one.
func removeAPIKey(u *url.URL) (key string, found bool) {
	if u.RawQuery == "" {
		return "", false
	}
	var kept []string
	for _, part := range strings.Split(u.RawQuery, "&") {
		rawName, rawVal, _ := strings.Cut(part, "=")
		name, err := url.QueryUnescape(rawName)
		if err != nil {
			name = rawName
		}
		if !strings.EqualFold(name, "apikey") {
			kept = append(kept, part)
			continue
		}
		if !found {
			key, err = url.QueryUnescape(rawVal)
			if err != nil {
				key = rawVal
			}
			found = true
		}
	}
	if found {
		u.RawQuery = strings.Join(kept, "&")
		u.ForceQuery = false
	}
	return key, found
}

// createIndexer serves POST /api/indexers with an indexerInputDTO and
// answers 201 with the indexerDTO. Validation (400 with a plain message
// naming the field): name not empty after trimming; url an http or https
// URL with a host, without user info and without ";" in the query. An
// apikey query parameter (any case) is removed from the URL; when the
// input has no apiKey (absent, null or ""), a non-empty value from the URL
// becomes the key. The
// stored URL is the input URL without that parameter.
func (h *handlers) createIndexer(w http.ResponseWriter, r *http.Request) {
	in, ok := decodeIndexerInput(w, r)
	if !ok {
		return
	}
	ix, err := h.deps.Store.CreateIndexer(r.Context(), in)
	if err != nil {
		h.fail(w, r, fmt.Errorf("create indexer: %w", err))
		return
	}
	writeJSON(w, http.StatusCreated, indexerToDTO(ix))
}

// updateIndexer serves PUT /api/indexers/{id}: like createIndexer, 200;
// an absent apiKey keeps the stored key. Unknown id 404.
func (h *handlers) updateIndexer(w http.ResponseWriter, r *http.Request) {
	in, ok := decodeIndexerInput(w, r)
	if !ok {
		return
	}
	ix, err := h.deps.Store.UpdateIndexer(r.Context(), chi.URLParam(r, "id"), in)
	if err != nil {
		h.failGone(w, r, fmt.Errorf("update indexer: %w", err), msgIndexerGone)
		return
	}
	writeJSON(w, http.StatusOK, indexerToDTO(ix))
}

// deleteIndexer serves DELETE /api/indexers/{id}: 204, unknown id 404.
func (h *handlers) deleteIndexer(w http.ResponseWriter, r *http.Request) {
	if err := h.deps.Store.DeleteIndexer(r.Context(), chi.URLParam(r, "id")); err != nil {
		h.failGone(w, r, fmt.Errorf("delete indexer: %w", err), msgIndexerGone)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// testIndexer serves POST /api/indexers/{id}/test: reads the indexer
// (unknown id 404), then Search.RefreshCaps, which stores caps and
// status (search.ErrNotRunning 503, store.ErrNotFound 404). A test that
// runs and fails is 200 with ok false, an error code and a plain message
// naming the indexer (<Name> is the indexer name):
//   - ok: "Connected to <Name>.", caps set
//   - indexer.ErrKeyRejected: "key-rejected", "<Name> rejected the API key."
//   - indexer.ErrNotNewznab: "not-newznab", "<Name> did not answer like a
//     Newznab indexer. Check the URL."
//   - indexer.ErrRateLimited: "unreachable", "<Name> reached its API
//     limit. Try again later."
//   - other *indexer.APIError: "unreachable", "<Name> answered:
//     <Description>"
//   - indexer.ErrUnreachable, a timeout and other indexer errors:
//     "unreachable", "Could not reach <Name>."
//
// Any other error (the store could not save the caps) is not a test
// outcome: 500, logged. Caps is null unless ok. The failure is logged with indexer id and name,
// never the URL or key.
func (h *handlers) testIndexer(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ix, err := h.deps.Store.Indexer(r.Context(), id)
	if err != nil {
		h.failGone(w, r, fmt.Errorf("read indexer %s: %w", id, err), msgIndexerGone)
		return
	}
	caps, err := h.deps.Search.RefreshCaps(r.Context(), id)
	switch {
	case errors.Is(err, search.ErrNotRunning):
		writeError(w, http.StatusServiceUnavailable, msgEngineNotRunning)
		return
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, msgIndexerGone)
		return
	case err != nil && !isIndexerOutcome(err):
		h.fail(w, r, fmt.Errorf("test indexer %s: %w", id, err))
		return
	}
	writeJSON(w, http.StatusOK, h.indexerTestResult(r.Context(), ix.ID, ix.Name, caps, err))
}

// testIndexerInput serves POST /api/indexers/test with an unsaved
// indexerInputDTO: validated and key-extracted like createIndexer, then
// indexer.New(...).Caps with Deps.HTTPClient under a
// search.DefaultTimeout deadline. Nothing is stored. Result as
// testIndexer.
func (h *handlers) testIndexerInput(w http.ResponseWriter, r *http.Request) {
	in, ok := decodeIndexerInput(w, r)
	if !ok {
		return
	}
	cfg := indexer.Config{URL: in.URL, HTTPClient: h.deps.HTTPClient}
	if in.APIKey != nil {
		cfg.APIKey = *in.APIKey
	}
	var caps indexer.Caps
	client, err := indexer.New(cfg)
	if err == nil {
		ctx, cancel := context.WithTimeout(r.Context(), search.DefaultTimeout)
		caps, err = client.Caps(ctx)
		cancel()
	}
	writeJSON(w, http.StatusOK, h.indexerTestResult(r.Context(), "", in.Name, caps, err))
}

// indexerTestResult turns the outcome of a caps request into the
// IndexerTestResult of testIndexer and logs a failure. id is "" for an
// unsaved indexer.
func (h *handlers) indexerTestResult(ctx context.Context, id, name string, caps indexer.Caps, err error) indexerTestResultDTO {
	if err == nil {
		dto := capsToDTO(caps)
		return indexerTestResultDTO{OK: true, Message: "Connected to " + name + ".", Caps: &dto}
	}
	// Errors of internal/indexer never contain the key or the URL query.
	h.log.InfoContext(ctx, "indexer test failed", "indexer", id, "name", name, "error", err)
	code, msg := describeIndexerError(name, err)
	return indexerTestResultDTO{Error: &code, Message: msg}
}

// isIndexerOutcome reports whether err is an answer (or the lack of one)
// from the indexer, as opposed to a failure inside Downstream.
func isIndexerOutcome(err error) bool {
	var apiErr *indexer.APIError
	return errors.Is(err, indexer.ErrKeyRejected) || errors.Is(err, indexer.ErrNotNewznab) ||
		errors.Is(err, indexer.ErrRateLimited) || errors.Is(err, indexer.ErrUnreachable) ||
		errors.Is(err, indexer.ErrNotNZB) || errors.Is(err, indexer.ErrNoSuchItem) ||
		errors.Is(err, context.DeadlineExceeded) || errors.As(err, &apiErr)
}

// describeIndexerError maps a caps error to the error code and message of
// testIndexer.
func describeIndexerError(name string, err error) (code, msg string) {
	var apiErr *indexer.APIError
	switch {
	case errors.Is(err, indexer.ErrKeyRejected):
		return errCodeKeyRejected, name + " rejected the API key."
	case errors.Is(err, indexer.ErrNotNewznab):
		return errCodeNotNewznab, name + " did not answer like a Newznab indexer. Check the URL."
	case errors.Is(err, indexer.ErrRateLimited):
		return errCodeUnreachable, name + " reached its API limit. Try again later."
	case errors.As(err, &apiErr):
		return errCodeUnreachable, name + " answered: " + apiErr.Description
	default:
		return errCodeUnreachable, "Could not reach " + name + "."
	}
}

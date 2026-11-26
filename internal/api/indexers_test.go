package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"downstream/internal/indexer"
	"downstream/internal/search"
	"downstream/internal/store"
)

const (
	idxKey      = "IDXKEY-first-7f3a9c"
	idxKey2     = "IDXKEY-second-b81d2e"
	idxURLKey   = "IDXKEY-fromurl-55c0aa"
	idxUnsavedK = "IDXKEY-unsaved-d4e7f1"
)

var indexerKeys = []string{"id", "name", "url", "hasApiKey", "enabled", "status", "lastSearchAt"}

var indexerTestKeys = []string{"ok", "error", "message", "caps"}

// validIndexer is a valid IndexerInput body.
func validIndexer(mod func(m map[string]any)) map[string]any {
	m := map[string]any{
		"name":    "NZBgeek",
		"url":     "https://api.nzbgeek.example/api",
		"apiKey":  idxKey,
		"enabled": true,
	}
	if mod != nil {
		mod(m)
	}
	return m
}

func checkIndexerShape(t *testing.T, what string, ix map[string]any) {
	t.Helper()
	assertKeys(t, what, ix, indexerKeys...)
	for _, k := range []string{"id", "name", "url", "status"} {
		str(t, what, ix, k)
	}
	boolean(t, what, ix, "hasApiKey")
	boolean(t, what, ix, "enabled")
	if !isNull(ix, "lastSearchAt") {
		assertTimestamp(t, what+".lastSearchAt", str(t, what, ix, "lastSearchAt"))
	}
}

// createIndexer sends POST /api/indexers and expects 201.
func (e *testEnv) createIndexer(t *testing.T, body any) map[string]any {
	t.Helper()
	res := e.send(t, http.MethodPost, "/api/indexers", body).want(t, http.StatusCreated)
	ix := res.object(t)
	checkIndexerShape(t, "created indexer", ix)
	return ix
}

// listIndexers returns GET /api/indexers.
func (e *testEnv) listIndexers(t *testing.T) []map[string]any {
	t.Helper()
	raw := e.get(t, "/api/indexers").want(t, http.StatusOK).array(t)
	out := make([]map[string]any, len(raw))
	for i, r := range raw {
		ix, ok := r.(map[string]any)
		if !ok {
			t.Fatalf("indexers[%d] = %#v, want an object", i, r)
		}
		checkIndexerShape(t, fmt.Sprintf("indexers[%d]", i), ix)
		out[i] = ix
	}
	return out
}

// storedIndexer reads an indexer from the store.
func (e *testEnv) storedIndexer(t *testing.T, id string) store.Indexer {
	t.Helper()
	ix, err := e.st.Indexer(t.Context(), id)
	if err != nil {
		t.Fatalf("store.Indexer(%s): %v", id, err)
	}
	return ix
}

// storeIndexer writes an indexer straight to the store.
func (e *testEnv) storeIndexer(t *testing.T, name, rawURL, key string, enabled bool) store.Indexer {
	t.Helper()
	ix, err := e.st.CreateIndexer(t.Context(), store.IndexerInput{Name: name, URL: rawURL, APIKey: &key, Enabled: enabled})
	if err != nil {
		t.Fatalf("store.CreateIndexer(%s): %v", name, err)
	}
	return ix
}

// wantNoIndexers fails when anything is stored.
func (e *testEnv) wantNoIndexers(t *testing.T) {
	t.Helper()
	all, err := e.st.ListIndexers(t.Context())
	if err != nil {
		t.Fatalf("store.ListIndexers: %v", err)
	}
	if len(all) != 0 {
		t.Errorf("store has %d indexers, want none", len(all))
	}
}

func assertNoKey(t *testing.T, what string, body []byte, keys ...string) {
	t.Helper()
	for _, k := range keys {
		if k != "" && bytes.Contains(body, []byte(k)) {
			t.Errorf("%s contains the API key %q: %s", what, k, body)
		}
	}
}

// docs/api.md "Settings" and Conventions: GET /api/indexers is [] when
// empty and lists by name (indexers.go listIndexers).
func TestListIndexers(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	if got := env.listIndexers(t); len(got) != 0 {
		t.Fatalf("indexers = %v, want []", got)
	}

	for _, n := range []string{"Gamma", "Alpha", "Beta"} {
		env.createIndexer(t, validIndexer(func(m map[string]any) { m["name"] = n }))
	}
	res := env.get(t, "/api/indexers").want(t, http.StatusOK)
	assertNoKey(t, "GET /api/indexers", res.Body, idxKey)
	got := env.listIndexers(t)
	var names []string
	for _, ix := range got {
		names = append(names, str(t, "indexer", ix, "name"))
	}
	if want := []string{"Alpha", "Beta", "Gamma"}; !reflect.DeepEqual(names, want) {
		t.Errorf("names = %v, want %v (store order: by name)", names, want)
	}
}

// indexers.go createIndexer: 201 with the indexer; dto.go indexerDTO: the
// key is never returned, status "untested" for a new indexer, "disabled"
// when not enabled, lastSearchAt null before the first search.
func TestCreateIndexer(t *testing.T) {
	tests := []struct {
		name        string
		mod         func(m map[string]any)
		wantHasKey  bool
		wantStatus  string
		wantEnabled bool
		wantKey     string
	}{
		{name: "full input", wantHasKey: true, wantStatus: "untested", wantEnabled: true, wantKey: idxKey},
		{name: "disabled", mod: func(m map[string]any) { m["enabled"] = false }, wantHasKey: true, wantStatus: "disabled", wantKey: idxKey},
		{name: "no apiKey field", mod: func(m map[string]any) { delete(m, "apiKey") }, wantStatus: "untested", wantEnabled: true},
		{name: "null apiKey", mod: func(m map[string]any) { m["apiKey"] = nil }, wantStatus: "untested", wantEnabled: true},
		{name: "plain http", mod: func(m map[string]any) { m["url"] = "http://192.0.2.10:5076/api" }, wantHasKey: true, wantStatus: "untested", wantEnabled: true, wantKey: idxKey},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{notRunning: true})
			in := validIndexer(tt.mod)
			res := env.send(t, http.MethodPost, "/api/indexers", in).want(t, http.StatusCreated)
			assertNoKey(t, "response", res.Body, idxKey)
			ix := res.object(t)
			checkIndexerShape(t, "indexer", ix)

			id := str(t, "indexer", ix, "id")
			if id == "" {
				t.Fatal("indexer has no id")
			}
			if ix["name"] != in["name"] || ix["url"] != in["url"] {
				t.Errorf("name/url = %v/%v, want %v/%v", ix["name"], ix["url"], in["name"], in["url"])
			}
			if got := boolean(t, "indexer", ix, "enabled"); got != tt.wantEnabled {
				t.Errorf("enabled = %v, want %v", got, tt.wantEnabled)
			}
			if got := boolean(t, "indexer", ix, "hasApiKey"); got != tt.wantHasKey {
				t.Errorf("hasApiKey = %v, want %v", got, tt.wantHasKey)
			}
			if got := str(t, "indexer", ix, "status"); got != tt.wantStatus {
				t.Errorf("status = %q, want %q", got, tt.wantStatus)
			}
			assertNull(t, "indexer", ix, "lastSearchAt")

			stored := env.storedIndexer(t, id)
			if stored.APIKey != tt.wantKey {
				t.Errorf("stored key = %q, want %q", stored.APIKey, tt.wantKey)
			}
			if stored.URL != in["url"] {
				t.Errorf("stored url = %q, want %q", stored.URL, in["url"])
			}

			list := env.listIndexers(t)
			if len(list) != 1 || !reflect.DeepEqual(list[0], ix) {
				t.Errorf("GET /api/indexers = %v, want [%v]", list, ix)
			}
		})
	}
}

// dto.go indexerDTO: status "disabled" for a disabled indexer, else the
// stored status; lastSearchAt is the stored time once set.
func TestIndexerStatusAndLastSearch(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	on := env.storeIndexer(t, "Alpha", "https://alpha.example/api", idxKey, true)
	off := env.storeIndexer(t, "Beta", "https://beta.example/api", idxKey, false)
	searched := time.Date(2026, 11, 20, 18, 4, 5, 0, time.FixedZone("CET", 3600))
	for _, id := range []string{on.ID, off.ID} {
		if err := env.st.SetIndexerStatus(t.Context(), id, store.IndexerKeyRejected, searched); err != nil {
			t.Fatalf("SetIndexerStatus: %v", err)
		}
	}

	list := env.listIndexers(t)
	if len(list) != 2 {
		t.Fatalf("got %d indexers, want 2", len(list))
	}
	if got := list[0]["status"]; got != "key-rejected" {
		t.Errorf("enabled indexer status = %v, want key-rejected", got)
	}
	if got := list[1]["status"]; got != "disabled" {
		t.Errorf("disabled indexer status = %v, want disabled", got)
	}
	for i, ix := range list {
		s := str(t, "indexer", ix, "lastSearchAt")
		assertTimestamp(t, fmt.Sprintf("indexers[%d].lastSearchAt", i), s)
		if at, err := time.Parse(time.RFC3339, s); err != nil || !at.Equal(searched) {
			t.Errorf("indexers[%d].lastSearchAt = %q, want %s", i, s, searched.UTC().Format(time.RFC3339))
		}
	}
}

// indexers.go createIndexer: an apikey query parameter (any case) is
// removed from the URL; without an input apiKey its value becomes the key.
// docs/api.md "Settings": indexer URLs are stored without the API key.
func TestCreateIndexerExtractsKeyFromURL(t *testing.T) {
	tests := []struct {
		name   string
		url    string
		apiKey any // nil: field absent
		// wantURL is the exact stored URL; wantQuery, when set, is checked
		// instead as parsed parameters, because the contract does not fix
		// the parameter order.
		wantURL   string
		wantQuery url.Values
		wantKey   string
		absentKey []string // values that must not be stored or returned
	}{
		{
			name: "key and another parameter", url: "https://idx.example/api?apikey=" + idxURLKey + "&foo=1",
			wantURL: "https://idx.example/api?foo=1", wantKey: idxURLKey,
		},
		{
			name: "explicit apiKey wins", url: "https://idx.example/api?apikey=" + idxURLKey + "&foo=1", apiKey: idxKey,
			wantURL: "https://idx.example/api?foo=1", wantKey: idxKey, absentKey: []string{idxURLKey},
		},
		{
			// Decision (contract silent): with no other parameter left, the
			// URL has no "?".
			name: "upper case APIKEY only", url: "https://idx.example/api?APIKEY=" + idxURLKey,
			wantURL: "https://idx.example/api", wantKey: idxURLKey,
		},
		{
			name: "mixed case ApiKey between parameters", url: "https://idx.example/newznab/api?foo=1&ApiKey=" + idxURLKey + "&bar=2",
			wantQuery: url.Values{"foo": {"1"}, "bar": {"2"}}, wantKey: idxURLKey,
		},
		{
			name: "no key in the URL", url: "https://idx.example/api?foo=1", apiKey: idxKey,
			wantURL: "https://idx.example/api?foo=1", wantKey: idxKey,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{notRunning: true})
			in := validIndexer(func(m map[string]any) {
				m["url"] = tt.url
				delete(m, "apiKey")
				if tt.apiKey != nil {
					m["apiKey"] = tt.apiKey
				}
			})
			res := env.send(t, http.MethodPost, "/api/indexers", in).want(t, http.StatusCreated)
			assertNoKey(t, "response", res.Body, idxURLKey, idxKey)
			ix := res.object(t)
			checkIndexerShape(t, "indexer", ix)
			if !boolean(t, "indexer", ix, "hasApiKey") {
				t.Error("hasApiKey = false, want true")
			}

			stored := env.storedIndexer(t, str(t, "indexer", ix, "id"))
			if stored.APIKey != tt.wantKey {
				t.Errorf("stored key = %q, want %q", stored.APIKey, tt.wantKey)
			}
			if got := str(t, "indexer", ix, "url"); got != stored.URL {
				t.Errorf("response url = %q, stored url = %q, want the same", got, stored.URL)
			}
			if strings.Contains(strings.ToLower(stored.URL), "apikey") {
				t.Errorf("stored url %q still has an apikey parameter", stored.URL)
			}
			for _, k := range tt.absentKey {
				if strings.Contains(stored.URL, k) || stored.APIKey == k {
					t.Errorf("the overridden URL key %q is still stored (url %q)", k, stored.URL)
				}
			}
			if tt.wantQuery == nil {
				if stored.URL != tt.wantURL {
					t.Errorf("stored url = %q, want %q", stored.URL, tt.wantURL)
				}
				return
			}
			u, err := url.Parse(stored.URL)
			if err != nil {
				t.Fatalf("stored url %q does not parse: %v", stored.URL, err)
			}
			if u.Scheme != "https" || u.Host != "idx.example" || u.Path != "/newznab/api" {
				t.Errorf("stored url = %q, want https://idx.example/newznab/api with the other parameters", stored.URL)
			}
			if got := u.Query(); !reflect.DeepEqual(got, tt.wantQuery) {
				t.Errorf("stored url parameters = %v, want %v", got, tt.wantQuery)
			}
		})
	}
}

// indexerValidationCases are the 400 cases of indexers.go createIndexer:
// name not empty after trimming, url http(s) with a host, valid JSON.
var indexerValidationCases = []struct {
	name string
	body any
	// field must appear in the message (case-insensitive); "" for bad JSON.
	field string
}{
	{name: "empty name", body: validIndexer(func(m map[string]any) { m["name"] = "" }), field: "name"},
	{name: "whitespace name", body: validIndexer(func(m map[string]any) { m["name"] = " \t " }), field: "name"},
	{name: "missing name", body: validIndexer(func(m map[string]any) { delete(m, "name") }), field: "name"},
	{name: "empty url", body: validIndexer(func(m map[string]any) { m["url"] = "" }), field: "url"},
	{name: "url without scheme", body: validIndexer(func(m map[string]any) { m["url"] = "idx.example/api" }), field: "url"},
	{name: "ftp url", body: validIndexer(func(m map[string]any) { m["url"] = "ftp://idx.example/api" }), field: "url"},
	{name: "url without host", body: validIndexer(func(m map[string]any) { m["url"] = "https:///api" }), field: "url"},
	{name: "scheme only", body: validIndexer(func(m map[string]any) { m["url"] = "https://" }), field: "url"},
	{name: "not a url", body: validIndexer(func(m map[string]any) { m["url"] = "::not a url" }), field: "url"},
	{name: "url with user info", body: validIndexer(func(m map[string]any) { m["url"] = "https://user:pw@idx.example/api" }), field: "url"},
	{name: "url with semicolon query", body: validIndexer(func(m map[string]any) { m["url"] = "https://idx.example/api?t=x;apikey=k" }), field: "url"},
	{name: "invalid json", body: `{"name": "x", "url": `},
	{name: "wrong type", body: `{"name": 5, "url": "https://idx.example"}`},
}

// indexers.go createIndexer: validation errors are 400 with a plain message
// naming the field; nothing is stored.
func TestCreateIndexerValidation(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	for _, tt := range indexerValidationCases {
		t.Run(tt.name, func(t *testing.T) {
			res := env.send(t, http.MethodPost, "/api/indexers", tt.body)
			msg := res.wantError(t, http.StatusBadRequest)
			if tt.field != "" && !strings.Contains(strings.ToLower(msg), tt.field) {
				t.Errorf("message %q does not name the field %q", msg, tt.field)
			}
			assertNoKey(t, "response", res.Body, idxKey)
		})
	}
	env.wantNoIndexers(t)
}

// indexers.go updateIndexer: like create, 200; an absent apiKey keeps the
// stored key; a given one replaces it; the key is still taken from the URL.
func TestUpdateIndexer(t *testing.T) {
	tests := []struct {
		name    string
		mod     func(m map[string]any)
		wantKey string
		wantURL string
	}{
		{name: "apiKey absent keeps the key", mod: func(m map[string]any) { delete(m, "apiKey") }, wantKey: idxKey, wantURL: "https://renamed.example/api"},
		{name: "apiKey null keeps the key", mod: func(m map[string]any) { m["apiKey"] = nil }, wantKey: idxKey, wantURL: "https://renamed.example/api"},
		{name: "apiKey empty keeps the key", mod: func(m map[string]any) { m["apiKey"] = "" }, wantKey: idxKey, wantURL: "https://renamed.example/api"},
		{
			name: "empty apikey in the URL keeps the key",
			mod: func(m map[string]any) {
				delete(m, "apiKey")
				m["url"] = "https://renamed.example/api?apikey="
			},
			wantKey: idxKey, wantURL: "https://renamed.example/api",
		},
		{name: "apiKey replaces the key", mod: func(m map[string]any) { m["apiKey"] = idxKey2 }, wantKey: idxKey2, wantURL: "https://renamed.example/api"},
		{
			name: "key from the URL",
			mod: func(m map[string]any) {
				delete(m, "apiKey")
				m["url"] = "https://renamed.example/api?apikey=" + idxURLKey
			},
			wantKey: idxURLKey, wantURL: "https://renamed.example/api",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{notRunning: true})
			id := str(t, "created", env.createIndexer(t, validIndexer(nil)), "id")

			in := validIndexer(func(m map[string]any) {
				m["name"] = "Renamed"
				m["url"] = "https://renamed.example/api"
				m["enabled"] = false
				tt.mod(m)
			})
			res := env.send(t, http.MethodPut, "/api/indexers/"+id, in).want(t, http.StatusOK)
			assertNoKey(t, "response", res.Body, idxKey, idxKey2, idxURLKey)
			ix := res.object(t)
			checkIndexerShape(t, "updated indexer", ix)
			if ix["id"] != id || ix["name"] != "Renamed" || ix["url"] != tt.wantURL || ix["enabled"] != false {
				t.Errorf("updated indexer = %v, want id %s, name Renamed, url %s, enabled false", ix, id, tt.wantURL)
			}
			if ix["status"] != "disabled" {
				t.Errorf("status = %v, want disabled", ix["status"])
			}
			if ix["hasApiKey"] != true {
				t.Errorf("hasApiKey = %v, want true", ix["hasApiKey"])
			}
			stored := env.storedIndexer(t, id)
			if stored.APIKey != tt.wantKey {
				t.Errorf("stored key = %q, want %q", stored.APIKey, tt.wantKey)
			}
			if stored.URL != tt.wantURL {
				t.Errorf("stored url = %q, want %q", stored.URL, tt.wantURL)
			}
		})
	}
}

// indexers.go updateIndexer: unknown id 404; invalid input 400 and the
// stored indexer is unchanged.
func TestUpdateIndexerErrors(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	env.send(t, http.MethodPut, "/api/indexers/no-such-id", validIndexer(nil)).wantError(t, http.StatusNotFound)

	created := env.createIndexer(t, validIndexer(nil))
	id := str(t, "created", created, "id")
	for _, tt := range indexerValidationCases {
		t.Run(tt.name, func(t *testing.T) {
			msg := env.send(t, http.MethodPut, "/api/indexers/"+id, tt.body).wantError(t, http.StatusBadRequest)
			if tt.field != "" && !strings.Contains(strings.ToLower(msg), tt.field) {
				t.Errorf("message %q does not name the field %q", msg, tt.field)
			}
		})
	}
	stored := env.storedIndexer(t, id)
	if stored.Name != "NZBgeek" || stored.URL != "https://api.nzbgeek.example/api" || stored.APIKey != idxKey || !stored.Enabled {
		t.Errorf("stored indexer changed by rejected updates: %+v", stored)
	}
}

// indexers.go deleteIndexer: 204, unknown id 404.
func TestDeleteIndexer(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	keep := str(t, "created", env.createIndexer(t, validIndexer(func(m map[string]any) { m["name"] = "Keep" })), "id")
	gone := str(t, "created", env.createIndexer(t, validIndexer(func(m map[string]any) { m["name"] = "Gone" })), "id")

	env.send(t, http.MethodDelete, "/api/indexers/"+gone, nil).wantNoContent(t)
	list := env.listIndexers(t)
	if len(list) != 1 || list[0]["id"] != keep {
		t.Errorf("indexers after delete = %v, want only %s", list, keep)
	}
	env.send(t, http.MethodDelete, "/api/indexers/"+gone, nil).wantError(t, http.StatusNotFound)
	env.send(t, http.MethodDelete, "/api/indexers/no-such-id", nil).wantError(t, http.StatusNotFound)
}

// ---------------------------------------------------------------------------
// Connection tests.

// testResult checks the IndexerTestResult shape and returns it.
func testResult(t *testing.T, res response) map[string]any {
	t.Helper()
	obj := res.want(t, http.StatusOK).object(t)
	assertKeys(t, "IndexerTestResult", obj, indexerTestKeys...)
	boolean(t, "IndexerTestResult", obj, "ok")
	str(t, "IndexerTestResult", obj, "message")
	return obj
}

// wantTestOK checks a passing test and returns the caps object.
func wantTestOK(t *testing.T, obj map[string]any, wantMsg string) map[string]any {
	t.Helper()
	if obj["ok"] != true {
		t.Fatalf("ok = %v, want true; result %v", obj["ok"], obj)
	}
	assertNull(t, "IndexerTestResult", obj, "error")
	if got := obj["message"]; got != wantMsg {
		t.Errorf("message = %v, want %q", got, wantMsg)
	}
	caps, ok := obj["caps"].(map[string]any)
	if !ok {
		t.Fatalf("caps = %#v, want an object", obj["caps"])
	}
	assertKeys(t, "caps", caps, "searchTypes", "categories")
	return caps
}

// wantTestFailed checks a failed test (dto.go indexerTestResultDTO: caps
// is set only when OK).
func wantTestFailed(t *testing.T, obj map[string]any, wantCode, wantMsg string) {
	t.Helper()
	if obj["ok"] != false {
		t.Errorf("ok = %v, want false", obj["ok"])
	}
	if got := obj["error"]; got != wantCode {
		t.Errorf("error = %v, want %q", got, wantCode)
	}
	if got := obj["message"]; got != wantMsg {
		t.Errorf("message = %v, want %q", got, wantMsg)
	}
	assertNull(t, "IndexerTestResult", obj, "caps")
}

// capsJSON is the caps object in the form a test compares it with.
type capsJSON struct {
	SearchTypes []string
	Categories  []catJSON
}

type catJSON struct {
	ID   int
	Name string
	Subs []subJSON
}

type subJSON struct {
	ID   int
	Name string
}

// decodeCaps checks the shape of a caps object and converts it.
func decodeCaps(t *testing.T, caps map[string]any) capsJSON {
	t.Helper()
	out := capsJSON{SearchTypes: []string{}, Categories: []catJSON{}}
	for i, v := range list(t, "caps", caps, "searchTypes") {
		s, ok := v.(string)
		if !ok {
			t.Fatalf("caps.searchTypes[%d] = %#v, want a string", i, v)
		}
		out.SearchTypes = append(out.SearchTypes, s)
	}
	for i, v := range list(t, "caps", caps, "categories") {
		what := fmt.Sprintf("caps.categories[%d]", i)
		c, ok := v.(map[string]any)
		if !ok {
			t.Fatalf("%s = %#v, want an object", what, v)
		}
		assertKeys(t, what, c, "id", "name", "subcategories")
		cat := catJSON{ID: int(num(t, what, c, "id")), Name: str(t, what, c, "name"), Subs: []subJSON{}}
		for j, sv := range list(t, what, c, "subcategories") {
			swhat := fmt.Sprintf("%s.subcategories[%d]", what, j)
			s, ok := sv.(map[string]any)
			if !ok {
				t.Fatalf("%s = %#v, want an object", swhat, sv)
			}
			assertKeys(t, swhat, s, "id", "name")
			cat.Subs = append(cat.Subs, subJSON{ID: int(num(t, swhat, s, "id")), Name: str(t, swhat, s, "name")})
		}
		out.Categories = append(out.Categories, cat)
	}
	return out
}

// docs/search.md "API handlers" and indexers.go testIndexer: the stored
// indexer is tested through Search.RefreshCaps; the result maps the caps,
// or the error to a code and a plain message naming the indexer.
func TestTestStoredIndexer(t *testing.T) {
	fullCaps := indexer.Caps{
		Search:   indexer.SearchCaps{Available: true, Params: []string{"q"}},
		TVSearch: indexer.SearchCaps{Available: true, Params: []string{"q", "season", "ep"}},
		Movie:    indexer.SearchCaps{Available: true, Params: []string{"q", "imdbid"}},
		Categories: []indexer.Category{
			{ID: 2000, Name: "Movies", Subcategories: []indexer.Category{{ID: 2040, Name: "HD"}, {ID: 2045, Name: "UHD"}}},
			{ID: 5000, Name: "TV"},
		},
	}
	tests := []struct {
		name     string
		caps     indexer.Caps
		err      error
		wantCode string // "" for ok
		wantMsg  string
		wantCaps capsJSON
	}{
		{
			name: "ok with every search type", caps: fullCaps,
			wantMsg: "Connected to Geek One.",
			wantCaps: capsJSON{
				SearchTypes: []string{"search", "tv-search", "movie-search"},
				Categories: []catJSON{
					{ID: 2000, Name: "Movies", Subs: []subJSON{{2040, "HD"}, {2045, "UHD"}}},
					{ID: 5000, Name: "TV", Subs: []subJSON{}},
				},
			},
		},
		{
			// dto.go indexerCapsDTO: "in that order, as far as available".
			name: "ok without tv-search",
			caps: indexer.Caps{
				Search: indexer.SearchCaps{Available: true},
				Movie:  indexer.SearchCaps{Available: true},
			},
			wantMsg:  "Connected to Geek One.",
			wantCaps: capsJSON{SearchTypes: []string{"search", "movie-search"}, Categories: []catJSON{}},
		},
		{
			name:     "ok with nothing available",
			caps:     indexer.Caps{},
			wantMsg:  "Connected to Geek One.",
			wantCaps: capsJSON{SearchTypes: []string{}, Categories: []catJSON{}},
		},
		{
			name: "key rejected", err: fmt.Errorf("caps: %w", indexer.ErrKeyRejected),
			wantCode: "key-rejected", wantMsg: "Geek One rejected the API key.",
		},
		{
			// errors.go APIError.Is: code 100 matches ErrKeyRejected.
			name: "key rejected as api error 100", err: fmt.Errorf("caps: %w", &indexer.APIError{Code: 100, Description: "Incorrect user credentials"}),
			wantCode: "key-rejected", wantMsg: "Geek One rejected the API key.",
		},
		{
			name: "key rejected as http 401", err: &indexer.APIError{HTTPStatus: 401, Description: "Unauthorized"},
			wantCode: "key-rejected", wantMsg: "Geek One rejected the API key.",
		},
		{
			name: "not newznab", err: fmt.Errorf("caps: %w", indexer.ErrNotNewznab),
			wantCode: "not-newznab", wantMsg: "Geek One did not answer like a Newznab indexer. Check the URL.",
		},
		{
			name: "rate limited code 500", err: &indexer.APIError{Code: 500, Description: "Request limit reached"},
			wantCode: "unreachable", wantMsg: "Geek One reached its API limit. Try again later.",
		},
		{
			name: "rate limited http 429", err: fmt.Errorf("caps: %w", &indexer.APIError{HTTPStatus: 429, Description: "Too Many Requests"}),
			wantCode: "unreachable", wantMsg: "Geek One reached its API limit. Try again later.",
		},
		{
			name: "other api error", err: &indexer.APIError{Code: 200, Description: "x"},
			wantCode: "unreachable", wantMsg: "Geek One answered: x",
		},
		{
			name: "other api error wrapped", err: fmt.Errorf("caps: %w", &indexer.APIError{Code: 201, Description: "Incorrect parameter"}),
			wantCode: "unreachable", wantMsg: "Geek One answered: Incorrect parameter",
		},
		{
			name: "unreachable", err: fmt.Errorf("caps: %w: dial tcp: connection refused", indexer.ErrUnreachable),
			wantCode: "unreachable", wantMsg: "Could not reach Geek One.",
		},
		{
			name: "deadline", err: fmt.Errorf("caps: %w", context.DeadlineExceeded),
			wantCode: "unreachable", wantMsg: "Could not reach Geek One.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := newFakeSearcher()
			fake.setCaps(tt.caps, tt.err)
			env := newEnv(t, envOpts{notRunning: true, search: fake})
			ix := env.storeIndexer(t, "Geek One", "https://geek-one.example/api", idxKey, true)

			res := env.send(t, http.MethodPost, "/api/indexers/"+ix.ID+"/test", nil)
			assertNoKey(t, "response", res.Body, idxKey)
			obj := testResult(t, res)
			if tt.wantCode == "" {
				caps := wantTestOK(t, obj, tt.wantMsg)
				if got := decodeCaps(t, caps); !reflect.DeepEqual(got, tt.wantCaps) {
					t.Errorf("caps = %+v, want %+v", got, tt.wantCaps)
				}
			} else {
				wantTestFailed(t, obj, tt.wantCode, tt.wantMsg)
			}

			calls := fake.callsOf("RefreshCaps")
			if len(calls) != 1 || calls[0].Args[0] != ix.ID {
				t.Errorf("RefreshCaps calls = %v, want one with id %s", calls, ix.ID)
			}
			logs := env.logs.String()
			if strings.Contains(logs, idxKey) {
				t.Errorf("the log contains the API key:\n%s", logs)
			}
			if strings.Contains(logs, "geek-one.example") {
				t.Errorf("the log contains the indexer URL:\n%s", logs)
			}
			// indexers.go testIndexer: the failure is logged with indexer
			// id and name.
			if tt.wantCode != "" && !strings.Contains(logs, ix.ID) {
				t.Errorf("the failed test is not logged with the indexer id %s:\n%s", ix.ID, logs)
			}
		})
	}
}

// indexers.go testIndexer: unknown id 404 (read before RefreshCaps);
// store.ErrNotFound from RefreshCaps 404; search.ErrNotRunning 503.
func TestTestStoredIndexerErrors(t *testing.T) {
	t.Run("unknown id", func(t *testing.T) {
		fake := newFakeSearcher()
		fake.setCaps(indexer.Caps{}, nil)
		env := newEnv(t, envOpts{notRunning: true, search: fake})
		env.send(t, http.MethodPost, "/api/indexers/no-such-id/test", nil).wantError(t, http.StatusNotFound)
		if calls := fake.callsOf("RefreshCaps"); len(calls) != 0 {
			t.Errorf("RefreshCaps called %d times for an unknown id, want 0", len(calls))
		}
	})
	tests := []struct {
		name string
		err  error
		want int
	}{
		{name: "deleted meanwhile", err: fmt.Errorf("refresh caps: %w", store.ErrNotFound), want: http.StatusNotFound},
		{name: "search not running", err: search.ErrNotRunning, want: http.StatusServiceUnavailable},
		{name: "search not running wrapped", err: fmt.Errorf("refresh caps: %w", search.ErrNotRunning), want: http.StatusServiceUnavailable},
		// Not an indexer answer (for example the store failed to save the
		// caps): the test itself could not run, docs/api.md Settings.
		{name: "not an indexer outcome", err: fmt.Errorf("save caps: %w", errors.New("database is locked")), want: http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := newFakeSearcher()
			fake.setCaps(indexer.Caps{}, tt.err)
			env := newEnv(t, envOpts{notRunning: true, search: fake})
			ix := env.storeIndexer(t, "Geek One", "https://geek-one.example/api", idxKey, true)
			res := env.send(t, http.MethodPost, "/api/indexers/"+ix.ID+"/test", nil)
			res.wantError(t, tt.want)
			assertNoKey(t, "response", res.Body, idxKey)
		})
	}
}

// ---------------------------------------------------------------------------
// Unsaved indexer test against an httptest Newznab server.

const capsXML = `<?xml version="1.0" encoding="UTF-8"?>
<caps>
  <limits max="100" default="50"/>
  <searching>
    <search available="yes" supportedParams="q"/>
    <tv-search available="yes" supportedParams="q,season,ep"/>
    <movie-search available="no" supportedParams="q,imdbid"/>
  </searching>
  <categories>
    <category id="2000" name="Movies">
      <subcat id="2040" name="HD"/>
      <subcat id="2045" name="UHD"/>
    </category>
    <category id="5000" name="TV"/>
  </categories>
</caps>`

const loginHTML = `<!DOCTYPE html>
<html><head><title>Example Indexer - Login</title></head>
<body><form method="post" action="/login"><input type="password" name="password"></form></body></html>`

// newznabReq is one request the fake indexer saw.
type newznabReq struct {
	Path   string
	T      string
	APIKey []string
}

// newznab is a fake Newznab indexer that answers every request with one
// body.
type newznab struct {
	srv  *httptest.Server
	mu   sync.Mutex
	reqs []newznabReq
}

func newNewznab(t *testing.T, contentType, body string) *newznab {
	t.Helper()
	n := &newznab{}
	n.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		n.mu.Lock()
		n.reqs = append(n.reqs, newznabReq{Path: r.URL.Path, T: q.Get("t"), APIKey: q["apikey"]})
		n.mu.Unlock()
		w.Header().Set("Content-Type", contentType)
		_, _ = fmt.Fprint(w, body)
	}))
	t.Cleanup(n.srv.Close)
	return n
}

func (n *newznab) requests() []newznabReq {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]newznabReq(nil), n.reqs...)
}

// countingTransport counts the requests sent through Deps.HTTPClient.
type countingTransport struct{ n atomic.Int32 }

func (c *countingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	c.n.Add(1)
	return http.DefaultTransport.RoundTrip(r)
}

// indexers.go testIndexerInput: an unsaved input is validated and
// key-extracted like createIndexer, then indexer.New(...).Caps runs with
// Deps.HTTPClient. Nothing is stored. Results as testIndexer.
func TestTestUnsavedIndexer(t *testing.T) {
	tests := []struct {
		name        string
		contentType string
		body        string
		closed      bool
		// urlKey puts the key into the URL instead of the apiKey field.
		urlKey   bool
		wantCode string
		wantMsg  string
	}{
		{name: "ok", contentType: "application/xml", body: capsXML, wantMsg: "Connected to Fresh Indexer."},
		{name: "ok with the key in the url", contentType: "application/xml", body: capsXML, urlKey: true, wantMsg: "Connected to Fresh Indexer."},
		{
			name: "key rejected", contentType: "application/xml",
			body:     `<?xml version="1.0" encoding="UTF-8"?><error code="100" description="Incorrect user credentials"/>`,
			wantCode: "key-rejected", wantMsg: "Fresh Indexer rejected the API key.",
		},
		{
			name: "html login page", contentType: "text/html; charset=utf-8", body: loginHTML,
			wantCode: "not-newznab", wantMsg: "Fresh Indexer did not answer like a Newznab indexer. Check the URL.",
		},
		{
			name: "rate limited", contentType: "application/xml",
			body:     `<?xml version="1.0" encoding="UTF-8"?><error code="500" description="Request limit reached"/>`,
			wantCode: "unreachable", wantMsg: "Fresh Indexer reached its API limit. Try again later.",
		},
		{
			name: "other api error", contentType: "application/xml",
			body:     `<?xml version="1.0" encoding="UTF-8"?><error code="201" description="Incorrect parameter"/>`,
			wantCode: "unreachable", wantMsg: "Fresh Indexer answered: Incorrect parameter",
		},
		{name: "closed server", closed: true, wantCode: "unreachable", wantMsg: "Could not reach Fresh Indexer."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := newFakeSearcher()
			tr := &countingTransport{}
			env := newEnv(t, envOpts{notRunning: true, search: fake, httpClient: &http.Client{Transport: tr}})
			nz := newNewznab(t, tt.contentType, tt.body)
			if tt.closed {
				nz.srv.Close()
			}
			in := map[string]any{"name": "Fresh Indexer", "url": nz.srv.URL + "/api", "apiKey": idxUnsavedK, "enabled": true}
			if tt.urlKey {
				delete(in, "apiKey")
				in["url"] = nz.srv.URL + "/api?apikey=" + idxUnsavedK
			}

			res := env.send(t, http.MethodPost, "/api/indexers/test", in)
			assertNoKey(t, "response", res.Body, idxUnsavedK)
			obj := testResult(t, res)
			if tt.wantCode == "" {
				caps := decodeCaps(t, wantTestOK(t, obj, tt.wantMsg))
				want := capsJSON{
					SearchTypes: []string{"search", "tv-search"},
					Categories: []catJSON{
						{ID: 2000, Name: "Movies", Subs: []subJSON{{2040, "HD"}, {2045, "UHD"}}},
						{ID: 5000, Name: "TV", Subs: []subJSON{}},
					},
				}
				if !reflect.DeepEqual(caps, want) {
					t.Errorf("caps = %+v, want %+v", caps, want)
				}
			} else {
				wantTestFailed(t, obj, tt.wantCode, tt.wantMsg)
			}

			if tr.n.Load() == 0 {
				t.Error("no request went through Deps.HTTPClient")
			}
			if !tt.closed {
				reqs := nz.requests()
				if len(reqs) != 1 {
					t.Fatalf("indexer saw %d requests, want 1", len(reqs))
				}
				// internal/indexer client.go: GET <url>/api?t=caps&apikey=...
				if reqs[0].T != "caps" || reqs[0].Path != "/api" {
					t.Errorf("request = %+v, want t=caps on /api", reqs[0])
				}
				if !reflect.DeepEqual(reqs[0].APIKey, []string{idxUnsavedK}) {
					t.Errorf("apikey sent = %q, want exactly [%q]", reqs[0].APIKey, idxUnsavedK)
				}
			}
			env.wantNoIndexers(t)
			if calls := fake.callsOf("RefreshCaps"); len(calls) != 0 {
				t.Errorf("RefreshCaps called %d times for an unsaved indexer, want 0", len(calls))
			}
			if logs := env.logs.String(); strings.Contains(logs, idxUnsavedK) {
				t.Errorf("the log contains the API key:\n%s", logs)
			}
		})
	}
}

// indexers.go testIndexerInput: validated like createIndexer; nothing is
// sent and nothing stored.
func TestTestUnsavedIndexerValidation(t *testing.T) {
	tr := &countingTransport{}
	env := newEnv(t, envOpts{notRunning: true, httpClient: &http.Client{Transport: tr}})
	for _, tt := range indexerValidationCases {
		t.Run(tt.name, func(t *testing.T) {
			msg := env.send(t, http.MethodPost, "/api/indexers/test", tt.body).wantError(t, http.StatusBadRequest)
			if tt.field != "" && !strings.Contains(strings.ToLower(msg), tt.field) {
				t.Errorf("message %q does not name the field %q", msg, tt.field)
			}
		})
	}
	if n := tr.n.Load(); n != 0 {
		t.Errorf("%d requests sent for invalid input, want 0", n)
	}
	env.wantNoIndexers(t)
}

// CLAUDE.md "Never log ... API keys", docs/api.md "Settings": a full round
// of indexer routes leaves no key in the daemon log.
func TestIndexerKeysNeverLogged(t *testing.T) {
	fake := newFakeSearcher()
	fake.setCaps(indexer.Caps{}, fmt.Errorf("caps: %w", indexer.ErrUnreachable))
	env := newEnv(t, envOpts{notRunning: true, search: fake})

	ix := env.createIndexer(t, validIndexer(func(m map[string]any) {
		delete(m, "apiKey")
		m["url"] = "https://idx.example/api?apikey=" + idxURLKey
	}))
	id := str(t, "indexer", ix, "id")
	env.send(t, http.MethodPut, "/api/indexers/"+id, validIndexer(func(m map[string]any) { m["apiKey"] = idxKey2 })).want(t, http.StatusOK)
	testResult(t, env.send(t, http.MethodPost, "/api/indexers/"+id+"/test", nil))

	for _, body := range []string{capsXML, `<error code="100" description="Incorrect user credentials"/>`, loginHTML} {
		nz := newNewznab(t, "application/xml", body)
		testResult(t, env.send(t, http.MethodPost, "/api/indexers/test",
			map[string]any{"name": "Fresh", "url": nz.srv.URL + "/api?apikey=" + idxUnsavedK, "enabled": true}))
	}
	closed := newNewznab(t, "application/xml", capsXML)
	closed.srv.Close()
	testResult(t, env.send(t, http.MethodPost, "/api/indexers/test",
		map[string]any{"name": "Fresh", "url": closed.srv.URL + "/api?apikey=" + idxUnsavedK, "enabled": true}))

	env.send(t, http.MethodPost, "/api/indexers", validIndexer(func(m map[string]any) {
		m["name"] = ""
		m["url"] = "https://idx.example/api?apikey=" + idxKey
	})).wantError(t, http.StatusBadRequest)

	logs := env.logs.String()
	for _, k := range []string{idxKey, idxKey2, idxURLKey, idxUnsavedK} {
		if strings.Contains(logs, k) {
			t.Errorf("the log contains the API key %q:\n%s", k, logs)
		}
	}
}

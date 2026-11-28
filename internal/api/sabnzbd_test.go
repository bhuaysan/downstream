package api

// Tests for the SABnzbd API (docs/specs/sabnzbd.md, docs/api.md "SABnzbd
// API"): the pure helpers, routing and authentication, mode=version and
// mode=get_config, and the two settings routes for the SABnzbd key. The add,
// queue and history modes are in sabnzbd_add_test.go, sabnzbd_queue_test.go
// and sabnzbd_history_test.go.
//
// Responses are decoded into map[string]any so the JSON types the *arr apps
// parse are checked: "mb" is a string, "bytes" a number, "slots" an array
// that is never null.

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"math"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"downstream/internal/engine"
	"downstream/internal/store"
)

const (
	// sabVersionText is what mode=version reports (sabnzbd.md "mode=version").
	sabVersionText = "4.5.5"

	sabMsgKeyRequired  = "API Key Required"
	sabMsgKeyIncorrect = "API Key Incorrect"
	sabMsgNotImpl      = "not implemented"
)

var (
	sabKeyPattern      = regexp.MustCompile(`^[0-9a-f]{32}$`)
	sabMBPattern       = regexp.MustCompile(`^\d+\.\d{2}$`)
	sabPercentPattern  = regexp.MustCompile(`^\d+$`)
	sabTimeLeftPattern = regexp.MustCompile(`^\d+:\d{2}:\d{2}(:\d{2})?$`)
)

// ---------------------------------------------------------------------------
// Request helpers. Requests carry no X-Api-Key, no cookie, no Origin and no
// Sec-Fetch-Site, as the *arr apps send them.

// sabKey returns the SABnzbd key of the env's store.
func (e *testEnv) sabKey(t *testing.T) string {
	t.Helper()
	key, err := e.st.SabnzbdKey(t.Context())
	if err != nil {
		t.Fatalf("store.SabnzbdKey: %v", err)
	}
	return key
}

// sabQuery builds the query string the way Sonarr orders it: mode first,
// then the call's parameters, then apikey (left out when key is "") and
// output=json (sabnzbd.md "Transport").
func sabQuery(key, mode string, kv ...string) string {
	if len(kv)%2 != 0 {
		panic("sabQuery: odd number of key/value arguments")
	}
	parts := []string{"mode=" + url.QueryEscape(mode)}
	for i := 0; i < len(kv); i += 2 {
		parts = append(parts, url.QueryEscape(kv[i])+"="+url.QueryEscape(kv[i+1]))
	}
	if key != "" {
		parts = append(parts, "apikey="+url.QueryEscape(key))
	}
	parts = append(parts, "output=json")
	return strings.Join(parts, "&")
}

// sabGet sends GET /api?<sabQuery>.
func (e *testEnv) sabGet(t *testing.T, key, mode string, kv ...string) response {
	t.Helper()
	return e.serve(t, httptest.NewRequest(http.MethodGet, "/api?"+sabQuery(key, mode, kv...), nil))
}

// sab sends a GET with the SABnzbd key and returns the object of the 200
// JSON answer.
func (e *testEnv) sab(t *testing.T, mode string, kv ...string) map[string]any {
	t.Helper()
	return e.sabGet(t, e.sabKey(t), mode, kv...).want(t, http.StatusOK).object(t)
}

// sabMultipart builds a multipart body with one file part and text fields
// (written before the file).
func sabMultipart(t *testing.T, field, filename string, data []byte, fields [][2]string) (contentType string, body []byte) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for _, f := range fields {
		if err := mw.WriteField(f[0], f[1]); err != nil {
			t.Fatalf("write field %s: %v", f[0], err)
		}
	}
	if field != "" {
		part, err := mw.CreateFormFile(field, filename)
		if err != nil {
			t.Fatalf("create file part: %v", err)
		}
		if _, err := part.Write(data); err != nil {
			t.Fatalf("write file part: %v", err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart: %v", err)
	}
	return mw.FormDataContentType(), buf.Bytes()
}

// sabPostFile sends POST /api?mode=addfile&... with the NZB in the multipart
// field "field" (sabnzbd.md "mode=addfile": "name", also "nzbfile").
func (e *testEnv) sabPostFile(t *testing.T, key, field, filename string, data []byte, kv ...string) response {
	t.Helper()
	ct, body := sabMultipart(t, field, filename, data, nil)
	req := httptest.NewRequest(http.MethodPost, "/api?"+sabQuery(key, "addfile", kv...), bytes.NewReader(body))
	req.Header.Set("Content-Type", ct)
	return e.serve(t, req)
}

// sabPostURL sends Prowlarr's addurl: POST, every parameter in the query,
// empty body (sabnzbd.md "Transport").
func (e *testEnv) sabPostURL(t *testing.T, key string, kv ...string) response {
	t.Helper()
	return e.serve(t, httptest.NewRequest(http.MethodPost, "/api?"+sabQuery(key, "addurl", kv...), nil))
}

// ---------------------------------------------------------------------------
// Response checks.

// wantSabError checks HTTP 200 and the exact error body.
func wantSabError(t *testing.T, r response, msg string) {
	t.Helper()
	obj := r.want(t, http.StatusOK).object(t)
	assertKeys(t, "SABnzbd error", obj, "status", "error")
	if boolean(t, "SABnzbd error", obj, "status") {
		t.Errorf("status = true, want false (body %s)", r.Body)
	}
	if got := str(t, "SABnzbd error", obj, "error"); got != msg {
		t.Errorf("error = %q, want %q", got, msg)
	}
}

// wantSabFailed checks HTTP 200 and status false with a non-empty error
// whose text the spec does not fix. It returns the text.
func wantSabFailed(t *testing.T, r response) string {
	t.Helper()
	obj := r.want(t, http.StatusOK).object(t)
	assertKeys(t, "SABnzbd error", obj, "status", "error")
	if boolean(t, "SABnzbd error", obj, "status") {
		t.Errorf("status = true, want false (body %s)", r.Body)
	}
	msg := str(t, "SABnzbd error", obj, "error")
	if msg == "" {
		t.Errorf("error is empty (body %s)", r.Body)
	}
	return msg
}

// wantSabOK checks status true in a decoded body.
func wantSabOK(t *testing.T, obj map[string]any) {
	t.Helper()
	if !boolean(t, "answer", obj, "status") {
		t.Fatalf("status = false, want true (body %v)", obj)
	}
}

// sabIDs returns the nzo_ids of a decoded body. A body without nzo_ids gives
// nil; null is an error.
func sabIDs(t *testing.T, obj map[string]any) []string {
	t.Helper()
	raw, ok := obj["nzo_ids"]
	if !ok {
		return nil
	}
	arr, ok := raw.([]any)
	if !ok {
		t.Fatalf("nzo_ids = %#v, want an array", raw)
	}
	ids := make([]string, len(arr))
	for i, v := range arr {
		s, ok := v.(string)
		if !ok {
			t.Fatalf("nzo_ids[%d] = %#v, want a string", i, v)
		}
		ids[i] = s
	}
	return ids
}

// wantSabAdded checks a successful add answer and returns the one job id.
func wantSabAdded(t *testing.T, r response) string {
	t.Helper()
	obj := r.want(t, http.StatusOK).object(t)
	assertKeys(t, "add answer", obj, "status", "nzo_ids")
	wantSabOK(t, obj)
	ids := sabIDs(t, obj)
	if len(ids) != 1 || ids[0] == "" {
		t.Fatalf("nzo_ids = %v, want exactly one job id (Sonarr rejects the release otherwise)", ids)
	}
	return ids[0]
}

// sabWrapper returns obj[key]["slots"] after checking the wrapper shape.
func sabWrapper(t *testing.T, obj map[string]any, key string) (wrapper map[string]any, slots []map[string]any) {
	t.Helper()
	assertKeys(t, "answer", obj, key)
	w, ok := obj[key].(map[string]any)
	if !ok {
		t.Fatalf("%s = %#v, want an object", key, obj[key])
	}
	assertKeys(t, key, w, "paused", "slots")
	boolean(t, key, w, "paused")
	for i, raw := range list(t, key, w, "slots") {
		s, ok := raw.(map[string]any)
		if !ok {
			t.Fatalf("%s.slots[%d] = %#v, want an object", key, i, raw)
		}
		slots = append(slots, s)
	}
	return w, slots
}

// sabQueueSlots calls mode=queue and returns the checked slots and the
// paused flag.
func (e *testEnv) sabQueueSlots(t *testing.T, kv ...string) (slots []map[string]any, paused bool) {
	t.Helper()
	w, slots := sabWrapper(t, e.sab(t, "queue", kv...), "queue")
	for i, s := range slots {
		checkSabQueueSlot(t, fmt.Sprintf("queue.slots[%d]", i), s)
	}
	return slots, w["paused"] == true
}

// sabHistorySlots calls mode=history and returns the checked slots.
func (e *testEnv) sabHistorySlots(t *testing.T, kv ...string) []map[string]any {
	t.Helper()
	_, slots := sabWrapper(t, e.sab(t, "history", kv...), "history")
	for i, s := range slots {
		checkSabHistorySlot(t, fmt.Sprintf("history.slots[%d]", i), s)
	}
	return slots
}

// slotIDs returns the nzo_id of every slot.
func slotIDs(slots []map[string]any) []string {
	out := make([]string, len(slots))
	for i, s := range slots {
		out[i], _ = s["nzo_id"].(string)
	}
	return out
}

// checkSabQueueSlot checks the keys and JSON types of a queue slot
// (sabnzbd.md "mode=queue"). "labels" is not sent.
func checkSabQueueSlot(t *testing.T, what string, s map[string]any) {
	t.Helper()
	for _, k := range []string{"nzo_id", "filename", "cat", "mb", "mbleft", "percentage", "index", "status", "timeleft", "priority"} {
		if _, ok := s[k]; !ok {
			t.Errorf("%s: missing key %q; have %v", what, k, keysOf(s))
		}
	}
	if _, ok := s["labels"]; ok {
		t.Errorf("%s: has a \"labels\" key, which is neither read nor sent", what)
	}
	if str(t, what, s, "nzo_id") == "" {
		t.Errorf("%s.nzo_id is empty", what)
	}
	str(t, what, s, "filename")
	str(t, what, s, "cat")
	// mb, mbleft and percentage are strings (a number fails Sonarr's parse).
	for _, k := range []string{"mb", "mbleft"} {
		if v := str(t, what, s, k); !sabMBPattern.MatchString(v) {
			t.Errorf("%s.%s = %q, want a string with two decimals", what, k, v)
		}
	}
	if v := str(t, what, s, "percentage"); !sabPercentPattern.MatchString(v) {
		t.Errorf("%s.percentage = %q, want an integer string", what, v)
	}
	if n := num(t, what, s, "index"); n != math.Trunc(n) || n < 0 {
		t.Errorf("%s.index = %v, want a whole number", what, n)
	}
	if v := str(t, what, s, "timeleft"); !sabTimeLeftPattern.MatchString(v) {
		t.Errorf("%s.timeleft = %q, want H:MM:SS or D:HH:MM:SS", what, v)
	}
	if v := str(t, what, s, "priority"); v != "Normal" {
		t.Errorf("%s.priority = %q, want Normal", what, v)
	}
	switch v := str(t, what, s, "status"); v {
	case "Queued", "Paused", "Downloading", "Verifying", "Repairing", "Extracting", "Moving":
	default:
		t.Errorf("%s.status = %q, want one of the queue statuses of the spec's mapping table", what, v)
	}
}

// checkSabHistorySlot checks the keys and JSON types of a history slot
// (sabnzbd.md "mode=history"). path and nzb_name are not sent.
func checkSabHistorySlot(t *testing.T, what string, s map[string]any) {
	t.Helper()
	for _, k := range []string{"nzo_id", "name", "category", "bytes", "download_time", "status", "fail_message", "storage"} {
		if _, ok := s[k]; !ok {
			t.Errorf("%s: missing key %q; have %v", what, k, keysOf(s))
		}
	}
	for _, k := range []string{"path", "nzb_name"} {
		if _, ok := s[k]; ok {
			t.Errorf("%s: has a %q key, which is neither read nor sent", what, k)
		}
	}
	if str(t, what, s, "nzo_id") == "" {
		t.Errorf("%s.nzo_id is empty", what)
	}
	str(t, what, s, "name")
	str(t, what, s, "category")
	str(t, what, s, "fail_message")
	str(t, what, s, "storage")
	// bytes and download_time are integers, not strings.
	for _, k := range []string{"bytes", "download_time"} {
		if n := num(t, what, s, k); n != math.Trunc(n) || n < 0 {
			t.Errorf("%s.%s = %v, want a whole number", what, k, n)
		}
	}
	switch v := str(t, what, s, "status"); v {
	case "Completed", "Failed":
	default:
		t.Errorf("%s.status = %q, want Completed or Failed", what, v)
	}
}

// slotByID returns the slot with the nzo_id or fails.
func slotByID(t *testing.T, slots []map[string]any, id string) map[string]any {
	t.Helper()
	for _, s := range slots {
		if s["nzo_id"] == id {
			return s
		}
	}
	t.Fatalf("no slot with nzo_id %s in %v", id, slotIDs(slots))
	return nil
}

// ---------------------------------------------------------------------------
// Job helpers.

// sabNZB builds a one-file NZB whose single segment declares size bytes, so
// the job's size is known. It is never downloaded: the tests that use it have
// no news server.
func sabNZB(t *testing.T, id string, size int64) []byte {
	t.Helper()
	var b bytes.Buffer
	b.WriteString(xml.Header)
	fmt.Fprintf(&b, "<nzb xmlns=%q>\n", nzbNamespace)
	subject := fmt.Sprintf(`"%s.bin" yEnc (1/1)`, id)
	fmt.Fprintf(&b, "<file poster=\"tester@example.invalid\" date=\"1700000000\" subject=\"%s\">\n", xmlEscape(subject))
	b.WriteString("<groups><group>alt.binaries.test</group></groups>\n<segments>\n")
	fmt.Fprintf(&b, "<segment bytes=\"%d\" number=\"1\">%s@sab.test</segment>\n", size, xmlEscape(id))
	b.WriteString("</segments>\n</file>\n</nzb>\n")
	return b.Bytes()
}

// addSabJob queues a job of the given size in a category through the engine
// (not through the API under test).
func (e *testEnv) addSabJob(t *testing.T, name, category string, size int64, paused bool) string {
	t.Helper()
	v, err := e.eng.AddNZB(t.Context(), engine.AddRequest{
		Name:     name,
		Data:     sabNZB(t, name, size),
		Category: category,
		Paused:   paused,
		Source:   store.SourceUpload,
	})
	if err != nil {
		t.Fatalf("Engine.AddNZB(%s): %v", name, err)
	}
	return v.ID
}

// ---------------------------------------------------------------------------
// Pure helpers.

// sabnzbd.md "mode=queue" mapping table; completed and failed map to the
// history statuses; an unknown state gives Queued (sabnzbd.go doc comment).
func TestSabnzbdStatus(t *testing.T) {
	tests := []struct {
		name  string
		state store.JobState
		want  string
	}{
		{"queued", store.StateQueued, "Queued"},
		{"paused", store.StatePaused, "Paused"},
		{"downloading", store.StateDownloading, "Downloading"},
		{"verifying", store.StateVerifying, "Verifying"},
		{"repairing", store.StateRepairing, "Repairing"},
		{"extracting", store.StateExtracting, "Extracting"},
		// "cleaning" is "Moving": Sonarr has no Cleaning status.
		{"cleaning", store.StateCleaning, "Moving"},
		{"completed", store.StateCompleted, "Completed"},
		{"failed", store.StateFailed, "Failed"},
		{"unknown state", store.JobState("bogus"), "Queued"},
		{"empty state", store.JobState(""), "Queued"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := sabnzbdStatus(tt.state); got != tt.want {
				t.Errorf("sabnzbdStatus(%q) = %q, want %q", tt.state, got, tt.want)
			}
		})
	}
}

// sabnzbd.md "mode=queue" timeleft: "H:MM:SS" (hours may exceed 23) or
// "D:HH:MM:SS"; "0:00:00" when the ETA is unknown. Sonarr accepts only 3 or
// 4 parts and fails the whole poll on anything else. Seconds are truncated.
func TestSabnzbdTimeLeft(t *testing.T) {
	d := func(v time.Duration) *time.Duration { return &v }
	tests := []struct {
		name string
		eta  *time.Duration
		want string
	}{
		{"nil", nil, "0:00:00"},
		{"negative", d(-5 * time.Second), "0:00:00"},
		{"zero", d(0), "0:00:00"},
		{"59 seconds", d(59 * time.Second), "0:00:59"},
		{"one minute", d(time.Minute), "0:01:00"},
		{"1h1m1s", d(time.Hour + time.Minute + time.Second), "1:01:01"},
		{"23:59:59", d(23*time.Hour + 59*time.Minute + 59*time.Second), "23:59:59"},
		// The day format starts at exactly 24 hours.
		{"exactly 24 hours", d(24 * time.Hour), "1:00:00:00"},
		{"25 hours", d(25 * time.Hour), "1:01:00:00"},
		{"10 days 3:04:05", d(10*24*time.Hour + 3*time.Hour + 4*time.Minute + 5*time.Second), "10:03:04:05"},
		{"fractional seconds are truncated", d(1500 * time.Millisecond), "0:00:01"},
		{"just under a second", d(999 * time.Millisecond), "0:00:00"},
		{"59.999 seconds", d(59999 * time.Millisecond), "0:00:59"},
		{"just under 24 hours", d(24*time.Hour - time.Nanosecond), "23:59:59"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := sabnzbdTimeLeft(tt.eta); got != tt.want {
				t.Errorf("sabnzbdTimeLeft(%v) = %q, want %q", tt.eta, got, tt.want)
			}
		})
	}
}

// sabnzbd.md "mode=get_config": the Default category is "*", the others use
// their name in lower case.
func TestSabnzbdCategoryName(t *testing.T) {
	tests := []struct {
		name string
		cat  store.Category
		want string
	}{
		{"default", store.Category{Name: "Default", IsDefault: true}, "*"},
		{"default with a folder", store.Category{Name: "Default", Folder: "misc", IsDefault: true}, "*"},
		{"spaces and capitals", store.Category{Name: "TV Shows", Folder: "tv"}, "tv shows"},
		{"already lower case", store.Category{Name: "movies"}, "movies"},
		{"capital first letter", store.Category{Name: "Movies", Folder: "Movies"}, "movies"},
		{"non-ASCII letters", store.Category{Name: "Ärzte"}, "ärzte"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := sabnzbdCategoryName(tt.cat); got != tt.want {
				t.Errorf("sabnzbdCategoryName(%+v) = %q, want %q", tt.cat, got, tt.want)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Routing.

// sabnzbd.md "Transport": without a mode, /api stays an unknown REST route:
// 401 without the main key, 404 with it. docs/api.md "Conventions".
func TestSabnzbdWithoutModeIsTheRESTRoute(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	for _, path := range []string{"/api", "/api/", "/api?output=json", "/api?apikey=" + url.QueryEscape(testKey)} {
		t.Run(path, func(t *testing.T) {
			env.serve(t, httptest.NewRequest(http.MethodGet, path, nil)).wantError(t, http.StatusUnauthorized)
			env.do(t, http.MethodGet, path, nil, nil).wantError(t, http.StatusNotFound)
		})
	}
}

// sabnzbd.md "mode=version": {"version": "4.5.5"}, no key needed, at /api
// and /api/. Sonarr needs three numbers; "downstream" or "4.5" fails its test.
func TestSabnzbdVersion(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	key := env.sabKey(t)
	tests := []struct {
		name   string
		method string
		target string
	}{
		{"/api without key", http.MethodGet, "/api?mode=version"},
		{"/api/ without key", http.MethodGet, "/api/?mode=version"},
		{"with output=json", http.MethodGet, "/api?" + sabQuery("", "version")},
		// SAB interface.py L384-386: version is answered before the key
		// check, so a wrong key does not matter either.
		{"wrong key", http.MethodGet, "/api?" + sabQuery("wrong", "version")},
		{"right key", http.MethodGet, "/api?" + sabQuery(key, "version")},
		{"POST", http.MethodPost, "/api?mode=version"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := env.serve(t, httptest.NewRequest(tt.method, tt.target, nil))
			obj := res.want(t, http.StatusOK).object(t)
			assertKeys(t, "version answer", obj, "version")
			if got := str(t, "version answer", obj, "version"); got != sabVersionText {
				t.Errorf("version = %q, want %q", got, sabVersionText)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Authentication.

// sabnzbd.md "Authentication and errors", docs/api.md "SABnzbd API": every
// mode but version answers HTTP 200 {"status": false, "error": ...}:
// "API Key Required" without a key, "API Key Incorrect" with a wrong one.
// Only the SABnzbd key counts: not the main key as apikey, not X-Api-Key,
// not the session cookie.
func TestSabnzbdAuth(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	key := env.sabKey(t)
	nzbData, _ := smallNZB(t, "auth", 1)

	// Each mode builds its request for a given apikey ("-" leaves it out).
	type call struct {
		name  string
		build func(apikey string) *http.Request
	}
	getCall := func(name, mode string, kv ...string) call {
		return call{name, func(apikey string) *http.Request {
			q := sabQuery("", mode, kv...)
			switch apikey {
			case "-":
			default:
				q += "&apikey=" + url.QueryEscape(apikey)
			}
			return httptest.NewRequest(http.MethodGet, "/api?"+q, nil)
		}}
	}
	calls := []call{
		getCall("get_config", "get_config"),
		getCall("queue", "queue"),
		getCall("history", "history"),
		getCall("queue delete", "queue", "name", "delete", "value", "x"),
		getCall("history delete", "history", "name", "delete", "value", "x"),
		// The key check comes before the mode is looked at.
		getCall("unknown mode", "no_such_mode"),
		{"addfile", func(apikey string) *http.Request {
			ct, body := sabMultipart(t, "name", "auth.nzb", nzbData, nil)
			q := sabQuery("", "addfile")
			if apikey != "-" {
				q += "&apikey=" + url.QueryEscape(apikey)
			}
			req := httptest.NewRequest(http.MethodPost, "/api?"+q, bytes.NewReader(body))
			req.Header.Set("Content-Type", ct)
			return req
		}},
		{"addurl", func(apikey string) *http.Request {
			q := sabQuery("", "addurl", "name", "http://127.0.0.1:1/x.nzb")
			if apikey != "-" {
				q += "&apikey=" + url.QueryEscape(apikey)
			}
			return httptest.NewRequest(http.MethodPost, "/api?"+q, nil)
		}},
	}
	variants := []struct {
		name   string
		apikey string
		mutate func(*http.Request)
		want   string
	}{
		{name: "no apikey", apikey: "-", want: sabMsgKeyRequired},
		// Ambiguity: an empty apikey counts as a missing one (SABnzbd does).
		{name: "empty apikey", apikey: "", want: sabMsgKeyRequired},
		{name: "wrong apikey", apikey: "not-the-key", want: sabMsgKeyIncorrect},
		{name: "apikey in upper case", apikey: strings.ToUpper(key), want: sabMsgKeyIncorrect},
		{name: "the main API key as apikey", apikey: testKey, want: sabMsgKeyIncorrect},
		{
			name: "main key in X-Api-Key, no apikey", apikey: "-", want: sabMsgKeyRequired,
			mutate: func(r *http.Request) { r.Header.Set("X-Api-Key", testKey) },
		},
		{
			name: "valid session cookie, no apikey", apikey: "-", want: sabMsgKeyRequired,
			mutate: func(r *http.Request) {
				r.AddCookie(&http.Cookie{Name: sessionCookieName, Value: mintCookie(sessionSecret(t, env.st), testKey, time.Now())})
			},
		},
		{
			// The header does not replace the SABnzbd key.
			name: "main key in X-Api-Key, wrong apikey", apikey: "wrong", want: sabMsgKeyIncorrect,
			mutate: func(r *http.Request) { r.Header.Set("X-Api-Key", testKey) },
		},
	}
	for _, c := range calls {
		for _, v := range variants {
			t.Run(c.name+"/"+v.name, func(t *testing.T) {
				req := c.build(v.apikey)
				if v.mutate != nil {
					v.mutate(req)
				}
				wantSabError(t, env.serve(t, req), v.want)
			})
		}
	}
	env.wantQueueEmpty(t)
}

// sabnzbd.md "Transport": parameters come from the query and, for POST, from
// the form. docs/api.md: the SABnzbd key works only on the SABnzbd API.
func TestSabnzbdKeyTransport(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	key := env.sabKey(t)

	checkConfig := func(t *testing.T, res response) {
		t.Helper()
		obj := res.want(t, http.StatusOK).object(t)
		if _, ok := obj["config"].(map[string]any); !ok {
			t.Errorf("answer = %s, want a config object", res.Body)
		}
	}
	t.Run("apikey in the query", func(t *testing.T) {
		checkConfig(t, env.sabGet(t, key, "get_config"))
	})
	t.Run("apikey in a POST form", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api?mode=get_config&output=json", strings.NewReader("apikey="+url.QueryEscape(key)))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		checkConfig(t, env.serve(t, req))
	})
	t.Run("wrong apikey in a POST form", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api?mode=get_config", strings.NewReader("apikey=wrong"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		wantSabError(t, env.serve(t, req), sabMsgKeyIncorrect)
	})
	t.Run("apikey in a multipart field of addfile", func(t *testing.T) {
		data, _ := smallNZB(t, "formkey", 2)
		ct, body := sabMultipart(t, "name", "formkey.nzb", data, [][2]string{{"apikey", key}})
		req := httptest.NewRequest(http.MethodPost, "/api?mode=addfile&output=json", bytes.NewReader(body))
		req.Header.Set("Content-Type", ct)
		wantSabAdded(t, env.serve(t, req))
	})

	// The SABnzbd key opens nothing else (docs/api.md "SABnzbd API").
	t.Run("SABnzbd key as X-Api-Key on a REST route", func(t *testing.T) {
		env.do(t, http.MethodGet, "/api/queue", nil, map[string]string{"X-Api-Key": key}).wantError(t, http.StatusUnauthorized)
	})
	t.Run("SABnzbd key in the query of a REST route", func(t *testing.T) {
		env.serve(t, httptest.NewRequest(http.MethodGet, "/api/queue?apikey="+key, nil)).wantError(t, http.StatusUnauthorized)
	})
	t.Run("SABnzbd key cannot read the settings", func(t *testing.T) {
		env.do(t, http.MethodGet, "/api/settings/sabnzbd", nil, map[string]string{"X-Api-Key": key}).wantError(t, http.StatusUnauthorized)
	})
}

// sabnzbd.md "Authentication and errors": an unknown mode, or a name
// sub-command Downstream does not support, is "not implemented". Modes the
// *arr apps never call are left out on purpose (retry, pause, change_cat...).
func TestSabnzbdNotImplemented(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	tests := []struct {
		name string
		mode string
		kv   []string
	}{
		{"unknown mode", "no_such_mode", nil},
		{"empty mode", "", nil},
		{"fullstatus", "fullstatus", nil},
		{"get_cats", "get_cats", nil},
		{"retry", "retry", []string{"value", "x"}},
		{"retry_all", "retry_all", nil},
		{"pause", "pause", nil},
		{"resume", "resume", nil},
		{"change_cat", "change_cat", []string{"value", "x", "value2", "tv"}},
		{"server_stats", "server_stats", nil},
		{"queue name=pause", "queue", []string{"name", "pause", "value", "x"}},
		{"queue name=resume", "queue", []string{"name", "resume", "value", "x"}},
		{"queue name=priority", "queue", []string{"name", "priority", "value", "x", "value2", "1"}},
		{"queue name=purge", "queue", []string{"name", "purge"}},
		{"history name=retry", "history", []string{"name", "retry", "value", "x"}},
		{"history name=purge", "history", []string{"name", "purge"}},
		{"history name=pause", "history", []string{"name", "pause"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wantSabError(t, env.sabGet(t, env.sabKey(t), tt.mode, tt.kv...), sabMsgNotImpl)
		})
	}
}

// docs/api.md "SABnzbd API": every answer, errors included, is JSON.
func TestSabnzbdAnswersAreJSON(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	key := env.sabKey(t)
	for name, res := range map[string]response{
		"version":      env.sabGet(t, "", "version"),
		"get_config":   env.sabGet(t, key, "get_config"),
		"queue":        env.sabGet(t, key, "queue"),
		"history":      env.sabGet(t, key, "history"),
		"no key":       env.sabGet(t, "", "queue"),
		"wrong key":    env.sabGet(t, "wrong", "queue"),
		"unknown mode": env.sabGet(t, key, "nope"),
	} {
		t.Run(name, func(t *testing.T) {
			res.want(t, http.StatusOK)
			res.requireJSON(t)
		})
	}
}

// docs/api.md "SABnzbd API", sabnzbd.md "Authentication and errors": "A wrong
// key is logged at WARN, like a 401 on the REST API." The request log keeps
// only the path, so neither the SABnzbd key, nor a wrong key, nor the query
// string reaches the daemon log.
func TestSabnzbdLogNeverHasTheQuery(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	key := env.sabKey(t)
	const wrong = "wrong-key-in-the-query"

	warnsBefore := strings.Count(env.logs.String(), "level=WARN")
	query := sabQuery(wrong, "queue", "start", "0", "limit", "7")
	wantSabError(t, env.serve(t, httptest.NewRequest(http.MethodGet, "/api?"+query, nil)), sabMsgKeyIncorrect)
	if got := strings.Count(env.logs.String(), "level=WARN"); got <= warnsBefore {
		t.Errorf("a wrong SABnzbd key logged no WARN line; log:\n%s", env.logs.String())
	}

	// Successful calls, errors and an add with a key in the query.
	data, _ := smallNZB(t, "logcheck", 3)
	env.sab(t, "version")
	env.sab(t, "get_config")
	env.sab(t, "queue", "start", "0", "limit", "7")
	env.sab(t, "history", "start", "0", "limit", "7")
	env.sabGet(t, key, "no_such_mode").want(t, http.StatusOK)
	env.sabGet(t, "", "queue").want(t, http.StatusOK)
	wantSabAdded(t, env.sabPostFile(t, key, "name", "logcheck.nzb", data, "cat", "tv"))

	time.Sleep(50 * time.Millisecond) // asynchronous job log lines
	logs := env.logs.String()
	for _, leak := range []string{key, wrong, "apikey", "output=json", query, "limit=7"} {
		if strings.Contains(logs, leak) {
			t.Errorf("daemon log contains %q:\n%s", leak, logs)
		}
	}
}

// docs/api.md "SABnzbd API": the origin check applies as on every /api
// route; the *arr apps send neither Origin nor Sec-Fetch-Site, so they pass
// (every addfile test), and a write from another website is refused.
func TestSabnzbdOriginCheck(t *testing.T) {
	env := newEnv(t, envOpts{})
	key := env.sabKey(t)
	data, _ := smallNZB(t, "origin", 4)

	tests := []struct {
		name    string
		header  map[string]string
		wantAdd bool
	}{
		{name: "neither Origin nor Sec-Fetch-Site", wantAdd: true},
		{name: "same-origin Sec-Fetch-Site", header: map[string]string{"Sec-Fetch-Site": "same-origin"}, wantAdd: true},
		{name: "cross-site Sec-Fetch-Site", header: map[string]string{"Sec-Fetch-Site": "cross-site"}},
		{name: "Origin of another host", header: map[string]string{"Origin": "http://evil.example"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := len(env.queueIDs(t))
			ct, body := sabMultipart(t, "name", "origin.nzb", data, nil)
			req := httptest.NewRequest(http.MethodPost, "/api?"+sabQuery(key, "addfile"), bytes.NewReader(body))
			req.Header.Set("Content-Type", ct)
			for k, v := range tt.header {
				req.Header.Set(k, v)
			}
			res := env.serve(t, req)
			if tt.wantAdd {
				wantSabAdded(t, res)
				return
			}
			res.wantError(t, http.StatusForbidden)
			if got := len(env.queueIDs(t)); got != before {
				t.Errorf("queue has %d jobs after a refused write, want %d", got, before)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// get_config.

// sabnzbd.md "mode=get_config".
func TestSabnzbdGetConfig(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	if _, err := env.st.CreateCategory(t.Context(), store.CategoryInput{Name: "TV Shows", Folder: "tv shows dir"}); err != nil {
		t.Fatalf("store.CreateCategory: %v", err)
	}
	obj := env.sab(t, "get_config")
	assertKeys(t, "get_config answer", obj, "config")
	cfg, ok := obj["config"].(map[string]any)
	if !ok {
		t.Fatalf("config = %#v, want an object", obj["config"])
	}
	for _, k := range []string{"misc", "categories", "sorters"} {
		if _, ok := cfg[k]; !ok {
			t.Errorf("config has no %q; have %v", k, keysOf(cfg))
		}
	}

	t.Run("misc", func(t *testing.T) {
		misc, ok := cfg["misc"].(map[string]any)
		if !ok {
			t.Fatalf("config.misc = %#v, want an object (never null)", cfg["misc"])
		}
		// The completed folder in effect, absolute (Engine.PathsInEffect).
		complete := str(t, "misc", misc, "complete_dir")
		if complete != env.paths.Completed {
			t.Errorf("complete_dir = %q, want %q", complete, env.paths.Completed)
		}
		if !filepath.IsAbs(complete) {
			t.Errorf("complete_dir = %q, want an absolute path", complete)
		}
		// pre_check true would make Sonarr run an extra version check;
		// active sorting fails its test.
		for _, k := range []string{"pre_check", "enable_tv_sorting", "enable_movie_sorting", "enable_date_sorting"} {
			if boolean(t, "misc", misc, k) {
				t.Errorf("misc.%s = true, want false", k)
			}
		}
		if got := str(t, "misc", misc, "history_retention_option"); got != "all" {
			t.Errorf("misc.history_retention_option = %q, want all", got)
		}
		num(t, "misc", misc, "history_retention_number")
	})

	t.Run("sorters", func(t *testing.T) {
		if got := list(t, "config", cfg, "sorters"); len(got) != 0 {
			t.Errorf("sorters = %v, want []", got)
		}
	})

	t.Run("categories", func(t *testing.T) {
		raw := list(t, "config", cfg, "categories")
		byName := map[string]map[string]any{}
		for i, r := range raw {
			c, ok := r.(map[string]any)
			if !ok {
				t.Fatalf("categories[%d] = %#v, want an object", i, r)
			}
			what := fmt.Sprintf("categories[%d]", i)
			name := str(t, what, c, "name")
			if _, dup := byName[name]; dup {
				t.Errorf("category %q is listed twice", name)
			}
			byName[name] = c
			// dir must not be null and must not end in "*" (Sonarr's "Enable
			// Job folders" error). priority, pp and script are values Sonarr
			// does not interpret, but their types are parsed.
			if dir := str(t, what, c, "dir"); strings.HasSuffix(dir, "*") {
				t.Errorf("%s.dir = %q, must not end in *", what, dir)
			}
			num(t, what, c, "priority")
			str(t, what, c, "pp")
			str(t, what, c, "script")
		}
		// One entry per Downstream category: the Default category is "*", the
		// others lower-case; dir is the folder relative to the completed
		// folder.
		want := map[string]string{"*": "", "movies": "Movies", "tv": "TV", "tv shows": "tv shows dir"}
		if len(byName) != len(want) {
			t.Errorf("categories = %v, want exactly %v", catNames(byName), want)
		}
		for name, dir := range want {
			c, ok := byName[name]
			if !ok {
				t.Errorf("no category %q; have %v", name, catNames(byName))
				continue
			}
			if got := str(t, "category "+name, c, "dir"); got != dir {
				t.Errorf("category %q dir = %q, want %q", name, got, dir)
			}
		}
	})
}

// sabnzbd.md "mode=get_config": complete_dir is Engine.PathsInEffect, also
// when no paths were saved (defaults under the data folder) and after the
// folder changed.
func TestSabnzbdConfigCompleteDir(t *testing.T) {
	tests := []struct {
		name  string
		paths func(root string) store.Paths
	}{
		{"another saved folder", func(root string) store.Paths {
			return store.Paths{Incomplete: filepath.Join(root, "inc2"), Completed: filepath.Join(root, "done2")}
		}},
		{"nothing saved: the default under the data folder", func(string) store.Paths { return store.Paths{} }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{notRunning: true})
			if err := env.st.SetPaths(t.Context(), tt.paths(env.root)); err != nil {
				t.Fatalf("store.SetPaths: %v", err)
			}
			in, err := env.eng.PathsInEffect(t.Context())
			if err != nil {
				t.Fatalf("Engine.PathsInEffect: %v", err)
			}
			cfg, _ := env.sab(t, "get_config")["config"].(map[string]any)
			misc, _ := cfg["misc"].(map[string]any)
			got := str(t, "misc", misc, "complete_dir")
			if got != in.Completed || !filepath.IsAbs(got) {
				t.Errorf("complete_dir = %q, want the absolute path in effect %q", got, in.Completed)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Settings routes.

// docs/api.md "Settings": SabnzbdSettings is {"apiKey"}, 32 hex characters,
// created on first use and then stable; the routes need the main auth.
func TestSabnzbdSettingsKey(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})

	t.Run("needs the main auth", func(t *testing.T) {
		env.serve(t, httptest.NewRequest(http.MethodGet, "/api/settings/sabnzbd", nil)).wantError(t, http.StatusUnauthorized)
		env.serve(t, httptest.NewRequest(http.MethodPost, "/api/settings/sabnzbd/key", nil)).wantError(t, http.StatusUnauthorized)
	})

	readKey := func(t *testing.T, res response) string {
		t.Helper()
		obj := res.want(t, http.StatusOK).object(t)
		assertKeys(t, "SabnzbdSettings", obj, "apiKey")
		key := str(t, "SabnzbdSettings", obj, "apiKey")
		if !sabKeyPattern.MatchString(key) {
			t.Fatalf("apiKey = %q, want 32 lower-case hex characters", key)
		}
		return key
	}

	first := readKey(t, env.get(t, "/api/settings/sabnzbd"))
	t.Run("same key every time", func(t *testing.T) {
		if second := readKey(t, env.get(t, "/api/settings/sabnzbd")); second != first {
			t.Errorf("second read = %q, want %q", second, first)
		}
	})
	t.Run("the key works on the SABnzbd API", func(t *testing.T) {
		obj := env.sabGet(t, first, "get_config").want(t, http.StatusOK).object(t)
		if _, ok := obj["config"]; !ok {
			t.Errorf("answer = %v, want a config", obj)
		}
	})

	t.Run("regenerate", func(t *testing.T) {
		fresh := readKey(t, env.send(t, http.MethodPost, "/api/settings/sabnzbd/key", nil))
		if fresh == first {
			t.Fatalf("POST /api/settings/sabnzbd/key returned the old key %q", first)
		}
		if again := readKey(t, env.get(t, "/api/settings/sabnzbd")); again != fresh {
			t.Errorf("GET after regenerate = %q, want %q", again, fresh)
		}
		wantSabError(t, env.sabGet(t, first, "get_config"), sabMsgKeyIncorrect)
		obj := env.sabGet(t, fresh, "get_config").want(t, http.StatusOK).object(t)
		if _, ok := obj["config"]; !ok {
			t.Errorf("new key: answer = %v, want a config", obj)
		}
	})
}

// catNames returns the names in a category map, sorted.
func catNames(m map[string]map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

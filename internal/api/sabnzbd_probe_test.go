package api

// A key check of the SABnzbd API must not create the SABnzbd key (docs/api.md
// "SABnzbd API", Auth): a probe with any key on a fresh install would store
// the setting sabnzbd_key and so close the first-run setup window
// (store.SetupOpen). The key is created by GET /api/settings/sabnzbd.

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// wantSabProbeError sends req to the rig's router and checks for the SABnzbd error
// body with the given text (HTTP 200, status false).
func (r *authRig) wantSabProbeError(req *http.Request, msg string) {
	r.t.Helper()
	rec := httptest.NewRecorder()
	r.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		r.t.Fatalf("%s %s: status = %d, want 200 (body %q)", req.Method, req.URL.Path, rec.Code, rec.Body.String())
	}
	var body struct {
		Status bool   `json:"status"`
		Error  string `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		r.t.Fatalf("body %q is not JSON: %v", rec.Body.String(), err)
	}
	if body.Status || body.Error != msg {
		r.t.Fatalf("answer = %q, want status false and error %q", rec.Body.String(), msg)
	}
}

// wantFreshInstall fails unless the install still looks fresh: no stored
// SABnzbd key, the setup window open, GET /api/auth "setup".
func (r *authRig) wantFreshInstall() {
	r.t.Helper()
	key, err := r.st.StoredSabnzbdKey(r.t.Context())
	if err != nil {
		r.t.Fatalf("store.StoredSabnzbdKey: %v", err)
	}
	if key != "" {
		r.t.Errorf("a SABnzbd key was stored (%d characters), want none", len(key))
	}
	open, err := r.st.SetupOpen(r.t.Context())
	if err != nil {
		r.t.Fatalf("store.SetupOpen: %v", err)
	}
	if !open {
		r.t.Error("SetupOpen = false, want true: the SABnzbd probe stored a setting")
	}
	auth := r.do(sessionReq{method: http.MethodGet, path: "/api/auth"})
	if !strings.Contains(auth.Body.String(), `"mode":"setup"`) {
		r.t.Errorf("GET /api/auth = %q, want mode setup", auth.Body.String())
	}
}

func TestSabnzbdProbeDoesNotCreateKey(t *testing.T) {
	const probe = "whatever"
	formPost := func(target, form string) *http.Request {
		req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(form))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		return req
	}
	multipartPost := func(target string, fields [][2]string) *http.Request {
		ct, body := sabMultipart(t, "name", "probe.nzb", []byte("<nzb/>"), fields)
		req := httptest.NewRequest(http.MethodPost, target, bytes.NewReader(body))
		req.Header.Set("Content-Type", ct)
		return req
	}
	tests := []struct {
		name string
		req  func() *http.Request
		want string
	}{
		{name: "GET queue", req: func() *http.Request {
			return httptest.NewRequest(http.MethodGet, "/api?mode=queue&apikey="+probe, nil)
		}, want: sabMsgKeyIncorrect},
		{name: "GET history", req: func() *http.Request {
			return httptest.NewRequest(http.MethodGet, "/api?mode=history&apikey="+probe+"&output=json", nil)
		}, want: sabMsgKeyIncorrect},
		{name: "GET get_config", req: func() *http.Request {
			return httptest.NewRequest(http.MethodGet, "/api?mode=get_config&apikey="+probe, nil)
		}, want: sabMsgKeyIncorrect},
		{name: "GET unknown mode", req: func() *http.Request {
			return httptest.NewRequest(http.MethodGet, "/api?mode=no_such_mode&apikey="+probe, nil)
		}, want: sabMsgKeyIncorrect},
		{name: "GET the main API key as apikey", req: func() *http.Request {
			return httptest.NewRequest(http.MethodGet, "/api?mode=queue&apikey="+url.QueryEscape(testKey), nil)
		}, want: sabMsgKeyIncorrect},
		{name: "POST addurl with the key in the query (Prowlarr)", req: func() *http.Request {
			return httptest.NewRequest(http.MethodPost, "/api?mode=addurl&apikey="+probe+"&name=http%3A%2F%2F127.0.0.1%3A1%2Fx.nzb&output=json", nil)
		}, want: sabMsgKeyIncorrect},
		{name: "POST addurl with the key in a form", req: func() *http.Request {
			return formPost("/api?mode=addurl&output=json", "apikey="+probe+"&name=http%3A%2F%2F127.0.0.1%3A1%2Fx.nzb")
		}, want: sabMsgKeyIncorrect},
		{name: "POST addfile with the key in a multipart field", req: func() *http.Request {
			return multipartPost("/api?mode=addfile&output=json", [][2]string{{"apikey", probe}})
		}, want: sabMsgKeyIncorrect},
		// No key at all: "API Key Required", and no key is created either.
		{name: "GET queue without a key", req: func() *http.Request {
			return httptest.NewRequest(http.MethodGet, "/api?mode=queue", nil)
		}, want: sabMsgKeyRequired},
		{name: "POST addurl without a key", req: func() *http.Request {
			return formPost("/api?mode=addurl", "name=http%3A%2F%2F127.0.0.1%3A1%2Fx.nzb")
		}, want: sabMsgKeyRequired},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rig := newAuthRig(t, testKey, io.Discard)
			rig.wantSabProbeError(tt.req(), tt.want)
			rig.wantFreshInstall()
		})
	}

	t.Run("many probes in a row, then the setup still works", func(t *testing.T) {
		rig := newAuthRig(t, testKey, io.Discard)
		for i := range 5 {
			rig.wantSabProbeError(httptest.NewRequest(http.MethodGet, "/api?mode=queue&apikey="+probe+string(rune('a'+i)), nil), sabMsgKeyIncorrect)
		}
		rig.wantFreshInstall()
		rec := postSetup(rig, loginInput("password", loginUser, loginPass))
		if rec.Code != http.StatusNoContent {
			t.Fatalf("POST /api/setup/login after the probes: status = %d, want 204 (body %q)", rec.Code, rec.Body.String())
		}
	})
}

// A probe with a wrong key never creates the key, and the key that
// GET /api/settings/sabnzbd creates then works as before.
func TestSabnzbdKeyCreatedBySettingsRoute(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	stored := func(t *testing.T) string {
		t.Helper()
		key, err := env.st.StoredSabnzbdKey(t.Context())
		if err != nil {
			t.Fatalf("store.StoredSabnzbdKey: %v", err)
		}
		return key
	}

	wantSabError(t, env.sabGet(t, "whatever", "queue"), sabMsgKeyIncorrect)
	wantSabError(t, env.sabPostURL(t, "whatever", "name", "http://127.0.0.1:1/x.nzb"), sabMsgKeyIncorrect)
	if key := stored(t); key != "" {
		t.Fatalf("a probe stored the SABnzbd key %q, want none", key)
	}

	res := env.get(t, "/api/settings/sabnzbd").want(t, http.StatusOK).object(t)
	key := str(t, "SabnzbdSettings", res, "apiKey")
	if !sabKeyPattern.MatchString(key) {
		t.Fatalf("apiKey = %q, want 32 lower-case hex characters", key)
	}
	if got := stored(t); got != key {
		t.Errorf("StoredSabnzbdKey = %q after GET /api/settings/sabnzbd, want %q", got, key)
	}

	// The created key works, a wrong one is still refused, and neither call
	// changes the key.
	if obj := env.sabGet(t, key, "get_config").want(t, http.StatusOK).object(t); obj["config"] == nil {
		t.Errorf("get_config with the key = %v, want a config", obj)
	}
	wantSabError(t, env.sabGet(t, "whatever", "queue"), sabMsgKeyIncorrect)
	wantSabError(t, env.sabGet(t, key+"0", "queue"), sabMsgKeyIncorrect)
	if got := stored(t); got != key {
		t.Errorf("StoredSabnzbdKey = %q after the calls, want unchanged %q", got, key)
	}
}

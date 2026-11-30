package api

import (
	"net/http"
	"testing"
	"time"

	"downstream/internal/nntp/nntptest"
	"downstream/internal/store"
)

// docs/api.md "Error texts": the exact texts of a negative quota field.
func TestServerQuotaErrorTexts(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	id := str(t, "created", env.createServer(t, validServer(nil)), "id")
	tests := []struct {
		name string
		mod  func(m map[string]any)
		want string
	}{
		{"quotaBytes", func(m map[string]any) { m["quotaBytes"] = -5 }, "quotaBytes must not be negative."},
		{"quotaUsedBytes", func(m map[string]any) { m["quotaUsedBytes"] = -5 }, "quotaUsedBytes must not be negative."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, req := range []struct{ method, path string }{
				{http.MethodPost, "/api/servers"},
				{http.MethodPut, "/api/servers/" + id},
				{http.MethodPost, "/api/servers/test"},
			} {
				msg := env.send(t, req.method, req.path, validServer(tt.mod)).wantError(t, http.StatusBadRequest)
				if msg != tt.want {
					t.Errorf("%s %s: message %q, want %q", req.method, req.path, msg, tt.want)
				}
			}
		})
	}
}

// docs/api.md "Settings": quotaBytes and quotaUsedBytes are 0 on create
// when omitted, are returned as stored, and an omitted or null field keeps
// the stored value on PUT.
func TestServerQuotaFields(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})

	plain := env.createServer(t, validServer(nil))
	if plain["quotaBytes"] != float64(0) || plain["quotaUsedBytes"] != float64(0) {
		t.Errorf("created without quota: quotaBytes %v quotaUsedBytes %v, want 0 / 0", plain["quotaBytes"], plain["quotaUsedBytes"])
	}

	const block, used = 500_000_000_000, 120_000_000_000
	s := env.createServer(t, validServer(func(m map[string]any) {
		m["name"] = "Blocknews"
		m["quotaBytes"] = int64(block)
		m["quotaUsedBytes"] = int64(used)
	}))
	id := str(t, "created", s, "id")
	if s["quotaBytes"] != float64(block) || s["quotaUsedBytes"] != float64(used) {
		t.Errorf("created: quotaBytes %v quotaUsedBytes %v, want %d / %d", s["quotaBytes"], s["quotaUsedBytes"], block, used)
	}

	steps := []struct {
		name               string
		mod                func(m map[string]any)
		wantQuota, wantUse float64
	}{
		{"omitted keeps", func(m map[string]any) { m["name"] = "Blocknews" }, block, used},
		{"null keeps", func(m map[string]any) { m["quotaBytes"] = nil; m["quotaUsedBytes"] = nil }, block, used},
		{"used corrected", func(m map[string]any) { m["quotaUsedBytes"] = 130_000_000_000 }, block, 130_000_000_000},
		{"block raised", func(m map[string]any) { m["quotaBytes"] = 1_000_000_000_000 }, 1_000_000_000_000, 130_000_000_000},
		{"block removed", func(m map[string]any) { m["quotaBytes"] = 0; m["quotaUsedBytes"] = 0 }, 0, 0},
	}
	for _, st := range steps {
		got := env.send(t, http.MethodPut, "/api/servers/"+id, validServer(st.mod)).want(t, http.StatusOK).object(t)
		checkServerShape(t, "updated server", got)
		if got["quotaBytes"] != st.wantQuota || got["quotaUsedBytes"] != st.wantUse {
			t.Errorf("%s: quotaBytes %v quotaUsedBytes %v, want %v / %v",
				st.name, got["quotaBytes"], got["quotaUsedBytes"], st.wantQuota, st.wantUse)
		}
		var listed map[string]any
		for _, l := range env.listServers(t) {
			if l["id"] == id {
				listed = l
			}
		}
		if listed["quotaBytes"] != st.wantQuota || listed["quotaUsedBytes"] != st.wantUse {
			t.Errorf("%s: list shows %v / %v, want %v / %v",
				st.name, listed["quotaBytes"], listed["quotaUsedBytes"], st.wantQuota, st.wantUse)
		}
	}
}

// docs/api.md "Settings": Server.usage is today, this month (local time) and
// the total from server_usage, in GET /api/servers and in the Server that
// POST and PUT return. A server without downloads has zeros.
func TestServerUsage(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	a := str(t, "created", env.createServer(t, validServer(func(m map[string]any) { m["name"] = "A" })), "id")
	b := str(t, "created", env.createServer(t, validServer(func(m map[string]any) { m["name"] = "B"; m["priority"] = 1 })), "id")

	now := time.Now()
	bookings := []struct {
		at    time.Time
		bytes int64
	}{
		{now, 1000},
		{now.AddDate(0, 0, -1), 200},
		{now.AddDate(0, -2, 0), 30},
	}
	var want struct{ today, month, total int64 }
	for _, bk := range bookings {
		// The job does not exist: server_usage is booked anyway
		// (docs/block-accounts.md).
		err := env.st.SaveProgress(t.Context(), store.Progress{
			At:      bk.at,
			Servers: []store.ServerUsage{{JobID: "gone", ServerID: a, Articles: 1, Bytes: bk.bytes}},
		})
		if err != nil {
			t.Fatalf("store.SaveProgress: %v", err)
		}
		local, today := bk.at.In(time.Local), now.In(time.Local)
		if local.Format("2006-01-02") == today.Format("2006-01-02") {
			want.today += bk.bytes
		}
		if local.Format("2006-01") == today.Format("2006-01") {
			want.month += bk.bytes
		}
		want.total += bk.bytes
	}

	checkUsage := func(what string, s map[string]any, today, month, total int64) {
		t.Helper()
		u, _ := s["usage"].(map[string]any)
		if u["todayBytes"] != float64(today) || u["monthBytes"] != float64(month) || u["totalBytes"] != float64(total) {
			t.Errorf("%s usage = %v, want today %d month %d total %d", what, u, today, month, total)
		}
	}

	for _, s := range env.listServers(t) {
		switch s["id"] {
		case a:
			checkUsage("list A", s, want.today, want.month, want.total)
		case b:
			checkUsage("list B", s, 0, 0, 0)
		}
	}

	updated := env.send(t, http.MethodPut, "/api/servers/"+a, validServer(func(m map[string]any) { m["name"] = "A" })).
		want(t, http.StatusOK).object(t)
	checkUsage("PUT A", updated, want.today, want.month, want.total)

	created := env.createServer(t, validServer(func(m map[string]any) { m["name"] = "C" }))
	checkUsage("POST C", created, 0, 0, 0)
}

const blockHint = " If the block is used up, top it up and update the amount in Settings."

// docs/api.md "Settings" and "Error texts": a rejected login of a server
// with a block gets the hint after the usual text, saved or unsaved; a
// server without a block does not.
func TestServerTestLoginHint(t *testing.T) {
	const base = "The server rejected the username or password."
	for _, tt := range []struct {
		name  string
		quota any
		want  string
	}{
		{"with a block", int64(500_000_000_000), base + blockHint},
		{"without a block", nil, base},
		{"block 0", 0, base},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := connCase{
				cfg:   nntptest.Config{TLS: true, Username: testUser, Password: testPassword},
				trust: true, tls: true, user: testUser, pass: wrongPassword,
			}
			env, input := c.setup(t)
			if tt.quota != nil {
				input["quotaBytes"] = tt.quota
			}

			unsaved := env.send(t, http.MethodPost, "/api/servers/test", input).want(t, http.StatusOK).object(t)
			if got := unsaved["message"]; got != tt.want {
				t.Errorf("unsaved test message = %q, want %q", got, tt.want)
			}

			id := str(t, "created", env.createServer(t, input), "id")
			saved := env.send(t, http.MethodPost, "/api/servers/"+id+"/test", nil).want(t, http.StatusOK).object(t)
			if got := saved["message"]; got != tt.want {
				t.Errorf("saved test message = %q, want %q", got, tt.want)
			}
			if got := saved["error"]; got != "login-rejected" {
				t.Errorf("error = %v, want login-rejected", got)
			}
		})
	}
}

// docs/api.md "Settings" and docs/block-accounts.md "Back in use": a
// passing test of a saved server whose block is used up does not save ok;
// the status stays quota-used-up. A server with room left saves ok.
func TestServerTestKeepsQuotaUsedUp(t *testing.T) {
	tests := []struct {
		name        string
		quota, used int64
		status      store.ServerStatus
		wantStatus  string
	}{
		{"used up, status quota-used-up", 1000, 1000, store.ServerQuotaUsedUp, "quota-used-up"},
		{"used above the block", 1000, 1500, store.ServerQuotaUsedUp, "quota-used-up"},
		{"at the limit, not yet stopped", 1000, 1000, store.ServerUntested, "quota-used-up"},
		{"room left", 1000, 400, store.ServerUntested, "ok"},
		{"no block", 0, 0, store.ServerUntested, "ok"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := connCase{cfg: nntptest.Config{}, connections: 2}
			env, input := c.setup(t)
			input["quotaBytes"] = tt.quota
			input["quotaUsedBytes"] = tt.used
			id := str(t, "created", env.createServer(t, input), "id")
			before := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
			if err := env.st.SetServerStatus(t.Context(), id, tt.status, before); err != nil {
				t.Fatalf("store.SetServerStatus: %v", err)
			}

			res := env.send(t, http.MethodPost, "/api/servers/"+id+"/test", nil).want(t, http.StatusOK).object(t)
			if res["ok"] != true {
				t.Fatalf("test result = %v, want ok", res)
			}

			s := storedStatus(t, env)
			if got := s["status"]; got != tt.wantStatus {
				t.Errorf("stored status = %v, want %s", got, tt.wantStatus)
			}
			if s["lastTestedAt"] == "2026-01-02T03:04:05Z" || isNull(s, "lastTestedAt") {
				t.Errorf("lastTestedAt = %v, want the time of this test", s["lastTestedAt"])
			}
		})
	}
}

// The status quota-used-up passes through GET /api/servers; disabled wins.
func TestServerStatusQuotaUsedUp(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	id := str(t, "created", env.createServer(t, validServer(func(m map[string]any) {
		m["quotaBytes"] = 1000
		m["quotaUsedBytes"] = 1000
	})), "id")
	if err := env.st.SetServerStatus(t.Context(), id, store.ServerQuotaUsedUp, time.Now()); err != nil {
		t.Fatalf("store.SetServerStatus: %v", err)
	}
	if got := storedStatus(t, env)["status"]; got != "quota-used-up" {
		t.Errorf("status = %v, want quota-used-up", got)
	}
	off := env.send(t, http.MethodPut, "/api/servers/"+id, validServer(func(m map[string]any) { m["enabled"] = false })).
		want(t, http.StatusOK).object(t)
	if off["status"] != "disabled" {
		t.Errorf("disabled server status = %v, want disabled", off["status"])
	}
}

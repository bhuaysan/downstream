package api

import (
	"net/http"
	"testing"
	"time"

	"downstream/internal/nntp/nntptest"
	"downstream/internal/store"
)

// docs/block-accounts.md "Back in use": a passing test of a saved server
// whose block is used up keeps quota-used-up, but the stored status alone
// does not make a block used up: after a top-up (a larger block or a lower
// used amount) the engine may not have saved ok yet, and the stored status
// is still quota-used-up. quotaUsedUp ignores the stored status when the
// stored used amount is below the block size, so the passing test saves ok.
// A used amount at or above the block keeps quota-used-up, whatever the
// stored status says (see TestServerTestKeepsQuotaUsedUp).
func TestServerTestOfToppedUpServerSavesOK(t *testing.T) {
	tests := []struct {
		name        string
		quota, used int64
		wantStatus  string
	}{
		{"block raised above the used amount", 2000, 1000, "ok"},
		{"used amount lowered", 1000, 100, "ok"},
		{"used amount one byte below the block", 1000, 999, "ok"},
		{"used amount reset to 0", 1000, 0, "ok"},
		{"block removed", 0, 5000, "ok"},
		// Controls: the used amount decides, so these stay used up.
		{"used equals the block", 1000, 1000, "quota-used-up"},
		{"used above the block", 1000, 1001, "quota-used-up"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := connCase{cfg: nntptest.Config{}, connections: 2}
			env, input := c.setup(t)
			input["quotaBytes"] = tt.quota
			input["quotaUsedBytes"] = tt.used
			id := str(t, "created", env.createServer(t, input), "id")
			// What the engine saved when the block ran out, before the
			// top-up.
			if err := env.st.SetServerStatus(t.Context(), id, store.ServerQuotaUsedUp, time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)); err != nil {
				t.Fatalf("store.SetServerStatus: %v", err)
			}

			res := env.send(t, http.MethodPost, "/api/servers/"+id+"/test", nil).want(t, http.StatusOK).object(t)
			if res["ok"] != true {
				t.Fatalf("test result = %v, want ok", res)
			}
			if got := storedStatus(t, env)["status"]; got != tt.wantStatus {
				t.Errorf("stored status = %v, want %s", got, tt.wantStatus)
			}
		})
	}
}

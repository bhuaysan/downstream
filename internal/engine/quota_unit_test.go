package engine

// Unit tests of the block account helpers (M12). Sources: ROADMAP.md M12
// "Decisions", docs/block-accounts.md ("When a block is used up", "Login
// hint", "Sizes in messages") and the texts in docs/api.md (Status).

import (
	"errors"
	"fmt"
	"math"
	"testing"
	"time"

	"downstream/internal/nntp"
	"downstream/internal/store"
)

// docs/block-accounts.md "Sizes in messages": decimal units (GB = 10^9),
// 1000 GB and more in TB; one decimal below 10 of the unit (round half
// away from zero), whole numbers from 10 on, a trailing ".0" dropped. The
// same rule as blockSize in web/src/api/mock/status.ts.
func TestBlockSize(t *testing.T) {
	tests := []struct {
		name string
		n    int64
		want string
	}{
		{"zero", 0, "0 GB"},
		{"0.4 GB", 400_000_000, "0.4 GB"},
		{"exactly one GB drops the .0", 1_000_000_000, "1 GB"},
		{"1.5 GB keeps its decimal", 1_500_000_000, "1.5 GB"},
		{"rounds down at one decimal", 9_940_000_000, "9.9 GB"},
		{"a value that rounds up to 10 shows no decimal", 9_960_000_000, "10 GB"},
		{"exactly 10 GB is whole", 10_000_000_000, "10 GB"},
		{"38 GB", 38_000_000_000, "38 GB"},
		{"whole numbers round down", 38_400_000_000, "38 GB"},
		// Half rounds away from zero: 38.5 -> 39, 0.25 -> 0.3, 0.05 -> 0.1.
		{"whole numbers round half up", 38_500_000_000, "39 GB"},
		{"one decimal rounds half up", 250_000_000, "0.3 GB"},
		{"0.05 GB rounds up to 0.1", 50_000_000, "0.1 GB"},
		{"just below 0.05 GB shows 0", 49_999_999, "0 GB"},
		{"500 GB", 500_000_000_000, "500 GB"},
		{"999 GB stays in GB", 999_400_000_000, "999 GB"},
		{"1 TB", 1_000_000_000_000, "1 TB"},
		{"1.5 TB", 1_500_000_000_000, "1.5 TB"},
		{"2 TB", 2_000_000_000_000, "2 TB"},
		{"1.04 TB rounds to 1 TB", 1_040_000_000_000, "1 TB"},
		{"12.34 TB is whole", 12_340_000_000_000, "12 TB"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := blockSize(tc.n); got != tc.want {
				t.Errorf("blockSize(%d) = %q, want %q", tc.n, got, tc.want)
			}
		})
	}
}

// ROADMAP M12 "Low and used up": used up when the used amount reaches the
// block size; a server without a block (quota 0) is never used up.
func TestQuotaUsedUp(t *testing.T) {
	tests := []struct {
		name        string
		quota, used int64
		want        bool
	}{
		{"nothing used", 100, 0, false},
		{"one byte left", 100, 99, false},
		{"exactly at the block size", 100, 100, true},
		{"above the block size", 100, 101, true},
		{"far above the block size", 100, 5_000, true},
		{"no block, nothing used", 0, 0, false},
		{"no block ignores the used amount", 0, 1_000_000, false},
		{"a negative block size is no block", -5, 10, false},
		{"huge block, huge used amount below it", math.MaxInt64, math.MaxInt64 - 1, false},
		{"huge block, used exactly it", math.MaxInt64, math.MaxInt64, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := quotaUsedUp(tc.quota, tc.used); got != tc.want {
				t.Errorf("quotaUsedUp(%d, %d) = %v, want %v", tc.quota, tc.used, got, tc.want)
			}
		})
	}
}

// ROADMAP M12 "Low and used up": warning when less than 10 % of the block
// is left (fixed). Exactly 10 % is not low; nothing left (or less) is used
// up, not low; no block is never low. The check is exact: left*10 < quota
// in unbounded arithmetic, so a huge block must not overflow.
func TestQuotaLow(t *testing.T) {
	const maxI = math.MaxInt64
	tests := []struct {
		name        string
		quota, used int64
		want        bool
	}{
		{"nothing used", 1000, 0, false},
		{"half left", 1000, 500, false},
		{"just over 10 % left", 1000, 899, false},
		{"exactly 10 % left is not low", 1000, 900, false},
		{"just below 10 % left", 1000, 901, true},
		{"one byte left", 1000, 999, true},
		{"nothing left is used up, not low", 1000, 1000, false},
		{"over the block is used up, not low", 1000, 1001, false},
		{"far over the block", 1000, 1_000_000, false},
		{"quota 0 is never low", 0, 0, false},
		{"quota 0 with a used amount", 0, 5, false},
		{"negative quota is never low", -1000, -950, false},
		// 505 / 10 = 50.5: 50 left is 9.9 %, 51 left is 10.1 %.
		{"fractional threshold, below", 505, 455, true},
		{"fractional threshold, above", 505, 454, false},
		// Overflow: left*10 does not fit into int64 for these.
		{"huge block, everything left", maxI, 0, false},
		{"huge block, one byte left", maxI, maxI - 1, true},
		{"huge block, a little over 10 % left", maxI, maxI - (maxI/10 + 1), false},
		{"huge block, exactly maxI/10 left is low", maxI, maxI - maxI/10, true},
		{"huge block, nothing left", maxI, maxI, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := quotaLow(tc.quota, tc.used); got != tc.want {
				t.Errorf("quotaLow(%d, %d) = %v, want %v (left %d)", tc.quota, tc.used, got, tc.want, tc.quota-tc.used)
			}
		})
	}
}

// quotaServer is a stored server with a block, as the engine sees it.
func quotaServer(quota int64) store.Server {
	return store.Server{ID: "srv-1", Name: "Blocknews", QuotaBytes: quota}
}

// usedUpText is the status bar text of a used-up block (docs/api.md,
// Status): the size comes from blockSize.
func usedUpText(name, size string) string {
	return name + " has used up its " + size + " block. Downloads go on with your other servers. " +
		"Top up the block and update the amount in Settings."
}

// ROADMAP M12 "Low and used up", docs/api.md Status: texts and kinds of
// the two block warnings. A server has at most one of them; the used-up
// one wins.
func TestQuotaWarning(t *testing.T) {
	const gb = 1_000_000_000
	tests := []struct {
		name  string
		quota int64
		used  int64
		want  Warning
		ok    bool
	}{
		{name: "no block", quota: 0, used: 10 * gb},
		{name: "plenty left", quota: 500 * gb, used: 100 * gb},
		{name: "exactly 10 % left", quota: 500 * gb, used: 450 * gb},
		{
			// docs/api.md: "Blocknews has 38 GB left of its 500 GB block."
			name: "low", quota: 500 * gb, used: 462 * gb, ok: true,
			want: Warning{Kind: WarnServerQuotaLow, ServerID: "srv-1", Message: "Blocknews has 38 GB left of its 500 GB block."},
		},
		{
			name: "low with a decimal", quota: 10 * gb, used: 9_600_000_000, ok: true,
			want: Warning{Kind: WarnServerQuotaLow, ServerID: "srv-1", Message: "Blocknews has 0.4 GB left of its 10 GB block."},
		},
		{
			name: "low, block in TB", quota: 2000 * gb, used: 1850 * gb, ok: true,
			want: Warning{Kind: WarnServerQuotaLow, ServerID: "srv-1", Message: "Blocknews has 150 GB left of its 2 TB block."},
		},
		{
			// docs/api.md: "Blocknews has used up its 500 GB block. Downloads go
			// on with your other servers. Top up the block and update the
			// amount in Settings."
			name: "used up exactly", quota: 500 * gb, used: 500 * gb, ok: true,
			want: Warning{Kind: WarnServerQuotaUsedUp, ServerID: "srv-1", Message: usedUpText("Blocknews", "500 GB")},
		},
		{
			// docs/api.md: quotaUsedBytes above quotaBytes is allowed.
			name: "used above the block", quota: 500 * gb, used: 512 * gb, ok: true,
			want: Warning{Kind: WarnServerQuotaUsedUp, ServerID: "srv-1", Message: usedUpText("Blocknews", "500 GB")},
		},
		{
			name: "used up, block in TB", quota: 1500 * gb, used: 1500 * gb, ok: true,
			want: Warning{Kind: WarnServerQuotaUsedUp, ServerID: "srv-1", Message: usedUpText("Blocknews", "1.5 TB")},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := quotaWarning(quotaServer(tc.quota), tc.used)
			if ok != tc.ok {
				t.Fatalf("quotaWarning(quota %d, used %d) ok = %v (warning %+v), want %v", tc.quota, tc.used, ok, got, tc.ok)
			}
			if got != tc.want {
				t.Errorf("quotaWarning(quota %d, used %d) =\n %+v\nwant\n %+v", tc.quota, tc.used, got, tc.want)
			}
		})
	}
}

// The server's name goes into the text as stored.
func TestQuotaWarningUsesServerName(t *testing.T) {
	srv := store.Server{ID: "x", Name: "Eweka Block", QuotaBytes: 100_000_000_000}
	w, ok := quotaWarning(srv, 100_000_000_000)
	if !ok {
		t.Fatal("quotaWarning reported nothing for a used-up block")
	}
	if want := usedUpText("Eweka Block", "100 GB"); w.Message != want || w.ServerID != "x" {
		t.Errorf("warning = %+v, want message %q for server x", w, want)
	}
}

// docs/block-accounts.md "When a block is used up": the runner reports the
// server as failed with errQuotaUsedUp; serverDown saves status
// quota-used-up and shows the used-up warning. Sentinel errors are matched
// with errors.Is, so a wrapped cause counts too.
func TestDownWarningQuotaUsedUp(t *testing.T) {
	causes := []struct {
		name  string
		cause error
	}{
		{"the sentinel", errQuotaUsedUp},
		{"a wrapped sentinel", fmt.Errorf("server Blocknews: %w", errQuotaUsedUp)},
	}
	for _, tc := range causes {
		t.Run(tc.name, func(t *testing.T) {
			srv := quotaServer(500_000_000_000)
			status, w := downWarning(srv, serverFailed, tc.cause)
			if status != store.ServerQuotaUsedUp {
				t.Errorf("status = %q, want %q", status, store.ServerQuotaUsedUp)
			}
			want := Warning{Kind: WarnServerQuotaUsedUp, ServerID: "srv-1", Message: usedUpText("Blocknews", "500 GB")}
			if w != want {
				t.Errorf("warning =\n %+v\nwant\n %+v", w, want)
			}
		})
	}
}

// docs/block-accounts.md "Login hint": a server with a block whose login
// is rejected gets the hint after the usual text; no guessing from the
// provider's reply. Insecure auth, a 502 refusal and an unreachable server
// keep their texts, with or without a block.
func TestDownWarningLoginHint(t *testing.T) {
	const hint = " If the block is used up, top it up and update the amount in Settings."
	const rejected = "Blocknews rejected the login. Check the username and password."
	tests := []struct {
		name       string
		quota      int64
		state      serverState
		cause      error
		wantStatus store.ServerStatus
		wantKind   WarningKind
		wantMsg    string
	}{
		{
			name: "login rejected, with a block", quota: 500_000_000_000, state: serverFailed, cause: nntp.ErrAuthFailed,
			wantStatus: store.ServerLoginFailed, wantKind: WarnServerLoginFailed, wantMsg: rejected + hint,
		},
		{
			name: "login rejected, wrapped error", quota: 500_000_000_000, state: serverFailed,
			cause:      fmt.Errorf("login: %w", nntp.ErrAuthFailed),
			wantStatus: store.ServerLoginFailed, wantKind: WarnServerLoginFailed, wantMsg: rejected + hint,
		},
		{
			name: "authentication required (480 after re-login), with a block", quota: 1, state: serverFailed, cause: nntp.ErrAuthRequired,
			wantStatus: store.ServerLoginFailed, wantKind: WarnServerLoginFailed, wantMsg: rejected + hint,
		},
		{
			name: "login rejected, no block: text unchanged", quota: 0, state: serverFailed, cause: nntp.ErrAuthFailed,
			wantStatus: store.ServerLoginFailed, wantKind: WarnServerLoginFailed, wantMsg: rejected,
		},
		{
			name: "insecure auth, with a block: text unchanged", quota: 500_000_000_000, state: serverFailed, cause: nntp.ErrInsecureAuth,
			wantStatus: store.ServerLoginFailed, wantKind: WarnServerLoginFailed,
			wantMsg: "Blocknews would get the password without encryption. Turn on TLS for this server.",
		},
		{
			name: "502 refusal, with a block: text unchanged", quota: 500_000_000_000, state: serverFailed, cause: nntp.ErrServiceUnavailable,
			wantStatus: store.ServerUnreachable, wantKind: WarnServerLoginFailed,
			wantMsg: "Blocknews refused the service. Check that the account is active.",
		},
		{
			name: "unreachable, with a block: text unchanged", quota: 500_000_000_000, state: serverUnreachable, cause: nntp.ErrConnectionLost,
			wantStatus: store.ServerUnreachable, wantKind: WarnServerUnreachable,
			wantMsg: "Downstream cannot reach Blocknews and keeps trying.",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			status, w := downWarning(quotaServer(tc.quota), tc.state, tc.cause)
			if status != tc.wantStatus {
				t.Errorf("status = %q, want %q", status, tc.wantStatus)
			}
			want := Warning{Kind: tc.wantKind, ServerID: "srv-1", Message: tc.wantMsg}
			if w != want {
				t.Errorf("warning =\n %+v\nwant\n %+v", w, want)
			}
		})
	}
}

// errQuotaUsedUp is a sentinel of its own: it must not look like any of the
// errors downWarning tells apart, and must be comparable with errors.Is.
func TestErrQuotaUsedUpIsDistinct(t *testing.T) {
	if errQuotaUsedUp == nil {
		t.Fatal("errQuotaUsedUp is nil")
	}
	for _, other := range []error{nntp.ErrAuthFailed, nntp.ErrAuthRequired, nntp.ErrInsecureAuth, nntp.ErrServiceUnavailable} {
		if errors.Is(errQuotaUsedUp, other) || errors.Is(other, errQuotaUsedUp) {
			t.Errorf("errQuotaUsedUp matches %v", other)
		}
	}
	if errQuotaUsedUp.Error() == "" {
		t.Error("errQuotaUsedUp has an empty message")
	}
}

// docs/block-accounts.md "Day key": store.SaveProgress books the usage at
// the day of Progress.At, and the zero time means "now" there, so a
// checkpoint that is saved late would book to the wrong day. collect sets
// At to the time of the checkpoint.
func TestCollectSetsProgressAt(t *testing.T) {
	e, _ := unitEngineWith(t, time.Hour) // no flusher tick during the test
	before := time.Now()
	e.mu.Lock()
	p, _ := e.collect(t.Context(), nil, nil)
	e.mu.Unlock()
	after := time.Now()
	if p.At.IsZero() {
		t.Fatal("collect left Progress.At zero")
	}
	if p.At.Before(before) || p.At.After(after) {
		t.Errorf("Progress.At = %v, want a time between %v and %v", p.At, before, after)
	}
}

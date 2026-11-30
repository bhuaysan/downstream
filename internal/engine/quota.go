package engine

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"downstream/internal/store"
)

// errQuotaUsedUp is the cause of the down report of a runner whose block is
// used up (docs/block-accounts.md "When a block is used up").
var errQuotaUsedUp = errors.New("block used up")

// block is the in-memory state of one server's prepaid block (quota > 0): its
// definition with the current block size, and the used amount, which is the
// stored amount plus every delivered body byte booked since, saved or not.
// The download path never reads the store for it. Guarded by Engine.mu.
type block struct {
	srv  store.Server
	used int64
}

// blockSize formats a size for the block warnings: decimal GB, TB from
// 10^12, one decimal below 10 of the unit, no trailing ".0".
func blockSize(n int64) string {
	unit, div := "GB", 1e9
	if n >= 1e12 {
		unit, div = "TB", 1e12
	}
	v := float64(n) / div
	if v >= 10 {
		return strconv.FormatFloat(math.Round(v), 'f', 0, 64) + " " + unit
	}
	s := strconv.FormatFloat(math.Round(v*10)/10, 'f', 1, 64)
	return strings.TrimSuffix(s, ".0") + " " + unit
}

// quotaUsedUp reports whether a block of quota bytes (> 0) is used up.
func quotaUsedUp(quota, used int64) bool { return quota > 0 && used >= quota }

// quotaLow reports whether less than 10 % of the block is left, but not
// nothing. left*10 < quota is written as left <= (quota-1)/10 so a huge
// block cannot overflow.
func quotaLow(quota, used int64) bool {
	if quota <= 0 {
		return false
	}
	left := quota - used
	return left > 0 && left <= (quota-1)/10
}

// usedUpWarning is the warning of a server whose block is used up.
func usedUpWarning(srv store.Server) Warning {
	return Warning{
		Kind: WarnServerQuotaUsedUp,
		Message: fmt.Sprintf("%s has used up its %s block. Downloads go on with your other servers. "+
			"Top up the block and update the amount in Settings.", srv.Name, blockSize(srv.QuotaBytes)),
		ServerID: srv.ID,
	}
}

// quotaWarning returns the block warning of a server with used bytes
// used: used up, else low, else none.
func quotaWarning(srv store.Server, used int64) (Warning, bool) {
	switch {
	case quotaUsedUp(srv.QuotaBytes, used):
		return usedUpWarning(srv), true
	case quotaLow(srv.QuotaBytes, used):
		return Warning{
			Kind: WarnServerQuotaLow,
			Message: fmt.Sprintf("%s has %s left of its %s block.",
				srv.Name, blockSize(srv.QuotaBytes-used), blockSize(srv.QuotaBytes)),
			ServerID: srv.ID,
		}, true
	}
	return Warning{}, false
}

// isQuotaWarning reports whether w is one of the two block warnings.
func isQuotaWarning(w Warning) bool {
	return w.Kind == WarnServerQuotaLow || w.Kind == WarnServerQuotaUsedUp
}

// unsavedUsageLocked sums the usage the jobs delivered since the last
// checkpoint, by server. The caller holds e.mu.
func (e *Engine) unsavedUsageLocked() map[string]int64 {
	out := map[string]int64{}
	for _, j := range e.jobs {
		for id, u := range j.usage {
			out[id] += u.Bytes
		}
	}
	for _, u := range e.pendingUsage {
		out[u.ServerID] += u.Bytes
	}
	return out
}

// setBlocksLocked replaces the blocks with those of the enabled servers:
// the stored used amount plus the unsaved usage. The caller holds e.mu.
func (e *Engine) setBlocksLocked(servers []store.Server, unsaved map[string]int64) {
	e.blocks = map[string]*block{}
	for _, s := range servers {
		if s.QuotaBytes > 0 {
			e.blocks[s.ID] = &block{srv: s, used: s.QuotaUsedBytes + unsaved[s.ID]}
		}
	}
}

// splitUsedUp separates the servers whose block is used up (stored amount
// plus unsaved) from those that get a runner: a server at its limit is not
// started (docs/block-accounts.md "When a block is used up").
func splitUsedUp(servers []store.Server, unsaved map[string]int64) (active, left []store.Server) {
	for _, s := range servers {
		if quotaUsedUp(s.QuotaBytes, s.QuotaUsedBytes+unsaved[s.ID]) {
			left = append(left, s)
		} else {
			active = append(active, s)
		}
	}
	return active, left
}

// markUsedUp saves status quota-used-up for the servers left out because
// their block is used up, where the stored status differs.
func (e *Engine) markUsedUp(ctx context.Context, left []store.Server) {
	for _, s := range left {
		if s.Status == store.ServerQuotaUsedUp {
			continue
		}
		if err := e.deps.Store.SetServerStatus(ctx, s.ID, store.ServerQuotaUsedUp, time.Now()); err != nil && ctx.Err() == nil {
			e.log.ErrorContext(ctx, "save server status", "server", s.Name, "err", err)
		}
	}
}

// markOK saves status ok for the servers of ids, which are started with
// room in their block again.
func (e *Engine) markOK(ctx context.Context, servers []store.Server, ids []string) {
	for _, s := range servers {
		if !slices.Contains(ids, s.ID) {
			continue
		}
		if err := e.deps.Store.SetServerStatus(ctx, s.ID, store.ServerOK, time.Now()); err != nil && ctx.Err() == nil {
			e.log.ErrorContext(ctx, "save server status", "server", s.Name, "err", err)
		}
	}
}

// syncQuotaWarningLocked makes the server's block warning match its block:
// used up, low or none. A login or reachability warning is never replaced.
// It reports whether the warning changed. The caller holds e.mu.
func (e *Engine) syncQuotaWarningLocked(id string) bool {
	cur, has := e.serverWarnings[id]
	if has && !isQuotaWarning(cur) {
		return false
	}
	var want Warning
	var ok bool
	if b, found := e.blocks[id]; found {
		want, ok = quotaWarning(b.srv, b.used)
	}
	switch {
	case ok && (!has || cur != want):
		e.serverWarnings[id] = want
	case !ok && has:
		delete(e.serverWarnings, id)
	default:
		return false
	}
	return true
}

// bookBlockLocked counts n delivered bytes against the block of a server
// and reports whether it is used up. Crossing into low shows the low
// warning. The overshoot of a block is what is in flight: those articles
// are delivered, booked and counted too. The caller holds e.mu.
func (e *Engine) bookBlockLocked(server string, n int64) bool {
	b, ok := e.blocks[server]
	if !ok {
		return false
	}
	b.used += n
	if quotaUsedUp(b.srv.QuotaBytes, b.used) {
		return true
	}
	if quotaLow(b.srv.QuotaBytes, b.used) && e.syncQuotaWarningLocked(server) {
		e.publishStatus()
	}
	return false
}

// blockUsedUp reports whether the server's block is used up now.
func (e *Engine) blockUsedUp(id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	b, ok := e.blocks[id]
	return ok && quotaUsedUp(b.srv.QuotaBytes, b.used)
}

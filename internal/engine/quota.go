package engine

import (
	"errors"

	"downstream/internal/store"
)

// errNotImplemented marks the API stubs below: the M12 engine task
// (docs/block-accounts.md) replaces them, removes this variable and moves
// the helpers to their real home. Until then the pre-commit hook does not
// run this package's tests (docs/claude-workflow.md "Contract changes
// during the test-first phase").
var errNotImplemented = errors.New("engine: not implemented")

// errQuotaUsedUp is the cause of the down report of a runner whose block is
// used up.
var errQuotaUsedUp = errNotImplemented

// blockSize formats a size for the block warnings: decimal GB, TB from
// 10^12, one decimal below 10 of the unit, no trailing ".0".
func blockSize(int64) string { return "" }

// quotaUsedUp reports whether a block of quota bytes (> 0) is used up.
func quotaUsedUp(int64, int64) bool { return false }

// quotaLow reports whether less than 10 % of the block is left, but not
// nothing.
func quotaLow(int64, int64) bool { return false }

// quotaWarning returns the block warning of a server with used bytes
// used: used up, else low, else none.
func quotaWarning(store.Server, int64) (Warning, bool) { return Warning{}, false }

package engine

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
)

// maxPar2Blocks is the most recovery blocks a par2 set can have.
const maxPar2Blocks = 32768

// Bounds of the exact search in pickRecovery, since block counts come from
// untrusted file names: above maxRecoveryTotal offered blocks, or more
// than maxRecoveryWork table updates, it picks greedily. Either bound keeps
// a call within milliseconds while the engine holds its locks.
const (
	maxRecoveryTotal = 1 << 16
	maxRecoveryWork  = 1 << 18
)

// par2Blocks returns the number of recovery blocks of a par2 recovery
// volume from its name: "name.vol07+08.par2" has 8 blocks (the number
// after '+'). Matching is case-insensitive. ok is false for any other
// name and for counts above 32768, the most recovery blocks a par2 set can
// have.
func par2Blocks(name string) (blocks int, ok bool) {
	stem, found := strings.CutSuffix(strings.ToLower(name), ".par2")
	if !found {
		return 0, false
	}
	i := strings.LastIndex(stem, ".vol")
	if i < 0 {
		return 0, false
	}
	first, count, found := strings.Cut(stem[i+len(".vol"):], "+")
	if !found || !allDigits(first) || !allDigits(count) {
		return 0, false
	}
	n, err := strconv.Atoi(count)
	if err != nil || n > maxPar2Blocks {
		return 0, false
	}
	return n, true
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// recoveryNode is an immutable linked list of volume indexes in ascending
// order; lists share their tails.
type recoveryNode struct {
	idx  int
	next *recoveryNode
}

// pickRecovery chooses volumes to fetch for need recovery blocks. blocks
// holds the block count of each held-back volume. It returns the indexes
// of the subset with the smallest block total >= need, preferring fewer
// volumes on a tie and then lower indexes, sorted ascending. When all
// volumes together have fewer than need blocks it returns all of them.
// need <= 0 returns nil.
//
// Volumes with no blocks are never picked. The search is a subset-sum
// table over totals; a total of need+max(blocks) or more is never optimal
// because any volume could be dropped from it, so the table stays small.
// Beyond maxRecoveryTotal offered blocks or maxRecoveryWork table updates
// it uses pickGreedy, which is fast but not always optimal.
func pickRecovery(blocks []int, need int) []int {
	if need <= 0 {
		return nil
	}
	sum, maxBlock := 0, 0
	for _, b := range blocks {
		if b > 0 {
			sum += b
			maxBlock = max(maxBlock, b)
		}
	}
	if sum < need {
		return allIndexes(len(blocks))
	}
	upper := min(sum, need+maxBlock-1)
	if sum > maxRecoveryTotal || len(blocks)*(upper+1) > maxRecoveryWork {
		return pickGreedy(blocks, need)
	}

	// count[t] is the fewest volumes reaching total t (-1: unreachable);
	// best[t] is the lexicographically lowest such list. Volumes are
	// added from the last to the first, so the new volume is always the
	// smallest index and wins every tie on count.
	count := make([]int, upper+1)
	best := make([]*recoveryNode, upper+1)
	for t := 1; t <= upper; t++ {
		count[t] = -1
	}
	for i := len(blocks) - 1; i >= 0; i-- {
		b := blocks[i]
		if b <= 0 {
			continue
		}
		for t := upper; t >= b; t-- {
			if count[t-b] < 0 {
				continue
			}
			if count[t] < 0 || count[t-b]+1 <= count[t] {
				count[t] = count[t-b] + 1
				best[t] = &recoveryNode{idx: i, next: best[t-b]}
			}
		}
	}

	for t := need; t <= upper; t++ {
		if count[t] < 0 {
			continue
		}
		out := make([]int, 0, count[t])
		for n := best[t]; n != nil; n = n.next {
			out = append(out, n.idx)
		}
		return out
	}
	return allIndexes(len(blocks))
}

// pickGreedy takes volumes largest first (lower index on a tie) until
// they reach need, then drops the smallest ones the total can spare. The
// caller has checked that all volumes together reach need.
func pickGreedy(blocks []int, need int) []int {
	order := allIndexes(len(blocks))
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(blocks[b], blocks[a]) })
	var picked []int
	total := 0
	for _, i := range order {
		if total >= need {
			break
		}
		picked = append(picked, i)
		total += blocks[i]
	}
	for k := len(picked) - 1; k >= 0; k-- {
		if b := blocks[picked[k]]; total-b >= need {
			total -= b
			picked = slices.Delete(picked, k, k+1)
		}
	}
	slices.Sort(picked)
	return picked
}

func allIndexes(n int) []int {
	all := make([]int, n)
	for i := range all {
		all[i] = i
	}
	return all
}

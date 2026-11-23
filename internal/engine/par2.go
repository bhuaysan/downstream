//nolint:unused // Contract stub: the tests written next use it; the implementation removes this line.
package engine

// par2Blocks returns the number of recovery blocks of a par2 recovery
// volume from its name: "name.vol07+08.par2" has 8 blocks (the number
// after '+'). Matching is case-insensitive. ok is false for any other
// name.
func par2Blocks(name string) (blocks int, ok bool) {
	return 0, false
}

// pickRecovery chooses volumes to fetch for need recovery blocks. blocks
// holds the block count of each held-back volume. It returns the indexes
// of the subset with the smallest block total >= need, preferring fewer
// volumes on a tie and then lower indexes, sorted ascending. When all
// volumes together have fewer than need blocks it returns all of them.
// need <= 0 returns nil.
func pickRecovery(blocks []int, need int) []int {
	return nil
}

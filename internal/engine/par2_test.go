package engine

import (
	"slices"
	"testing"
	"time"
)

// par2.go par2Blocks: "name.vol07+08.par2" has 8 blocks (the number after
// '+'); case-insensitive; ok is false for any other name.
func TestPar2Blocks(t *testing.T) {
	tests := []struct {
		name       string
		wantBlocks int
		wantOK     bool
	}{
		{"movie.vol00+01.par2", 1, true},
		{"movie.vol07+08.par2", 8, true},
		{"MOVIE.VOL1+2.PAR2", 2, true},
		{"movie.vol10+10.PAR2", 10, true},
		{"Movie.Vol031+032.Par2", 32, true},
		{"my.volume.name.vol003+004.par2", 4, true},
		{"movie.vol127+128.par2", 128, true},
		// par2.go: ok is false "for counts above 32768, the most recovery
		// blocks a par2 set can have".
		{"movie.vol0+32768.par2", 32768, true},
		{"movie.vol0+32769.par2", 0, false},
		{"movie.vol0+100000.par2", 0, false},
		{"movie.vol0+9223372036854775807.par2", 0, false},

		{"movie.par2", 0, false},                           // index file, no vol
		{"movie.vol+5.par2", 0, false},                     // no first number
		{"movie.vol7+.par2", 0, false},                     // no block count
		{"movie.vol7-8.par2", 0, false},                    // '-' instead of '+'
		{"movie.vol07+08.rar", 0, false},                   // not par2
		{"movie.vol07+08.par2.txt", 0, false},              // not par2
		{"movie.vol07+08", 0, false},                       // no suffix
		{"movie.volab+08.par2", 0, false},                  // non-numeric
		{"movie.vol07+0x8.par2", 0, false},                 // non-numeric
		{"movie.vol07+08.par", 0, false},                   // wrong suffix
		{"movie.vol0+99999999999999999999.par2", 0, false}, // overflows int
		{"", 0, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			blocks, ok := par2Blocks(tc.name)
			if ok != tc.wantOK || (ok && blocks != tc.wantBlocks) {
				t.Errorf("par2Blocks(%q) = (%d, %v), want (%d, %v)", tc.name, blocks, ok, tc.wantBlocks, tc.wantOK)
			}
		})
	}
}

// par2.go pickRecovery: the subset with the smallest block total >= need,
// fewer volumes on a tie, then lower indexes, sorted ascending; all when
// they are not enough; nil for need <= 0.
func TestPickRecovery(t *testing.T) {
	tests := []struct {
		name   string
		blocks []int
		need   int
		want   []int
	}{
		{"exact single volume", []int{1, 2, 4, 8}, 4, []int{2}},
		{"exact pair beats greedy largest", []int{1, 2, 4, 8, 16, 32}, 9, []int{0, 3}},
		{"exact three volumes", []int{1, 2, 4, 8, 16}, 13, []int{0, 2, 3}},
		{"typical vol set needs 5", []int{1, 2, 4, 8, 16}, 5, []int{0, 2}},
		{"everything exactly", []int{1, 2, 4, 8, 16}, 31, []int{0, 1, 2, 3, 4}},
		{"smallest total above need", []int{4, 4, 7}, 5, []int{2}},
		{"one big volume beats two that overshoot more", []int{5, 10}, 6, []int{1}},
		{"two small beat one large", []int{3, 3, 10}, 6, []int{0, 1}},
		{"tie on total prefers fewer volumes", []int{1, 1, 2}, 2, []int{2}},
		{"tie on total and count prefers lower indexes", []int{2, 2, 2}, 2, []int{0}},
		{"tie between pairs prefers lower indexes", []int{1, 2, 1, 2}, 3, []int{0, 1}},
		{"single volume beats pairs of the same total", []int{1, 2, 3, 2, 1}, 3, []int{2}},
		{"not enough returns all", []int{1, 2}, 10, []int{0, 1}},
		{"need equals all", []int{3, 5}, 8, []int{0, 1}},
		{"need zero", []int{1, 2}, 0, nil},
		{"need negative", []int{1, 2}, -3, nil},
		{"empty input, need zero", nil, 0, nil},
		{"empty input, need positive", nil, 3, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := pickRecovery(tc.blocks, tc.need)
			if len(tc.want) == 0 {
				if len(got) != 0 {
					t.Fatalf("pickRecovery(%v, %d) = %v, want none", tc.blocks, tc.need, got)
				}
				if tc.need <= 0 && got != nil {
					t.Fatalf("pickRecovery(%v, %d) = %#v, want nil", tc.blocks, tc.need, got)
				}
				return
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("pickRecovery(%v, %d) = %v, want %v", tc.blocks, tc.need, got, tc.want)
			}
		})
	}
}

// pickRecovery gets the block counts of held-back volumes from an
// untrusted NZB: many volumes must not make it exponential.
func TestPickRecoveryManyVolumes(t *testing.T) {
	blocks := make([]int, 100)
	for i := range blocks {
		blocks[i] = 3
	}
	want := make([]int, 34) // 34 × 3 = 102 is the smallest total >= 100
	for i := range want {
		want[i] = i
	}

	done := make(chan []int, 1)
	go func() { done <- pickRecovery(blocks, 100) }()
	select {
	case got := <-done:
		if !slices.Equal(got, want) {
			t.Fatalf("pickRecovery(100 × 3, 100) = %v, want indexes 0..33", got)
		}
	case <-time.After(testTimeout):
		t.Fatalf("pickRecovery with 100 volumes did not finish within %v", testTimeout)
	}
}

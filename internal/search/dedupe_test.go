package search

import (
	"crypto/sha256"
	"encoding/hex"
	"reflect"
	"regexp"
	"testing"
	"time"

	"downstream/internal/indexer"
)

// dedupeHit builds a hit. Tests adjust other item fields afterwards.
func dedupeHit(indexerID, guid, title string, size int64) Hit {
	return Hit{
		IndexerID:   indexerID,
		IndexerName: "name-" + indexerID,
		Item: indexer.Item{
			Title:  title,
			GUID:   guid,
			Size:   size,
			Grabs:  -1,
			NZBURL: "https://" + indexerID + ".example/get/" + guid,
		},
	}
}

// dedupeWantID computes the documented result id.
func dedupeWantID(normTitle, indexerID, guid string) string {
	sum := sha256.Sum256([]byte(normTitle + "\x00" + indexerID + "\x00" + guid))
	return "r-" + hex.EncodeToString(sum[:])[:16]
}

// dedupeGroups checks that the results have exactly the given hits as
// sources: groups[i] lists the indexes into hits of result i.
func dedupeGroups(t *testing.T, hits []Hit, got []Result, groups [][]int) {
	t.Helper()
	if len(got) != len(groups) {
		t.Fatalf("got %d results, want %d: %+v", len(got), len(groups), got)
	}
	for i, g := range groups {
		want := make([]Source, 0, len(g))
		for _, idx := range g {
			want = append(want, hits[idx])
		}
		if !reflect.DeepEqual(got[i].Sources, want) {
			t.Errorf("result %d sources = %+v, want hits %v", i, got[i].Sources, g)
		}
	}
}

func TestNormalizeTitle(t *testing.T) {
	tests := []struct {
		name  string
		title string
		want  string
	}{
		// search.md Dedupe "Key": the two example spellings are equal.
		{"scene name", "The.Expanse.S02E05.1080p-NTb", "the expanse s02e05 1080p ntb"},
		{"spaced lowercase name", "the expanse s02e05 1080p ntb", "the expanse s02e05 1080p ntb"},
		{"dots become spaces", "a.b.c", "a b c"},
		{"dashes become spaces", "a-b-c", "a b c"},
		{"underscores become spaces", "a_b_c", "a b c"},
		{"runs of mixed separators collapse to one space", "a..-_  b", "a b"},
		{"case is folded", "MiXeD CaSe", "mixed case"},
		{"digits are kept", "Show 2.0 1080p", "show 2 0 1080p"},
		{"trailing rartv tag removed", "Show.S01E01-GRP[rartv]", "show s01e01 grp"},
		{"trailing tag with other text removed", "Show.S01E01-GRP[eztv]", "show s01e01 grp"},
		{"trailing tag after space removed", "Show.S01E01-GRP [rartv]", "show s01e01 grp"},
		{"trailing nzb removed", "Show.S01E01-GRP.nzb", "show s01e01 grp"},
		{"trailing NZB upper case removed", "Show.S01E01-GRP.NZB", "show s01e01 grp"},
		{"trailing Nzb mixed case removed", "Show.S01E01-GRP.Nzb", "show s01e01 grp"},
		// search.md Dedupe "Key": name[tag].nzb and name.nzb[tag] lose both.
		{"tag then nzb both removed", "Show.S01E01-GRP[rartv].nzb", "show s01e01 grp"},
		{"nzb then tag both removed", "Show.S01E01-GRP.nzb[rartv]", "show s01e01 grp"},
		{"removal repeats for several tags", "Show[a][b]", "show"},
		{"removal repeats for repeated nzb", "Show.nzb.nzb", "show"},
		{"whitespace is trimmed after each removal", "Show .nzb [rartv] ", "show"},
		{"surrounding whitespace trimmed", "  \t Show Name \n", "show name"},
		{"surrounding whitespace around tag and nzb", " Show[tag].nzb  ", "show"},
		// search.md Dedupe "Key": only a trailing tag is removed.
		{"bracket tag at the start stays", "[tag] Show", "tag show"},
		{"bracket tag in the middle stays", "Show [x264] Name", "show x264 name"},
		{"nzb not at the end stays", "Show.nzb.Name", "show nzb name"},
		{"nzb without dot is not removed", "mynzb", "mynzb"},
		{"Unicode letters are kept", "Amélie.2001.1080p", "amélie 2001 1080p"},
		{"Unicode letters are lower-cased", "ÉCOLE.Ünï", "école ünï"},
		{"non Latin letters are kept", "Игра.престолов.S01", "игра престолов s01"},
		{"leading and trailing separators trimmed", "..-_Show-_..", "show"},
		{"empty title", "", ""},
		{"only separators", " ..-- ", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := NormalizeTitle(tt.title); got != tt.want {
				t.Errorf("NormalizeTitle(%q) = %q, want %q", tt.title, got, tt.want)
			}
		})
	}
}

func TestDedupeEmpty(t *testing.T) {
	t.Run("nil", func(t *testing.T) {
		if got := Dedupe(nil); len(got) != 0 {
			t.Errorf("Dedupe(nil) has %d results, want 0", len(got))
		}
	})
	t.Run("empty slice", func(t *testing.T) {
		if got := Dedupe([]Hit{}); len(got) != 0 {
			t.Errorf("Dedupe([]) has %d results, want 0", len(got))
		}
	})
}

func TestDedupeClustering(t *testing.T) {
	const title = "The.Expanse.S02E05.1080p-NTb"
	tests := []struct {
		name   string
		hits   []Hit
		groups [][]int
	}{
		{
			name:   "single hit",
			hits:   []Hit{dedupeHit("i1", "g1", title, 1000)},
			groups: [][]int{{0}},
		},
		{
			name: "same title and size merge across indexers",
			hits: []Hit{
				dedupeHit("i1", "g1", title, 1000),
				dedupeHit("i2", "g2", title, 1000),
			},
			groups: [][]int{{0, 1}},
		},
		{
			// search.md Dedupe "Key": equal after normalization.
			name: "titles equal after normalization merge",
			hits: []Hit{
				dedupeHit("i1", "g1", "The.Expanse.S02E05.1080p-NTb", 1000),
				dedupeHit("i2", "g2", "the expanse s02e05 1080p ntb.nzb", 1000),
				dedupeHit("i3", "g3", "THE_EXPANSE_S02E05_1080P_NTB[rartv]", 1000),
			},
			groups: [][]int{{0, 1, 2}},
		},
		{
			name: "different keys never merge even with equal size",
			hits: []Hit{
				dedupeHit("i1", "g1", "Show.S01E01-GRP", 1000),
				dedupeHit("i2", "g2", "Show.S01E02-GRP", 1000),
			},
			groups: [][]int{{0}, {1}},
		},
		{
			name: "same title with very different sizes stay apart",
			hits: []Hit{
				dedupeHit("i1", "g1", title, 1000),
				dedupeHit("i2", "g2", title, 2000),
			},
			groups: [][]int{{0}, {1}},
		},
		// search.md Dedupe "Size": |a-b| <= a/100, integer division.
		{
			name: "anchor 1050: 1060 joins (difference 10 = 1050/100)",
			hits: []Hit{
				dedupeHit("i1", "g1", title, 1050),
				dedupeHit("i2", "g2", title, 1060),
			},
			groups: [][]int{{0, 1}},
		},
		{
			name: "anchor 1050: 1061 starts a new cluster",
			hits: []Hit{
				dedupeHit("i1", "g1", title, 1050),
				dedupeHit("i2", "g2", title, 1061),
			},
			groups: [][]int{{0}, {1}},
		},
		{
			name: "anchor 1050: 1040 joins (below the anchor)",
			hits: []Hit{
				dedupeHit("i1", "g1", title, 1050),
				dedupeHit("i2", "g2", title, 1040),
			},
			groups: [][]int{{0, 1}},
		},
		{
			name: "anchor 1050: 1039 starts a new cluster (below the anchor)",
			hits: []Hit{
				dedupeHit("i1", "g1", title, 1050),
				dedupeHit("i2", "g2", title, 1039),
			},
			groups: [][]int{{0}, {1}},
		},
		{
			// 99/100 = 0 with integer division: only equal sizes join.
			name: "anchor 99: integer division allows no difference",
			hits: []Hit{
				dedupeHit("i1", "g1", title, 99),
				dedupeHit("i2", "g2", title, 100),
			},
			groups: [][]int{{0}, {1}},
		},
		{
			name: "anchor 100: 101 joins",
			hits: []Hit{
				dedupeHit("i1", "g1", title, 100),
				dedupeHit("i2", "g2", title, 101),
			},
			groups: [][]int{{0, 1}},
		},
		{
			name: "anchor 100: 102 does not join",
			hits: []Hit{
				dedupeHit("i1", "g1", title, 100),
				dedupeHit("i2", "g2", title, 102),
			},
			groups: [][]int{{0}, {1}},
		},
		{
			// search.md Dedupe "Size": the anchor is the cluster's first hit; 1020
			// is within 1 % of 1010 but not of 1000.
			name: "comparison is against the anchor, not the latest member",
			hits: []Hit{
				dedupeHit("i1", "g1", title, 1000),
				dedupeHit("i2", "g2", title, 1010),
				dedupeHit("i3", "g3", title, 1020),
			},
			groups: [][]int{{0, 1}, {2}},
		},
		{
			// search.md Dedupe "Size": first existing cluster in creation order.
			// 1015 starts a second cluster (15 > 10); 1010 fits both (10 <= 10 and
			// 5 <= 10) and is closer to the second, but the first created wins.
			name: "a hit within two clusters joins the first created",
			hits: []Hit{
				dedupeHit("i1", "g1", title, 1000),
				dedupeHit("i2", "g2", title, 1015),
				dedupeHit("i3", "g3", title, 1010),
			},
			groups: [][]int{{0, 2}, {1}},
		},
		{
			// search.md Dedupe "Size": size 0 is not special.
			name: "size 0 joins an anchor of 0",
			hits: []Hit{
				dedupeHit("i1", "g1", title, 0),
				dedupeHit("i2", "g2", title, 0),
			},
			groups: [][]int{{0, 1}},
		},
		{
			name: "size 0 does not join a known anchor",
			hits: []Hit{
				dedupeHit("i1", "g1", title, 1000),
				dedupeHit("i2", "g2", title, 0),
			},
			groups: [][]int{{0}, {1}},
		},
		{
			name: "a known size does not join an anchor of 0",
			hits: []Hit{
				dedupeHit("i1", "g1", title, 0),
				dedupeHit("i2", "g2", title, 1000),
			},
			groups: [][]int{{0}, {1}},
		},
		{
			name: "size 0 hit joins the zero cluster created in between",
			hits: []Hit{
				dedupeHit("i1", "g1", title, 0),
				dedupeHit("i2", "g2", title, 5),
				dedupeHit("i3", "g3", title, 0),
			},
			groups: [][]int{{0, 2}, {1}},
		},
		{
			// search.md Dedupe "Merged result": results in cluster creation order.
			name: "results follow the order of first appearance across keys",
			hits: []Hit{
				dedupeHit("i1", "g1", "B.Show.S01E01", 1000),
				dedupeHit("i1", "g2", "A.Show.S01E01", 1000),
				dedupeHit("i2", "g3", "B.Show.S01E01", 1000),
				dedupeHit("i2", "g4", "A.Show.S01E01", 5000),
			},
			groups: [][]int{{0, 2}, {1}, {3}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Dedupe(tt.hits)
			dedupeGroups(t, tt.hits, got, tt.groups)
		})
	}
}

func TestDedupeSameGUID(t *testing.T) {
	const title = "Show.S01E01-GRP"
	tests := []struct {
		name   string
		hits   []Hit
		groups [][]int
	}{
		// search.md Dedupe "Same guid": later hit is ignored whatever its title/size.
		{
			name: "same indexer and guid: later hit dropped",
			hits: []Hit{
				dedupeHit("i1", "g1", title, 1000),
				dedupeHit("i1", "g1", title, 1000),
			},
			groups: [][]int{{0}},
		},
		{
			name: "same indexer and guid: dropped even with another title and size",
			hits: []Hit{
				dedupeHit("i1", "g1", title, 1000),
				dedupeHit("i1", "g1", "Other.Show.S09E09", 99999),
			},
			groups: [][]int{{0}},
		},
		{
			name: "same indexer and guid: a dropped hit does not start a cluster even between others",
			hits: []Hit{
				dedupeHit("i1", "g1", title, 1000),
				dedupeHit("i2", "g2", title, 1000),
				dedupeHit("i1", "g1", "Other.Show", 1),
			},
			groups: [][]int{{0, 1}},
		},
		{
			// search.md Dedupe "Same guid": the pair (indexer, guid) counts.
			name: "same guid from different indexers is kept as two sources",
			hits: []Hit{
				dedupeHit("i1", "g1", title, 1000),
				dedupeHit("i2", "g1", title, 1000),
			},
			groups: [][]int{{0, 1}},
		},
		{
			name: "same guid from different indexers with different titles gives two results",
			hits: []Hit{
				dedupeHit("i1", "g1", title, 1000),
				dedupeHit("i2", "g1", "Other.Show.S01E01", 1000),
			},
			groups: [][]int{{0}, {1}},
		},
		{
			name: "same indexer with different guids is kept",
			hits: []Hit{
				dedupeHit("i1", "g1", title, 1000),
				dedupeHit("i1", "g2", title, 1000),
			},
			groups: [][]int{{0, 1}},
		},
		{
			// search.md Dedupe "Same guid": empty guids are never dropped.
			name: "empty guids are never dropped",
			hits: []Hit{
				dedupeHit("i1", "", title, 1000),
				dedupeHit("i1", "", title, 1000),
				dedupeHit("i1", "", title, 1000),
			},
			groups: [][]int{{0, 1, 2}},
		},
		{
			name: "an empty guid does not collide with a non-empty guid",
			hits: []Hit{
				dedupeHit("i1", "g1", title, 1000),
				dedupeHit("i1", "", title, 1000),
			},
			groups: [][]int{{0, 1}},
		},
		{
			name: "same guid dropped even when it would have fallen into another cluster",
			hits: []Hit{
				dedupeHit("i1", "g1", title, 1000),
				dedupeHit("i2", "g2", title, 2000),
				dedupeHit("i1", "g1", title, 2000),
			},
			groups: [][]int{{0}, {1}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Dedupe(tt.hits)
			dedupeGroups(t, tt.hits, got, tt.groups)
		})
	}
}

func TestDedupeID(t *testing.T) {
	const title = "The.Expanse.S02E05.1080p-NTb"
	const norm = "the expanse s02e05 1080p ntb"
	idPattern := regexp.MustCompile(`^r-[0-9a-f]{16}$`)

	t.Run("format is r- plus 16 lowercase hex", func(t *testing.T) {
		got := Dedupe([]Hit{dedupeHit("i1", "g1", title, 1000)})
		if len(got) != 1 {
			t.Fatalf("got %d results, want 1", len(got))
		}
		if !idPattern.MatchString(got[0].ID) {
			t.Errorf("ID = %q, want r- and 16 lowercase hex digits", got[0].ID)
		}
	})

	t.Run("is the hash of normalized title, indexer id and guid", func(t *testing.T) {
		got := Dedupe([]Hit{dedupeHit("i1", "g1", title, 1000)})
		if len(got) != 1 {
			t.Fatalf("got %d results, want 1", len(got))
		}
		if want := dedupeWantID(norm, "i1", "g1"); got[0].ID != want {
			t.Errorf("ID = %q, want %q", got[0].ID, want)
		}
	})

	t.Run("hash uses the normalized title, not the raw one", func(t *testing.T) {
		got := Dedupe([]Hit{dedupeHit("i1", "g1", "THE_EXPANSE.S02E05.1080p-NTb[rartv].nzb", 1000)})
		if len(got) != 1 {
			t.Fatalf("got %d results, want 1", len(got))
		}
		if want := dedupeWantID(norm, "i1", "g1"); got[0].ID != want {
			t.Errorf("ID = %q, want %q", got[0].ID, want)
		}
	})

	t.Run("NZB URL takes the place of an empty guid", func(t *testing.T) {
		h := dedupeHit("i1", "", title, 1000)
		h.Item.NZBURL = "https://i1.example/getnzb/abc.nzb"
		got := Dedupe([]Hit{h})
		if len(got) != 1 {
			t.Fatalf("got %d results, want 1", len(got))
		}
		if want := dedupeWantID(norm, "i1", "https://i1.example/getnzb/abc.nzb"); got[0].ID != want {
			t.Errorf("ID = %q, want %q", got[0].ID, want)
		}
	})

	t.Run("NZB URL is ignored when the guid is set", func(t *testing.T) {
		h := dedupeHit("i1", "g1", title, 1000)
		h.Item.NZBURL = "https://i1.example/getnzb/abc.nzb"
		got := Dedupe([]Hit{h})
		if len(got) != 1 {
			t.Fatalf("got %d results, want 1", len(got))
		}
		if want := dedupeWantID(norm, "i1", "g1"); got[0].ID != want {
			t.Errorf("ID = %q, want %q", got[0].ID, want)
		}
	})

	t.Run("empty guid and empty NZB URL hash an empty third part", func(t *testing.T) {
		h := dedupeHit("i1", "", title, 1000)
		h.Item.NZBURL = ""
		got := Dedupe([]Hit{h})
		if len(got) != 1 {
			t.Fatalf("got %d results, want 1", len(got))
		}
		if want := dedupeWantID(norm, "i1", ""); got[0].ID != want {
			t.Errorf("ID = %q, want %q", got[0].ID, want)
		}
	})

	t.Run("comes from the anchor, not from later hits", func(t *testing.T) {
		got := Dedupe([]Hit{
			dedupeHit("i2", "g9", title, 1000),
			dedupeHit("i1", "g1", title, 1000),
		})
		if len(got) != 1 {
			t.Fatalf("got %d results, want 1", len(got))
		}
		if want := dedupeWantID(norm, "i2", "g9"); got[0].ID != want {
			t.Errorf("ID = %q, want %q (anchor i2/g9)", got[0].ID, want)
		}
	})

	t.Run("stays the same when later hits are appended", func(t *testing.T) {
		anchor := dedupeHit("i1", "g1", title, 1000)
		first := Dedupe([]Hit{anchor})
		second := Dedupe([]Hit{anchor, dedupeHit("i2", "g2", title, 1005), dedupeHit("i3", "g3", title, 995)})
		if len(first) != 1 || len(second) != 1 {
			t.Fatalf("got %d and %d results, want 1 and 1", len(first), len(second))
		}
		if first[0].ID != second[0].ID {
			t.Errorf("ID changed from %q to %q after appending hits", first[0].ID, second[0].ID)
		}
	})

	t.Run("stays the same when hits after the anchor are reordered", func(t *testing.T) {
		anchor := dedupeHit("i1", "g1", title, 1000)
		b := dedupeHit("i2", "g2", title, 1005)
		c := dedupeHit("i3", "g3", title, 995)
		one := Dedupe([]Hit{anchor, b, c})
		two := Dedupe([]Hit{anchor, c, b})
		if len(one) != 1 || len(two) != 1 {
			t.Fatalf("got %d and %d results, want 1 and 1", len(one), len(two))
		}
		if one[0].ID != two[0].ID {
			t.Errorf("ID changed from %q to %q after reordering", one[0].ID, two[0].ID)
		}
	})

	t.Run("two distinct results have distinct IDs", func(t *testing.T) {
		got := Dedupe([]Hit{
			dedupeHit("i1", "g1", title, 1000),
			dedupeHit("i1", "g2", title, 5000),
			dedupeHit("i1", "g3", "Other.Show.S01E01", 1000),
		})
		if len(got) != 3 {
			t.Fatalf("got %d results, want 3", len(got))
		}
		seen := map[string]bool{}
		for _, r := range got {
			if seen[r.ID] {
				t.Errorf("duplicate ID %q", r.ID)
			}
			seen[r.ID] = true
		}
	})

	t.Run("same release from another indexer has another ID when it anchors", func(t *testing.T) {
		a := Dedupe([]Hit{dedupeHit("i1", "g1", title, 1000)})
		b := Dedupe([]Hit{dedupeHit("i2", "g1", title, 1000)})
		if len(a) != 1 || len(b) != 1 {
			t.Fatalf("got %d and %d results, want 1 and 1", len(a), len(b))
		}
		if a[0].ID == b[0].ID {
			t.Errorf("anchors of different indexers share ID %q", a[0].ID)
		}
	})
}

func TestDedupeMergedFields(t *testing.T) {
	t.Run("Title and Size come from the anchor", func(t *testing.T) {
		hits := []Hit{
			dedupeHit("i1", "g1", "The.Expanse.S02E05-NTb", 1000),
			dedupeHit("i2", "g2", "the expanse s02e05 ntb.nzb", 1005),
		}
		got := Dedupe(hits)
		if len(got) != 1 {
			t.Fatalf("got %d results, want 1", len(got))
		}
		if got[0].Title != "The.Expanse.S02E05-NTb" {
			t.Errorf("Title = %q, want the anchor's title", got[0].Title)
		}
		if got[0].Size != 1000 {
			t.Errorf("Size = %d, want 1000 (anchor)", got[0].Size)
		}
	})

	t.Run("Sources keep every hit in arrival order", func(t *testing.T) {
		hits := []Hit{
			dedupeHit("i3", "g3", "Show.S01E01", 1000),
			dedupeHit("i1", "g1", "Show.S01E01", 1004),
			dedupeHit("i2", "g2", "Show.S01E01.nzb", 996),
			dedupeHit("i1", "g4", "show-s01e01", 1000),
		}
		got := Dedupe(hits)
		if len(got) != 1 {
			t.Fatalf("got %d results, want 1", len(got))
		}
		if !reflect.DeepEqual(got[0].Sources, hits) {
			t.Errorf("Sources = %+v, want the hits in arrival order %+v", got[0].Sources, hits)
		}
	})

	t.Run("Info, Score, SuggestedCategory and flags are left zero", func(t *testing.T) {
		h := dedupeHit("i1", "g1", "Show.S01E01.1080p-GRP", 1000)
		h.CategoryName = "TV > HD"
		h.Item.Password = true
		got := Dedupe([]Hit{h})
		if len(got) != 1 {
			t.Fatalf("got %d results, want 1", len(got))
		}
		r := got[0]
		if !reflect.DeepEqual(r.Info, ReleaseInfo{}) {
			t.Errorf("Info = %+v, want zero", r.Info)
		}
		if r.Score != 0 || r.SuggestedCategory != "" || r.AlreadyDownloaded || r.InQueue {
			t.Errorf("Score/SuggestedCategory/flags not zero: %+v", r)
		}
	})
}

func TestDedupePublishedAt(t *testing.T) {
	t1 := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 11, 5, 10, 0, 0, 0, time.UTC)
	t3 := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	var zero time.Time
	tests := []struct {
		name  string
		dates []time.Time
		want  time.Time
	}{
		{"single date", []time.Time{t2}, t2},
		{"earliest wins when anchor is not the earliest", []time.Time{t3, t1, t2}, t1},
		{"earliest wins when anchor is the earliest", []time.Time{t1, t3, t2}, t1},
		{"zero dates are ignored", []time.Time{zero, t2, zero, t3}, t2},
		{"zero anchor with a date later", []time.Time{zero, t3}, t3},
		{"all zero gives zero", []time.Time{zero, zero}, zero},
		{"single zero gives zero", []time.Time{zero}, zero},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hits := make([]Hit, len(tt.dates))
			for i, d := range tt.dates {
				hits[i] = dedupeHit("i"+string(rune('1'+i)), "g"+string(rune('1'+i)), "Show.S01E01", 1000)
				hits[i].Item.PostedAt = d
			}
			got := Dedupe(hits)
			if len(got) != 1 {
				t.Fatalf("got %d results, want 1", len(got))
			}
			if !got[0].PublishedAt.Equal(tt.want) {
				t.Errorf("PublishedAt = %v, want %v", got[0].PublishedAt, tt.want)
			}
			if tt.want.IsZero() && !got[0].PublishedAt.IsZero() {
				t.Errorf("PublishedAt = %v, want the zero time", got[0].PublishedAt)
			}
		})
	}
}

func TestDedupeCategories(t *testing.T) {
	tests := []struct {
		name string
		cats [][]int
		want []int
	}{
		{"single source", [][]int{{5040, 5000}}, []int{5000, 5040}},
		{"union is ascending", [][]int{{5040}, {2000}, {5000}}, []int{2000, 5000, 5040}},
		{"duplicates across sources removed", [][]int{{5000, 5040}, {5040, 2000}, {2000}}, []int{2000, 5000, 5040}},
		{"duplicates inside one source removed", [][]int{{5040, 5040, 5000}}, []int{5000, 5040}},
		{"sources without categories are fine", [][]int{nil, {5040}, {}}, []int{5040}},
		{"no categories anywhere", [][]int{nil, {}}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hits := make([]Hit, len(tt.cats))
			for i, c := range tt.cats {
				hits[i] = dedupeHit("i"+string(rune('1'+i)), "g"+string(rune('1'+i)), "Show.S01E01", 1000)
				hits[i].Item.Categories = c
			}
			got := Dedupe(hits)
			if len(got) != 1 {
				t.Fatalf("got %d results, want 1", len(got))
			}
			if len(tt.want) == 0 {
				if len(got[0].Categories) != 0 {
					t.Errorf("Categories = %v, want none", got[0].Categories)
				}
				return
			}
			if !reflect.DeepEqual(got[0].Categories, tt.want) {
				t.Errorf("Categories = %v, want %v", got[0].Categories, tt.want)
			}
		})
	}

	t.Run("each result has its own union", func(t *testing.T) {
		a := dedupeHit("i1", "g1", "A.Show", 1000)
		a.Item.Categories = []int{5040}
		b := dedupeHit("i1", "g2", "B.Show", 1000)
		b.Item.Categories = []int{2040}
		got := Dedupe([]Hit{a, b})
		if len(got) != 2 {
			t.Fatalf("got %d results, want 2", len(got))
		}
		if !reflect.DeepEqual(got[0].Categories, []int{5040}) || !reflect.DeepEqual(got[1].Categories, []int{2040}) {
			t.Errorf("Categories = %v and %v, want [5040] and [2040]", got[0].Categories, got[1].Categories)
		}
	})
}

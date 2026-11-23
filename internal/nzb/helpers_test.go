package nzb_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"

	"downstream/internal/nzb"
)

// parseFixture opens testdata/<name> and parses it, failing the test on error.
func parseFixture(t *testing.T, name string) *nzb.NZB {
	t.Helper()
	n, err := parseFixtureErr(t, name)
	if err != nil {
		t.Fatalf("Parse(%s): %v", name, err)
	}
	if n == nil {
		t.Fatalf("Parse(%s) returned nil NZB and nil error", name)
	}
	return n
}

// parseFixtureErr opens testdata/<name> and returns Parse's result.
func parseFixtureErr(t *testing.T, name string) (*nzb.NZB, error) {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("open fixture: %v", err)
	}
	defer f.Close()
	return nzb.Parse(f)
}

// normalize returns a copy of n whose dates are in UTC so that DeepEqual does
// not depend on the time.Location pointer chosen by the implementation.
func normalize(n *nzb.NZB) *nzb.NZB {
	c := *n
	c.Files = make([]nzb.File, len(n.Files))
	for i, f := range n.Files {
		f.Date = f.Date.UTC()
		c.Files[i] = f
	}
	return &c
}

// hasWarning reports whether any warning contains one of the keywords,
// compared case-insensitively.
func hasWarning(n *nzb.NZB, keywords ...string) bool {
	for _, w := range n.Warnings {
		lw := strings.ToLower(w)
		for _, k := range keywords {
			if strings.Contains(lw, strings.ToLower(k)) {
				return true
			}
		}
	}
	return false
}

// checkSafeName fails the test unless name is usable as a single path element
// inside a job directory (docs/specs/nzb.md "Deriving the file name").
func checkSafeName(t *testing.T, name string) {
	t.Helper()
	if name == "" {
		t.Errorf("name is empty")
		return
	}
	if name == "." || name == ".." {
		t.Errorf("name %q is a dot element", name)
	}
	if strings.HasPrefix(name, ".") {
		t.Errorf("name %q starts with a dot", name)
	}
	if strings.ContainsAny(name, `/\`) {
		t.Errorf("name %q contains a path separator", name)
	}
	if i := strings.IndexFunc(name, unicode.IsControl); i >= 0 {
		t.Errorf("name %q contains a control character at byte %d", name, i)
	}
}

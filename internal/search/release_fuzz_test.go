package search

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// FuzzParseRelease checks properties of ParseRelease that hold for any
// input (docs/search.md, "Release-name parser": it never fails). Under
// plain `go test` it runs the table names as seeds only.
func FuzzParseRelease(f *testing.F) {
	for _, tc := range releaseCases {
		f.Add(tc.in)
	}
	f.Fuzz(func(t *testing.T, in string) {
		got := ParseRelease(in)

		// ReleaseInfo: -1 when not found; rule 4 sets the episode only
		// together with a season.
		if got.Season < -1 {
			t.Errorf("ParseRelease(%q).Season = %d, want >= -1", in, got.Season)
		}
		if got.Episode < -1 {
			t.Errorf("ParseRelease(%q).Episode = %d, want >= -1", in, got.Episode)
		}
		if got.Season == -1 && got.Episode != -1 {
			t.Errorf("ParseRelease(%q).Episode = %d without a season, want -1", in, got.Episode)
		}
		// rule 5: 1900-2099, else 0.
		if got.Year != 0 && (got.Year < 1900 || got.Year > 2099) {
			t.Errorf("ParseRelease(%q).Year = %d, want 0 or 1900..2099", in, got.Year)
		}
		// rule 7: HDR and audio without duplicates, canonical values only.
		releaseCheckSet(t, in, "HDR", got.HDR, releaseHDRs)
		releaseCheckSet(t, in, "Audio", got.Audio, releaseAudios)
		releaseCheckOne(t, in, "Resolution", got.Resolution, releaseResolutions)
		releaseCheckOne(t, in, "Source", got.Source, releaseSources)
		releaseCheckOne(t, in, "Codec", got.Codec, releaseCodecs)
		// rule 2: no dot, no space, 1-30 characters.
		if strings.ContainsAny(got.Group, ". ") {
			t.Errorf("ParseRelease(%q).Group = %q contains a dot or space", in, got.Group)
		}
		if n := utf8.RuneCountInString(got.Group); n > 30 {
			t.Errorf("ParseRelease(%q).Group = %q has %d characters, want <= 30", in, got.Group, n)
		}
	})
}

// releaseCheckSet reports duplicates and non-canonical values in vals.
func releaseCheckSet(t *testing.T, in, field string, vals, canonical []string) {
	t.Helper()
	seen := make(map[string]bool, len(vals))
	for _, v := range vals {
		if seen[v] {
			t.Errorf("ParseRelease(%q).%s = %q has duplicate %q", in, field, vals, v)
		}
		seen[v] = true
		if !slices.Contains(canonical, v) {
			t.Errorf("ParseRelease(%q).%s = %q has non-canonical value %q", in, field, vals, v)
		}
	}
}

// releaseCheckOne reports a value that is neither empty nor canonical.
func releaseCheckOne(t *testing.T, in, field, v string, canonical []string) {
	t.Helper()
	if v != "" && !slices.Contains(canonical, v) {
		t.Errorf("ParseRelease(%q).%s = %q, want empty or one of %q", in, field, v, canonical)
	}
}

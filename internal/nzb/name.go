package nzb

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// trailingCounter matches a segment counter at the end of a subject: an
// optional "yEnc" (any case), "(n/m)", an optional size with an optional
// "bytes", and trailing whitespace.
var trailingCounter = regexp.MustCompile(`(?i)\s*(?:\byenc\s*)?\(\d+/\d+\)(?:\s+\d+(?:\s*bytes)?)?\s*$`)

// NameFromSubject derives a file name from an article subject: the text in
// the first pair of double quotes, or else the whole subject without a
// trailing segment counter such as `yEnc (1/52) 15728640 bytes`. The
// result is passed through SanitizeFileName.
func NameFromSubject(subject string) string {
	if start := strings.IndexByte(subject, '"'); start >= 0 {
		if end := strings.IndexByte(subject[start+1:], '"'); end >= 0 {
			return SanitizeFileName(subject[start+1 : start+1+end])
		}
	}
	// docs/specs/nzb.md "Deriving the file name", step 3: fall back to the
	// subject. Dropping the counter keeps the extension last, so Classify
	// still recognises archive and par2 names.
	return SanitizeFileName(trailingCounter.ReplaceAllString(subject, ""))
}

// SanitizeFileName makes an untrusted name safe to use as a single path
// element inside a job directory. It splits the name on '/' and '\',
// drops empty, "." and ".." elements and joins the rest with '_'. Then it
// strips leading dots from the result, removes control characters,
// replaces the wildcards "*" and "?" with "_" and
// trims whitespace. A result longer than 255 bytes is shortened to 255
// bytes at a UTF-8 boundary, keeping the extension (the part from the
// last '.') when it is at most 32 bytes. It returns "unnamed" when nothing
// is left.
// Example: "../../etc/passwd" becomes "etc_passwd".
func SanitizeFileName(name string) string {
	parts := strings.FieldsFunc(name, func(r rune) bool { return r == '/' || r == '\\' })
	kept := parts[:0]
	for _, p := range parts {
		if p != "." && p != ".." {
			kept = append(kept, p)
		}
	}
	s := strings.Map(func(r rune) rune {
		switch {
		case unicode.IsControl(r):
			return -1
		case r == '*' || r == '?':
			// Wildcards: 7-Zip expands "*" in its -o path, and names
			// become job folders.
			return '_'
		}
		return r
	}, strings.Join(kept, "_"))
	// Whitespace can hide leading dots and the reverse, so trim both together.
	s = strings.TrimLeftFunc(s, func(r rune) bool { return r == '.' || unicode.IsSpace(r) })
	s = strings.TrimSpace(s)
	if s == "" {
		return "unnamed"
	}
	return capNameLength(s)
}

const (
	maxNameBytes = 255
	maxExtBytes  = 32
)

// capNameLength shortens s to maxNameBytes at a UTF-8 boundary, keeping the
// extension (from the last '.', dot included) when it is at most maxExtBytes.
func capNameLength(s string) string {
	if len(s) <= maxNameBytes {
		return s
	}
	ext := ""
	if i := strings.LastIndexByte(s, '.'); i > 0 && len(s)-i <= maxExtBytes {
		ext = s[i:]
		s = s[:i]
	}
	n := maxNameBytes - len(ext)
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + ext
}

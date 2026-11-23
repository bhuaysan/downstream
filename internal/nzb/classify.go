package nzb

import "strings"

// Kind is the role of a file in a post, used for the smart par2 logic and
// the post-processing order.
type Kind int

// File kinds, see docs/specs/nzb.md "Classifying files".
const (
	// KindOther is everything that is not par2 or an archive volume
	// (nfo, sfv, mkv, ...).
	KindOther Kind = iota
	// KindPar2Index is a *.par2 file that is not a recovery volume.
	KindPar2Index
	// KindPar2Volume is a *.volNN+NN.par2 recovery volume.
	KindPar2Volume
	// KindRar is a rar volume: *.rar, *.partNN.rar or *.rNN.
	KindRar
	// KindSevenZip is a 7z volume: *.7z or *.7z.NNN.
	KindSevenZip
)

// String returns a lower-case name for logs and the API, for example
// "par2-volume".
func (k Kind) String() string {
	switch k {
	case KindPar2Index:
		return "par2-index"
	case KindPar2Volume:
		return "par2-volume"
	case KindRar:
		return "rar"
	case KindSevenZip:
		return "7z"
	default:
		return "other"
	}
}

// Classify returns the kind of a file by its name, case-insensitively.
func Classify(name string) Kind {
	n := strings.ToLower(name)
	switch {
	case strings.HasSuffix(n, ".par2"):
		if isPar2Volume(strings.TrimSuffix(n, ".par2")) {
			return KindPar2Volume
		}
		return KindPar2Index
	case strings.HasSuffix(n, ".rar"):
		return KindRar
	case strings.HasSuffix(n, ".7z"):
		return KindSevenZip
	}
	if i := strings.LastIndexByte(n, '.'); i >= 0 {
		ext := n[i+1:]
		if len(ext) > 1 && ext[0] == 'r' && allDigits(ext[1:]) {
			return KindRar
		}
		if allDigits(ext) && strings.HasSuffix(n[:i], ".7z") {
			return KindSevenZip
		}
	}
	return KindOther
}

// isPar2Volume reports whether base (a name without ".par2") ends in
// ".vol<digits>+<digits>".
func isPar2Volume(base string) bool {
	i := strings.LastIndexByte(base, '.')
	if i < 0 || !strings.HasPrefix(base[i+1:], "vol") {
		return false
	}
	first, second, ok := strings.Cut(base[i+4:], "+")
	return ok && allDigits(first) && allDigits(second)
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

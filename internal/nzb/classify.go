package nzb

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
func (k Kind) String() string { return "" }

// Classify returns the kind of a file by its name, case-insensitively.
func Classify(name string) Kind { return KindOther }

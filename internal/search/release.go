package search

// ParseRelease reads a scene-style release name (docs/search.md,
// "Release-name parser"). It never fails; parts it does not recognise
// stay empty (Season, Episode -1; Year 0).
//
// Stub: returns an empty ReleaseInfo until implemented
// (errNotImplemented).
func ParseRelease(title string) ReleaseInfo {
	_ = title
	return ReleaseInfo{Season: -1, Episode: -1}
}

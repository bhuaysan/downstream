package nzb

// NameFromSubject derives a file name from an article subject: the text in
// the first pair of double quotes, or the whole subject when there is none.
// The result is passed through SanitizeFileName.
func NameFromSubject(subject string) string { return "" }

// SanitizeFileName makes an untrusted name safe to use as a single path
// element inside a job directory. It removes path separators, ".." elements,
// control characters and leading dots, and trims whitespace. It returns
// "unnamed" when nothing is left.
func SanitizeFileName(name string) string { return "" }

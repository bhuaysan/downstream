// Package nzb parses NZB documents into files and segments and classifies
// the files for post-processing. See docs/specs/nzb.md.
//
// NZB input is untrusted: Parse caps its size, never resolves the DTD or
// external entities, and every derived file name is sanitized.
package nzb

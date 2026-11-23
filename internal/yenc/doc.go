// Package yenc decodes and encodes yEnc article bodies and checks their
// CRC32 values. See docs/specs/yenc.md.
//
// Decode is on the download hot path: it decodes into a caller-provided
// buffer and does not allocate per line.
package yenc

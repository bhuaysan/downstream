// Package nntp is a read-only NNTP client: connections with implicit TLS
// and AUTHINFO, pipelined BODY commands, and one connection pool per
// server. See docs/specs/nntp.md (RFC 3977, RFC 4643, RFC 8143).
//
// Message-ids are passed without angle brackets, as they appear in NZB
// files; the client adds them.
package nntp

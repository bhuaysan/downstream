// Package nntptest provides an in-process fake NNTP server for tests, with
// configurable articles, authentication, refusals, delays and dropped
// connections, and a helper that turns a file into yEnc articles plus a
// matching NZB.
//
// It does not import package nntp, so nntp's internal tests can use it.
package nntptest

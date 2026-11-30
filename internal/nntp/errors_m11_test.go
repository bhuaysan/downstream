package nntp_test

import (
	"errors"
	"fmt"
	"testing"

	"downstream/internal/nntp"
)

// Some servers answer a BODY by message-id with 411, 423 or 451 instead of
// 430 when they do not have the article. ResponseError.Is must treat them
// like 430, so the engine tries the next server instead of retrying for
// ever. Any other unknown code (503, 205, ...) matches no sentinel: the
// caller decides what to do with it.
func TestResponseErrorIsNoSuchArticleCodes(t *testing.T) {
	sentinels := []struct {
		name string
		err  error
	}{
		{"ErrNoSuchArticle", nntp.ErrNoSuchArticle},
		{"ErrAuthRequired", nntp.ErrAuthRequired},
		{"ErrAuthFailed", nntp.ErrAuthFailed},
		{"ErrTooManyConnections", nntp.ErrTooManyConnections},
		{"ErrServiceUnavailable", nntp.ErrServiceUnavailable},
		{"ErrInsecureAuth", nntp.ErrInsecureAuth},
		{"ErrBodyTooLarge", nntp.ErrBodyTooLarge},
		{"ErrConnectionLost", nntp.ErrConnectionLost},
		{"ErrPoolClosed", nntp.ErrPoolClosed},
	}
	tests := []struct {
		code int
		// want is the one sentinel the code maps to; nil maps to none.
		want error
	}{
		{code: 430, want: nntp.ErrNoSuchArticle},
		{code: 411, want: nntp.ErrNoSuchArticle},
		{code: 423, want: nntp.ErrNoSuchArticle},
		{code: 451, want: nntp.ErrNoSuchArticle},
		// Neighbours of the new codes and the codes the engine retries.
		{code: 412},
		{code: 420},
		{code: 421},
		{code: 422},
		{code: 431},
		{code: 450},
		{code: 452},
		{code: 503},
		{code: 205},
		{code: 0},
		// The existing mappings stay as they are.
		{code: 480, want: nntp.ErrAuthRequired},
		{code: 481, want: nntp.ErrAuthFailed},
		{code: 482, want: nntp.ErrAuthFailed},
		{code: 400, want: nntp.ErrTooManyConnections},
		{code: 502, want: nntp.ErrServiceUnavailable},
	}
	for _, tt := range tests {
		for _, wrapped := range []bool{false, true} {
			t.Run(fmt.Sprintf("code %d wrapped %v", tt.code, wrapped), func(t *testing.T) {
				var err error = &nntp.ResponseError{Code: tt.code, Msg: "text"}
				if wrapped {
					err = fmt.Errorf("fetch article <a@b>: %w", err)
				}
				for _, s := range sentinels {
					got := errors.Is(err, s.err)
					want := tt.want != nil && errors.Is(s.err, tt.want)
					if got != want {
						t.Errorf("errors.Is(%d, %s) = %v, want %v", tt.code, s.name, got, want)
					}
				}
			})
		}
	}
}

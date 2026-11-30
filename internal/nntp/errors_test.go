package nntp_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"downstream/internal/nntp"
)

func TestResponseError_Is(t *testing.T) {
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
		// nntp.md "Error codes that matter" and errors.go ResponseError.Is.
		{code: 430, want: nntp.ErrNoSuchArticle},
		{code: 480, want: nntp.ErrAuthRequired},
		{code: 481, want: nntp.ErrAuthFailed},
		{code: 482, want: nntp.ErrAuthFailed},
		{code: 400, want: nntp.ErrTooManyConnections},
		{code: 502, want: nntp.ErrServiceUnavailable},
		// nntp.md: 500/501 are bugs on our side, not conditions the caller
		// handles. 411, 423 and 451 are per-article "not here" replies
		// some servers send for a BODY by message-id (errors_m11_test.go).
		{code: 411, want: nntp.ErrNoSuchArticle},
		{code: 423, want: nntp.ErrNoSuchArticle},
		{code: 451, want: nntp.ErrNoSuchArticle},
		{code: 500},
		{code: 501},
		{code: 205},
		{code: 0},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("code %d", tt.code), func(t *testing.T) {
			err := &nntp.ResponseError{Code: tt.code, Msg: "text"}
			for _, s := range sentinels {
				got := errors.Is(err, s.err)
				want := errors.Is(s.err, tt.want)
				if got != want {
					t.Errorf("errors.Is(%d, %s) = %v, want %v", tt.code, s.name, got, want)
				}
			}
		})
	}
}

func TestResponseError_IsThroughWrapping(t *testing.T) {
	// Callers get *ResponseError wrapped with context ("fetch article x: %w");
	// errors.Is and errors.As must still work.
	wrapped := fmt.Errorf("fetch article abc@x: %w", &nntp.ResponseError{Code: 430, Msg: "no such article"})
	if !errors.Is(wrapped, nntp.ErrNoSuchArticle) {
		t.Error("errors.Is does not see ErrNoSuchArticle through a wrapped ResponseError")
	}
	var re *nntp.ResponseError
	if !errors.As(wrapped, &re) || re.Code != 430 {
		t.Errorf("errors.As = %v, %+v; want code 430", errors.As(wrapped, &re), re)
	}
}

func TestResponseError_Error(t *testing.T) {
	err := &nntp.ResponseError{Code: 430, Msg: "No such article"}
	got := err.Error()
	for _, want := range []string{"430", "No such article"} {
		if !strings.Contains(got, want) {
			t.Errorf("Error() = %q, want it to contain %q", got, want)
		}
	}
}

func TestSentinels_AreDistinct(t *testing.T) {
	all := []error{
		nntp.ErrNoSuchArticle, nntp.ErrAuthRequired, nntp.ErrAuthFailed,
		nntp.ErrTooManyConnections, nntp.ErrServiceUnavailable, nntp.ErrInsecureAuth,
		nntp.ErrBodyTooLarge, nntp.ErrConnectionLost, nntp.ErrPoolClosed,
	}
	for i, a := range all {
		for j, b := range all {
			if (i == j) != errors.Is(a, b) {
				t.Errorf("errors.Is(%v, %v) = %v", a, b, errors.Is(a, b))
			}
		}
	}
}

package indexer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	// userAgent is sent with every request.
	userAgent = "Downstream"
	// apiBodyCap caps caps and search answers.
	apiBodyCap = 10 << 20
	// sniffBytes is how much of an NZB download is checked for HTML.
	sniffBytes = 512
)

// answer is an HTTP response with its capped body.
type answer struct {
	status int
	header http.Header
	// body is nil when tooLarge is set.
	body     []byte
	tooLarge bool
}

// get sends a GET for target and reads at most limit body bytes. A longer
// body sets tooLarge. A cancelled or expired ctx returns ctx.Err(); other
// failures ErrUnreachable without the URL.
func (c *Client) get(ctx context.Context, target string, limit int64) (answer, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		// The parse error would quote the URL and with it the key.
		return answer{}, fmt.Errorf("%w: the request URL cannot be used", ErrInvalidURL)
	}
	// No X-Api-Key: Downstream's own key must not reach an indexer.
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.hc.Do(req)
	if err != nil {
		return answer{}, c.transportError(ctx, err)
	}
	defer func() { _ = resp.Body.Close() }()

	// One byte over the cap tells "exactly the cap" from "too large".
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return answer{}, c.transportError(ctx, err)
	}
	a := answer{status: resp.StatusCode, header: resp.Header, body: body}
	if int64(len(body)) > limit {
		a.body, a.tooLarge = nil, true
	}
	return a, nil
}

// transportError maps a failed request or body read: the context error
// when ctx ended, else ErrUnreachable with the cause. *url.Error quotes the
// whole URL, so only its cause is kept, and that with the key redacted (a
// bad Location header is quoted in it).
func (c *Client) transportError(ctx context.Context, err error) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return fmt.Errorf("%w: %s", ErrUnreachable, c.clean(err.Error(), maxDescriptionBytes))
}

// answerError returns the error an answer carries before its body is
// looked at: a Newznab <error> root whatever the status, then HTTP
// 401/403/429 as *APIError, then any other non-2xx as ErrUnreachable. It
// returns nil for a 2xx answer without an <error> root. charset reads
// non-UTF-8 documents (apiCharset or anyCharset).
func (c *Client) answerError(a answer, charset charsetFunc) error {
	if !a.tooLarge {
		if ae, ok := c.newznabError(a, charset); ok {
			return ae
		}
	}
	switch a.status {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusTooManyRequests:
		return &APIError{
			HTTPStatus:  a.status,
			Description: http.StatusText(a.status),
			RetryAfter:  retryAfter(a.header),
		}
	}
	if a.status < 200 || a.status > 299 {
		return fmt.Errorf("%w: HTTP %d", ErrUnreachable, a.status)
	}
	return nil
}

// newznabError parses an <error code description/> root. It reports false
// when the body has another root or the code is not an integer.
func (c *Client) newznabError(a answer, charset charsetFunc) (*APIError, bool) {
	start, ok := rootElement(a.body, charset)
	if !ok || start.Name.Local != "error" {
		return nil, false
	}
	var code, desc string
	for _, at := range start.Attr {
		switch at.Name.Local {
		case "code":
			code = at.Value
		case "description":
			desc = at.Value
		}
	}
	n, ok := parseInt(code)
	if !ok {
		return nil, false
	}
	ae := &APIError{
		Code:        n,
		Description: c.clean(desc, maxDescriptionBytes),
		RetryAfter:  retryAfter(a.header),
	}
	// HTTP 429 is a rate limit whatever the body's code says, so the
	// status is kept for Is. 401 and 403 match by their Newznab code.
	if a.status == http.StatusTooManyRequests {
		ae.HTTPStatus = a.status
	}
	return ae, true
}

// maxRetryAfter caps a Retry-After value: an untrusted indexer must not
// park itself for years.
const maxRetryAfter = 24 * time.Hour

// retryAfter reads a Retry-After header: integer seconds ≥ 0 or an HTTP
// date (RFC 9110, 10.2.3). Missing, invalid or past values are 0; values
// above 24 h (including numbers too large for an int) are 24 h.
func retryAfter(h http.Header) time.Duration {
	v := strings.TrimSpace(h.Get("Retry-After"))
	if v == "" {
		return 0
	}
	if secs, err := strconv.Atoi(v); err == nil {
		if secs >= int(maxRetryAfter/time.Second) {
			return maxRetryAfter
		}
		return time.Duration(max(secs, 0)) * time.Second
	}
	if allDigits(v) {
		return maxRetryAfter
	}
	if t, err := http.ParseTime(v); err == nil {
		return min(max(time.Until(t), 0), maxRetryAfter)
	}
	return 0
}

// allDigits reports whether s is a non-empty run of ASCII digits.
func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// isHTML reports whether an NZB download is a web page: Content-Type
// text/html, or an HTML start in the first sniffBytes bytes (like
// internal/api/nzb.go).
func (a answer) isHTML() bool {
	if mt, _, err := mime.ParseMediaType(a.header.Get("Content-Type")); err == nil && mt == "text/html" {
		return true
	}
	head := bytes.ToLower(a.body[:min(len(a.body), sniffBytes)])
	return bytes.Contains(head, []byte("<!doctype html")) || bytes.Contains(head, []byte("<html"))
}

// callAPI requests the API with params and decodes a 2xx answer whose
// root element is root into v.
func (c *Client) callAPI(ctx context.Context, params url.Values, root string, v any) error {
	a, err := c.get(ctx, c.apiURL(params), apiBodyCap)
	if err != nil {
		return err
	}
	if err := c.answerError(a, apiCharset); err != nil {
		return err
	}
	if a.tooLarge {
		return fmt.Errorf("%w: the answer is larger than %d bytes", ErrNotNewznab, apiBodyCap)
	}
	d, start, err := openRoot(a.body, apiCharset)
	if err != nil {
		return c.notNewznab(err)
	}
	if start.Name.Local != root {
		return fmt.Errorf("%w: the root element is not %s", ErrNotNewznab, root)
	}
	if err := d.DecodeElement(v, &start); err != nil {
		return c.notNewznab(err)
	}
	return nil
}

// notNewznab wraps an XML error. Its text can quote the document, so it is
// cleaned like an error description.
func (c *Client) notNewznab(err error) error {
	return fmt.Errorf("%w: %s", ErrNotNewznab, c.clean(err.Error(), maxDescriptionBytes))
}

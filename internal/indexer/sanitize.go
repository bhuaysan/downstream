package indexer

import (
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// maxTitleBytes caps item titles and category names.
	maxTitleBytes = 512
	// maxDescriptionBytes caps APIError.Description and other indexer text
	// in error messages.
	maxDescriptionBytes = 200
	// redacted replaces the API key in indexer text.
	redacted = "[redacted]"
)

// clean makes untrusted indexer text safe to show: invalid UTF-8 becomes
// U+FFFD, control, format and line/paragraph separator characters are
// removed (the rule of internal/api nzbName), the key is replaced by
// "[redacted]", spaces are trimmed and the result is cut to n bytes at a
// UTF-8 boundary. Redaction comes before the cut so that no key prefix
// survives it.
func (c *Client) clean(s string, n int) string {
	s = strings.ToValidUTF8(s, string(utf8.RuneError))
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) {
			return -1
		}
		return r
	}, s)
	if c.key != "" {
		s = strings.ReplaceAll(s, c.key, redacted)
	}
	return cutUTF8(strings.TrimSpace(s), n)
}

// hasKey reports whether s contains the API key.
func (c *Client) hasKey(s string) bool {
	return c.key != "" && strings.Contains(s, c.key)
}

// cutUTF8 returns s shortened to at most n bytes at a UTF-8 boundary.
func cutUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// isWebURL reports whether u is an absolute http or https URL with a host.
func isWebURL(u *url.URL) bool {
	return (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != ""
}

// firstWebURL returns the first of links that is an absolute http(s) URL
// with a host, trimmed; "" when there is none.
func firstWebURL(links ...string) string {
	for _, l := range links {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if u, err := url.Parse(l); err == nil && isWebURL(u) {
			return l
		}
	}
	return ""
}

// parseInt parses s, trimmed, as an integer.
func parseInt(s string) (int, bool) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	return n, err == nil
}

// positiveInt parses s as an integer > 0; anything else is 0.
func positiveInt(s string) int {
	if n, ok := parseInt(s); ok && n > 0 {
		return n
	}
	return 0
}

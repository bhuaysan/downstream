package indexer

import (
	"context"
	"net/http"
	"time"
)

// Config describes one indexer.
type Config struct {
	// URL is the API endpoint without the key, for example
	// https://indexer.example or https://indexer.example/api. "/api" is
	// appended when the path does not already end in it.
	URL string
	// APIKey is sent as apikey=. It is a secret (package doc).
	APIKey string
	// HTTPClient sends the requests; nil uses http.DefaultClient. New
	// uses a copy whose CheckRedirect deletes the Referer header (it would
	// carry the previous URL with the key) and stops after 10 redirects.
	// The caller sets deadlines through the context, not the client.
	HTTPClient *http.Client
}

// Client talks to one indexer. It is safe for concurrent use and holds no
// state besides its configuration.
type Client struct {
	cfg Config
}

// New checks cfg and returns a client. It returns ErrInvalidURL for a URL
// that is not http(s), has no host, or carries an apikey query parameter.
// Trailing slashes are removed from the path, then "/api" is appended
// unless the path ends in it.
func New(cfg Config) (*Client, error) {
	_ = cfg
	return nil, errNotImplemented
}

// Request is one search. Zero values are not sent.
type Request struct {
	Function Function
	// Query is q.
	Query string
	// Categories is cat, sent as a comma list.
	Categories []int
	// Season and Episode are season and ep; 0 is not sent. Season 0
	// (specials) cannot be sent and is searched as text by the caller.
	Season  int
	Episode int
	// IMDbID is imdbid: digits only, without "tt".
	IMDbID string
	// MaxAgeDays is maxage.
	MaxAgeDays int
	// Limit is limit.
	Limit int
}

// Item is one search result.
type Item struct {
	// Title has control characters removed, the API key replaced by
	// "[redacted]", and is cut to 512 bytes.
	Title string
	GUID  string
	// NZBURL is the download link (enclosure url, else link). It may carry
	// the API key: never show or log it. It is left out of JSON.
	NZBURL string `json:"-"`
	// DetailsURL is comments, else the guid when isPermaLink is true; ""
	// unless it is http(s) and does not contain the API key.
	DetailsURL string
	// Size is the size attribute, else the enclosure length; 0 when
	// unknown.
	Size int64
	// PostedAt is usenetdate, else pubDate, in UTC; zero when unknown.
	PostedAt time.Time
	// Categories are the category attributes, without duplicates, in
	// document order.
	Categories []int
	// Grabs is the grabs attribute, -1 when absent.
	Grabs int
	// Password is true when the password attribute is 1 or true. A hint
	// only.
	Password bool
	// IMDbID is the imdb attribute as digits, "" when absent.
	IMDbID string
}

// Caps fetches t=caps.
func (c *Client) Caps(ctx context.Context) (Caps, error) {
	_, _ = ctx, c.cfg
	return Caps{}, errNotImplemented
}

// Search runs req (t=search, tvsearch or movie, with extended=1) and
// returns the items in document order. Items without a title, or without
// both an NZB URL and a guid, are skipped. Search does not check req
// against the caps.
func (c *Client) Search(ctx context.Context, req Request) ([]Item, error) {
	_, _, _ = ctx, req, c.cfg
	return nil, errNotImplemented
}

// FetchNZB downloads the NZB of it: it.NZBURL, else t=get&id=<guid> on
// the API URL. The body is capped at nzb.MaxSize. A Newznab error body is
// an *APIError; HTML or another XML root is ErrNotNZB. The NZB is not
// parsed further.
func (c *Client) FetchNZB(ctx context.Context, it Item) ([]byte, error) {
	_, _, _ = ctx, it, c.cfg
	return nil, errNotImplemented
}

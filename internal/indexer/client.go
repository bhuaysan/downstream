package indexer

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"downstream/internal/nzb"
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
	// api is the normalized API URL; its query holds the extra parameters
	// of Config.URL, never the key.
	api *url.URL
	key string
	hc  *http.Client
}

// New checks cfg and returns a client. It returns ErrInvalidURL for a URL
// that is not http(s), has no host, or carries an apikey query parameter.
// Trailing slashes are removed from the path, then "/api" is appended
// unless the path ends in it.
func New(cfg Config) (*Client, error) {
	api, err := normalizeURL(cfg.URL)
	if err != nil {
		return nil, err
	}
	var hc http.Client
	if cfg.HTTPClient != nil {
		hc = *cfg.HTTPClient
	}
	hc.CheckRedirect = checkRedirect
	return &Client{api: api, key: cfg.APIKey, hc: &hc}, nil
}

// normalizeURL checks raw and returns the API URL (see New). Errors do not
// quote raw.
func normalizeURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || !isWebURL(u) {
		return nil, fmt.Errorf("%w: want an http or https URL with a host", ErrInvalidURL)
	}
	for k := range u.Query() {
		if strings.EqualFold(k, "apikey") {
			return nil, fmt.Errorf("%w: remove the apikey parameter, the key is a separate setting", ErrInvalidURL)
		}
	}
	u.Fragment, u.RawFragment = "", ""
	u.Path = withAPISuffix(u.Path)
	if u.RawPath != "" {
		u.RawPath = withAPISuffix(u.RawPath)
	}
	return u, nil
}

// withAPISuffix removes trailing slashes from p and appends "/api" unless
// p then ends in it.
func withAPISuffix(p string) string {
	p = strings.TrimRight(p, "/")
	if strings.HasSuffix(p, "/api") {
		return p
	}
	return p + "/api"
}

// maxRedirects is the redirect limit of the client (Config.HTTPClient).
const maxRedirects = 10

// checkRedirect drops the Referer header, which would carry the previous
// URL and with it the key, and stops after maxRedirects redirects.
func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= maxRedirects {
		return fmt.Errorf("stopped after %d redirects", maxRedirects)
	}
	req.Header.Del("Referer")
	return nil
}

// apiURL returns the API URL with the extra parameters of Config.URL,
// params and the key.
func (c *Client) apiURL(params url.Values) string {
	q := c.api.Query()
	for k, v := range params {
		q[k] = v
	}
	if c.key != "" {
		q.Set("apikey", c.key)
	}
	u := *c.api
	u.RawQuery = q.Encode()
	return u.String()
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
	var doc capsXML
	if err := c.callAPI(ctx, url.Values{"t": {"caps"}}, "caps", &doc); err != nil {
		return Caps{}, fmt.Errorf("caps: %w", err)
	}
	return c.capsFromXML(doc), nil
}

// maxItems is how many items one Search answer yields at most.
const maxItems = 1000

// Search runs req (t=search, tvsearch or movie, with extended=1) and
// returns the first 1000 items in document order. Items without a title,
// or without both an NZB URL and a guid, are skipped. Search does not
// check req against the caps.
func (c *Client) Search(ctx context.Context, req Request) ([]Item, error) {
	var doc rssXML
	if err := c.callAPI(ctx, searchParams(req), "rss", &doc); err != nil {
		return nil, fmt.Errorf("search: %w", err)
	}
	items := make([]Item, 0, min(len(doc.Items), maxItems))
	for _, x := range doc.Items {
		if len(items) >= maxItems {
			break
		}
		if it, ok := c.itemFromXML(x); ok {
			items = append(items, it)
		}
	}
	return items, nil
}

// searchParams returns the query parameters of req without the key.
func searchParams(req Request) url.Values {
	p := url.Values{"t": {string(req.Function)}, "extended": {"1"}}
	if req.Query != "" {
		p.Set("q", req.Query)
	}
	if len(req.Categories) > 0 {
		ids := make([]string, len(req.Categories))
		for i, id := range req.Categories {
			ids[i] = strconv.Itoa(id)
		}
		p.Set("cat", strings.Join(ids, ","))
	}
	if req.IMDbID != "" {
		p.Set("imdbid", req.IMDbID)
	}
	setNonZero(p, "season", req.Season)
	setNonZero(p, "ep", req.Episode)
	setNonZero(p, "maxage", req.MaxAgeDays)
	setNonZero(p, "limit", req.Limit)
	return p
}

func setNonZero(p url.Values, key string, v int) {
	if v != 0 {
		p.Set(key, strconv.Itoa(v))
	}
}

// FetchNZB downloads the NZB of it: it.NZBURL, else t=get&id=<guid> on
// the API URL. The body is capped at nzb.MaxSize. A Newznab error body is
// an *APIError; HTML or another XML root is ErrNotNZB. The NZB is not
// parsed further.
func (c *Client) FetchNZB(ctx context.Context, it Item) ([]byte, error) {
	target, err := c.nzbURL(it)
	if err != nil {
		return nil, fmt.Errorf("fetch nzb: %w", err)
	}
	body, err := c.fetchNZB(ctx, target)
	if err != nil {
		return nil, fmt.Errorf("fetch nzb: %w", err)
	}
	return body, nil
}

// nzbURL returns the download URL of it.
func (c *Client) nzbURL(it Item) (string, error) {
	switch {
	case it.NZBURL != "":
		u, err := url.Parse(it.NZBURL)
		if err != nil || !isWebURL(u) {
			return "", fmt.Errorf("%w: the NZB link is not an http or https URL", ErrInvalidURL)
		}
		return it.NZBURL, nil
	case it.GUID != "":
		return c.apiURL(url.Values{"t": {"get"}, "id": {it.GUID}}), nil
	}
	return "", errors.New("indexer: the item has neither an NZB link nor a guid")
}

// fetchNZB downloads target and checks that the answer is an NZB.
func (c *Client) fetchNZB(ctx context.Context, target string) ([]byte, error) {
	a, err := c.get(ctx, target, nzb.MaxSize)
	if err != nil {
		return nil, err
	}
	if err := c.answerError(a, anyCharset); err != nil {
		return nil, err
	}
	if a.tooLarge {
		return nil, fmt.Errorf("%w: %w", ErrNotNZB, nzb.ErrTooLarge)
	}
	if a.isHTML() {
		return nil, fmt.Errorf("%w: the indexer answered with a web page", ErrNotNZB)
	}
	if start, ok := rootElement(a.body, anyCharset); !ok || start.Name.Local != "nzb" {
		return nil, fmt.Errorf("%w: the root element is not nzb", ErrNotNZB)
	}
	return a.body, nil
}

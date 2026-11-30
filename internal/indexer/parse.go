package indexer

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// charsetFunc is an xml.Decoder.CharsetReader.
type charsetFunc func(label string, r io.Reader) (io.Reader, error)

// apiCharset accepts ISO-8859-1 (also "latin1") besides UTF-8, which
// encoding/xml reads itself. Any other declared charset is an error.
func apiCharset(label string, r io.Reader) (io.Reader, error) {
	switch strings.ToLower(label) {
	case "iso-8859-1", "latin1":
		return latin1Reader(r)
	}
	return nil, fmt.Errorf("unsupported charset %q", label)
}

// anyCharset passes every charset through unchanged. FetchNZB only checks
// the root element name, which is ASCII in every charset it can meet.
func anyCharset(_ string, r io.Reader) (io.Reader, error) {
	return r, nil
}

// latin1Reader decodes ISO-8859-1 to UTF-8: every byte is the code point
// of the same value. r is an in-memory body, already capped.
func latin1Reader(r io.Reader) (io.Reader, error) {
	b, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("read latin1 body: %w", err)
	}
	out := make([]byte, 0, len(b)+len(b)/2)
	for _, c := range b {
		out = utf8.AppendRune(out, rune(c))
	}
	return bytes.NewReader(out), nil
}

// openRoot returns a decoder positioned after the root start element.
// The decoder is lenient the way a browser is: an HTML entity such as
// &eacute; or &nbsp; is decoded and a bare & is kept as text, since
// indexers print both. Only the NZB itself is parsed strictly (nzb package).
func openRoot(body []byte, charset charsetFunc) (*xml.Decoder, xml.StartElement, error) {
	d := xml.NewDecoder(bytes.NewReader(body))
	d.CharsetReader = charset
	d.Strict = false
	d.Entity = xml.HTMLEntity
	for {
		tok, err := d.Token()
		if err != nil {
			return nil, xml.StartElement{}, fmt.Errorf("find root element: %w", err)
		}
		if start, ok := tok.(xml.StartElement); ok {
			return d, start, nil
		}
	}
}

// rootElement returns the root start element of body; false when the body
// has none or is not well-formed up to it.
func rootElement(body []byte, charset charsetFunc) (xml.StartElement, bool) {
	_, start, err := openRoot(body, charset)
	return start, err == nil
}

// capsXML is a t=caps document (docs/specs/newznab.md "t=caps response").
type capsXML struct {
	Limits struct {
		Max     string `xml:"max,attr"`
		Default string `xml:"default,attr"`
	} `xml:"limits"`
	Searching struct {
		Search   searchXML `xml:"search"`
		TVSearch searchXML `xml:"tv-search"`
		Movie    searchXML `xml:"movie-search"`
	} `xml:"searching"`
	Categories []categoryXML `xml:"categories>category"`
}

type searchXML struct {
	Available string `xml:"available,attr"`
	Params    string `xml:"supportedParams,attr"`
}

type categoryXML struct {
	ID      string        `xml:"id,attr"`
	Name    string        `xml:"name,attr"`
	Subcats []categoryXML `xml:"subcat"`
}

func (c *Client) capsFromXML(doc capsXML) Caps {
	return Caps{
		Limits: Limits{
			Max:     positiveInt(doc.Limits.Max),
			Default: positiveInt(doc.Limits.Default),
		},
		Search:     searchCapsFromXML(doc.Searching.Search),
		TVSearch:   searchCapsFromXML(doc.Searching.TVSearch),
		Movie:      searchCapsFromXML(doc.Searching.Movie),
		Categories: c.categoriesFromXML(doc.Categories),
	}
}

func searchCapsFromXML(s searchXML) SearchCaps {
	var params []string
	for p := range strings.SplitSeq(s.Params, ",") {
		p = strings.ToLower(strings.TrimSpace(p))
		if p != "" && !slices.Contains(params, p) {
			params = append(params, p)
		}
	}
	return SearchCaps{
		Available: strings.EqualFold(strings.TrimSpace(s.Available), "yes"),
		Params:    params,
	}
}

// categoriesFromXML skips categories whose id is not a positive integer.
// Subcategories of subcategories are not read.
func (c *Client) categoriesFromXML(xs []categoryXML) []Category {
	var out []Category
	for _, x := range xs {
		id := positiveInt(x.ID)
		if id == 0 {
			continue
		}
		cat := Category{ID: id, Name: c.clean(x.Name, maxTitleBytes)}
		for _, sub := range x.Subcats {
			if subID := positiveInt(sub.ID); subID != 0 {
				cat.Subcategories = append(cat.Subcategories, Category{ID: subID, Name: c.clean(sub.Name, maxTitleBytes)})
			}
		}
		out = append(out, cat)
	}
	return out
}

// rssXML is a search answer (docs/specs/newznab.md "Search response").
type rssXML struct {
	Items []itemXML `xml:"channel>item"`
}

type itemXML struct {
	Title string `xml:"title"`
	GUID  struct {
		Value       string `xml:",chardata"`
		IsPermaLink string `xml:"isPermaLink,attr"`
	} `xml:"guid"`
	Link      string `xml:"link"`
	Comments  string `xml:"comments"`
	PubDate   string `xml:"pubDate"`
	Enclosure struct {
		URL    string `xml:"url,attr"`
		Length string `xml:"length,attr"`
	} `xml:"enclosure"`
	// Attrs are the newznab:attr elements; a tag without a namespace
	// matches the local name in any namespace.
	Attrs []struct {
		Name  string `xml:"name,attr"`
		Value string `xml:"value,attr"`
	} `xml:"attr"`
}

// itemAttrs are the newznab:attr values of one item: the first value of
// each name, and every category.
type itemAttrs struct {
	first      map[string]string
	categories []string
}

func attrsOf(x itemXML) itemAttrs {
	a := itemAttrs{first: make(map[string]string, len(x.Attrs))}
	for _, at := range x.Attrs {
		name := strings.ToLower(strings.TrimSpace(at.Name))
		if name == "category" {
			a.categories = append(a.categories, at.Value)
			continue
		}
		if _, ok := a.first[name]; !ok {
			a.first[name] = strings.TrimSpace(at.Value)
		}
	}
	return a
}

// itemFromXML converts one item; false when it is skipped (no title, or
// neither an NZB URL nor a guid).
func (c *Client) itemFromXML(x itemXML) (Item, bool) {
	a := attrsOf(x)
	it := Item{
		Title:      c.clean(x.Title, maxTitleBytes),
		GUID:       c.itemGUID(x, a),
		NZBURL:     firstWebURL(x.Enclosure.URL, x.Link),
		DetailsURL: c.detailsURL(x),
		Size:       itemSize(x, a),
		PostedAt:   postedAt(x, a),
		Categories: categoryIDs(a.categories),
		Grabs:      grabs(a.first["grabs"]),
		Password:   isTrue(a.first["password"]),
		IMDbID:     imdbID(a.first["imdb"]),
	}
	if it.Title == "" || (it.NZBURL == "" && it.GUID == "") {
		return Item{}, false
	}
	return it, true
}

// itemGUID is the guid attr, else the <guid> text; "" when it contains the
// key, so the key cannot reach a DTO through it.
func (c *Client) itemGUID(x itemXML, a itemAttrs) string {
	guid := a.first["guid"]
	if guid == "" {
		guid = strings.TrimSpace(x.GUID.Value)
	}
	if c.hasKey(guid) {
		return ""
	}
	return guid
}

// detailsURL is <comments>, else the <guid> when it is a permalink
// (isPermaLink "true" or absent, the RSS 2.0 default); "" unless it is an
// http(s) URL without the key.
func (c *Client) detailsURL(x itemXML) string {
	link := strings.TrimSpace(x.Comments)
	perma := strings.TrimSpace(x.GUID.IsPermaLink)
	if link == "" && (perma == "" || strings.EqualFold(perma, "true")) {
		link = strings.TrimSpace(x.GUID.Value)
	}
	if c.hasKey(link) {
		return ""
	}
	return firstWebURL(link)
}

func itemSize(x itemXML, a itemAttrs) int64 {
	if n, err := strconv.ParseInt(a.first["size"], 10, 64); err == nil && n > 0 {
		return n
	}
	if n, err := strconv.ParseInt(strings.TrimSpace(x.Enclosure.Length), 10, 64); err == nil && n > 0 {
		return n
	}
	return 0
}

func postedAt(x itemXML, a itemAttrs) time.Time {
	if t, ok := parseDate(a.first["usenetdate"]); ok {
		return t
	}
	t, _ := parseDate(x.PubDate)
	return t
}

// parseDate parses an RFC 1123/1123Z/822/822Z/2822 date with a numeric or
// named zone (docs/specs/newznab.md "Search response") and returns it in
// UTC. Layouts use "2" for the day, which also reads "02".
func parseDate(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	layouts := [...]string{
		"Mon, 2 Jan 2006 15:04:05 -0700",
		"Mon, 2 Jan 2006 15:04:05 MST",
		"2 Jan 2006 15:04:05 -0700",
		"2 Jan 2006 15:04:05 MST",
		"Mon, 2 Jan 06 15:04 -0700",
		"Mon, 2 Jan 06 15:04 MST",
		"2 Jan 06 15:04 -0700",
		"2 Jan 06 15:04 MST",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

// categoryIDs keeps the positive integer ids, without duplicates, in
// document order.
func categoryIDs(values []string) []int {
	var ids []int
	for _, v := range values {
		if id := positiveInt(v); id != 0 && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}

// grabs is the grabs attr as an integer ≥ 0, else -1.
func grabs(v string) int {
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return -1
	}
	return n
}

func isTrue(v string) bool {
	return v == "1" || strings.EqualFold(v, "true")
}

// imdbID removes an optional "tt" prefix and keeps only digits.
func imdbID(v string) string {
	v = strings.TrimPrefix(v, "tt")
	if v == "" || strings.ContainsFunc(v, func(r rune) bool { return r < '0' || r > '9' }) {
		return ""
	}
	return v
}

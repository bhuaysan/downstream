package indexer_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"downstream/internal/indexer"
)

// normItem makes empty and nil category slices compare equal.
func normItem(it indexer.Item) indexer.Item {
	if len(it.Categories) == 0 {
		it.Categories = nil
	}
	return it
}

// docs/search.md "Items" and decisions "Items", against testdata/search.xml.
// Items d (empty title) and e (no link, no guid) are skipped.
func TestSearchParsesFixture(t *testing.T) {
	f := newFakeIndexer(t, xmlOK(readFixture(t, "search.xml")))
	items, err := newClient(t, f.URL()).Search(context.Background(),
		indexer.Request{Function: indexer.FuncSearch, Query: "some"})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	want := []indexer.Item{
		{
			Title: "Some.Movie.2024.1080p.WEB-DL.x264-GRP",
			// decisions: GUID from the guid attr, not the <guid> URL.
			GUID: "aaa111",
			// Enclosure url wins over link; &amp; decoded.
			NZBURL: "https://indexer.example/getnzb/aaa111.nzb?i=1&r=" + fakeKey,
			// <comments> wins over the permalink guid.
			DetailsURL: "https://indexer.example/details/aaa111#comments",
			// attr size wins over enclosure length (999); > 32 bit.
			Size: 4294967296,
			// usenetdate wins over pubDate.
			PostedAt: time.Date(2026, 11, 20, 9, 58, 0, 0, time.UTC),
			// 2000 appears twice: deduplicated, document order.
			Categories: []int{2000, 2040},
			Grabs:      152,
			Password:   false, // "0"
			IMDbID:     "1234567",
		},
		{
			Title:  "Some.Show.S02E05.720p.HDTV.x264-TV",
			GUID:   "bbb222",
			NZBURL: "https://indexer.example/getnzb/bbb222.nzb",
			// isPermaLink="false", no comments.
			DetailsURL: "",
			Size:       0,
			// pubDate with a named zone (GMT).
			PostedAt:   time.Date(2026, 11, 21, 8, 30, 0, 0, time.UTC),
			Categories: []int{5040},
			Grabs:      -1, // absent
			Password:   true,
			IMDbID:     "",
		},
		{
			Title:  "Enclosure.Size.Only",
			GUID:   "ccc333",
			NZBURL: "https://indexer.example/getnzb/ccc333.nzb",
			// No size attr: enclosure length.
			Size: 123456,
			// usenetdate "garbage" falls back to pubDate; -0500 → UTC.
			PostedAt: time.Date(2026, 11, 22, 17, 0, 0, 0, time.UTC),
			Grabs:    -1, // "notanumber"
			Password: true,
			IMDbID:   "0765432",
		},
		{
			Title: "Guid.Only.Item",
			GUID:  "eee555",
			// No enclosure, no link: FetchNZB falls back to t=get.
			NZBURL: "",
			// Category "abc" skipped.
			Categories: []int{8000},
			Grabs:      -1,
		},
	}
	if len(items) != len(want) {
		titles := make([]string, len(items))
		for i, it := range items {
			titles[i] = it.Title
		}
		t.Fatalf("Search returned %d items %q, want %d (d and e skipped)", len(items), titles, len(want))
	}
	for i := range want {
		got := normItem(items[i])
		if !got.PostedAt.IsZero() && got.PostedAt.Location() != time.UTC {
			t.Errorf("item %d PostedAt location = %v, want UTC", i, got.PostedAt.Location())
		}
		if !reflect.DeepEqual(got, normItem(want[i])) {
			t.Errorf("item %d =\n%+v\nwant\n%+v", i, got, want[i])
		}
	}
}

// docs/search.md "Items": an empty result is not an error.
func TestSearchEmptyResult(t *testing.T) {
	items, err := searchBody(t, fakeKey, readFixture(t, "search_empty.xml"))
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(items) != 0 {
		t.Errorf("Search returned %d items, want none", len(items))
	}
	// An rss root without a channel is a valid, empty answer as well.
	items, err = searchBody(t, fakeKey, []byte(`<?xml version="1.0"?><rss version="2.0"></rss>`))
	if err != nil {
		t.Fatalf("Search without channel: %v", err)
	}
	if len(items) != 0 {
		t.Errorf("Search without channel returned %d items, want none", len(items))
	}
}

// decisions "Items": GUID, DetailsURL, NZBURL rules on single items.
func TestSearchItemLinks(t *testing.T) {
	const enc = `<enclosure url="https://indexer.example/getnzb/x.nzb" length="10" type="application/x-nzb"/>`
	tests := []struct {
		name           string
		item           string
		wantGUID       string
		wantNZBURL     string
		wantDetailsURL string
	}{
		{
			name:           "guid text trimmed without attr",
			item:           `<title>T</title><guid isPermaLink="false">  xyz  </guid>` + enc,
			wantGUID:       "xyz",
			wantNZBURL:     "https://indexer.example/getnzb/x.nzb",
			wantDetailsURL: "",
		},
		{
			name:           "guid attr wins over guid text",
			item:           `<title>T</title><guid isPermaLink="false">text-guid</guid><newznab:attr name="guid" value="attr-guid"/>` + enc,
			wantGUID:       "attr-guid",
			wantNZBURL:     "https://indexer.example/getnzb/x.nzb",
			wantDetailsURL: "",
		},
		{
			name:           "permalink true used as details",
			item:           `<title>T</title><guid isPermaLink="true">https://indexer.example/details/x</guid>` + enc,
			wantGUID:       "https://indexer.example/details/x",
			wantNZBURL:     "https://indexer.example/getnzb/x.nzb",
			wantDetailsURL: "https://indexer.example/details/x",
		},
		{
			// decisions: "isPermaLink is "true" or absent (RSS 2.0 default true)".
			name:           "permalink absent used as details",
			item:           `<title>T</title><guid>https://indexer.example/details/y</guid>` + enc,
			wantGUID:       "https://indexer.example/details/y",
			wantNZBURL:     "https://indexer.example/getnzb/x.nzb",
			wantDetailsURL: "https://indexer.example/details/y",
		},
		{
			name:           "permalink false not used",
			item:           `<title>T</title><guid isPermaLink="false">https://indexer.example/details/z</guid>` + enc,
			wantGUID:       "https://indexer.example/details/z",
			wantNZBURL:     "https://indexer.example/getnzb/x.nzb",
			wantDetailsURL: "",
		},
		{
			name: "comments win over permalink",
			item: `<title>T</title><guid isPermaLink="true">https://indexer.example/details/g</guid>` +
				`<comments>https://indexer.example/details/g#c</comments>` + enc,
			wantGUID:       "https://indexer.example/details/g",
			wantNZBURL:     "https://indexer.example/getnzb/x.nzb",
			wantDetailsURL: "https://indexer.example/details/g#c",
		},
		{
			// docs/search.md: details "dropped (empty) unless it is http/https
			// and does not contain the API key".
			name:           "details with key dropped",
			item:           `<title>T</title><guid isPermaLink="false">g</guid><comments>https://indexer.example/details/g?apikey=` + fakeKey + `</comments>` + enc,
			wantGUID:       "g",
			wantNZBURL:     "https://indexer.example/getnzb/x.nzb",
			wantDetailsURL: "",
		},
		{
			// decisions: a GUID that contains the key is dropped like a
			// details URL, so the key cannot reach a DTO through Item.GUID.
			name:           "permalink with key dropped",
			item:           `<title>T</title><guid isPermaLink="true">https://indexer.example/details/g?r=` + fakeKey + `</guid>` + enc,
			wantGUID:       "",
			wantNZBURL:     "https://indexer.example/getnzb/x.nzb",
			wantDetailsURL: "",
		},
		{
			name:           "details javascript dropped",
			item:           `<title>T</title><guid isPermaLink="false">g</guid><comments>javascript:alert(1)</comments>` + enc,
			wantGUID:       "g",
			wantNZBURL:     "https://indexer.example/getnzb/x.nzb",
			wantDetailsURL: "",
		},
		{
			name:           "details relative dropped",
			item:           `<title>T</title><guid isPermaLink="false">g</guid><comments>/details/g</comments>` + enc,
			wantGUID:       "g",
			wantNZBURL:     "https://indexer.example/getnzb/x.nzb",
			wantDetailsURL: "",
		},
		{
			name:           "details ftp dropped",
			item:           `<title>T</title><guid isPermaLink="false">g</guid><comments>ftp://indexer.example/g</comments>` + enc,
			wantGUID:       "g",
			wantNZBURL:     "https://indexer.example/getnzb/x.nzb",
			wantDetailsURL: "",
		},
		{
			name:           "details without host dropped",
			item:           `<title>T</title><guid isPermaLink="false">g</guid><comments>https:///details</comments>` + enc,
			wantGUID:       "g",
			wantNZBURL:     "https://indexer.example/getnzb/x.nzb",
			wantDetailsURL: "",
		},
		{
			name:           "permalink not a URL dropped",
			item:           `<title>T</title><guid isPermaLink="true">abc123</guid>` + enc,
			wantGUID:       "abc123",
			wantNZBURL:     "https://indexer.example/getnzb/x.nzb",
			wantDetailsURL: "",
		},
		{
			name:           "link used without enclosure",
			item:           `<title>T</title><guid isPermaLink="false">g</guid><link>http://indexer.example/getnzb/l.nzb</link>`,
			wantGUID:       "g",
			wantNZBURL:     "http://indexer.example/getnzb/l.nzb",
			wantDetailsURL: "",
		},
		{
			// decisions: "NZBURL ... kept only when absolute http/https with a
			// host (otherwise treated as missing)".
			name:           "link ftp treated as missing",
			item:           `<title>T</title><guid isPermaLink="false">g</guid><link>ftp://indexer.example/getnzb/l.nzb</link>`,
			wantGUID:       "g",
			wantNZBURL:     "",
			wantDetailsURL: "",
		},
		{
			name:           "link relative treated as missing",
			item:           `<title>T</title><guid isPermaLink="false">g</guid><link>/getnzb/l.nzb</link>`,
			wantGUID:       "g",
			wantNZBURL:     "",
			wantDetailsURL: "",
		},
		{
			name:           "enclosure javascript treated as missing",
			item:           `<title>T</title><guid isPermaLink="false">g</guid><enclosure url="javascript:alert(1)" length="1"/>`,
			wantGUID:       "g",
			wantNZBURL:     "",
			wantDetailsURL: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			it := searchOne(t, tt.item)
			if it.GUID != tt.wantGUID {
				t.Errorf("GUID = %q, want %q", it.GUID, tt.wantGUID)
			}
			if it.NZBURL != tt.wantNZBURL {
				t.Errorf("NZBURL = %q, want %q", it.NZBURL, tt.wantNZBURL)
			}
			if it.DetailsURL != tt.wantDetailsURL {
				t.Errorf("DetailsURL = %q, want %q", it.DetailsURL, tt.wantDetailsURL)
			}
		})
	}
}

// decisions "Items": "Skipped: sanitized title empty, or no NZBURL and no GUID".
func TestSearchSkipsItems(t *testing.T) {
	body := rssWithItems(
		`<title>Keep.First</title><guid isPermaLink="false">k1</guid>`,
		`<guid isPermaLink="false">no-title</guid><link>https://indexer.example/getnzb/a.nzb</link>`,
		`<title>   </title><guid isPermaLink="false">blank-title</guid>`,
		`<title>&#10;&#9;&#x202E;</title><guid isPermaLink="false">control-only-title</guid>`,
		`<title>No.Links</title>`,
		`<title>Bad.Link.No.Guid</title><link>ftp://indexer.example/getnzb/a.nzb</link>`,
		`<title>Empty.Guid</title><guid isPermaLink="false">   </guid>`,
		`<title>Keep.Link.Only</title><link>https://indexer.example/getnzb/b.nzb</link>`,
	)
	items, err := searchBody(t, fakeKey, body)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	var titles []string
	for _, it := range items {
		titles = append(titles, it.Title)
	}
	want := []string{"Keep.First", "Keep.Link.Only"}
	if !reflect.DeepEqual(titles, want) {
		t.Errorf("titles = %q, want %q", titles, want)
	}
}

// decisions "Items": Size, PostedAt, Categories, Grabs, Password, IMDbID.
func TestSearchItemAttributes(t *testing.T) {
	const head = `<title>T</title><guid isPermaLink="false">g</guid>`
	date := func(y int, mo time.Month, d, h, mi, s int) time.Time {
		return time.Date(y, mo, d, h, mi, s, 0, time.UTC)
	}
	tests := []struct {
		name  string
		item  string
		check func(t *testing.T, it indexer.Item)
	}{
		{
			name: "size attr zero falls back to enclosure",
			item: head + `<enclosure url="https://indexer.example/x.nzb" length="500"/><newznab:attr name="size" value="0"/>`,
			check: func(t *testing.T, it indexer.Item) {
				if it.Size != 500 {
					t.Errorf("Size = %d, want 500", it.Size)
				}
			},
		},
		{
			name: "size attr invalid falls back to enclosure",
			item: head + `<enclosure url="https://indexer.example/x.nzb" length="700"/><newznab:attr name="size" value="big"/>`,
			check: func(t *testing.T, it indexer.Item) {
				if it.Size != 700 {
					t.Errorf("Size = %d, want 700", it.Size)
				}
			},
		},
		{
			name: "size negative everywhere is unknown",
			item: head + `<enclosure url="https://indexer.example/x.nzb" length="-1"/><newznab:attr name="size" value="-5"/>`,
			check: func(t *testing.T, it indexer.Item) {
				if it.Size != 0 {
					t.Errorf("Size = %d, want 0", it.Size)
				}
			},
		},
		{
			name: "no date is zero",
			item: head,
			check: func(t *testing.T, it indexer.Item) {
				if !it.PostedAt.IsZero() {
					t.Errorf("PostedAt = %v, want zero", it.PostedAt)
				}
			},
		},
		{
			name: "both dates unparsable is zero",
			item: head + `<pubDate>yesterday</pubDate><newznab:attr name="usenetdate" value="soon"/>`,
			check: func(t *testing.T, it indexer.Item) {
				if !it.PostedAt.IsZero() {
					t.Errorf("PostedAt = %v, want zero", it.PostedAt)
				}
			},
		},
		{
			// docs/search.md "Items": "RFC 1123/1123Z/822/822Z/2822 layouts".
			name: "usenetdate RFC 1123Z positive offset",
			item: head + `<newznab:attr name="usenetdate" value="Fri, 20 Nov 2026 10:00:00 +0200"/>`,
			check: func(t *testing.T, it indexer.Item) {
				wantDate(t, it, date(2026, 11, 20, 8, 0, 0))
			},
		},
		{
			name: "pubDate RFC 1123 UTC",
			item: head + `<pubDate>Fri, 20 Nov 2026 10:00:00 UTC</pubDate>`,
			check: func(t *testing.T, it indexer.Item) {
				wantDate(t, it, date(2026, 11, 20, 10, 0, 0))
			},
		},
		{
			name: "pubDate RFC 822Z",
			item: head + `<pubDate>20 Nov 26 10:00 -0100</pubDate>`,
			check: func(t *testing.T, it indexer.Item) {
				wantDate(t, it, date(2026, 11, 20, 11, 0, 0))
			},
		},
		{
			name: "pubDate RFC 822 GMT",
			item: head + `<pubDate>20 Nov 26 10:00 GMT</pubDate>`,
			check: func(t *testing.T, it indexer.Item) {
				wantDate(t, it, date(2026, 11, 20, 10, 0, 0))
			},
		},
		{
			name: "pubDate RFC 2822 single digit day",
			item: head + `<pubDate>Fri, 6 Nov 2026 10:00:00 +0100</pubDate>`,
			check: func(t *testing.T, it indexer.Item) {
				wantDate(t, it, date(2026, 11, 6, 9, 0, 0))
			},
		},
		{
			// A named zone other than GMT/UTC must parse; its offset depends
			// on the local zone database, so only "known" is checked.
			name: "pubDate named zone EST accepted",
			item: head + `<pubDate>Fri, 20 Nov 2026 10:00:00 EST</pubDate>`,
			check: func(t *testing.T, it indexer.Item) {
				if it.PostedAt.IsZero() {
					t.Error("PostedAt is zero for a named-zone date")
				}
				if it.PostedAt.Location() != time.UTC {
					t.Errorf("PostedAt location = %v, want UTC", it.PostedAt.Location())
				}
			},
		},
		{
			// decisions: "Categories: every category attr that is a positive
			// integer, deduplicated, document order".
			name: "categories skip zero negative and junk",
			item: head + `<newznab:attr name="category" value="0"/><newznab:attr name="category" value="5040"/>` +
				`<newznab:attr name="category" value="-5000"/><newznab:attr name="category" value=" "/>` +
				`<newznab:attr name="category" value="5000"/><newznab:attr name="category" value="5040"/>`,
			check: func(t *testing.T, it indexer.Item) {
				if !reflect.DeepEqual(it.Categories, []int{5040, 5000}) {
					t.Errorf("Categories = %v, want [5040 5000]", it.Categories)
				}
			},
		},
		{
			name: "grabs zero kept",
			item: head + `<newznab:attr name="grabs" value="0"/>`,
			check: func(t *testing.T, it indexer.Item) {
				if it.Grabs != 0 {
					t.Errorf("Grabs = %d, want 0", it.Grabs)
				}
			},
		},
		{
			// decisions: "Grabs: attr grabs as integer ≥ 0, else -1".
			name: "grabs negative is unknown",
			item: head + `<newznab:attr name="grabs" value="-3"/>`,
			check: func(t *testing.T, it indexer.Item) {
				if it.Grabs != -1 {
					t.Errorf("Grabs = %d, want -1", it.Grabs)
				}
			},
		},
		{
			name: "password TRUE any case",
			item: head + `<newznab:attr name="password" value="TRUE"/>`,
			check: func(t *testing.T, it indexer.Item) {
				if !it.Password {
					t.Error("Password = false for TRUE")
				}
			},
		},
		{
			name: "password yes is not a password",
			item: head + `<newznab:attr name="password" value="yes"/>`,
			check: func(t *testing.T, it indexer.Item) {
				if it.Password {
					t.Error("Password = true for yes")
				}
			},
		},
		{
			name: "password 2 is not a password",
			item: head + `<newznab:attr name="password" value="2"/>`,
			check: func(t *testing.T, it indexer.Item) {
				if it.Password {
					t.Error("Password = true for 2")
				}
			},
		},
		{
			// decisions: "IMDbID: ... kept only when the rest is all digits".
			name: "imdb with letters dropped",
			item: head + `<newznab:attr name="imdb" value="tt12ab"/>`,
			check: func(t *testing.T, it indexer.Item) {
				if it.IMDbID != "" {
					t.Errorf("IMDbID = %q, want empty", it.IMDbID)
				}
			},
		},
		{
			name: "imdb tt only dropped",
			item: head + `<newznab:attr name="imdb" value="tt"/>`,
			check: func(t *testing.T, it indexer.Item) {
				if it.IMDbID != "" {
					t.Errorf("IMDbID = %q, want empty", it.IMDbID)
				}
			},
		},
		{
			name: "imdb digits kept",
			item: head + `<newznab:attr name="imdb" value="0133093"/>`,
			check: func(t *testing.T, it indexer.Item) {
				if it.IMDbID != "0133093" {
					t.Errorf("IMDbID = %q, want 0133093", it.IMDbID)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.check(t, searchOne(t, tt.item))
		})
	}
}

func wantDate(t *testing.T, it indexer.Item, want time.Time) {
	t.Helper()
	if !it.PostedAt.Equal(want) {
		t.Errorf("PostedAt = %v, want %v", it.PostedAt, want)
	}
	if it.PostedAt.Location() != time.UTC {
		t.Errorf("PostedAt location = %v, want UTC", it.PostedAt.Location())
	}
}

// decisions "Items": "attr elements are matched by local name attr in any
// namespace".
func TestSearchAttrAnyNamespace(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{
			name: "other prefix same namespace",
			body: `<?xml version="1.0"?><rss version="2.0" xmlns:nn="http://www.newznab.com/DTD/2010/feeds/attributes/"><channel>` +
				`<item><title>T</title><guid isPermaLink="false">g</guid><nn:attr name="size" value="42"/><nn:attr name="grabs" value="7"/></item>` +
				`</channel></rss>`,
		},
		{
			name: "other namespace",
			body: `<?xml version="1.0"?><rss version="2.0" xmlns:x="urn:example:other"><channel>` +
				`<item><title>T</title><guid isPermaLink="false">g</guid><x:attr name="size" value="42"/><x:attr name="grabs" value="7"/></item>` +
				`</channel></rss>`,
		},
		{
			name: "no namespace",
			body: `<?xml version="1.0"?><rss version="2.0"><channel>` +
				`<item><title>T</title><guid isPermaLink="false">g</guid><attr name="size" value="42"/><attr name="grabs" value="7"/></item>` +
				`</channel></rss>`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			items, err := searchBody(t, fakeKey, []byte(tt.body))
			if err != nil {
				t.Fatalf("Search: %v", err)
			}
			if len(items) != 1 {
				t.Fatalf("Search returned %d items, want 1", len(items))
			}
			if items[0].Size != 42 || items[0].Grabs != 7 {
				t.Errorf("Size, Grabs = %d, %d; want 42, 7", items[0].Size, items[0].Grabs)
			}
		})
	}
}

// docs/search.md "Responses": "UTF-8 and ISO-8859-1/latin1 (decoded by
// hand ...). Any other declared charset is ErrNotNewznab"; decisions:
// "exactly iso-8859-1 or latin1, any case".
func TestSearchCharsets(t *testing.T) {
	doc := func(decl string, title []byte) []byte {
		b := []byte(decl + `<rss version="2.0"><channel><item><title>`)
		b = append(b, title...)
		return append(b, []byte(`</title><guid isPermaLink="false">g</guid></item></channel></rss>`)...)
	}
	latin := []byte("Caf\xe9.Cr\xe8me.2024")
	tests := []struct {
		name    string
		body    []byte
		want    string
		wantErr error
	}{
		{name: "fixture ISO-8859-1", body: nil, want: "Café.Crème.2024"},
		{name: "iso-8859-1 lower case", body: doc(`<?xml version="1.0" encoding="iso-8859-1"?>`, latin), want: "Café.Crème.2024"},
		{name: "latin1", body: doc(`<?xml version="1.0" encoding="latin1"?>`, latin), want: "Café.Crème.2024"},
		{name: "LATIN1 upper case", body: doc(`<?xml version="1.0" encoding="LATIN1"?>`, latin), want: "Café.Crème.2024"},
		{name: "UTF-8 declared", body: doc(`<?xml version="1.0" encoding="UTF-8"?>`, []byte("Café")), want: "Café"},
		{name: "no declaration is UTF-8", body: doc(``, []byte("Café")), want: "Café"},
		{
			// A C1 control from a latin1 byte (0x85) is removed like any other.
			name: "latin1 C1 control removed",
			body: doc(`<?xml version="1.0" encoding="ISO-8859-1"?>`, []byte("A\x85B")),
			want: "AB",
		},
		{name: "windows-1252", body: doc(`<?xml version="1.0" encoding="windows-1252"?>`, latin), wantErr: indexer.ErrNotNewznab},
		{name: "utf-16", body: doc(`<?xml version="1.0" encoding="utf-16"?>`, []byte("Cafe")), wantErr: indexer.ErrNotNewznab},
		{name: "iso-8859-15", body: doc(`<?xml version="1.0" encoding="iso-8859-15"?>`, latin), wantErr: indexer.ErrNotNewznab},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := tt.body
			if body == nil {
				body = readFixture(t, "search_latin1.xml")
			}
			items, err := searchBody(t, fakeKey, body)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("Search error = %v, want %v", err, tt.wantErr)
				}
				assertNoKey(t, err)
				return
			}
			if err != nil {
				t.Fatalf("Search: %v", err)
			}
			if len(items) != 1 || items[0].Title != tt.want {
				t.Fatalf("items = %+v, want one titled %q", items, tt.want)
			}
		})
	}
}

// decisions "Sanitizing": control characters (unicode.IsControl, Cf, Zl,
// Zp) removed, key → "[redacted]", spaces trimmed, cut to 512 bytes at a
// UTF-8 boundary, redaction before the cut.
func TestSearchSanitizesTitle(t *testing.T) {
	a := strings.Repeat("a", 505)
	tests := []struct {
		name  string
		title string // XML text content
		want  string
	}{
		{name: "newline and tab", title: "A\nB\tC&#13;D", want: "ABCD"},
		{name: "bidi override U+202E", title: "Evil&#x202E;gpj.exe", want: "Evilgpj.exe"},
		{name: "C1 controls", title: "C1&#x85;X&#x9F;Y", want: "C1XY"},
		{name: "zero width space Cf", title: "Zero&#x200B;Width", want: "ZeroWidth"},
		{name: "line and paragraph separators", title: "L&#x2028;P&#x2029;S", want: "LPS"},
		{name: "spaces trimmed", title: "   Padded.Title   ", want: "Padded.Title"},
		{name: "spaces trimmed after control removal", title: "&#9; Padded &#10;", want: "Padded"},
		{name: "inner spaces kept", title: "Slow Horses S03E01", want: "Slow Horses S03E01"},
		{name: "key redacted", title: "Release." + fakeKey + ".x", want: "Release.[redacted].x"},
		{name: "key redacted twice", title: fakeKey + "-" + fakeKey, want: "[redacted]-[redacted]"},
		{name: "exactly 512 bytes kept", title: strings.Repeat("b", 512), want: strings.Repeat("b", 512)},
		{name: "cut to 512 bytes", title: strings.Repeat("a", 600), want: strings.Repeat("a", 512)},
		{
			// "é" is 2 bytes at offsets 511-512: cut before it.
			name:  "cut on UTF-8 boundary",
			title: strings.Repeat("a", 511) + "é" + "zzz",
			want:  strings.Repeat("a", 511),
		},
		{
			// The key straddles byte 512: redaction first, then the cut, so no
			// key prefix survives.
			name:  "key straddling the cut",
			title: a + fakeKey + "tail",
			want:  a + "[redact",
		},
		{
			// A key split by a control character is not the key; after control
			// removal it is, and it must be redacted (removal comes first).
			name:  "key joined by control removal",
			title: fakeKey[:10] + "&#x200B;" + fakeKey[10:],
			want:  "[redacted]",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			it := searchOne(t, "<title>"+tt.title+`</title><guid isPermaLink="false">g</guid>`)
			if it.Title != tt.want {
				t.Errorf("Title = %q, want %q", it.Title, tt.want)
			}
			if !utf8.ValidString(it.Title) {
				t.Errorf("Title is not valid UTF-8: %q", it.Title)
			}
			if strings.Contains(it.Title, fakeKey[:8]) {
				t.Errorf("Title %q contains a key prefix", it.Title)
			}
		})
	}
}

// decisions "Sanitizing": NUL is a control character and output must be
// valid UTF-8. encoding/xml itself rejects NUL and invalid UTF-8 in a
// UTF-8 document, so either outcome is acceptable: ErrNotNewznab for the
// whole answer, or a title without NUL that is valid UTF-8.
func TestSearchRejectsOrCleansRawBytes(t *testing.T) {
	tests := []struct {
		name  string
		title string
	}{
		{name: "raw NUL", title: "A\x00B"},
		{name: "invalid UTF-8", title: "Bad\xff\xfeName"},
		{name: "raw C0 control", title: "A\x01B"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			items, err := searchBody(t, fakeKey, rssWithItems("<title>"+tt.title+`</title><guid isPermaLink="false">g</guid>`))
			if err != nil {
				if !errors.Is(err, indexer.ErrNotNewznab) {
					t.Fatalf("Search error = %v, want nil or ErrNotNewznab", err)
				}
				return
			}
			for _, it := range items {
				if !utf8.ValidString(it.Title) || strings.ContainsAny(it.Title, "\x00\x01") {
					t.Errorf("Title = %q, want valid UTF-8 without control characters", it.Title)
				}
			}
		})
	}
}

// decisions "Sanitizing": "Empty APIKey: no redaction (never ReplaceAll
// with "")".
func TestSearchEmptyKeyDoesNotAlterTitles(t *testing.T) {
	items, err := searchBody(t, "", rssWithItems(`<title>Some.Title.2024</title><guid isPermaLink="false">g</guid>`))
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(items) != 1 || items[0].Title != "Some.Title.2024" {
		t.Errorf("items = %+v, want one titled Some.Title.2024", items)
	}
}

// client.go Item.NZBURL: "It is left out of JSON".
func TestItemJSONOmitsNZBURL(t *testing.T) {
	it := indexer.Item{Title: "T", GUID: "g", NZBURL: "https://indexer.example/getnzb/g.nzb?r=" + fakeKey}
	b, err := json.Marshal(it)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if strings.Contains(string(b), fakeKey) || strings.Contains(string(b), "getnzb") || strings.Contains(string(b), "NZBURL") {
		t.Errorf("JSON carries the NZB URL: %s", b)
	}

	// Items from a real answer marshal without the key as well.
	f := newFakeIndexer(t, xmlOK(readFixture(t, "search.xml")))
	items, err := newClient(t, f.URL()).Search(context.Background(), indexer.Request{Function: indexer.FuncSearch, Query: "x"})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(items) == 0 {
		t.Fatal("Search returned no items")
	}
	b, err = json.Marshal(items)
	if err != nil {
		t.Fatalf("Marshal items: %v", err)
	}
	if strings.Contains(string(b), fakeKey) {
		t.Errorf("items JSON contains the API key: %s", b)
	}
}

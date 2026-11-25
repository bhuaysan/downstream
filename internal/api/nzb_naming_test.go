package api

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// docs/api.md "Queue": "A job added by URL is named from the NZB's <meta
// type="name">, else the Content-Disposition file name, else the last path
// segment without the query string." engine.AddRequest: the name is, in this
// order, <meta type="name">, the file name the caller knows, <meta
// type="title">, the first file name. Indexer links carry apikey= in the query,
// so "the query never ends up in a job name, an error item or a log line".

const leakyQuery = "?t=get&id=7&apikey=" + secretQuery

func TestURLJobNaming(t *testing.T) {
	tests := []struct {
		name string
		// meta are the <meta> values of the NZB.
		meta [][2]string
		// disposition is the Content-Disposition header ("" for none).
		disposition string
		path        string
		wantName    string
	}{
		{
			name: "meta name beats the content disposition file name",
			meta: [][2]string{{"name", "Meta.Name"}}, disposition: `attachment; filename="Header.Name.nzb"`,
			path: "/api", wantName: "Meta.Name",
		},
		{
			name: "meta name beats the path segment",
			meta: [][2]string{{"name", "Meta.Name"}},
			path: "/getnzb/abc123", wantName: "Meta.Name",
		},
		{
			name: "meta name beats title and file name",
			meta: [][2]string{{"title", "Some Title"}, {"name", "Meta.Name"}}, disposition: `attachment; filename="Header.Name.nzb"`,
			path: "/api", wantName: "Meta.Name",
		},
		{
			name:        "content disposition without a meta name",
			disposition: `attachment; filename="Header.Name.nzb"`,
			path:        "/api", wantName: "Header.Name",
		},
		{
			name: "content disposition beats the title",
			meta: [][2]string{{"title", "Some Title"}}, disposition: `attachment; filename="Header.Name.nzb"`,
			path: "/api", wantName: "Header.Name",
		},
		{
			name: "content disposition nzb.gz",
			meta: nil, disposition: `attachment; filename="Header.Name.nzb.gz"`,
			path: "/api", wantName: "Header.Name",
		},
		{
			name: "path segment without query and extension",
			path: "/dl/Last.Segment.nzb" + leakyQuery, wantName: "Last.Segment",
		},
		{
			name: "path segment without extension",
			path: "/getnzb/abc123" + leakyQuery, wantName: "abc123",
		},
		{
			// The file name the caller knows beats the NZB's title.
			name: "path segment beats the title",
			meta: [][2]string{{"title", "Some Title"}},
			path: "/getnzb/abc123" + leakyQuery, wantName: "abc123",
		},
		{
			name:        "content disposition with a leaky query on the link",
			disposition: `attachment; filename="Header.Name.nzb"`,
			path:        "/api" + leakyQuery, wantName: "Header.Name",
		},
		{
			name: "newznab link: the last segment is api",
			path: "/api" + leakyQuery, wantName: "api",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{})
			f := newTestFile("payload.bin", 4096, 2048, 71)
			data := buildNZBMeta(t, tt.meta, f)
			header := http.Header{}
			if tt.disposition != "" {
				header.Set("Content-Disposition", tt.disposition)
			}
			up := newUpstream(t, serveNZB(data, header))

			res := env.postURL(t, map[string]any{"url": up.srv.URL + tt.path})
			items := addItems(t, res)
			if len(items) != 1 {
				t.Fatalf("got %d items, want 1", len(items))
			}
			id := wantAdded(t, "items[0]", items[0])
			job := env.queueJob(t, id)
			if got := str(t, "job", job, "name"); got != tt.wantName {
				t.Errorf("job name = %q, want %q", got, tt.wantName)
			}
			if got := items[0]["name"]; got != tt.wantName {
				t.Errorf("item name = %v, want %q", got, tt.wantName)
			}
			for _, leak := range []string{secretQuery, "apikey", "?"} {
				if strings.Contains(string(res.Body), leak) {
					t.Errorf("response contains %q: %s", leak, res.Body)
				}
			}
			if got := env.storedJob(t, id).Dir; strings.Contains(got, secretQuery) {
				t.Errorf("job directory %q contains the query", got)
			}
		})
	}
}

// docs/api.md "Queue": the query never ends up in an error item.
func TestURLErrorItemsNeverCarryTheQuery(t *testing.T) {
	tests := []struct {
		name    string
		handler http.HandlerFunc
	}{
		{name: "http 404", handler: func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "gone", http.StatusNotFound) }},
		{name: "http 500", handler: func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "boom", http.StatusInternalServerError) }},
		{name: "web page", handler: func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html><body>log in</body></html>"))
		}},
		{name: "not an nzb", handler: func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("garbage")) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{})
			up := newUpstream(t, tt.handler)
			res := env.postURL(t, map[string]any{"url": up.srv.URL + "/getnzb/abc123" + leakyQuery})
			items := addItems(t, res)
			wantItemError(t, "items[0]", items[0])
			for _, leak := range []string{secretQuery, "apikey"} {
				if strings.Contains(string(res.Body), leak) {
					t.Errorf("response contains %q: %s", leak, res.Body)
				}
			}
			env.wantQueueEmpty(t)
		})
	}

	t.Run("unreachable host", func(t *testing.T) {
		env := newEnv(t, envOpts{})
		url := "http://127.0.0.1:" + strconv.Itoa(closedPort(t)) + "/getnzb/abc123" + leakyQuery
		res := env.postURL(t, map[string]any{"url": url})
		items := addItems(t, res)
		wantItemError(t, "items[0]", items[0])
		for _, leak := range []string{secretQuery, "apikey"} {
			if strings.Contains(string(res.Body), leak) {
				t.Errorf("response contains %q: %s", leak, res.Body)
			}
		}
	})
}

// docs/api.md "Queue" and engine.AddRequest: an upload's file name is the
// name the caller knows. <meta type="name"> beats it, and it beats <meta
// type="title">.
func TestUploadJobNameSources(t *testing.T) {
	tests := []struct {
		name     string
		meta     [][2]string
		fileName string
		gzip     bool
		wantName string
	}{
		{name: "meta name beats the file name", meta: [][2]string{{"name", "Meta.Name"}}, fileName: "Upload.File.nzb", wantName: "Meta.Name"},
		{name: "meta name beats file name and title", meta: [][2]string{{"title", "Some Title"}, {"name", "Meta.Name"}}, fileName: "Upload.File.nzb", wantName: "Meta.Name"},
		{name: "meta name in a gzip upload", meta: [][2]string{{"name", "Meta.Name"}}, fileName: "Upload.File.nzb.gz", gzip: true, wantName: "Meta.Name"},
		{name: "file name without meta name", fileName: "Upload.File.nzb", wantName: "Upload.File"},
		{name: "file name beats the title", meta: [][2]string{{"title", "Some Title"}}, fileName: "Upload.File.nzb", wantName: "Upload.File"},
		{name: "gzip file name beats the title", meta: [][2]string{{"title", "Some Title"}}, fileName: "Upload.File.nzb.gz", gzip: true, wantName: "Upload.File"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{})
			data := buildNZBMeta(t, tt.meta, newTestFile("payload.bin", 4096, 2048, 72))
			if tt.gzip {
				data = gzipped(t, data)
			}
			items := addItems(t, env.postUpload(t, nil, []upload{{Name: tt.fileName, Data: data}}))
			if len(items) != 1 {
				t.Fatalf("got %d items, want 1", len(items))
			}
			id := wantAdded(t, "items[0]", items[0])
			if got := str(t, "job", env.queueJob(t, id), "name"); got != tt.wantName {
				t.Errorf("job name = %q, want %q", got, tt.wantName)
			}
			if got := items[0]["name"]; got != tt.wantName {
				t.Errorf("item name = %v, want %q", got, tt.wantName)
			}
		})
	}
}

// docs/api.md "Queue": the display name of an upload is the original file
// name. Only the path elements and the .nzb / .nzb.gz extension are removed,
// whitespace is trimmed and control characters are dropped. Characters that
// are unusual in a file name (? : * " < > |) stay, because the folder name is
// sanitized later (engine jobDirName, postproc), not the display name.
func TestUploadJobNameKeepsOriginalCharacters(t *testing.T) {
	tests := []struct {
		name     string
		fileName string
		gzip     bool
		want     string
	}{
		{name: "question mark", fileName: "What If?.nzb", want: "What If?"},
		{name: "question mark in a gzip upload", fileName: "What If?.nzb.gz", gzip: true, want: "What If?"},
		{name: "colon", fileName: "Series: The Movie.nzb", want: "Series: The Movie"},
		{name: "asterisk", fileName: "Star*Gate.nzb", want: "Star*Gate"},
		{name: "angle brackets", fileName: "Release <2024>.nzb", want: "Release <2024>"},
		{name: "pipe", fileName: "A|B.nzb", want: "A|B"},
		{name: "double quotes", fileName: `Say "Hello".nzb`, want: `Say "Hello"`},
		{name: "all of them", fileName: `Q? A: B* "C" <D> E|F.nzb`, want: `Q? A: B* "C" <D> E|F`},
		{name: "surrounding whitespace is trimmed", fileName: "  Padded Name  .nzb", want: "Padded Name"},
		{name: "path elements are removed", fileName: "some/dir/What If?.nzb", want: "What If?"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{})
			data, _ := smallNZB(t, "x", 9)
			if tt.gzip {
				data = gzipped(t, data)
			}
			items := addItems(t, env.postUpload(t, nil, []upload{{Name: tt.fileName, Data: data}}))
			if len(items) != 1 {
				t.Fatalf("got %d items, want 1", len(items))
			}
			id := wantAdded(t, "items[0]", items[0])
			if got := items[0]["name"]; got != tt.want {
				t.Errorf("item name = %v, want %q", got, tt.want)
			}
			if got := str(t, "job", env.queueJob(t, id), "name"); got != tt.want {
				t.Errorf("job name = %q, want %q", got, tt.want)
			}
		})
	}
}

// nzbName reduces an untrusted name (upload file name, Content-Disposition
// file name, URL path element) to a display name. It keeps the original
// characters; path traversal is handled by dropping every path element but
// the last, so none of the cases below may keep a separator or "..".
func TestNZBName(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		// Kept characters.
		{name: "question mark", in: "What If?.nzb", want: "What If?"},
		{name: "wildcards and punctuation", in: `a?b*c:d"e<f>g|h.nzb`, want: `a?b*c:d"e<f>g|h`},
		{name: "gzip extension", in: "What If?.nzb.gz", want: "What If?"},
		{name: "upper case extension", in: "Release.NZB", want: "Release"},
		{name: "no extension", in: "plain", want: "plain"},
		{name: "only the last extension", in: "archive.part1.nzb", want: "archive.part1"},
		{name: "unicode", in: "Über Größe 日本.nzb", want: "Über Größe 日本"},
		{name: "whitespace is trimmed", in: " \t Name \t .nzb", want: "Name"},

		// Control characters are dropped, not replaced.
		{name: "NUL", in: "Foo\x00Bar.nzb", want: "FooBar"},
		{name: "newline", in: "Foo\nBar.nzb", want: "FooBar"},
		{name: "carriage return and tab inside", in: "Foo\r\tBar.nzb", want: "FooBar"},
		{name: "DEL and escape", in: "Foo\x7fBar\x1b.nzb", want: "FooBar"},

		// Path elements are removed (kept from the earlier tests).
		{name: "relative traversal", in: "../../etc/evil.nzb", want: "evil"},
		{name: "single parent", in: "../evil.nzb", want: "evil"},
		{name: "absolute path", in: "/etc/passwd.nzb", want: "passwd"},
		{name: "nested directories", in: "a/b/c/Name.nzb", want: "Name"},
		{name: "backslash separators", in: `dir\sub\Name.nzb`, want: "Name"},
		{name: "backslash traversal", in: `..\..\evil.nzb`, want: "evil"},
		{name: "windows absolute path", in: `C:\Users\me\Name.nzb`, want: "Name"},
		{name: "mixed separators", in: `a/b\..\c/Name.nzb`, want: "Name"},
		{name: "question mark behind a path", in: "../dir/What If?.nzb", want: "What If?"},

		// Unicode format and line-separator characters are dropped, not
		// replaced (bidi overrides and isolates, zero-width, U+2028/U+2029).
		{name: "right-to-left override", in: "Movie\u202eevil.nzb", want: "Movieevil"},
		{name: "left-to-right isolate", in: "Movie\u2066evil.nzb", want: "Movieevil"},
		{name: "zero width space", in: "Movie\u200bevil.nzb", want: "Movieevil"},
		{name: "line separator", in: "Movie\u2028evil.nzb", want: "Movieevil"},
		{name: "paragraph separator", in: "Movie\u2029evil.nzb", want: "Movieevil"},
		{name: "format characters next to kept unicode", in: "\u202e日本\u200b語\u2066.nzb", want: "日本語"},

		// Names are cut to at most 255 bytes at a UTF-8 boundary.
		{name: "255 bytes are kept", in: strings.Repeat("a", 255) + ".nzb", want: strings.Repeat("a", 255)},
		{name: "256 ASCII bytes are cut", in: strings.Repeat("a", 256) + ".nzb", want: strings.Repeat("a", 255)},
		{name: "long ASCII name is cut", in: strings.Repeat("a", 300) + ".nzb", want: strings.Repeat("a", 255)},
		{name: "two byte runes are cut at a boundary", in: strings.Repeat("\u00e9", 200) + ".nzb", want: strings.Repeat("\u00e9", 127)},
		{name: "three byte runes fit exactly", in: strings.Repeat("日", 100) + ".nzb", want: strings.Repeat("日", 85)},
		{name: "four byte runes are cut at a boundary", in: strings.Repeat("\U0001F600", 70) + ".nzb", want: strings.Repeat("\U0001F600", 63)},

		// Names with no usable last element.
		{name: "empty", in: "", want: ""},
		{name: "dot", in: ".", want: ""},
		{name: "dot dot", in: "..", want: ""},
		{name: "slash", in: "/", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := nzbName(tt.in)
			if got != tt.want {
				t.Errorf("nzbName(%q) = %q, want %q", tt.in, got, tt.want)
			}
			if strings.ContainsAny(got, `/\`) || strings.Contains(got, "..") {
				t.Errorf("nzbName(%q) = %q, want no path parts", tt.in, got)
			}
		})
	}
	// Whatever the input, the result is valid UTF-8, at most 255 bytes, and
	// for names without path parts a prefix of the input.
	for _, in := range []string{
		strings.Repeat("a", 1000) + ".nzb",
		strings.Repeat("\u00e9", 500) + ".nzb.gz",
		strings.Repeat("日本", 300) + ".nzb",
		"x" + strings.Repeat("\U0001F600", 100) + ".nzb",
		"xy" + strings.Repeat("\u00e9", 300),
	} {
		got := nzbName(in)
		if len(got) > 255 {
			t.Errorf("nzbName(%d byte input) has %d bytes, want at most 255", len(in), len(got))
		}
		if !utf8.ValidString(got) {
			t.Errorf("nzbName(%d byte input) = %q, want valid UTF-8", len(in), got)
		}
		if got == "" || !strings.HasPrefix(in, got) {
			t.Errorf("nzbName(%d byte input) = %q, want a non-empty prefix of the input", len(in), got)
		}
	}
}

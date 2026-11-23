package nntptest_test

import (
	"bytes"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"downstream/internal/nntp/nntptest"
	"downstream/internal/nzb"
	"downstream/internal/yenc"
)

// randomData returns n deterministic pseudo-random bytes. Random data hits
// every escape case of yEnc.
func randomData(seed uint64, n int) []byte {
	r := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(r.UintN(256))
	}
	return b
}

func ceilDiv(a, b int) int { return (a + b - 1) / b }

func TestBuildPost(t *testing.T) {
	tests := []struct {
		name     string
		dataLen  int
		partSize int
	}{
		{name: "several parts with a short last part", dataLen: 10000, partSize: 3000},
		{name: "length is an exact multiple of the part size", dataLen: 9000, partSize: 3000},
		{name: "single part smaller than the part size", dataLen: 100, partSize: 3000},
		{name: "data length equals part size", dataLen: 3000, partSize: 3000},
		{name: "one byte over a part boundary", dataLen: 3001, partSize: 3000},
		{name: "one byte of data", dataLen: 1, partSize: 1024},
		{name: "many tiny parts", dataLen: 2500, partSize: 100},
		{name: "typical article size", dataLen: 2_000_000, partSize: 768_000},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			const name = "movie.part01.rar"
			data := randomData(uint64(tt.dataLen), tt.dataLen)
			post := nntptest.BuildPost(name, data, tt.partSize)

			wantParts := ceilDiv(tt.dataLen, tt.partSize)
			if len(post.Articles) != wantParts {
				t.Fatalf("got %d articles, want ceil(%d/%d) = %d", len(post.Articles), tt.dataLen, tt.partSize, wantParts)
			}

			// Every article is a multi-part yEnc body; reassembling the parts
			// at Part.Begin yields the input (yenc.md "=ypart begin").
			out := make([]byte, tt.dataLen)
			covered := 0
			for i, a := range post.Articles {
				if a.MessageID == "" || strings.ContainsAny(a.MessageID, "<> \t\r\n") {
					t.Fatalf("article %d message-id %q must be non-empty without brackets or whitespace", i, a.MessageID)
				}
				if !bytes.HasSuffix(a.Body, []byte("\r\n")) {
					t.Errorf("article %d body does not end with CRLF", i)
				}
				part, err := yenc.Decode(make([]byte, tt.partSize), a.Body)
				if err != nil {
					t.Fatalf("decode article %d: %v", i, err)
				}
				wantBegin := int64(i * tt.partSize)
				wantEnd := min(int64((i+1)*tt.partSize), int64(tt.dataLen))
				if part.Name != name {
					t.Errorf("article %d name = %q, want %q", i, part.Name, name)
				}
				if part.FileSize != int64(tt.dataLen) {
					t.Errorf("article %d FileSize = %d, want %d", i, part.FileSize, tt.dataLen)
				}
				if part.Number != i+1 || part.Total != wantParts {
					t.Errorf("article %d part %d/%d, want %d/%d", i, part.Number, part.Total, i+1, wantParts)
				}
				if part.Begin != wantBegin || part.End != wantEnd {
					t.Errorf("article %d range [%d,%d), want [%d,%d)", i, part.Begin, part.End, wantBegin, wantEnd)
				}
				if !part.HasPartCRC {
					t.Errorf("article %d has no pcrc32", i)
				}
				copy(out[part.Begin:], part.Data)
				covered += len(part.Data)
			}
			if covered != tt.dataLen {
				t.Errorf("parts cover %d bytes, want %d", covered, tt.dataLen)
			}
			if !bytes.Equal(out, data) {
				t.Error("reassembled data differs from the input")
			}
		})
	}
}

func TestBuildPost_NZB(t *testing.T) {
	const name = "archive.7z.001"
	data := randomData(7, 10000)
	post := nntptest.BuildPost(name, data, 3000)

	if !bytes.Contains(post.NZB, []byte("http://www.newzbin.com/DTD/2003/nzb")) {
		t.Error("NZB lacks the newzbin namespace (nntptest.Post: \"with the namespace\")")
	}
	parsed, err := nzb.Parse(bytes.NewReader(post.NZB))
	if err != nil {
		t.Fatalf("nzb.Parse(post.NZB): %v", err)
	}
	if len(parsed.Files) != 1 {
		t.Fatalf("NZB lists %d files, want 1", len(parsed.Files))
	}
	f := parsed.Files[0]
	if f.Name != name {
		t.Errorf("NZB file name = %q, want %q", f.Name, name)
	}
	if len(f.Segments) != len(post.Articles) || len(f.Segments) != 4 {
		t.Fatalf("NZB has %d segments, post has %d articles, want 4", len(f.Segments), len(post.Articles))
	}
	for i, s := range f.Segments {
		if s.Number != i+1 {
			t.Errorf("segment %d number = %d, want %d", i, s.Number, i+1)
		}
		if s.MessageID != post.Articles[i].MessageID {
			t.Errorf("segment %d message-id = %q, want %q", i, s.MessageID, post.Articles[i].MessageID)
		}
		if s.Bytes <= 0 {
			t.Errorf("segment %d bytes = %d, want > 0", i, s.Bytes)
		}
	}
	if len(f.Groups) == 0 {
		t.Error("NZB file has no group")
	}
}

func TestBuildPost_UniqueIDsAcrossCalls(t *testing.T) {
	data := randomData(3, 5000)
	seen := map[string]bool{}
	// Same inputs, several calls: ids must still differ so two servers or
	// two jobs never collide.
	for call := range 3 {
		post := nntptest.BuildPost("same.bin", data, 1000)
		for _, a := range post.Articles {
			if seen[a.MessageID] {
				t.Fatalf("call %d reused message-id %q", call, a.MessageID)
			}
			seen[a.MessageID] = true
		}
	}
	if len(seen) != 15 {
		t.Errorf("got %d distinct ids, want 15", len(seen))
	}
}

func TestBuildPost_DoesNotRetainInput(t *testing.T) {
	data := randomData(11, 4000)
	orig := slices.Clone(data)
	post := nntptest.BuildPost("f.bin", data, 1500)
	if !bytes.Equal(data, orig) {
		t.Fatal("BuildPost modified its input")
	}
	// Mutating the input afterwards must not change the encoded articles.
	for i := range data {
		data[i] ^= 0xff
	}
	out := make([]byte, len(orig))
	for i, a := range post.Articles {
		part, err := yenc.Decode(make([]byte, 1500), a.Body)
		if err != nil {
			t.Fatalf("decode article %d: %v", i, err)
		}
		copy(out[part.Begin:], part.Data)
	}
	if !bytes.Equal(out, orig) {
		t.Error("articles changed when the input slice was modified afterwards")
	}
}

func TestAddPost_ServesEveryArticle(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{})
	data := randomData(5, 9000)
	post := nntptest.BuildPost("served.bin", data, 4000)
	srv.AddPost(post)

	c := dialRaw(t, srv)
	c.expect("200")
	for i, a := range post.Articles {
		c.send("BODY <" + a.MessageID + ">")
		c.expect("222")
		lines := c.readBlock()
		// Undo dot-stuffing and compare with the stored body.
		for j, l := range lines {
			if strings.HasPrefix(l, "..") {
				lines[j] = l[1:]
			}
		}
		got := strings.Join(lines, "\r\n") + "\r\n"
		if got != string(a.Body) {
			t.Errorf("article %d served body differs from Post.Articles[%d].Body", i, i)
		}
	}
}

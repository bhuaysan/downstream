//go:build devstack

// Package devstack starts fake news servers and fake Newznab indexers for
// checking the web UI against a real daemon, and fills that daemon with
// jobs in every state. It is a test behind the devstack build tag, so it
// is never linked into the downstream binary. It never touches the real
// network: every fake listens on 127.0.0.1.
//
// Run it next to a daemon started with a fresh data dir, where KEY is any
// API key of 16 or more characters:
//
//	DOWNSTREAM_API_KEY=KEY bin/downstream --data-dir DIR
//	DEVSTACK_URL=http://127.0.0.1:PORT DEVSTACK_KEY=KEY \
//	  go test -tags devstack -run TestDevStack -v -timeout 0 ./test/devstack
//
// It configures servers and indexers, adds the jobs, waits for the short
// ones to finish and then keeps the fakes running until it is stopped
// with Ctrl+C.
package devstack

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"downstream/internal/nntp/nntptest"
)

const partSize = 256 << 10

// stack holds the fakes. badLogin asks for a login; the daemon refuses to
// send a password without TLS and the fakes have no trusted certificate,
// so that server shows as "login failed" in the run bar and Settings.
type stack struct {
	primary, backup, badLogin *nntptest.Server
	mu                        sync.Mutex
	grabbed                   map[string][]byte // release id -> NZB
}

func TestDevStack(t *testing.T) {
	base, key := os.Getenv("DEVSTACK_URL"), os.Getenv("DEVSTACK_KEY")
	if base == "" || key == "" {
		t.Skip("set DEVSTACK_URL and DEVSTACK_KEY (see the package doc)")
	}
	for _, tool := range []string{"par2", "7z"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not on PATH", tool)
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	s := &stack{
		primary:  nntptest.Start(t, nntptest.Config{}),
		backup:   nntptest.Start(t, nntptest.Config{}),
		badLogin: nntptest.Start(t, nntptest.Config{Username: "dev", Password: "right"}),
		grabbed:  map[string][]byte{},
	}
	caps, err := os.ReadFile(filepath.Join("..", "..", "internal", "indexer", "testdata", "caps.xml"))
	if err != nil {
		t.Fatal(err)
	}
	keyErr, err := os.ReadFile(filepath.Join("..", "..", "internal", "indexer", "testdata", "error_100.xml"))
	if err != nil {
		t.Fatal(err)
	}
	fjord := httptest.NewServer(s.indexer(caps, catalog, 0))
	defer fjord.Close()
	skerry := httptest.NewServer(s.indexer(caps, catalog[:len(catalog)/2], 0))
	defer skerry.Close()
	slow := httptest.NewServer(s.indexer(caps, catalog, 25*time.Second))
	defer slow.Close()
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("t") == "caps" {
			_, _ = w.Write(caps)
			return
		}
		_, _ = w.Write(keyErr)
	}))
	defer broken.Close()

	c := &client{base: strings.TrimRight(base, "/"), key: key}
	c.post(t, "/api/servers", map[string]any{"name": "Fjordnet", "host": s.primary.Host(), "port": s.primary.Port(),
		"connections": 8, "priority": 0, "enabled": true})
	c.post(t, "/api/servers", map[string]any{"name": "Skerry Block", "host": s.backup.Host(), "port": s.backup.Port(),
		"connections": 4, "priority": 1, "enabled": true})
	c.post(t, "/api/servers", map[string]any{"name": "Old Block", "host": s.badLogin.Host(), "port": s.badLogin.Port(),
		"username": "dev", "password": "wrong", "connections": 2, "priority": 2, "enabled": true})
	for _, ix := range []struct{ name, url string }{
		{"Fjord Index", fjord.URL}, {"Skerry Index", skerry.URL},
		{"Slow Index", slow.URL}, {"Broken Index", broken.URL},
	} {
		c.post(t, "/api/indexers", map[string]any{"name": ix.name, "url": ix.url, "apiKey": "devkey", "enabled": true})
	}
	t.Logf("fakes: primary %d, backup %d, bad login %d; indexers %s %s %s %s",
		s.primary.Port(), s.backup.Port(), s.badLogin.Port(), fjord.URL, skerry.URL, slow.URL, broken.URL)

	// Short jobs first, without a speed limit.
	dir := t.TempDir()
	short := []string{
		c.upload(t, "Big.Buck.Bunny.2008.1080p.BluRay.x264-PEACH", s.archiveJob(t, dir, "bbb", 6<<20, 10, jobOpts{dropPrimary: 3}), false),
		c.upload(t, "Tears.of.Steel.2012.2160p.BluRay.x264-MANGO", s.archiveJob(t, dir, "tos", 8<<20, 10, jobOpts{dropAll: 2}), false),
		c.upload(t, "Spring.2019.1080p.WEB-DL.x264-BLENDER", s.archiveJob(t, dir, "spring", 4<<20, 5, jobOpts{dropAll: 8}), false),
		c.upload(t, "Agent.327.Operation.Barbershop.2017.1080p.WEB-DL.x264-BLENDER", s.archiveJob(t, dir, "agent", 3<<20, 5, jobOpts{corrupt: true}), false),
		c.upload(t, "Coffee.Run.2020.720p.WEB-DL.x264-BLENDER", s.plainJob(t, "coffee.mkv", 2<<20, 2), false),
	}
	c.waitFinished(ctx, t, short)

	// Then the long ones: a slow running download, a queued and a paused job.
	limit := int64(400 << 10)
	c.put(t, "/api/settings/downloads", map[string]any{"speedLimit": limit, "cleanupAfterSuccess": true})
	c.upload(t, "Sintel.2010.2160p.WEB-DL.DTS-HD.x264-BLENDER", s.plainJob(t, "sintel.mkv", 400<<20, 0), false)
	c.upload(t, "Cosmos.Laundromat.2015.2160p.BluRay.REMUX.AVC-GOOSEBERRY", s.plainJob(t, "cosmos.mkv", 60<<20, 0), false)
	c.upload(t, "Elephants.Dream.2006.1080p.BluRay-ORANGE", s.plainJob(t, "ed.mkv", 40<<20, 0), true)
	t.Log("stack is up; Ctrl+C to stop")
	<-ctx.Done()
}

// jobOpts damages a job's main file: dropPrimary leaves that many
// articles off the primary server (the backup has them), dropAll leaves
// them off every server, corrupt flips bytes in the archive before par2
// is made, so verify passes and extraction fails.
type jobOpts struct {
	dropPrimary, dropAll int
	corrupt              bool
}

// archiveJob builds a 7z archive of size random bytes with par2 files of
// the given redundancy and posts them. It returns the NZB.
func (s *stack) archiveJob(t *testing.T, dir, name string, size, redundancy int, o jobOpts) []byte {
	t.Helper()
	jd := filepath.Join(dir, name)
	if err := os.MkdirAll(jd, 0o755); err != nil {
		t.Fatal(err)
	}
	payload := make([]byte, size)
	_, _ = rand.Read(payload)
	if err := os.WriteFile(filepath.Join(jd, name+".bin"), payload, 0o644); err != nil {
		t.Fatal(err)
	}
	archive := name + ".7z"
	run(t, jd, "7z", "a", "-mx0", archive, name+".bin")
	if err := os.Remove(filepath.Join(jd, name+".bin")); err != nil {
		t.Fatal(err)
	}
	if o.corrupt {
		p := filepath.Join(jd, archive)
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		for i := len(b) / 3; i < len(b)/3+4096; i++ {
			b[i] ^= 0xff
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run(t, jd, "par2", "create", "-q", fmt.Sprintf("-r%d", redundancy), "-n3", name+".par2", archive)
	entries, err := os.ReadDir(jd)
	if err != nil {
		t.Fatal(err)
	}
	var nzbs [][]byte
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(jd, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		post := nntptest.BuildPost(e.Name(), data, partSize)
		if e.Name() == archive {
			s.addDamaged(post, o)
		} else {
			s.primary.AddPost(post)
		}
		nzbs = append(nzbs, post.NZB)
	}
	return mergeNZB(t, nzbs)
}

// addDamaged posts p, leaving articles off as o says. Dropped articles
// are spread over the file.
func (s *stack) addDamaged(p nntptest.Post, o jobOpts) {
	spread := func(n int) map[int]bool {
		out := map[int]bool{}
		for k := range n {
			out[(k+1)*len(p.Articles)/(n+1)] = true
		}
		return out
	}
	dropAll, dropPrimary := spread(o.dropAll), spread(o.dropPrimary)
	for i, a := range p.Articles {
		if dropAll[i] {
			continue
		}
		s.backup.AddArticle(a.MessageID, a.Body)
		if !dropPrimary[i] {
			s.primary.AddArticle(a.MessageID, a.Body)
		}
	}
}

// plainJob posts one file of size zero bytes, dropping drop articles off
// the primary server.
func (s *stack) plainJob(t *testing.T, name string, size, drop int) []byte {
	t.Helper()
	post := nntptest.BuildPost(name, make([]byte, size), partSize)
	s.addDamaged(post, jobOpts{dropPrimary: drop})
	return post.NZB
}

// release is one catalog entry of the fake indexers.
type release struct {
	title string
	cat   int
	size  int64
	age   time.Duration
	grabs int
}

var catalog = []release{
	{"Sintel.2010.2160p.WEB-DL.DTS-HD.x264-BLENDER", 2045, 6_400_000_000, 3 * time.Hour, 812},
	{"Sintel.2010.1080p.BluRay.x264-PEACH", 2040, 4_100_000_000, 26 * time.Hour, 455},
	{"Sintel.2010.2160p.BluRay.REMUX.HEVC.DTS-HD.MA.5.1-FJORD", 2045, 38_200_000_000, 5 * 24 * time.Hour, 97},
	{"Sintel.2010.720p.WEB-DL.AAC2.0.x264-SKERRY", 2040, 1_400_000_000, 40 * 24 * time.Hour, 61},
	{"Sintel.2010.1080p.WEB-DL.DDP5.1.x265.10bit-NORD", 2040, 2_700_000_000, 9 * time.Hour, 203},
	{"Sintel.2010.2160p.WEB-DL.DV.HDR.HEVC-NORD", 2045, 9_800_000_000, 2 * 24 * time.Hour, 140},
	{"Tears.of.Steel.2012.2160p.BluRay.x264-MANGO", 2045, 11_200_000_000, 11 * 24 * time.Hour, 334},
	{"Tears.of.Steel.2012.1080p.WEB-DL.x264-BLENDER", 2040, 3_300_000_000, 30 * time.Hour, 129},
	{"Big.Buck.Bunny.2008.1080p.BluRay.x264-PEACH", 2040, 3_400_000_000, 300 * 24 * time.Hour, 1450},
	{"Big.Buck.Bunny.2008.2160p.WEB-DL.HEVC-FJORD", 2045, 7_900_000_000, 12 * time.Hour, 88},
	{"Cosmos.Laundromat.2015.2160p.BluRay.REMUX.AVC-GOOSEBERRY", 2045, 25_900_000_000, 7 * 24 * time.Hour, 76},
	{"Elephants.Dream.2006.1080p.BluRay-ORANGE", 2040, 4_100_000_000, 60 * 24 * time.Hour, 210},
	{"Spring.2019.1080p.WEB-DL.x264-BLENDER", 2040, 2_200_000_000, 4 * 24 * time.Hour, 318},
	{"Coffee.Run.2020.720p.WEB-DL.x264-BLENDER", 2040, 900_000_000, 90 * 24 * time.Hour, 52},
	{"Sprite.Fright.S01E01.1080p.WEB-DL.x264-BLENDER", 5040, 1_200_000_000, 6 * time.Hour, 44},
	{"Sprite.Fright.S01E02.1080p.WEB-DL.x264-BLENDER", 5040, 1_150_000_000, 5 * time.Hour, 39},
	{"Agent.327.Operation.Barbershop.2017.1080p.WEB-DL.x264-BLENDER", 2040, 1_100_000_000, 20 * 24 * time.Hour, 140},
	{"Charge.2022.2160p.WEB-DL.HDR10.HEVC.Atmos-BLENDER", 2045, 5_600_000_000, 2 * time.Hour, 23},
}

// indexer serves caps, search and get for releases. A search answers
// after delay, or when the request is cancelled.
func (s *stack) indexer(caps []byte, releases []release, delay time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch q.Get("t") {
		case "caps":
			_, _ = w.Write(caps)
		case "get":
			s.serveNZB(w, q.Get("id"))
		default:
			select {
			case <-time.After(delay):
			case <-r.Context().Done():
				return
			}
			words := strings.Fields(strings.ToLower(q.Get("q")))
			var b strings.Builder
			b.WriteString(`<?xml version="1.0" encoding="UTF-8"?><rss version="2.0" xmlns:newznab="http://www.newznab.com/DTD/2010/feeds/attributes/"><channel>`)
			for _, rel := range releases {
				name := strings.ToLower(strings.ReplaceAll(rel.title, ".", " "))
				if !containsAll(name, words) {
					continue
				}
				id := strings.ToLower(strings.ReplaceAll(rel.title, ".", "-"))
				link := fmt.Sprintf("http://%s/api?t=get&id=%s&apikey=devkey", r.Host, id)
				date := time.Now().Add(-rel.age).Format(time.RFC1123Z)
				fmt.Fprintf(&b, `<item><title>%s</title><guid isPermaLink="false">%s</guid><link>%s</link><pubDate>%s</pubDate>`+
					`<newznab:attr name="category" value="%d"/><newznab:attr name="size" value="%d"/><newznab:attr name="grabs" value="%d"/><newznab:attr name="guid" value="%s"/></item>`,
					rel.title, id, html.EscapeString(link), date, rel.cat, rel.size, rel.grabs, id)
			}
			b.WriteString(`</channel></rss>`)
			_, _ = io.WriteString(w, b.String())
		}
	})
}

func containsAll(s string, words []string) bool {
	for _, w := range words {
		if !strings.Contains(s, w) {
			return false
		}
	}
	return true
}

// serveNZB answers a grab: a small post for the release, made once.
func (s *stack) serveNZB(w http.ResponseWriter, id string) {
	s.mu.Lock()
	nzb, ok := s.grabbed[id]
	if !ok {
		post := nntptest.BuildPost(id+".mkv", make([]byte, 24<<20), partSize)
		s.primary.AddPost(post)
		nzb = post.NZB
		s.grabbed[id] = nzb
	}
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/x-nzb")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.nzb"`, id))
	_, _ = w.Write(nzb)
}

// nzbDoc keeps each file element as it is, to merge NZBs.
type nzbDoc struct {
	XMLName xml.Name  `xml:"nzb"`
	Xmlns   string    `xml:"xmlns,attr"`
	Files   []nzbFile `xml:"file"`
}

type nzbFile struct {
	Attrs []xml.Attr `xml:",any,attr"`
	Inner []byte     `xml:",innerxml"`
}

func mergeNZB(t *testing.T, docs [][]byte) []byte {
	t.Helper()
	out := nzbDoc{Xmlns: "http://www.newzbin.com/DTD/2003/nzb"}
	for _, d := range docs {
		var doc nzbDoc
		if err := xml.Unmarshal(d, &doc); err != nil {
			t.Fatal(err)
		}
		out.Files = append(out.Files, doc.Files...)
	}
	b, err := xml.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	return append([]byte(xml.Header), b...)
}

func run(t *testing.T, dir, bin string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), bin, args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s %v: %v\n%s", bin, args, err, out)
	}
}

// client calls the daemon's REST API.
type client struct {
	base, key string
}

func (c *client) do(ctx context.Context, t *testing.T, method, path, ctype string, body io.Reader) []byte {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Api-Key", c.key)
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode >= 300 {
		t.Fatalf("%s %s = %d: %s", method, path, resp.StatusCode, out)
	}
	return out
}

func (c *client) send(t *testing.T, method, path string, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	c.do(t.Context(), t, method, path, "application/json", bytes.NewReader(b))
}

func (c *client) post(t *testing.T, path string, v any) {
	t.Helper()
	c.send(t, http.MethodPost, path, v)
}
func (c *client) put(t *testing.T, path string, v any) {
	t.Helper()
	c.send(t, http.MethodPut, path, v)
}

// upload adds nzb as a job called name and returns its id.
func (c *client) upload(t *testing.T, name string, nzb []byte, paused bool) string {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("files", name+".nzb")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write(nzb)
	if paused {
		_ = mw.WriteField("paused", "true")
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	var res struct {
		Items []struct {
			JobID *string `json:"jobId"`
			Error *string `json:"error"`
		} `json:"items"`
	}
	if err := json.Unmarshal(c.do(t.Context(), t, http.MethodPost, "/api/nzb", mw.FormDataContentType(), &buf), &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || res.Items[0].JobID == nil {
		t.Fatalf("add %s: %+v", name, res)
	}
	return *res.Items[0].JobID
}

// waitFinished waits until every job is in history.
func (c *client) waitFinished(ctx context.Context, t *testing.T, ids []string) {
	t.Helper()
	for {
		var page struct {
			Items []struct {
				ID     string `json:"id"`
				Status string `json:"status"`
			} `json:"items"`
		}
		if err := json.Unmarshal(c.do(ctx, t, http.MethodGet, "/api/history?limit=200", "", nil), &page); err != nil {
			t.Fatal(err)
		}
		done := map[string]string{}
		for _, it := range page.Items {
			done[it.ID] = it.Status
		}
		left := 0
		for _, id := range ids {
			if _, ok := done[id]; !ok {
				left++
			}
		}
		if left == 0 {
			t.Logf("short jobs finished: %v", done)
			return
		}
		select {
		case <-ctx.Done():
			t.Fatal("stopped while waiting for the short jobs")
		case <-time.After(500 * time.Millisecond):
		}
	}
}

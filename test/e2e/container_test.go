//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"downstream/internal/nntp/nntptest"
)

// testKey is the fixed API key the container gets through DOWNSTREAM_API_KEY.
const testKey = "e2e-container-test-key"

const (
	containerData = "/data"
	fileName      = "e2e-payload.bin"
	fileSize      = 3<<20 + 12345 // several segments, the last one short
	partSize      = 256 << 10
)

func TestContainerDownload(t *testing.T) {
	docker, err := exec.LookPath("docker")
	if err != nil {
		t.Skip("docker is not on PATH")
	}
	image := os.Getenv("DOWNSTREAM_E2E_IMAGE")
	if image == "" {
		image = "downstream:latest"
	}
	if out, err := exec.CommandContext(t.Context(), docker, "image", "inspect", image).CombinedOutput(); err != nil {
		t.Skipf("image %s is missing (run make docker): %v: %s", image, err, bytes.TrimSpace(out))
	}

	checkVersion(t, docker, image)

	// The fake news server, on 127.0.0.1 of the host network.
	srv := nntptest.Start(t, nntptest.Config{})
	payload := make([]byte, fileSize)
	if _, err := rand.Read(payload); err != nil {
		t.Fatal(err)
	}
	post := nntptest.BuildPost(fileName, payload, partSize)
	srv.AddPost(post)

	dataDir := writableDir(t)
	c := startContainer(t, docker, image, dataDir)

	waitHealthy(t, c)
	// TLS news servers and HTTPS indexers need the system CA bundle.
	c.exec(t, "test", "-s", "/etc/ssl/certs/ca-certificates.crt")
	checkUI(t, c)
	checkTools(t, c)

	c.call(t, http.MethodPost, "/api/servers", map[string]any{
		"name": "fake", "host": srv.Host(), "port": srv.Port(), "tls": false,
		"username": "", "connections": 4, "priority": 0, "enabled": true,
	}, http.StatusCreated, nil)

	jobID := addNZB(t, c, post.NZB)
	outputPath := waitCompleted(t, c, jobID)

	// Hash inside the container: the output belongs to uid 1000 with
	// private modes, which the host user may not be able to read.
	got := c.exec(t, "sha256sum", path.Join(outputPath, fileName))
	sum := sha256.Sum256(payload)
	if want := hex.EncodeToString(sum[:]); !strings.HasPrefix(got, want+" ") {
		t.Fatalf("sha256sum = %q, want %s", got, want)
	}
	// The file must be on the bind mount, not only in the container.
	if !strings.HasPrefix(outputPath, containerData+"/") {
		t.Fatalf("outputPath %q is not under %s", outputPath, containerData)
	}
	host := filepath.Join(dataDir, filepath.FromSlash(strings.TrimPrefix(outputPath, containerData+"/")), fileName)
	if fi, err := os.Stat(host); err != nil || fi.Size() != fileSize {
		t.Fatalf("output on the host: stat %s = %v, %v; want size %d", host, fi, err, fileSize)
	}
}

// checkVersion runs the image with --version.
func checkVersion(t *testing.T, docker, image string) {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), docker, "run", "--rm", image, "--version").CombinedOutput()
	if err != nil {
		t.Fatalf("--version: %v: %s", err, out)
	}
	v := strings.TrimSpace(string(out))
	if !regexp.MustCompile(`^downstream \S+$`).MatchString(v) || v == "downstream dev" {
		t.Fatalf("--version printed %q, want \"downstream <version>\" set by the build", v)
	}
	// make e2e passes the version it would build; compare when it is set.
	if want := os.Getenv("DOWNSTREAM_E2E_VERSION"); want != "" && v != "downstream "+want {
		t.Fatalf("--version printed %q, want \"downstream %s\" (rebuild with make docker)", v, want)
	}
	t.Logf("image version: %s", v)
}

// writableDir returns a temp dir the container user (1000:1000) can write.
// Files the daemon creates there belong to that user, so a cleanup in the
// container makes them removable for t.TempDir's own cleanup.
func writableDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o777); err != nil { //nolint:gosec // the container runs as another uid
		t.Fatal(err)
	}
	return dir
}

type container struct {
	docker string
	name   string
	base   string
	client *http.Client
}

func startContainer(t *testing.T, docker, image, dataDir string) *container {
	t.Helper()
	port := freePort(t)
	c := &container{
		docker: docker,
		name:   "downstream-e2e-" + strings.ToLower(rand.Text()[:10]),
		base:   "http://127.0.0.1:" + strconv.Itoa(port),
		client: &http.Client{Timeout: 10 * time.Second},
	}
	args := []string{
		"run", "-d", "--name", c.name, "--label", "downstream-e2e",
		"--network", "host",
		"-e", "DOWNSTREAM_API_KEY=" + testKey,
		"-e", "DOWNSTREAM_LISTEN=127.0.0.1:" + strconv.Itoa(port),
		// :z relabels the dir for SELinux hosts; it is a no-op elsewhere.
		"-v", dataDir + ":" + containerData + ":z",
		image,
	}
	out, err := exec.CommandContext(t.Context(), docker, args...).CombinedOutput()
	// Registered before checking err: a failed run can still leave a
	// created container behind.
	t.Cleanup(func() { c.remove(t, image, dataDir) })
	if err != nil {
		t.Fatalf("docker run: %v: %s", err, out)
	}
	return c
}

// remove prints the logs of a failed test, removes the container and makes
// the files it wrote removable. It runs in t.Cleanup, after t.Context is
// cancelled, so it uses its own context.
func (c *container) remove(t *testing.T, image, dataDir string) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if t.Failed() {
		logs, _ := exec.CommandContext(ctx, c.docker, "logs", c.name).CombinedOutput()
		t.Logf("container logs:\n%s", logs)
	}
	if out, err := exec.CommandContext(ctx, c.docker, "rm", "-f", c.name).CombinedOutput(); err != nil {
		t.Errorf("docker rm -f %s: %v: %s", c.name, err, out)
	}
	out, err := exec.CommandContext(ctx, c.docker, "run", "--rm", "--user", "0:0", "--network", "none",
		"-v", dataDir+":"+containerData+":z", "--entrypoint", "chmod", image,
		"-R", "a+rwX", containerData).CombinedOutput()
	if err != nil {
		t.Errorf("make %s removable: %v: %s", dataDir, err, out)
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	return port
}

func (c *container) exec(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), c.docker, append([]string{"exec", c.name}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("docker exec %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// do sends one request with the API key and returns status and body.
func (c *container) do(t *testing.T, method, p, contentType string, body io.Reader) (int, http.Header, []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, c.base+p, body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Api-Key", testKey)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, p, err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("%s %s: read body: %v", method, p, err)
	}
	return resp.StatusCode, resp.Header, data
}

// call sends JSON (when in is not nil), checks the status and decodes the
// answer into out (when not nil).
func (c *container) call(t *testing.T, method, p string, in any, wantStatus int, out any) {
	t.Helper()
	var body io.Reader
	contentType := ""
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		body, contentType = bytes.NewReader(b), "application/json"
	}
	status, _, data := c.do(t, method, p, contentType, body)
	if status != wantStatus {
		t.Fatalf("%s %s = %d, want %d: %s", method, p, status, wantStatus, data)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			t.Fatalf("%s %s: decode %s: %v", method, p, data, err)
		}
	}
}

func waitHealthy(t *testing.T, c *container) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, c.base+"/api/health", nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := c.client.Do(req)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
			err = fmt.Errorf("status %d", resp.StatusCode)
		}
		if time.Now().After(deadline) {
			t.Fatalf("daemon in the container did not become healthy: %v", err)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

var assetRef = regexp.MustCompile(`(?:src|href)="(/assets/[^"]+\.js)"`)

// checkUI checks that / serves the built React app, not the hint page of a
// binary built without the UI, and that its script loads.
func checkUI(t *testing.T, c *container) {
	t.Helper()
	status, hdr, body := c.do(t, http.MethodGet, "/", "", nil)
	if status != http.StatusOK || !strings.HasPrefix(hdr.Get("Content-Type"), "text/html") {
		t.Fatalf("GET / = %d %q: %.200s", status, hdr.Get("Content-Type"), body)
	}
	m := assetRef.FindSubmatch(body)
	if m == nil {
		t.Fatalf("GET / has no /assets/*.js script, so the UI is not built in:\n%.500s", body)
	}
	status, hdr, _ = c.do(t, http.MethodGet, string(m[1]), "", nil)
	if status != http.StatusOK || !strings.Contains(hdr.Get("Content-Type"), "javascript") {
		t.Fatalf("GET %s = %d %q", m[1], status, hdr.Get("Content-Type"))
	}
}

func checkTools(t *testing.T, c *container) {
	t.Helper()
	var tools []struct {
		Name      string  `json:"name"`
		Available bool    `json:"available"`
		Path      *string `json:"path"`
		Message   *string `json:"message"`
	}
	c.call(t, http.MethodGet, "/api/tools", nil, http.StatusOK, &tools)
	found := map[string]bool{}
	for _, tool := range tools {
		if !tool.Available {
			t.Errorf("tool %s is not available: %v", tool.Name, deref(tool.Message))
			continue
		}
		found[tool.Name] = true
		t.Logf("tool %s at %s", tool.Name, deref(tool.Path))
	}
	for _, name := range []string{"par2", "unrar", "7z"} {
		if !found[name] {
			t.Errorf("tool %s not found in the image", name)
		}
	}
	if t.Failed() {
		t.FailNow()
	}
}

func deref(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return *s
}

// addNZB uploads the NZB and returns the new job's id.
func addNZB(t *testing.T, c *container, nzb []byte) string {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("files", "e2e.nzb")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(nzb); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	status, _, body := c.do(t, http.MethodPost, "/api/nzb", mw.FormDataContentType(), &buf)
	if status != http.StatusOK {
		t.Fatalf("POST /api/nzb = %d: %s", status, body)
	}
	var res struct {
		Items []struct {
			JobID *string `json:"jobId"`
			Error *string `json:"error"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
	if len(res.Items) != 1 || res.Items[0].JobID == nil {
		t.Fatalf("POST /api/nzb: %s", body)
	}
	return *res.Items[0].JobID
}

// waitCompleted waits until the job is completed in history and returns its
// output path inside the container.
func waitCompleted(t *testing.T, c *container, jobID string) string {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for {
		var page struct {
			Items []struct {
				ID            string  `json:"id"`
				Status        string  `json:"status"`
				OutputPath    *string `json:"outputPath"`
				FailureReason *string `json:"failureReason"`
			} `json:"items"`
		}
		c.call(t, http.MethodGet, "/api/history?limit=200", nil, http.StatusOK, &page)
		for _, it := range page.Items {
			if it.ID != jobID {
				continue
			}
			switch {
			case it.Status != "completed":
				t.Fatalf("job %s ended %s: %s", jobID, it.Status, deref(it.FailureReason))
			case it.OutputPath == nil:
				t.Fatalf("completed job %s has no outputPath", jobID)
			}
			return *it.OutputPath
		}
		if time.Now().After(deadline) {
			_, _, q := c.do(t, http.MethodGet, "/api/queue", "", nil)
			t.Fatalf("job %s did not finish in time; queue: %s", jobID, q)
		}
		time.Sleep(250 * time.Millisecond)
	}
}

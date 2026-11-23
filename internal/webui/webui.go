// Package webui serves the built React app. Paths that are not files fall
// back to index.html so the client-side router can handle deep links.
package webui

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

const notBuiltPage = `<!doctype html>
<title>Downstream</title>
<p>The web UI is not built into this binary. Run <code>make web</code>, then rebuild, or use <code>make dev</code>.</p>
`

// handler serves files from a built web/dist tree.
type handler struct {
	files fs.FS
	index []byte // nil when the UI was not built
}

// New returns a handler for files, the contents of web/dist.
func New(files fs.FS) (http.Handler, error) {
	index, err := fs.ReadFile(files, "index.html")
	switch {
	case errors.Is(err, fs.ErrNotExist):
		// A binary built without `make web` only embeds web/dist/.gitkeep.
		// Serve a hint page instead of failing, so `go run` stays usable.
		index = nil
	case err != nil:
		return nil, fmt.Errorf("read index.html: %w", err)
	}
	return &handler{files: files, index: index}, nil
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// path.Clean on a rooted path removes every "..", so name stays inside files.
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")

	if name != "" && name != "index.html" {
		if served := h.serveFile(w, r, name); served {
			return
		}
		// Vite puts hashed bundles under assets/. A missing one is a real
		// 404; answering with HTML would only cause a confusing MIME error.
		if name == "assets" || strings.HasPrefix(name, "assets/") {
			http.NotFound(w, r)
			return
		}
	}
	h.serveIndex(w, r)
}

// serveFile serves name if it is a regular file and reports whether it did.
func (h *handler) serveFile(w http.ResponseWriter, r *http.Request, name string) bool {
	f, err := h.files.Open(name)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil || info.IsDir() {
		return false
	}
	rs, ok := f.(io.ReadSeeker)
	if !ok {
		return false
	}

	if strings.HasPrefix(name, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	http.ServeContent(w, r, name, info.ModTime(), rs)
	return true
}

func (h *handler) serveIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	if h.index == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, notBuiltPage)
		return
	}
	http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(h.index))
}

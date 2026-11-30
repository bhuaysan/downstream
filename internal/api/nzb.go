package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"downstream/internal/engine"
	"downstream/internal/nzb"
	"downstream/internal/store"
)

const (
	msgNotNZB   = "This is not a valid NZB file."
	msgNZBLarge = "The NZB file is too large."
	msgWebPage  = "The link returned a web page, not an NZB. Check that it includes your indexer key."
	msgAddFail  = "Could not add the NZB. See the Downstream log."
	// maxFieldBytes caps the text fields of an upload.
	maxFieldBytes = 4 << 10
	// sniffBytes is how much of a response body is checked for HTML.
	sniffBytes = 512
)

// addNZB serves POST /api/nzb. Multipart (fields: files repeated,
// category, paused) adds each file as its own job with source "upload";
// JSON {url, category,
// paused} fetches the URL with Deps.HTTPClient (http and https only, body
// capped at nzb.MaxSize, source "url"). Uploads pass their file name and
// URLs the Content-Disposition file name, else the last path segment
// without the query, as engine.AddRequest.FileName; the engine then names
// the job (<meta type="name"> first, docs/api.md "Queue"). One bad file
// does not stop the others: each gets an item with jobId or a plain error
// with the texts of docs/api.md: "This is not a valid NZB file." for parse
// errors, "The link returned a web page, not an NZB. Check that it
// includes your indexer key." for an HTML response, the HTTP status for
// other failed fetches. An unknown category is 400 for the whole request.
// The response is 200 with addNZBResultDTO. The URL is never logged with
// its query string.
func (h *handlers) addNZB(w http.ResponseWriter, r *http.Request) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	switch {
	case err == nil && mediaType == "multipart/form-data":
		h.addUploads(w, r)
	case err == nil && mediaType == "application/json":
		h.addFromURL(w, r)
	default:
		writeError(w, http.StatusUnsupportedMediaType,
			"Send the NZB as multipart/form-data or a URL as JSON.")
	}
}

// uploadedFile is one "files" part of an upload.
type uploadedFile struct {
	name string
	data []byte
}

// addUploads handles the multipart form of POST /api/nzb. It reads every
// part first because a browser may send the category and paused fields
// after the files.
func (h *handlers) addUploads(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "The upload is not a valid multipart form.")
		return
	}

	var (
		files    []uploadedFile
		category string
		paused   bool
	)
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			h.badUpload(w, err)
			return
		}
		switch part.FormName() {
		case "files":
			data, err := io.ReadAll(part)
			if err != nil {
				h.badUpload(w, err)
				return
			}
			files = append(files, uploadedFile{name: part.FileName(), data: data})
		case "category", "paused":
			val, err := io.ReadAll(io.LimitReader(part, maxFieldBytes))
			if err != nil {
				h.badUpload(w, err)
				return
			}
			if part.FormName() == "category" {
				category = strings.TrimSpace(string(val))
				break
			}
			if s := strings.TrimSpace(string(val)); s != "" {
				paused, err = strconv.ParseBool(s)
				if err != nil {
					writeError(w, http.StatusBadRequest, "paused must be true or false.")
					return
				}
			}
		}
	}
	if len(files) == 0 {
		writeError(w, http.StatusBadRequest, "No NZB file in the upload.")
		return
	}
	cat, ok := h.category(w, r, category)
	if !ok {
		return
	}

	items := make([]addNZBItemDTO, 0, len(files))
	for _, f := range files {
		name := nzbName(f.name)
		items = append(items, h.addOne(r.Context(), name, f.name, f.data, cat.Name, paused, store.SourceUpload))
	}
	writeJSON(w, http.StatusOK, addNZBResultDTO{Items: items})
}

// badUpload answers for a multipart read error.
func (h *handlers) badUpload(w http.ResponseWriter, err error) {
	if isTooLarge(err) {
		writeError(w, http.StatusRequestEntityTooLarge, "The upload is too large.")
		return
	}
	writeError(w, http.StatusBadRequest, "The upload is not a valid multipart form.")
}

// addOne queues one NZB and reports the outcome as an item. label names
// the item when the job could not be created.
func (h *handlers) addOne(ctx context.Context, name, label string, data []byte, category string, paused bool, src store.Source) addNZBItemDTO {
	return h.addRequest(ctx, label, engine.AddRequest{
		FileName: name,
		Data:     data,
		Category: category,
		Paused:   paused,
		Source:   src,
	})
}

// addRequest queues req as addOne does; the SABnzbd API sets the job name
// (req.Name) itself.
func (h *handlers) addRequest(ctx context.Context, label string, req engine.AddRequest) addNZBItemDTO {
	name, src := req.FileName, req.Source
	v, err := h.deps.Engine.AddNZB(ctx, req)
	switch {
	case err == nil:
		id := v.ID
		return addNZBItemDTO{Name: v.Name, JobID: &id}
	case errors.Is(err, nzb.ErrTooLarge):
		return itemError(itemName(name, label), msgNZBLarge)
	case errors.Is(err, nzb.ErrInvalid), errors.Is(err, nzb.ErrNoFiles):
		return itemError(itemName(name, label), msgNotNZB)
	default:
		h.log.ErrorContext(ctx, "add nzb", "source", string(src), "name", name, "error", err)
		return itemError(itemName(name, label), msgAddFail)
	}
}

func itemName(name, label string) string {
	if name != "" {
		return name
	}
	return label
}

func itemError(name, msg string) addNZBItemDTO {
	return addNZBItemDTO{Name: name, Error: &msg}
}

// trimNZBExt removes one trailing .nzb or .nzb.gz, in any case.
func trimNZBExt(name string) string {
	lower := strings.ToLower(name)
	for _, ext := range []string{".nzb.gz", ".nzb"} {
		if strings.HasSuffix(lower, ext) {
			return name[:len(name)-len(ext)]
		}
	}
	return name
}

// addFromURL handles the JSON form of POST /api/nzb.
func (h *handlers) addFromURL(w http.ResponseWriter, r *http.Request) {
	var req addNZBURLRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	u, err := url.Parse(strings.TrimSpace(req.URL))
	// The parse error would quote the URL, so it is not passed on.
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		writeError(w, http.StatusBadRequest, "url must be an http or https link.")
		return
	}
	cat, ok := h.category(w, r, req.Category)
	if !ok {
		return
	}

	ctx := r.Context()
	fallback := urlName(u)
	data, header, item := h.fetch(ctx, u)
	if item != "" {
		writeJSON(w, http.StatusOK, addNZBResultDTO{Items: []addNZBItemDTO{itemError(fallback, item)}})
		return
	}
	name := fallback
	if n := dispositionName(header.Get("Content-Disposition")); n != "" {
		name = n
	}
	it := h.addOne(ctx, name, fallback, data, cat.Name, req.Paused, store.SourceURL)
	writeJSON(w, http.StatusOK, addNZBResultDTO{Items: []addNZBItemDTO{it}})
}

// fetch downloads the NZB with a copy of Deps.HTTPClient whose
// CheckRedirect deletes the Referer header (Go would send the previous
// URL, query and indexer key included, to the redirect target) and stops
// after 10 redirects, as internal/indexer does. A non-empty msg is the plain error for the
// item; data and header are valid when msg is empty.
// Only logURL(u) is logged.
func (h *handlers) fetch(ctx context.Context, u *url.URL) (data []byte, header http.Header, msg string) {
	safeURL := logURL(u)
	var client http.Client
	if h.deps.HTTPClient != nil {
		client = *h.deps.HTTPClient
	} else {
		client.Timeout = fetchTimeout
	}
	client.CheckRedirect = checkRedirect
	// No X-Api-Key and no other credentials: Downstream's own key must not
	// reach a third party.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		h.log.WarnContext(ctx, "build nzb request", "url", safeURL)
		return nil, nil, "The URL could not be used."
	}
	req.Header.Set("User-Agent", "Downstream")

	h.log.DebugContext(ctx, "fetch nzb", "url", safeURL)
	resp, err := client.Do(req)
	if err != nil {
		// url.Error quotes the whole URL, query included; log its cause.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		h.log.WarnContext(ctx, "fetch nzb failed", "url", safeURL, "error", err)
		return nil, nil, "Could not reach the URL."
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		h.log.WarnContext(ctx, "fetch nzb: bad status", "url", safeURL, "status", resp.StatusCode)
		return nil, nil, fmt.Sprintf("The URL answered with HTTP %s.", resp.Status)
	}
	if mt, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type")); err == nil && mt == "text/html" {
		return nil, nil, msgWebPage
	}
	data, err = io.ReadAll(io.LimitReader(resp.Body, nzb.MaxSize+1))
	if err != nil {
		h.log.WarnContext(ctx, "read nzb body failed", "url", safeURL, "error", err)
		return nil, nil, "The download was interrupted."
	}
	if len(data) > nzb.MaxSize {
		return nil, nil, msgNZBLarge
	}
	if looksLikeHTML(data) {
		return nil, nil, msgWebPage
	}
	return data, resp.Header, ""
}

// maxRedirects is the redirect limit of fetch, the same as internal/indexer.
const maxRedirects = 10

// checkRedirect drops the Referer header, which would carry the previous
// URL and with it the indexer key, and stops after maxRedirects redirects.
func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= maxRedirects {
		return fmt.Errorf("stopped after %d redirects", maxRedirects)
	}
	req.Header.Del("Referer")
	return nil
}

// looksLikeHTML reports whether the start of body is an HTML document, as
// served by hosts that answer a wrong key with a login page.
func looksLikeHTML(body []byte) bool {
	head := body[:min(len(body), sniffBytes)]
	head = bytes.ToLower(head)
	return bytes.Contains(head, []byte("<!doctype html")) || bytes.Contains(head, []byte("<html"))
}

// logURL is the part of an NZB URL that may be logged: scheme and host.
// The query often carries the indexer key, and some indexers put it into
// the path (…/getnzb/abc.nzb&i=1&r=KEY), so neither is logged.
func logURL(u *url.URL) string {
	return u.Scheme + "://" + u.Host
}

// urlName is the job name taken from the last path element of u, cut at
// the first "&" or ";": what follows can be an indexer key in the path.
// Without a usable element it is the host name.
func urlName(u *url.URL) string {
	base := path.Base(u.Path)
	if i := strings.IndexAny(base, "&;"); i >= 0 {
		base = base[:i]
	}
	if name := nzbName(base); name != "" {
		return name
	}
	return u.Hostname()
}

// dispositionName returns the job name from a Content-Disposition header,
// or "" when it has no usable file name.
func dispositionName(header string) string {
	_, params, err := mime.ParseMediaType(header)
	if err != nil {
		return ""
	}
	return nzbName(params["filename"])
}

// nzbName reduces an untrusted file name to its last path element without
// the .nzb or .nzb.gz extension and without control characters. The result
// is a display name only; the engine and postproc sanitize it again before
// it becomes a folder name (jobDirName, postproc destination).
func nzbName(name string) string {
	name = strings.ReplaceAll(name, `\`, "/")
	name = trimNZBExt(path.Base(name))
	if name == "/" || name == "." || name == ".." {
		return ""
	}
	name = strings.Map(func(r rune) rune {
		// Control, format (bidi overrides, zero-width) and line or
		// paragraph separator characters would only spoof the display.
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) {
			return -1
		}
		return r
	}, name)
	return strings.TrimSpace(cutUTF8(name, maxNameBytes))
}

// maxNameBytes caps a display name, the length most file systems allow
// for one name; the engine caps the folder name again.
const maxNameBytes = 255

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

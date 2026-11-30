package api

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"downstream/internal/engine"
	"downstream/internal/store"
)

// The SABnzbd API (docs/specs/sabnzbd.md, docs/api.md "SABnzbd API") lets
// Sonarr, Radarr, Lidarr and Prowlarr use Downstream as a "SABnzbd"
// download client. It is served at /api itself and dispatched on the
// "mode" query parameter. Unlike the REST routes it authenticates on its
// own (the apikey parameter against store.SabnzbdKey, never X-Api-Key or
// the session cookie), always answers HTTP 200 with JSON, and reports
// errors as sabnzbdError bodies.

const (
	// sabVersion is what mode=version reports: the SABnzbd version whose
	// API Downstream follows (Sonarr needs three numbers in it).
	sabVersion = "4.5.5"

	// sabMsgNotImplemented answers an unknown mode or name, as SABnzbd does.
	sabMsgNotImplemented = "not implemented"
	// Sonarr matches these two texts to show its field error.
	msgSabKeyRequired  = "API Key Required"
	msgSabKeyIncorrect = "API Key Incorrect"

	msgNoUpload = "No NZB file in the upload."
	msgBadForm  = "The upload is not a valid multipart form."
	msgTooLarge = "The upload is too large."
	// maxPreKeyFieldBytes caps the multipart text fields kept before the
	// key is checked, in all (see sabReadForm).
	maxPreKeyFieldBytes = 64 << 10
	msgBadURL           = "name must be an http or https link."

	// sabPausedPriority is SABnzbd's "Paused" priority.
	sabPausedPriority = -2
)

// sabnzbdError is the body of every SABnzbd API error.
type sabnzbdError struct {
	Status bool   `json:"status"`
	Error  string `json:"error"`
}

type sabnzbdVersionDTO struct {
	Version string `json:"version"`
}

// sabnzbdIDsDTO answers an add or a delete. NzoIDs is never null.
type sabnzbdIDsDTO struct {
	Status bool     `json:"status"`
	NzoIDs []string `json:"nzo_ids"`
}

type sabnzbdConfigDTO struct {
	Config sabnzbdConfigBodyDTO `json:"config"`
}

type sabnzbdConfigBodyDTO struct {
	Misc       sabnzbdMiscDTO       `json:"misc"`
	Categories []sabnzbdCategoryDTO `json:"categories"`
	Sorters    []struct{}           `json:"sorters"`
}

type sabnzbdMiscDTO struct {
	CompleteDir            string `json:"complete_dir"`
	PreCheck               bool   `json:"pre_check"`
	EnableTVSorting        bool   `json:"enable_tv_sorting"`
	EnableMovieSorting     bool   `json:"enable_movie_sorting"`
	EnableDateSorting      bool   `json:"enable_date_sorting"`
	HistoryRetentionOption string `json:"history_retention_option"`
	HistoryRetentionNumber int    `json:"history_retention_number"`
}

type sabnzbdCategoryDTO struct {
	Name     string `json:"name"`
	Dir      string `json:"dir"`
	Priority int    `json:"priority"`
	PP       string `json:"pp"`
	Script   string `json:"script"`
}

type sabnzbdQueueDTO struct {
	Queue sabnzbdQueueBodyDTO `json:"queue"`
}

type sabnzbdQueueBodyDTO struct {
	Paused bool                  `json:"paused"`
	Slots  []sabnzbdQueueSlotDTO `json:"slots"`
}

type sabnzbdQueueSlotDTO struct {
	NzoID      string `json:"nzo_id"`
	Filename   string `json:"filename"`
	Cat        string `json:"cat"`
	MB         string `json:"mb"`
	MBLeft     string `json:"mbleft"`
	Percentage string `json:"percentage"`
	Index      int    `json:"index"`
	Status     string `json:"status"`
	TimeLeft   string `json:"timeleft"`
	Priority   string `json:"priority"`
}

type sabnzbdHistoryDTO struct {
	History sabnzbdHistoryBodyDTO `json:"history"`
}

type sabnzbdHistoryBodyDTO struct {
	Paused bool                    `json:"paused"`
	Slots  []sabnzbdHistorySlotDTO `json:"slots"`
}

type sabnzbdHistorySlotDTO struct {
	NzoID        string `json:"nzo_id"`
	Name         string `json:"name"`
	Category     string `json:"category"`
	Bytes        int64  `json:"bytes"`
	DownloadTime int64  `json:"download_time"`
	Status       string `json:"status"`
	FailMessage  string `json:"fail_message"`
	Storage      string `json:"storage"`
}

// sabnzbdSettingsDTO is SabnzbdSettings.
type sabnzbdSettingsDTO struct {
	APIKey string `json:"apiKey"`
}

// sabRequest is one SABnzbd call: the parameters of the query, then of the
// form (the query wins, as in SABnzbd), and the uploaded NZB of addfile.
type sabRequest struct {
	vals url.Values
	file *uploadedFile
	// authed is set once the key has been checked.
	authed bool
}

func (q *sabRequest) get(name string) string { return strings.TrimSpace(q.vals.Get(name)) }

// setDefault adds a form value unless the query has the parameter.
func (q *sabRequest) setDefault(name, value string) {
	if !q.vals.Has(name) {
		q.vals.Set(name, value)
	}
}

// sabnzbd serves GET and POST /api with a "mode" query parameter. It reads
// parameters from the query and, for POST, from the form too (multipart for
// addfile). Supported modes: version (no key needed), get_config, addfile,
// addurl, queue (list, name=delete) and history (list, name=delete). A
// missing or wrong key, an unknown mode or name, and every failure answer
// HTTP 200 with a sabnzbdError. A wrong key is logged at WARN; the query
// string is never logged.
func (h *handlers) sabnzbd(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	mode := query.Get("mode")
	if mode == "version" {
		writeJSON(w, http.StatusOK, sabnzbdVersionDTO{Version: sabVersion})
		return
	}
	req := &sabRequest{vals: query}
	if key := query.Get("apikey"); key != "" {
		if msg := h.sabCheckKey(r.Context(), key); msg != "" {
			sabFailed(w, msg)
			return
		}
		req.authed = true
	}
	if r.Method == http.MethodPost {
		if msg := h.sabReadForm(w, r, req); msg != "" {
			sabFailed(w, msg)
			return
		}
	}
	if !req.authed {
		sabFailed(w, msgSabKeyRequired)
		return
	}

	switch mode {
	case "get_config":
		h.sabGetConfig(w, r)
	case "addfile":
		h.sabAddFile(w, r, req)
	case "addurl":
		h.sabAddURL(w, r, req)
	case "queue":
		h.sabQueue(w, r, req)
	case "history":
		h.sabHistory(w, r, req)
	default:
		sabFailed(w, sabMsgNotImplemented)
	}
}

func sabFailed(w http.ResponseWriter, msg string) {
	writeJSON(w, http.StatusOK, sabnzbdError{Error: msg})
}

// sabInternal logs err and answers with the plain internal error text.
func (h *handlers) sabInternal(w http.ResponseWriter, r *http.Request, err error) {
	h.log.ErrorContext(r.Context(), "sabnzbd request failed",
		"method", r.Method, "path", r.URL.Path, "error", err)
	sabFailed(w, msgInternal)
}

// sabCheckKey compares key with the SABnzbd key in constant time. It
// returns "" for a match, else the text to answer with. A wrong key is
// logged without the key.
func (h *handlers) sabCheckKey(ctx context.Context, key string) string {
	if key == "" {
		return msgSabKeyRequired
	}
	want, err := h.deps.Store.StoredSabnzbdKey(ctx)
	if err != nil {
		h.log.ErrorContext(ctx, "read sabnzbd key", "error", err)
		return msgInternal
	}
	if want == "" || subtle.ConstantTimeCompare([]byte(key), []byte(want)) != 1 {
		h.log.WarnContext(ctx, "sabnzbd request with a wrong api key")
		return msgSabKeyIncorrect
	}
	return ""
}

// sabReadForm merges the form of a POST into req. In a multipart body it
// reads the file of addfile ("name" or "nzbfile") and the text fields, and
// checks an apikey field as soon as it is read. Until the key is checked
// (in the query or that field), a file part answers msgSabKeyRequired, and
// text fields are kept up to maxPreKeyFieldBytes in all (more answers
// msgSabKeyRequired), so that nobody without the key makes Downstream
// buffer more than that. A urlencoded body is read whole, up to maxJSONBytes
// (1 MiB), before its apikey is checked. It returns the error text, or "".
func (h *handlers) sabReadForm(w http.ResponseWriter, r *http.Request, req *sabRequest) string {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil {
		return ""
	}
	switch mediaType {
	case "application/x-www-form-urlencoded":
		r.Body = http.MaxBytesReader(w, r.Body, maxJSONBytes)
		if err := r.ParseForm(); err != nil {
			if isTooLarge(err) {
				return msgTooLarge
			}
			return msgBadForm
		}
		for name, vals := range r.PostForm {
			if len(vals) > 0 {
				req.setDefault(name, vals[0])
			}
		}
		if !req.authed {
			if msg := h.sabCheckKey(r.Context(), req.get("apikey")); msg != "" {
				return msg
			}
			req.authed = true
		}
	case "multipart/form-data":
		return h.sabReadMultipart(w, r, req)
	}
	return ""
}

func (h *handlers) sabReadMultipart(w http.ResponseWriter, r *http.Request, req *sabRequest) string {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	mr, err := r.MultipartReader()
	if err != nil {
		return msgBadForm
	}
	bad := func(err error) string {
		if isTooLarge(err) {
			return msgTooLarge
		}
		return msgBadForm
	}
	preKey := 0 // bytes of text fields kept before the key was checked
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			return ""
		}
		if err != nil {
			return bad(err)
		}
		name := part.FormName()
		if part.FileName() != "" && (name == "name" || name == "nzbfile") {
			if !req.authed {
				return msgSabKeyRequired
			}
			data, err := io.ReadAll(part)
			if err != nil {
				return bad(err)
			}
			if req.file == nil {
				req.file = &uploadedFile{name: part.FileName(), data: data}
			}
			continue
		}
		if part.FileName() != "" || name == "" {
			continue
		}
		val, err := io.ReadAll(io.LimitReader(part, maxFieldBytes))
		if err != nil {
			return bad(err)
		}
		if !req.authed && name != "apikey" {
			// Fields before the key are kept up to maxPreKeyFieldBytes in
			// all, so a request without the key buffers little.
			preKey += len(val)
			if preKey > maxPreKeyFieldBytes {
				return msgSabKeyRequired
			}
		}
		if name == "apikey" && !req.authed {
			if msg := h.sabCheckKey(r.Context(), strings.TrimSpace(string(val))); msg != "" {
				return msg
			}
			req.authed = true
			continue
		}
		req.setDefault(name, string(val))
	}
}

// getSabnzbdSettings serves GET /api/settings/sabnzbd: SabnzbdSettings
// ({"apiKey"}, docs/api.md), the key created on first use.
func (h *handlers) getSabnzbdSettings(w http.ResponseWriter, r *http.Request) {
	key, err := h.deps.Store.SabnzbdKey(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, sabnzbdSettingsDTO{APIKey: key})
}

// regenerateSabnzbdKey serves POST /api/settings/sabnzbd/key: a new
// SABnzbd key, answered as SabnzbdSettings.
func (h *handlers) regenerateSabnzbdKey(w http.ResponseWriter, r *http.Request) {
	key, err := h.deps.Store.RegenerateSabnzbdKey(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, sabnzbdSettingsDTO{APIKey: key})
}

// sabGetConfig answers mode=get_config (docs/specs/sabnzbd.md).
func (h *handlers) sabGetConfig(w http.ResponseWriter, r *http.Request) {
	paths, err := h.deps.Engine.PathsInEffect(r.Context())
	if err != nil {
		h.sabInternal(w, r, fmt.Errorf("read paths: %w", err))
		return
	}
	cats, err := h.deps.Store.ListCategories(r.Context())
	if err != nil {
		h.sabInternal(w, r, fmt.Errorf("list categories: %w", err))
		return
	}
	out := sabnzbdConfigDTO{Config: sabnzbdConfigBodyDTO{
		Misc: sabnzbdMiscDTO{
			CompleteDir:            paths.Completed,
			HistoryRetentionOption: "all",
			HistoryRetentionNumber: 1,
		},
		Categories: make([]sabnzbdCategoryDTO, 0, len(cats)),
		Sorters:    []struct{}{},
	}}
	for _, c := range cats {
		d := sabnzbdCategoryDTO{Name: sabnzbdCategoryName(c), Dir: c.Folder, Priority: -100, Script: "Default"}
		if c.IsDefault {
			d.PP, d.Script = "3", "None"
		}
		out.Config.Categories = append(out.Config.Categories, d)
	}
	writeJSON(w, http.StatusOK, out)
}

// sabAddFile answers mode=addfile: the uploaded NZB is named after its file
// (or nzbname), which wins over the NZB's own name.
func (h *handlers) sabAddFile(w http.ResponseWriter, r *http.Request, req *sabRequest) {
	cat, paused, msg := h.sabAddParams(r.Context(), req)
	if msg != "" {
		sabFailed(w, msg)
		return
	}
	if req.file == nil {
		sabFailed(w, msgNoUpload)
		return
	}
	fileName := nzbName(req.file.name)
	name := nzbName(req.get("nzbname"))
	if name == "" {
		name = fileName
	}
	item := h.addRequest(r.Context(), req.file.name, engine.AddRequest{
		Name:     name,
		FileName: fileName,
		Data:     req.file.data,
		Category: cat.Name,
		Paused:   paused,
		Source:   store.SourceUpload,
	})
	sabAdded(w, item)
}

// sabAddURL answers mode=addurl: name is the NZB URL, fetched as in
// POST /api/nzb with a URL.
func (h *handlers) sabAddURL(w http.ResponseWriter, r *http.Request, req *sabRequest) {
	ctx := r.Context()
	cat, paused, msg := h.sabAddParams(ctx, req)
	if msg != "" {
		sabFailed(w, msg)
		return
	}
	u, err := url.Parse(req.get("name"))
	// The parse error would quote the URL, so it is not passed on.
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		sabFailed(w, msgBadURL)
		return
	}
	fallback := urlName(u)
	data, header, failure := h.fetch(ctx, u)
	if failure != "" {
		sabFailed(w, failure)
		return
	}
	fileName := fallback
	if n := dispositionName(header.Get("Content-Disposition")); n != "" {
		fileName = n
	}
	item := h.addRequest(ctx, fallback, engine.AddRequest{
		Name:     nzbName(req.get("nzbname")),
		FileName: fileName,
		Data:     data,
		Category: cat.Name,
		Paused:   paused,
		Source:   store.SourceURL,
	})
	sabAdded(w, item)
}

// sabAddParams reads cat and priority of an add call. A non-empty msg is
// the error to answer with.
func (h *handlers) sabAddParams(ctx context.Context, req *sabRequest) (cat store.Category, paused bool, msg string) {
	if p := req.get("priority"); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil {
			return store.Category{}, false, "priority must be a whole number."
		}
		paused = n == sabPausedPriority
	}
	name := req.get("cat")
	var err error
	switch strings.ToLower(name) {
	case "", "*", "default", "none":
		cat, err = h.deps.Store.DefaultCategory(ctx)
	default:
		// Resolved here, not by the store: its NOCASE collation folds ASCII
		// only, while the labels the API shows use Unicode lower-casing.
		var cats []store.Category
		cats, err = h.deps.Store.ListCategories(ctx)
		if err != nil {
			break
		}
		found := false
		for _, c := range cats {
			if !c.IsDefault && sabnzbdCategoryName(c) == strings.ToLower(name) {
				cat, found = c, true
				break
			}
		}
		if !found {
			return store.Category{}, false, fmt.Sprintf("Unknown category %s. Create it in Downstream under Settings, Categories.", name)
		}
	}
	if err != nil {
		h.log.ErrorContext(ctx, "sabnzbd: look up category", "error", err)
		return store.Category{}, false, msgInternal
	}
	return cat, paused, ""
}

// sabAdded answers an add call from the item addRequest returned.
func sabAdded(w http.ResponseWriter, item addNZBItemDTO) {
	if item.Error != nil || item.JobID == nil {
		msg := msgAddFail
		if item.Error != nil {
			msg = *item.Error
		}
		sabFailed(w, msg)
		return
	}
	writeJSON(w, http.StatusOK, sabnzbdIDsDTO{Status: true, NzoIDs: []string{*item.JobID}})
}

// sabCategories maps the category names of the SABnzbd API (lower case, "*"
// for Default) to what Downstream stores.
type sabCategories struct {
	// filter holds the lower-case names asked for; empty means all.
	filter map[string]bool
	// defaultName is the name of the Default category.
	defaultName string
	// stored maps an API label to the stored category name.
	stored map[string]string
}

func (h *handlers) sabCategoryFilter(ctx context.Context, req *sabRequest) (sabCategories, error) {
	def, err := h.deps.Store.DefaultCategory(ctx)
	if err != nil {
		return sabCategories{}, fmt.Errorf("default category: %w", err)
	}
	cats, err := h.deps.Store.ListCategories(ctx)
	if err != nil {
		return sabCategories{}, fmt.Errorf("list categories: %w", err)
	}
	c := sabCategories{filter: map[string]bool{}, defaultName: def.Name, stored: map[string]string{}}
	for _, cat := range cats {
		c.stored[sabnzbdCategoryName(cat)] = cat.Name
	}
	for _, part := range strings.Split(req.vals.Get("category"), ",") {
		if part = strings.ToLower(strings.TrimSpace(part)); part != "" {
			c.filter[part] = true
		}
	}
	return c, nil
}

// label is the name the API shows for a stored category name.
func (c sabCategories) label(name string) string {
	if strings.EqualFold(name, c.defaultName) {
		return "*"
	}
	return strings.ToLower(name)
}

func (c sabCategories) matches(name string) bool {
	return len(c.filter) == 0 || c.filter[c.label(name)]
}

// names are the stored category names to filter the history by.
func (c sabCategories) names() []string {
	var out []string
	for f := range c.filter {
		if f == "*" {
			f = c.defaultName
		} else if n, ok := c.stored[f]; ok {
			f = n
		}
		out = append(out, f)
	}
	return out
}

// sabPage reads start and limit; anything that is not a positive whole
// number counts as 0 (from the start, everything).
func sabPage(req *sabRequest) (start, limit int) {
	start, _ = strconv.Atoi(req.get("start"))
	limit, _ = strconv.Atoi(req.get("limit"))
	return max(start, 0), max(limit, 0)
}

// sabQueue answers mode=queue: the list, or name=delete.
func (h *handlers) sabQueue(w http.ResponseWriter, r *http.Request, req *sabRequest) {
	switch req.get("name") {
	case "":
		h.sabQueueList(w, r, req)
	case "delete":
		h.sabQueueDelete(w, r, req)
	default:
		sabFailed(w, sabMsgNotImplemented)
	}
}

func (h *handlers) sabQueueList(w http.ResponseWriter, r *http.Request, req *sabRequest) {
	cats, err := h.sabCategoryFilter(r.Context(), req)
	if err != nil {
		h.sabInternal(w, r, err)
		return
	}
	q, err := h.deps.Engine.Queue(r.Context())
	if err != nil {
		h.sabInternal(w, r, fmt.Errorf("read queue: %w", err))
		return
	}
	start, limit := sabPage(req)
	slots := []sabnzbdQueueSlotDTO{}
	skipped := 0
	for i, j := range q.Jobs {
		if !cats.matches(j.Category) {
			continue
		}
		if skipped < start {
			skipped++
			continue
		}
		if limit > 0 && len(slots) >= limit {
			break
		}
		slots = append(slots, sabQueueSlot(i, j, cats.label(j.Category)))
	}
	writeJSON(w, http.StatusOK, sabnzbdQueueDTO{Queue: sabnzbdQueueBodyDTO{Paused: q.Paused, Slots: slots}})
}

func sabQueueSlot(index int, j engine.JobView, cat string) sabnzbdQueueSlotDTO {
	size := max(j.SizeBytes, 0)
	done := j.DoneBytes
	switch j.State {
	case store.StateVerifying, store.StateRepairing, store.StateExtracting, store.StateCleaning:
		// Post-processing starts when the download is over.
		done = size
	}
	done = min(max(done, 0), size)
	percentage := int64(0)
	if size > 0 {
		percentage = done * 100 / size
	}
	var eta *time.Duration
	if j.State == store.StateDownloading {
		eta = j.ETA
	}
	const mib = 1 << 20
	return sabnzbdQueueSlotDTO{
		NzoID:      j.ID,
		Filename:   j.Name,
		Cat:        cat,
		MB:         fmt.Sprintf("%.2f", float64(size)/mib),
		MBLeft:     fmt.Sprintf("%.2f", float64(size-done)/mib),
		Percentage: strconv.FormatInt(percentage, 10),
		Index:      index,
		Status:     sabnzbdStatus(j.State),
		TimeLeft:   sabnzbdTimeLeft(eta),
		Priority:   "Normal",
	}
}

// sabIDList splits the value parameter into job ids.
func sabIDList(req *sabRequest) []string {
	var ids []string
	for _, id := range strings.Split(req.vals.Get("value"), ",") {
		if id = strings.TrimSpace(id); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

// sabQueueDelete removes jobs from the queue. Ids that are not in it are
// skipped; the answer lists the ones removed.
func (h *handlers) sabQueueDelete(w http.ResponseWriter, r *http.Request, req *sabRequest) {
	deleteFiles := req.get("del_files") == "1"
	removed := []string{}
	for _, id := range sabIDList(req) {
		err := h.deps.Engine.DeleteJob(r.Context(), id, deleteFiles)
		switch {
		case err == nil:
			removed = append(removed, id)
		case errors.Is(err, engine.ErrNotFound), errors.Is(err, engine.ErrInvalidState):
		case deleteFiles && h.jobRemoved(r.Context(), id):
			// DeleteJob removes the job first and its files after; only the
			// second step failed.
			h.log.WarnContext(r.Context(), "sabnzbd: job removed, its files were not", "job", id, "error", err)
			removed = append(removed, id)
		default:
			h.sabInternal(w, r, fmt.Errorf("delete job %s: %w", id, err))
			return
		}
	}
	writeJSON(w, http.StatusOK, sabnzbdIDsDTO{Status: true, NzoIDs: removed})
}

// jobRemoved reports whether the store no longer has the job.
func (h *handlers) jobRemoved(ctx context.Context, id string) bool {
	_, err := h.deps.Store.Job(ctx, id)
	return errors.Is(err, store.ErrNotFound)
}

// sabHistory answers mode=history: the list, or name=delete.
func (h *handlers) sabHistory(w http.ResponseWriter, r *http.Request, req *sabRequest) {
	switch req.get("name") {
	case "":
		h.sabHistoryList(w, r, req)
	case "delete":
		h.sabHistoryDelete(w, r, req)
	default:
		sabFailed(w, sabMsgNotImplemented)
	}
}

func (h *handlers) sabHistoryList(w http.ResponseWriter, r *http.Request, req *sabRequest) {
	cats, err := h.sabCategoryFilter(r.Context(), req)
	if err != nil {
		h.sabInternal(w, r, err)
		return
	}
	start, limit := sabPage(req)
	entries, err := h.deps.Store.SabnzbdHistory(r.Context(), store.SabnzbdHistoryFilter{
		Categories: cats.names(), Offset: start, Limit: limit,
	})
	if err != nil {
		h.sabInternal(w, r, err)
		return
	}
	slots := make([]sabnzbdHistorySlotDTO, 0, len(entries))
	for _, e := range entries {
		s := sabnzbdHistorySlotDTO{
			NzoID:        e.JobID,
			Name:         e.Name,
			Category:     cats.label(e.Category),
			Bytes:        e.SizeBytes,
			DownloadTime: int64(e.Duration / time.Second),
			Status:       sabnzbdStatus(e.Status),
			FailMessage:  e.FailureReason,
		}
		if e.Status == store.StateCompleted {
			s.Storage = e.OutputPath
		}
		slots = append(slots, s)
	}
	writeJSON(w, http.StatusOK, sabnzbdHistoryDTO{History: sabnzbdHistoryBodyDTO{Slots: slots}})
}

// sabHistoryDelete archives finished jobs, never deleting an entry
// (docs/specs/sabnzbd.md). With del_files=1 the incomplete folder of a
// failed job goes, and the store forgets its downloaded data. Unknown ids
// and ids still in the queue are skipped.
func (h *handlers) sabHistoryDelete(w http.ResponseWriter, r *http.Request, req *sabRequest) {
	deleteFiles := req.get("del_files") == "1"
	h.historyMu.Lock()
	defer h.historyMu.Unlock()
	removed := []string{}
	for _, id := range sabIDList(req) {
		ok, err := h.sabArchive(r, id, deleteFiles)
		if err != nil {
			h.sabInternal(w, r, fmt.Errorf("archive history of job %s: %w", id, err))
			return
		}
		if ok {
			removed = append(removed, id)
		}
	}
	writeJSON(w, http.StatusOK, sabnzbdIDsDTO{Status: true, NzoIDs: removed})
}

// sabArchive archives one history entry; ok is false when there is nothing
// to archive for id. The caller holds historyMu.
func (h *handlers) sabArchive(r *http.Request, id string, deleteFiles bool) (ok bool, err error) {
	ctx := r.Context()
	gone := func(err error) bool {
		return errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrConflict)
	}
	job, err := h.deps.Store.Job(ctx, id)
	if gone(err) || (err == nil && job.Position >= 0) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read job: %w", err)
	}
	entry, err := h.deps.Store.HistoryEntry(ctx, id)
	if gone(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read history entry: %w", err)
	}
	if deleteFiles && entry.Status == store.StateFailed {
		// Bits first: stale done bits for deleted files would let a retry
		// skip the download. Clearing them early only costs a re-download.
		if err := h.deps.Store.ForgetDownload(ctx, id); err != nil && !gone(err) {
			return false, fmt.Errorf("forget download: %w", err)
		}
		if err := h.removeJobFiles(r, entry, job); err != nil {
			return false, err
		}
	}
	if err := h.deps.Store.ArchiveHistory(ctx, id, time.Now()); err != nil {
		if gone(err) {
			return false, nil
		}
		return false, fmt.Errorf("archive: %w", err)
	}
	return true, nil
}

// sabnzbdStatus maps a job state to the status of a SABnzbd queue or
// history slot (docs/specs/sabnzbd.md, the mapping table under
// "mode=queue"; completed and failed map to Completed and Failed). It
// returns only names of Sonarr's SabnzbdDownloadStatus; an unknown state
// gives "Queued".
func sabnzbdStatus(s store.JobState) string {
	switch s {
	case store.StatePaused:
		return "Paused"
	case store.StateDownloading:
		return "Downloading"
	case store.StateVerifying:
		return "Verifying"
	case store.StateRepairing:
		return "Repairing"
	case store.StateExtracting:
		return "Extracting"
	case store.StateCleaning:
		return "Moving"
	case store.StateCompleted:
		return "Completed"
	case store.StateFailed:
		return "Failed"
	default:
		return "Queued"
	}
}

// sabnzbdTimeLeft formats an ETA as SABnzbd's timeleft: "H:MM:SS" below a
// day, "D:HH:MM:SS" from one day on, "0:00:00" for nil or a negative
// duration. Seconds are truncated.
func sabnzbdTimeLeft(eta *time.Duration) string {
	if eta == nil || *eta < 0 {
		return "0:00:00"
	}
	total := int64(*eta / time.Second)
	days, hours, minutes, seconds := total/86400, total/3600%24, total/60%60, total%60
	if days > 0 {
		return fmt.Sprintf("%d:%02d:%02d:%02d", days, hours, minutes, seconds)
	}
	return fmt.Sprintf("%d:%02d:%02d", hours, minutes, seconds)
}

// sabnzbdCategoryName is the name the SABnzbd API shows for a category:
// "*" for the Default category, otherwise the name in lower case.
func sabnzbdCategoryName(c store.Category) string {
	if c.IsDefault {
		return "*"
	}
	return strings.ToLower(c.Name)
}

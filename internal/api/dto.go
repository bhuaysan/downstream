package api

// Wire types of docs/api.md. They mirror web/src/api/types.ts on the D1
// branch; change docs/api.md, types.ts and these types together. Field
// names are camelCase, sizes bytes, speeds bytes per second, durations
// seconds, timestamps RFC 3339 strings in UTC. Optional values that the UI
// reads as null are pointers without omitempty, so they encode as null.

// jobDTO is Job. kind mapping and state values as in docs/api.md.
type jobDTO struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Category        string   `json:"category"`
	State           string   `json:"state"`
	Position        int      `json:"position"`
	SizeBytes       int64    `json:"sizeBytes"`
	DoneBytes       int64    `json:"doneBytes"`
	Speed           int64    `json:"speed"`
	ETASeconds      *int64   `json:"etaSeconds"`
	StageProgress   *float64 `json:"stageProgress"`
	MissingArticles int      `json:"missingArticles"`
	TotalArticles   int      `json:"totalArticles"`
	Source          string   `json:"source"`
	AddedAt         string   `json:"addedAt"`
	PausedReason    *string  `json:"pausedReason"`
}

// queueSnapshotDTO is QueueSnapshot: jobs sorted by position.
type queueSnapshotDTO struct {
	Jobs   []jobDTO `json:"jobs"`
	Paused bool     `json:"paused"`
	// Seq is the number of the last event the snapshot reflects.
	Seq uint64 `json:"seq"`
}

// jobFileDTO is JobFile. Kind is "data", "par2" (par2 index) or
// "par2-recovery" (par2 volume), mapped from nzb.Kind.
type jobFileDTO struct {
	Name      string `json:"name"`
	SizeBytes int64  `json:"sizeBytes"`
	DoneBytes int64  `json:"doneBytes"`
	Kind      string `json:"kind"`
	HeldBack  bool   `json:"heldBack"`
}

// serverUsageDTO is ServerUsage.
type serverUsageDTO struct {
	ServerID   string `json:"serverId"`
	ServerName string `json:"serverName"`
	Articles   int    `json:"articles"`
	Bytes      int64  `json:"bytes"`
}

// stageTimingDTO is StageTiming; DurationSeconds is null only while the
// stage runs. The terminal stage (completed, failed) has 0.
type stageTimingDTO struct {
	Stage           string   `json:"stage"`
	StartedAt       string   `json:"startedAt"`
	DurationSeconds *float64 `json:"durationSeconds"`
}

// stageLogEntryDTO is StageLogEntry.
type stageLogEntryDTO struct {
	At      string `json:"at"`
	Stage   string `json:"stage"`
	Level   string `json:"level"`
	Message string `json:"message"`
}

// jobDetailDTO is JobDetail. Empty strings encode as null.
type jobDetailDTO struct {
	Job           jobDTO             `json:"job"`
	Files         []jobFileDTO       `json:"files"`
	Servers       []serverUsageDTO   `json:"servers"`
	Stages        []stageTimingDTO   `json:"stages"`
	Log           []stageLogEntryDTO `json:"log"`
	OutputPath    *string            `json:"outputPath"`
	FailureReason *string            `json:"failureReason"`
	FailureOutput *string            `json:"failureOutput"`
	RetryStages   []string           `json:"retryStages"`
}

// statusWarningDTO is StatusWarning; SubjectID is the server id for
// server warnings, the job id for job-paused, else null.
type statusWarningDTO struct {
	Kind      string  `json:"kind"`
	Message   string  `json:"message"`
	SubjectID *string `json:"subjectId"`
}

// statusDTO is Status. SpeedLimit is null when there is no limit,
// FreeBytes null when unknown, CurrentStage null when the queue is empty.
type statusDTO struct {
	Speed          int64              `json:"speed"`
	Paused         bool               `json:"paused"`
	SpeedLimit     *int64             `json:"speedLimit"`
	JobsActive     int                `json:"jobsActive"`
	QueueLeftBytes int64              `json:"queueLeftBytes"`
	ETASeconds     *int64             `json:"etaSeconds"`
	CurrentStage   *string            `json:"currentStage"`
	DownloadPath   string             `json:"downloadPath"`
	FreeBytes      *int64             `json:"freeBytes"`
	Warnings       []statusWarningDTO `json:"warnings"`
	SpeedHistory   []int64            `json:"speedHistory"`
}

// addNZBItemDTO is one entry of AddNzbResult.items: either JobID or Error
// is set, the other is null.
type addNZBItemDTO struct {
	Name  string  `json:"name"`
	JobID *string `json:"jobId"`
	Error *string `json:"error"`
}

// addNZBResultDTO is AddNzbResult.
type addNZBResultDTO struct {
	Items []addNZBItemDTO `json:"items"`
}

// addNZBURLRequest is the JSON form of POST /api/nzb.
type addNZBURLRequest struct {
	URL      string `json:"url"`
	Category string `json:"category"`
	Paused   bool   `json:"paused"`
}

// patchQueueRequest is the body of PATCH /api/queue.
type patchQueueRequest struct {
	Paused *bool `json:"paused"`
}

// patchJobRequest is the body of PATCH /api/queue/{id}; absent fields are
// left unchanged.
type patchJobRequest struct {
	Paused   *bool   `json:"paused"`
	Position *int    `json:"position"`
	Category *string `json:"category"`
}

// downloadSettingsDTO is DownloadSettings: SpeedLimit null means no limit
// (stored as 0).
type downloadSettingsDTO struct {
	SpeedLimit          *int64 `json:"speedLimit"`
	CleanupAfterSuccess bool   `json:"cleanupAfterSuccess"`
}

// serverDTO is Server. The password is never returned; HasPassword says
// whether one is stored. Status is "disabled" for a disabled server,
// otherwise the stored status.
type serverDTO struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Host         string  `json:"host"`
	Port         int     `json:"port"`
	TLS          bool    `json:"tls"`
	Username     string  `json:"username"`
	HasPassword  bool    `json:"hasPassword"`
	Connections  int     `json:"connections"`
	Priority     int     `json:"priority"`
	Enabled      bool    `json:"enabled"`
	Status       string  `json:"status"`
	LastTestedAt *string `json:"lastTestedAt"`
	// QuotaBytes is the block size, 0 for no block (M12).
	QuotaBytes     int64                `json:"quotaBytes"`
	QuotaUsedBytes int64                `json:"quotaUsedBytes"`
	Usage          serverUsageTotalsDTO `json:"usage"`
}

// serverUsageTotalsDTO is ServerUsageTotals: article bytes received from a
// server today, this month and in total.
type serverUsageTotalsDTO struct {
	TodayBytes int64 `json:"todayBytes"`
	MonthBytes int64 `json:"monthBytes"`
	TotalBytes int64 `json:"totalBytes"`
}

// serverInputDTO is ServerInput. Password, QuotaBytes and QuotaUsedBytes
// absent (nil) keep the stored value on update; the quota fields mean 0 on
// create.
type serverInputDTO struct {
	Name           string  `json:"name"`
	Host           string  `json:"host"`
	Port           int     `json:"port"`
	TLS            bool    `json:"tls"`
	Username       string  `json:"username"`
	Password       *string `json:"password"`
	Connections    int     `json:"connections"`
	Priority       int     `json:"priority"`
	Enabled        bool    `json:"enabled"`
	QuotaBytes     *int64  `json:"quotaBytes"`
	QuotaUsedBytes *int64  `json:"quotaUsedBytes"`
}

// serverTestResultDTO is ServerTestResult. Error is one of "unreachable",
// "tls", "login-rejected", "too-many-connections", or null when OK.
// Connections is the number of connections that opened (1 up to the
// configured count) when OK, else null.
type serverTestResultDTO struct {
	OK          bool    `json:"ok"`
	Connections *int    `json:"connections"`
	Error       *string `json:"error"`
	Message     string  `json:"message"`
}

// historyItemDTO is HistoryItem, sent with the history.added event.
// Status is "completed" or "failed"; FailedStage is null when completed.
type historyItemDTO struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Category        string   `json:"category"`
	Status          string   `json:"status"`
	SizeBytes       int64    `json:"sizeBytes"`
	FinishedAt      string   `json:"finishedAt"`
	DurationSeconds float64  `json:"durationSeconds"`
	OutputPath      *string  `json:"outputPath"`
	FailureReason   *string  `json:"failureReason"`
	FailedStage     *string  `json:"failedStage"`
	RetryStages     []string `json:"retryStages"`
}

// historyPageDTO is HistoryPage. NextCursor is null on the last page.
type historyPageDTO struct {
	Items       []historyItemDTO `json:"items"`
	NextCursor  *string          `json:"nextCursor"`
	FailedCount int              `json:"failedCount"`
}

// categoryDTO is Category. IndexerCategories encodes as [] when empty.
type categoryDTO struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	Folder            string `json:"folder"`
	IndexerCategories []int  `json:"indexerCategories"`
	PostProcess       bool   `json:"postProcess"`
	IsDefault         bool   `json:"isDefault"`
}

// categoryInputDTO is CategoryInput.
type categoryInputDTO struct {
	Name              string `json:"name"`
	Folder            string `json:"folder"`
	IndexerCategories []int  `json:"indexerCategories"`
	PostProcess       bool   `json:"postProcess"`
}

// toolStatusDTO is ToolStatus; path, version and message are null when
// empty.
type toolStatusDTO struct {
	Name      string  `json:"name"`
	Available bool    `json:"available"`
	Path      *string `json:"path"`
	Version   *string `json:"version"`
	Message   *string `json:"message"`
}

// retryInputDTO is the body of POST /api/history/{id}/retry.
type retryInputDTO struct {
	Stage string `json:"stage"`
}

// indexerDTO is Indexer. The API key is never returned; HasAPIKey says
// whether one is stored. Status is "disabled" for a disabled indexer,
// otherwise the stored status. LastSearchAt is null before the first
// answered search.
type indexerDTO struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	URL          string  `json:"url"`
	HasAPIKey    bool    `json:"hasApiKey"`
	Enabled      bool    `json:"enabled"`
	Status       string  `json:"status"`
	LastSearchAt *string `json:"lastSearchAt"`
}

// indexerInputDTO is IndexerInput. APIKey absent (nil) keeps the stored
// key on update.
type indexerInputDTO struct {
	Name    string  `json:"name"`
	URL     string  `json:"url"`
	APIKey  *string `json:"apiKey"`
	Enabled bool    `json:"enabled"`
}

// indexerCapsDTO is IndexerCaps. SearchTypes lists "search", "tv-search"
// and "movie-search" in that order, as far as available; both slices
// encode as [] when empty.
type indexerCapsDTO struct {
	SearchTypes []string             `json:"searchTypes"`
	Categories  []indexerCategoryDTO `json:"categories"`
}

// indexerCategoryDTO is one top-level category of IndexerCaps;
// Subcategories encodes as [] when empty.
type indexerCategoryDTO struct {
	ID            int                     `json:"id"`
	Name          string                  `json:"name"`
	Subcategories []indexerSubcategoryDTO `json:"subcategories"`
}

// indexerSubcategoryDTO is a subcategory of IndexerCaps.
type indexerSubcategoryDTO struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// indexerTestResultDTO is IndexerTestResult. Error is "unreachable",
// "key-rejected" or "not-newznab", null when OK; Caps is set only when OK.
type indexerTestResultDTO struct {
	OK      bool            `json:"ok"`
	Error   *string         `json:"error"`
	Message string          `json:"message"`
	Caps    *indexerCapsDTO `json:"caps"`
}

// searchRequestDTO is the body of POST /api/search. An empty sort means
// relevance.
type searchRequestDTO struct {
	Query string `json:"query"`
	Sort  string `json:"sort"`
}

// grabRequestDTO is GrabRequest. An empty category means the result's
// suggested category.
type grabRequestDTO struct {
	ResultID string `json:"resultId"`
	Category string `json:"category"`
	Paused   bool   `json:"paused"`
}

// searchSnapshotDTO is SearchSnapshot. All slices encode as [].
type searchSnapshotDTO struct {
	ID       string                   `json:"id"`
	Query    string                   `json:"query"`
	Sort     string                   `json:"sort"`
	Running  bool                     `json:"running"`
	Revision int64                    `json:"revision"`
	Indexers []indexerSearchStatusDTO `json:"indexers"`
	Results  []searchResultDTO        `json:"results"`
	Facets   []facetDTO               `json:"facets"`
	Problems []queryProblemDTO        `json:"problems"`
}

// indexerSearchStatusDTO is IndexerSearchStatus. Error is null when
// empty; DurationMs is null while searching.
type indexerSearchStatusDTO struct {
	IndexerID   string  `json:"indexerId"`
	IndexerName string  `json:"indexerName"`
	State       string  `json:"state"`
	ResultCount int     `json:"resultCount"`
	Error       *string `json:"error"`
	DurationMs  *int64  `json:"durationMs"`
}

// searchResultDTO is SearchResult. PublishedAt is the earliest post date,
// null when no source has a date.
type searchResultDTO struct {
	ID                string             `json:"id"`
	Title             string             `json:"title"`
	SizeBytes         int64              `json:"sizeBytes"`
	PublishedAt       *string            `json:"publishedAt"`
	Sources           []releaseSourceDTO `json:"sources"`
	Info              releaseInfoDTO     `json:"info"`
	SuggestedCategory string             `json:"suggestedCategory"`
	AlreadyDownloaded bool               `json:"alreadyDownloaded"`
	InQueue           bool               `json:"inQueue"`
}

// releaseSourceDTO is ReleaseSource. Grabs is null when unknown (-1),
// DetailsURL null when empty, PublishedAt null when the indexer sent no
// date, Category the source's category name.
type releaseSourceDTO struct {
	IndexerID   string  `json:"indexerId"`
	IndexerName string  `json:"indexerName"`
	Grabs       *int    `json:"grabs"`
	PublishedAt *string `json:"publishedAt"`
	DetailsURL  *string `json:"detailsUrl"`
	Category    string  `json:"category"`
}

// releaseInfoDTO is ReleaseInfo. Unset fields are null: empty strings,
// season and episode -1, year 0. HDR and Audio are the values joined with
// a space ("DV HDR10").
type releaseInfoDTO struct {
	Resolution *string `json:"resolution"`
	Source     *string `json:"source"`
	Codec      *string `json:"codec"`
	HDR        *string `json:"hdr"`
	Audio      *string `json:"audio"`
	Group      *string `json:"group"`
	Season     *int    `json:"season"`
	Episode    *int    `json:"episode"`
	Year       *int    `json:"year"`
}

// facetDTO is Facet; Values encodes as [].
type facetDTO struct {
	Key    string          `json:"key"`
	Label  string          `json:"label"`
	Values []facetValueDTO `json:"values"`
}

// facetValueDTO is FacetValue.
type facetValueDTO struct {
	Value    string `json:"value"`
	Count    int    `json:"count"`
	Operator string `json:"operator"`
}

// queryProblemDTO is QueryProblem: offsets in UTF-16 code units.
type queryProblemDTO struct {
	Start   int    `json:"start"`
	End     int    `json:"end"`
	Message string `json:"message"`
}

// recentSearchDTO is RecentSearch.
type recentSearchDTO struct {
	Query string `json:"query"`
	At    string `json:"at"`
}

// savedSearchDTO is SavedSearch. Nothing creates one yet, so GET
// /api/search/saved always returns [].
type savedSearchDTO struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Query string `json:"query"`
}

// Wire types shared by the real and the mock API client. These mirror
// docs/api.md; change both together. Sizes are bytes, speeds bytes per
// second, durations seconds, timestamps RFC 3339 strings.

export type JobState =
  | 'queued'
  | 'downloading'
  | 'verifying'
  | 'repairing'
  | 'extracting'
  | 'cleaning'
  | 'completed'
  | 'failed'
  | 'paused'

/** Where a job came from. */
export type JobSource = 'search' | 'upload' | 'url' | 'watch'

export interface Job {
  id: string
  name: string
  category: string
  state: JobState
  /** Position in the queue, 0 = next. */
  position: number
  sizeBytes: number
  doneBytes: number
  /** Bytes per second; 0 when not downloading. */
  speed: number
  /** Seconds left for this job, null when unknown. */
  etaSeconds: number | null
  /** Progress of the current post-processing stage, 0 to 1, null when downloading. */
  stageProgress: number | null
  /** Articles that no server had. */
  missingArticles: number
  totalArticles: number
  source: JobSource
  addedAt: string
  /**
   * Why the engine paused this job on its own (its files changed on disk);
   * null for a job the user paused or one that is not paused.
   */
  pausedReason: string | null
}

export interface QueueSnapshot {
  jobs: Job[]
  paused: boolean
  /**
   * The `seq` of the last queue event this snapshot already reflects. A
   * snapshot older than an event the UI has applied is dropped.
   */
  seq: number
}

export interface JobFile {
  name: string
  sizeBytes: number
  doneBytes: number
  /** par2 recovery volumes are held back until a repair needs them. */
  kind: 'data' | 'par2' | 'par2-recovery'
  heldBack: boolean
}

export interface ServerUsage {
  serverId: string
  serverName: string
  articles: number
  bytes: number
}

export interface StageLogEntry {
  at: string
  stage: JobState
  level: 'info' | 'warn' | 'error'
  message: string
}

export interface StageTiming {
  stage: JobState
  startedAt: string
  durationSeconds: number | null
}

export interface JobDetail {
  job: Job
  files: JobFile[]
  servers: ServerUsage[]
  stages: StageTiming[]
  log: StageLogEntry[]
  /** Set once the job has finished. */
  outputPath: string | null
  /** Plain-language reason, set when the job failed. */
  failureReason: string | null
  /** Raw tool output for a failed stage, shown collapsed. */
  failureOutput: string | null
  /** Retries that can help, in order; empty unless the job failed. */
  retryStages: RetryStage[]
}

/** Where a retry restarts (POST /api/history/{id}/retry). */
export type RetryStage = 'download' | 'repair' | 'extract'

export interface HistoryItem {
  id: string
  name: string
  category: string
  status: 'completed' | 'failed'
  sizeBytes: number
  finishedAt: string
  durationSeconds: number
  outputPath: string | null
  failureReason: string | null
  failedStage: JobState | null
  /** Retries that can help, in order; empty for completed jobs. */
  retryStages: RetryStage[]
}

export interface HistoryQuery {
  status?: 'completed' | 'failed'
  category?: string
  text?: string
  cursor?: string
  limit?: number
}

export interface HistoryPage {
  items: HistoryItem[]
  nextCursor: string | null
  failedCount: number
}

// --- Search ---------------------------------------------------------------

export type IndexerSearchState = 'searching' | 'done' | 'failed' | 'timeout'

export interface IndexerSearchStatus {
  indexerId: string
  indexerName: string
  state: IndexerSearchState
  resultCount: number
  /** Plain-language error for failed or timed-out indexers. */
  error: string | null
  durationMs: number | null
}

export interface ReleaseSource {
  indexerId: string
  indexerName: string
  grabs: number | null
  /** Null when the indexer sent no date. */
  publishedAt: string | null
  detailsUrl: string | null
  category: string
}

/** Attributes parsed from the release name. */
export interface ReleaseInfo {
  resolution: string | null
  source: string | null
  codec: string | null
  hdr: string | null
  audio: string | null
  group: string | null
  season: number | null
  episode: number | null
  year: number | null
}

export interface SearchResult {
  /** Stable id for grabbing; covers all deduplicated sources. */
  id: string
  title: string
  sizeBytes: number
  /** Earliest post date of the sources; null when none has one. */
  publishedAt: string | null
  sources: ReleaseSource[]
  info: ReleaseInfo
  /** Category Downstream would grab into by default. */
  suggestedCategory: string
  alreadyDownloaded: boolean
  inQueue: boolean
}

export interface FacetValue {
  value: string
  count: number
  /** Query operator text that selecting this value adds, e.g. "res:1080p". */
  operator: string
}

export interface Facet {
  key:
    | 'category'
    | 'resolution'
    | 'source'
    | 'codec'
    | 'hdr'
    | 'audio'
    | 'group'
    | 'indexer'
    | 'size'
    | 'age'
  label: string
  values: FacetValue[]
}

export interface QueryProblem {
  /** Character offsets in the query text. */
  start: number
  end: number
  message: string
}

export type SearchSort = 'relevance' | 'age' | 'size' | 'grabs'

export interface SearchSnapshot {
  id: string
  query: string
  sort: SearchSort
  /** True while at least one indexer is still searching. */
  running: boolean
  /**
   * Grows with every change to this search. The POST response and the
   * search.snapshot events can arrive in either order; the UI keeps the
   * snapshot with the higher revision.
   */
  revision: number
  indexers: IndexerSearchStatus[]
  results: SearchResult[]
  facets: Facet[]
  problems: QueryProblem[]
}

export interface GrabRequest {
  resultId: string
  category?: string
  paused?: boolean
}

export interface RecentSearch {
  query: string
  at: string
}

export interface SavedSearch {
  id: string
  name: string
  query: string
}

// --- Manual add -------------------------------------------------------------

export interface AddNzbRequest {
  /** Either files or a URL. */
  files?: File[]
  url?: string
  category?: string
  paused?: boolean
}

export interface AddNzbResult {
  /** One entry per file (or one for the URL). */
  items: { name: string; jobId: string | null; error: string | null }[]
}

// --- Settings ---------------------------------------------------------------

export interface Server {
  id: string
  name: string
  host: string
  port: number
  tls: boolean
  username: string
  /** Never returned by the API; write-only. */
  hasPassword: boolean
  connections: number
  priority: number
  enabled: boolean
  status: 'ok' | 'login-failed' | 'unreachable' | 'untested' | 'quota-used-up' | 'disabled'
  lastTestedAt: string | null
  /** Size of the prepaid block in bytes; 0 means no block. */
  quotaBytes: number
  /** Bytes used of the block: counted by Downstream, corrected by the owner. */
  quotaUsedBytes: number
  usage: ServerUsageTotals
}

/** Article bytes received from one server (docs/api.md, Settings). */
export interface ServerUsageTotals {
  /** Today in the daemon's local time zone. */
  todayBytes: number
  /** This calendar month in the daemon's local time zone. */
  monthBytes: number
  totalBytes: number
}

export interface ServerInput {
  name: string
  host: string
  port: number
  tls: boolean
  username: string
  /** Omit to keep the stored password. */
  password?: string
  connections: number
  priority: number
  enabled: boolean
  /** Omit to keep the stored block size (0 on create). */
  quotaBytes?: number
  /** Omit to keep the stored used amount (0 on create). */
  quotaUsedBytes?: number
}

export interface ServerTestResult {
  ok: boolean
  /** Connections that could be opened. */
  connections: number | null
  error: 'unreachable' | 'tls' | 'login-rejected' | 'too-many-connections' | null
  message: string
}

export interface Indexer {
  id: string
  name: string
  url: string
  /** Never returned; write-only. */
  hasApiKey: boolean
  enabled: boolean
  status: 'ok' | 'key-rejected' | 'unreachable' | 'untested' | 'disabled'
  lastSearchAt: string | null
}

export interface IndexerInput {
  name: string
  url: string
  /** Omit to keep the stored key. */
  apiKey?: string
  enabled: boolean
}

export interface IndexerCaps {
  searchTypes: ('search' | 'tv-search' | 'movie-search')[]
  categories: { id: number; name: string; subcategories: { id: number; name: string }[] }[]
}

export interface IndexerTestResult {
  ok: boolean
  error: 'unreachable' | 'key-rejected' | 'not-newznab' | null
  message: string
  caps: IndexerCaps | null
}

export interface Category {
  id: string
  name: string
  /** Folder under the completed path. */
  folder: string
  /** Newznab category ids that map to this category. */
  indexerCategories: number[]
  postProcess: boolean
  /** The Default category always exists and cannot be deleted. */
  isDefault: boolean
}

export type CategoryInput = Omit<Category, 'id' | 'isDefault'>

export interface PathInfo {
  path: string
  freeBytes: number | null
  writable: boolean
}

export interface Paths {
  incomplete: PathInfo
  completed: PathInfo
  watch: PathInfo | null
}

export interface PathsInput {
  incomplete: string
  completed: string
  watch: string | null
}

export interface DownloadSettings {
  /** Bytes per second; null = no limit. */
  speedLimit: number | null
  /** Delete par2 files and archives after a successful unpack. */
  cleanupAfterSuccess: boolean
}

/** The key the *arr apps use on the SABnzbd-compatible API. It opens nothing else. */
export interface SabnzbdSettings {
  apiKey: string
}

/** What the login screen must show before anyone is logged in (GET /api/auth). */
export type AuthMode = 'password' | 'apikey' | 'off' | 'setup'

export interface AuthInfo {
  mode: AuthMode
}

/** What the login page sends: a user name and password, or the API key. */
export type LoginCredentials = { username: string; password: string } | { apiKey: string }

/** Write-only: the password is never returned. An empty password keeps the stored one. */
export interface LoginInput {
  mode: 'password' | 'off'
  username?: string
  password?: string
}

export interface LoginSettings {
  mode: 'password' | 'off' | 'apikey'
  /** Empty unless the mode is `password`. */
  username: string
}

/** An external post-processing tool as the daemon found it at startup. */
export interface ToolStatus {
  name: 'par2' | 'unrar' | '7z'
  available: boolean
  /** Resolved binary, null when not found. */
  path: string | null
  /** First line of the version output, null when not available. */
  version: string | null
  /** What is wrong and which stage is disabled; null when available. */
  message: string | null
}

// --- Status and events -------------------------------------------------------

export type WarningKind =
  | 'no-server'
  | 'server-login-failed'
  | 'server-unreachable'
  | 'server-quota-low'
  | 'server-quota-used-up'
  | 'disk-low'
  | 'disk-full'
  | 'job-paused'

export interface StatusWarning {
  kind: WarningKind
  /** Plain-language text for the status bar. */
  message: string
  /** Server id for server warnings, job id for job-paused. */
  subjectId: string | null
}

export interface Status {
  speed: number
  paused: boolean
  speedLimit: number | null
  jobsActive: number
  queueLeftBytes: number
  etaSeconds: number | null
  /** Current stage of the job at the top of the queue, null when idle. */
  currentStage: JobState | null
  downloadPath: string
  freeBytes: number | null
  warnings: StatusWarning[]
  /** Speed samples for the last 60 seconds, oldest first, one per second. */
  speedHistory: number[]
}

/**
 * Queue events carry the daemon's event number, which grows with every event
 * of one daemon run (docs/api.md, Events).
 */
export interface Numbered {
  seq: number
}

/** Events on GET /api/events (SSE). The `type` is the SSE event name. */
export type ServerEvent =
  | { type: 'status'; data: Status }
  | { type: 'job.updated'; data: Job & Numbered }
  | { type: 'job.removed'; data: { id: string } & Numbered }
  | { type: 'queue.paused'; data: { paused: boolean } & Numbered }
  | { type: 'queue.changed'; data: Numbered }
  | { type: 'history.added'; data: HistoryItem }
  | { type: 'search.snapshot'; data: SearchSnapshot }

/** `connecting` until the event stream first opens; `reconnecting` after a drop. */
export type ConnectionState = 'connecting' | 'connected' | 'reconnecting' | 'offline'

// Statistics (docs/api.md, Statistics)

export type StatsRange = '7d' | '30d' | '90d' | '1y' | 'all'
export type StatsBucket = 'day' | 'week' | 'month'

export interface StatsTotals {
  lifetimeBytes: number
  rangeBytes: number
  jobsCompleted: number
  jobsFailed: number
  /** completed / (completed + failed); null with no jobs. */
  successRate: number | null
  /** Null when unknown. */
  avgSpeedBps: number | null
  articles: number
  missingArticles: number
}

export interface StatsSeriesPoint {
  /** First day of the bucket, YYYY-MM-DD. */
  bucket: string
  bytes: number
  byServer: { server: string; bytes: number }[]
}

export interface StatsServer {
  name: string
  /** The server no longer exists; its stats are kept by name. */
  deleted: boolean
  bytes: number
  articles: number
  missing: number
  /** Part of the range's bytes, 0 to 1. */
  share: number
}

export interface StatsIndexer {
  name: string
  deleted: boolean
  searches: number
  errors: number
  /** Null with zero searches. */
  avgLatencyMs: number | null
  grabs: number
  completed: number
  failed: number
}

export interface StatsCategory {
  name: string
  jobs: number
  bytes: number
}

export interface StatsFailure {
  stage: JobState
  jobs: number
}

export interface StatsPostproc {
  jobs: number
  repaired: number
  repairRate: number | null
  avgVerifySecs: number | null
  avgRepairSecs: number | null
  avgExtractSecs: number | null
}

export interface Stats {
  range: StatsRange
  bucket: StatsBucket
  /** YYYY-MM-DD; null for "all". */
  from: string | null
  to: string
  /** First day with any recorded stat; null when nothing is recorded. */
  since: string | null
  totals: StatsTotals
  series: StatsSeriesPoint[]
  servers: StatsServer[]
  indexers: StatsIndexer[]
  categories: StatsCategory[]
  failures: StatsFailure[]
  postproc: StatsPostproc
}

import type {
  AddNzbRequest,
  AddNzbResult,
  Category,
  CategoryInput,
  ConnectionState,
  DownloadSettings,
  SabnzbdSettings,
  GrabRequest,
  HistoryPage,
  HistoryQuery,
  Indexer,
  IndexerInput,
  IndexerTestResult,
  Job,
  JobDetail,
  Paths,
  PathsInput,
  QueueSnapshot,
  RecentSearch,
  SavedSearch,
  SearchSnapshot,
  SearchSort,
  Server,
  ServerEvent,
  ServerInput,
  ServerTestResult,
  Status,
  ToolStatus,
} from './types'

/**
 * The one interface the UI talks to. `createRealClient` (fetch + SSE against
 * the daemon) and `createMockClient` (in-memory, VITE_API_MOCK=1) both
 * implement it. Every method maps to one endpoint in docs/api.md.
 *
 * Methods reject with ApiError for non-2xx responses.
 */
export interface ApiClient {
  // Browser session (docs/ui-integration.md, "Browser auth"). The real
  // client relies on the HttpOnly session cookie these set and clear; it
  // never stores the API key.
  /** Resolves when this browser is logged in; rejects with ApiError 401 when not. */
  session(signal?: AbortSignal): Promise<void>
  /** Trades the API key for a session cookie; ApiError 401 for a wrong key. */
  login(apiKey: string): Promise<void>
  /** Clears the session cookie. */
  logout(): Promise<void>

  status(signal?: AbortSignal): Promise<Status>

  // Queue
  queue(signal?: AbortSignal): Promise<QueueSnapshot>
  setQueuePaused(paused: boolean): Promise<void>
  updateJob(
    id: string,
    patch: { paused?: boolean; position?: number; category?: string },
  ): Promise<Job>
  deleteJob(id: string, opts: { deleteFiles: boolean }): Promise<void>
  job(id: string, signal?: AbortSignal): Promise<JobDetail>
  addNzb(req: AddNzbRequest): Promise<AddNzbResult>

  // History
  history(query: HistoryQuery, signal?: AbortSignal): Promise<HistoryPage>
  retryJob(historyId: string, opts?: { stage?: 'download' | 'repair' | 'extract' }): Promise<Job>
  deleteHistoryItem(id: string, opts: { deleteFiles: boolean }): Promise<void>

  // Search: starting a search returns the first snapshot; later snapshots
  // arrive as `search.snapshot` events until `running` is false.
  startSearch(query: string, sort: SearchSort): Promise<SearchSnapshot>
  search(id: string, signal?: AbortSignal): Promise<SearchSnapshot>
  retryIndexer(searchId: string, indexerId: string): Promise<SearchSnapshot>
  grab(req: GrabRequest): Promise<Job>
  recentSearches(signal?: AbortSignal): Promise<RecentSearch[]>
  savedSearches(signal?: AbortSignal): Promise<SavedSearch[]>

  // Settings: servers
  servers(signal?: AbortSignal): Promise<Server[]>
  createServer(input: ServerInput): Promise<Server>
  updateServer(id: string, input: ServerInput): Promise<Server>
  deleteServer(id: string): Promise<void>
  /** Tests a saved server, or unsaved input when `input` is given. */
  testServer(target: { id: string } | { input: ServerInput }): Promise<ServerTestResult>

  // Settings: indexers
  indexers(signal?: AbortSignal): Promise<Indexer[]>
  createIndexer(input: IndexerInput): Promise<Indexer>
  updateIndexer(id: string, input: IndexerInput): Promise<Indexer>
  deleteIndexer(id: string): Promise<void>
  testIndexer(target: { id: string } | { input: IndexerInput }): Promise<IndexerTestResult>

  // Settings: categories, paths, downloads
  categories(signal?: AbortSignal): Promise<Category[]>
  createCategory(input: CategoryInput): Promise<Category>
  updateCategory(id: string, input: CategoryInput): Promise<Category>
  deleteCategory(id: string): Promise<void>
  paths(signal?: AbortSignal): Promise<Paths>
  updatePaths(input: PathsInput): Promise<Paths>
  downloadSettings(signal?: AbortSignal): Promise<DownloadSettings>
  updateDownloadSettings(input: DownloadSettings): Promise<DownloadSettings>
  sabnzbdSettings(signal?: AbortSignal): Promise<SabnzbdSettings>
  /** Replaces the SABnzbd key; the old one stops working at once. */
  regenerateSabnzbdKey(): Promise<SabnzbdSettings>
  /** par2, unrar and 7z as found at startup. */
  tools(signal?: AbortSignal): Promise<ToolStatus[]>

  /**
   * Opens the event stream. `onEvent` gets every server event, `onConnection`
   * every connection change. Returns a function that closes the stream.
   */
  subscribe(
    onEvent: (event: ServerEvent) => void,
    onConnection: (state: ConnectionState) => void,
  ): () => void
}

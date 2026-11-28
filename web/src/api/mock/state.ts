import type {
  Category,
  DownloadSettings,
  LoginSettings,
  SabnzbdSettings,
  HistoryItem,
  Indexer,
  IndexerSearchState,
  Job,
  JobSource,
  JobState,
  Paths,
  RecentSearch,
  SavedSearch,
  SearchResult,
  SearchSort,
  Server,
  ServerEvent,
  QueryProblem,
} from '../types'
import type { Filter } from './searchQuery'

export type Scenario =
  | 'normal'
  | 'empty'
  | 'first-run'
  | 'offline'
  | 'disk-full'
  | 'login-failed'
  | 'slow'
  | 'logged-out'
  | 'login-apikey'
  | 'login-off'
  | 'login-setup'
  | 'job-paused'
  | 'large-queue'
  | 'indexer-failing'
  | 'grab-502'
  | 'grab-503'
  | 'search-expired'
  | 'history-no-retry'

export interface IndexerRun {
  state: IndexerSearchState
  error: string | null
  durationMs: number | null
}

export interface SearchRun {
  id: string
  query: string
  sort: SearchSort
  problems: QueryProblem[]
  /**
   * Every result with every source, before the local filter; snapshots
   * only show finished indexers and results that pass `filters`.
   */
  results: SearchResult[]
  /** The query's local filters (docs/search.md, Facets). */
  filters: Filter[]
  indexers: Map<string, IndexerRun>
  /** Grows only when the snapshot changes (docs/api.md, Search). */
  revision: number
  /** The last snapshot without its revision, to tell whether it changed. */
  lastKey: string
}

/** The stored login: `setup` is a fresh install, the rest are LoginSettings modes. */
export interface MockLogin {
  mode: LoginSettings['mode'] | 'setup'
  username: string
  password: string
}

export interface MockState {
  scenario: Scenario
  /** False after logout and in the logged-out scenario: calls answer 401. */
  loggedIn: boolean
  jobs: Job[]
  paused: boolean
  history: HistoryItem[]
  /** How each history item's job was added, so a retry keeps it. */
  historySources: Map<string, JobSource>
  /** When each queued job entered each stage, so the detail shows real stage times. */
  stageStarts: Map<string, Partial<Record<JobState, string>>>
  /** Raw tool output for failed history items, by history id. */
  failureOutput: Map<string, string>
  servers: Server[]
  indexers: Indexer[]
  categories: Category[]
  paths: Paths
  downloads: DownloadSettings
  sabnzbd: SabnzbdSettings
  login: MockLogin
  freeBytes: number
  recent: RecentSearch[]
  saved: SavedSearch[]
  searches: Map<string, SearchRun>
  /** Result ids that were grabbed, so snapshots can show "in queue". */
  grabbed: Set<string>
  speedHistory: number[]
  nextId: number
}

export interface MockContext {
  state: MockState
  emit(event: ServerEvent): void
}

export function newId(state: MockState, prefix: string): string {
  state.nextId += 1
  return `${prefix}-${String(state.nextId)}`
}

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
  Numbered,
  ServerEvent,
  QueryProblem,
} from '../types'
import type { Filter } from './searchQuery'
import type { StatsDay } from './statsOps'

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
  /** The recorded days behind Settings > Statistics; empty on a fresh install. */
  stats: StatsDay[]
  nextId: number
  /** The number of the last event sent, as the daemon's Event.Seq. */
  seq: number
}

/** A server event before emit numbers it: the same, without `seq`. */
export type UnnumberedEvent = Unnumbered<ServerEvent>

type Unnumbered<E> = E extends { type: infer T; data: infer D }
  ? D extends Numbered
    ? { type: T; data: Omit<D, 'seq'> }
    : E
  : never

export interface MockContext {
  state: MockState
  /** Numbers the event (every type counts, as in the daemon) and sends it. */
  emit(event: UnnumberedEvent): void
}

export function newId(state: MockState, prefix: string): string {
  state.nextId += 1
  return `${prefix}-${String(state.nextId)}`
}

/** The daemon's bulkJobEvents (internal/engine/events.go). */
const bulkJobEvents = 32

/**
 * Sends job.updated for each changed job, or one queue.changed when more
 * than bulkJobEvents changed at once, as the daemon does.
 */
export function emitJobs(ctx: MockContext, changed: Job[]): void {
  if (changed.length > bulkJobEvents) {
    ctx.emit({ type: 'queue.changed', data: {} })
    return
  }
  for (const j of changed) {
    ctx.emit({ type: 'job.updated', data: { ...j } })
  }
}

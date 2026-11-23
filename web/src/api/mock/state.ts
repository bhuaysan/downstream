import type {
  Category,
  DownloadSettings,
  HistoryItem,
  Indexer,
  IndexerSearchState,
  Job,
  Paths,
  RecentSearch,
  SavedSearch,
  SearchResult,
  SearchSort,
  Server,
  ServerEvent,
  QueryProblem,
} from '../types'

export type Scenario =
  'normal' | 'empty' | 'first-run' | 'offline' | 'disk-full' | 'login-failed' | 'slow'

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
  /** Every result with every source; snapshots only show finished indexers. */
  results: SearchResult[]
  indexers: Map<string, IndexerRun>
  /** Bumped for every snapshot handed out, so later snapshots win. */
  revision: number
}

export interface MockState {
  scenario: Scenario
  jobs: Job[]
  paused: boolean
  history: HistoryItem[]
  /** Raw tool output for failed history items, by history id. */
  failureOutput: Map<string, string>
  servers: Server[]
  indexers: Indexer[]
  categories: Category[]
  paths: Paths
  downloads: DownloadSettings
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

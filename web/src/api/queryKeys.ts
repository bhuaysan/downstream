import type { HistoryQuery, StatsBucket, StatsRange } from './types'

/** Query keys are shared by hooks, SSE cache updates and invalidation. */
export const queryKeys = {
  authInfo: ['authInfo'] as const,
  loginSettings: ['loginSettings'] as const,
  connection: ['connection'] as const,
  status: ['status'] as const,
  queue: ['queue'] as const,
  /** Prefix for every job detail query. */
  jobAll: ['job'] as const,
  job: (id: string) => ['job', id] as const,
  /** Prefix for every history query, whatever its filters. */
  historyAll: ['history'] as const,
  history: (query: Omit<HistoryQuery, 'cursor'>) => ['history', query] as const,
  search: (id: string) => ['search', id] as const,
  recentSearches: ['searches', 'recent'] as const,
  savedSearches: ['searches', 'saved'] as const,
  servers: ['servers'] as const,
  indexers: ['indexers'] as const,
  categories: ['categories'] as const,
  paths: ['paths'] as const,
  downloadSettings: ['downloadSettings'] as const,
  sabnzbdSettings: ['sabnzbdSettings'] as const,
  /** Prefix for every statistics query, whatever its range. */
  statsAll: ['stats'] as const,
  stats: (range: StatsRange, bucket?: StatsBucket) => ['stats', range, bucket ?? null] as const,
}

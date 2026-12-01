import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query'

import { freshQueue } from './cache'
import { queryKeys } from './queryKeys'
import type { HistoryQuery, SearchSnapshot, StatsBucket, StatsRange } from './types'
import { useApi } from './useApi'

// SSE-fed data (status, queue, search snapshots) uses staleTime Infinity:
// the event stream keeps it fresh and nothing polls.

export function useStatus() {
  const api = useApi()
  return useQuery({
    queryKey: queryKeys.status,
    queryFn: ({ signal }) => api.status(signal),
    staleTime: Infinity,
  })
}

/** Fetches of a stale queue before useQueue gives up and keeps the last one. */
const queueTries = 3

export function useQueue() {
  const api = useApi()
  const qc = useQueryClient()
  return useQuery({
    queryKey: queryKeys.queue,
    queryFn: async ({ signal }) => {
      // Events may have moved past the snapshot while the GET was in flight
      // (see freshQueue). When no complete queue is cached to hold them (none
      // yet, or one that missed events during a reconnect or a queue.changed),
      // fetch again: the next answer is newer than those events.
      let fetched = await api.queue(signal)
      for (let i = 1; i < queueTries; i++) {
        const fresh = freshQueue(qc, fetched)
        if (fresh) {
          return fresh
        }
        fetched = await api.queue(signal)
      }
      return freshQueue(qc, fetched) ?? fetched
    },
    staleTime: Infinity,
  })
}

/** Job detail; pass null while no job is open. */
export function useJob(id: string | null) {
  const api = useApi()
  return useQuery({
    queryKey: queryKeys.job(id ?? ''),
    queryFn: ({ signal }) => api.job(id ?? '', signal),
    enabled: id !== null,
  })
}

/**
 * History is fed by history.added (see cache.ts), so it is not refetched on
 * focus or mount. Its pages are kept in step by refreshHistory.
 */
export function useHistory(query: Omit<HistoryQuery, 'cursor'> = {}) {
  const api = useApi()
  return useInfiniteQuery({
    queryKey: queryKeys.history(query),
    queryFn: ({ pageParam, signal }) => api.history({ ...query, cursor: pageParam }, signal),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (page) => page.nextCursor ?? undefined,
    staleTime: Infinity,
  })
}

/** Search snapshot; pass null while there is no active search. */
export function useSearch(id: string | null) {
  const api = useApi()
  const qc = useQueryClient()
  return useQuery({
    queryKey: queryKeys.search(id ?? ''),
    queryFn: async ({ signal }) => {
      const fetched = await api.search(id ?? '', signal)
      // An event may have stored a newer snapshot while this GET was in flight.
      const cached = qc.getQueryData<SearchSnapshot>(queryKeys.search(fetched.id))
      return cached && cached.revision > fetched.revision ? cached : fetched
    },
    enabled: id !== null,
    staleTime: Infinity,
  })
}

export function useRecentSearches() {
  const api = useApi()
  return useQuery({
    queryKey: queryKeys.recentSearches,
    queryFn: ({ signal }) => api.recentSearches(signal),
  })
}

export function useSavedSearches() {
  const api = useApi()
  return useQuery({
    queryKey: queryKeys.savedSearches,
    queryFn: ({ signal }) => api.savedSearches(signal),
  })
}

export function useServers() {
  const api = useApi()
  return useQuery({ queryKey: queryKeys.servers, queryFn: ({ signal }) => api.servers(signal) })
}

export function useIndexers() {
  const api = useApi()
  return useQuery({ queryKey: queryKeys.indexers, queryFn: ({ signal }) => api.indexers(signal) })
}

export function useCategories() {
  const api = useApi()
  return useQuery({
    queryKey: queryKeys.categories,
    queryFn: ({ signal }) => api.categories(signal),
  })
}

export function usePaths() {
  const api = useApi()
  return useQuery({ queryKey: queryKeys.paths, queryFn: ({ signal }) => api.paths(signal) })
}

export function useDownloadSettings() {
  const api = useApi()
  return useQuery({
    queryKey: queryKeys.downloadSettings,
    queryFn: ({ signal }) => api.downloadSettings(signal),
  })
}

export function useSabnzbdSettings() {
  const api = useApi()
  return useQuery({
    queryKey: queryKeys.sabnzbdSettings,
    queryFn: ({ signal }) => api.sabnzbdSettings(signal),
  })
}

/** The login mode. Open to everyone, so it also works on the login page. */
export function useAuthInfo() {
  const api = useApi()
  return useQuery({ queryKey: queryKeys.authInfo, queryFn: ({ signal }) => api.authInfo(signal) })
}

export function useLoginSettings() {
  const api = useApi()
  return useQuery({
    queryKey: queryKeys.loginSettings,
    queryFn: ({ signal }) => api.loginSettings(signal),
  })
}

/**
 * Statistics for a range. history.added invalidates it (see cache.ts), so it
 * is not refetched on focus or mount.
 */
export function useStats(range: StatsRange, bucket?: StatsBucket) {
  const api = useApi()
  return useQuery({
    queryKey: queryKeys.stats(range, bucket),
    queryFn: ({ signal }) => api.stats(range, bucket, signal),
    staleTime: Infinity,
  })
}

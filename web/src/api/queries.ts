import { useInfiniteQuery, useQuery } from '@tanstack/react-query'

import { queryKeys } from './queryKeys'
import type { HistoryQuery } from './types'
import { useApi } from './useApi'

// SSE-fed data (status, queue, search snapshots) uses staleTime Infinity:
// the event stream keeps it fresh and nothing polls.

export function useHealth() {
  const api = useApi()
  return useQuery({ queryKey: queryKeys.health, queryFn: ({ signal }) => api.health(signal) })
}

export function useStatus() {
  const api = useApi()
  return useQuery({
    queryKey: queryKeys.status,
    queryFn: ({ signal }) => api.status(signal),
    staleTime: Infinity,
  })
}

export function useQueue() {
  const api = useApi()
  return useQuery({
    queryKey: queryKeys.queue,
    queryFn: ({ signal }) => api.queue(signal),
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

export function useHistory(query: Omit<HistoryQuery, 'cursor'> = {}) {
  const api = useApi()
  return useInfiniteQuery({
    queryKey: queryKeys.history(query),
    queryFn: ({ pageParam, signal }) => api.history({ ...query, cursor: pageParam }, signal),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (page) => page.nextCursor ?? undefined,
  })
}

/** Search snapshot; pass null while there is no active search. */
export function useSearch(id: string | null) {
  const api = useApi()
  return useQuery({
    queryKey: queryKeys.search(id ?? ''),
    queryFn: ({ signal }) => api.search(id ?? '', signal),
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

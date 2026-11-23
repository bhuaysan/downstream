import type { ApiClient } from './ApiClient'
import { apiDelete, apiGet, apiPatch, apiPost, apiPostForm, apiPut, withQuery } from './client'
import { openEventStream } from './sse'
import type {
  AddNzbResult,
  Category,
  DownloadSettings,
  HistoryPage,
  Indexer,
  IndexerTestResult,
  Job,
  JobDetail,
  Paths,
  QueueSnapshot,
  RecentSearch,
  SavedSearch,
  SearchSnapshot,
  Server,
  ServerTestResult,
  Status,
} from './types'

const enc = encodeURIComponent

export function createRealClient(): ApiClient {
  return {
    health: (signal) => apiGet<{ status: string }>('/api/health', signal),
    status: (signal) => apiGet<Status>('/api/status', signal),

    queue: (signal) => apiGet<QueueSnapshot>('/api/queue', signal),
    setQueuePaused: (paused) => apiPatch<undefined>('/api/queue', { paused }),
    updateJob: (id, patch) => apiPatch<Job>(`/api/queue/${enc(id)}`, patch),
    deleteJob: (id, { deleteFiles }) =>
      apiDelete(withQuery(`/api/queue/${enc(id)}`, { deleteFiles })),
    job: (id, signal) => apiGet<JobDetail>(`/api/jobs/${enc(id)}`, signal),
    addNzb: (req) => {
      if (req.files && req.files.length > 0) {
        const form = new FormData()
        for (const file of req.files) {
          form.append('files', file)
        }
        form.append('category', req.category ?? '')
        form.append('paused', String(req.paused ?? false))
        return apiPostForm<AddNzbResult>('/api/nzb', form)
      }
      return apiPost<AddNzbResult>('/api/nzb', {
        url: req.url,
        category: req.category,
        paused: req.paused ?? false,
      })
    },
    setSpeedLimit: (bytesPerSecond) =>
      apiPut<undefined>('/api/settings/speed-limit', { bytesPerSecond }),

    history: (query, signal) =>
      apiGet<HistoryPage>(withQuery('/api/history', { ...query }), signal),
    retryJob: (id, opts) => apiPost<Job>(`/api/history/${enc(id)}/retry`, { stage: opts?.stage }),
    deleteHistoryItem: (id, { deleteFiles }) =>
      apiDelete(withQuery(`/api/history/${enc(id)}`, { deleteFiles })),

    startSearch: (query, sort) => apiPost<SearchSnapshot>('/api/search', { query, sort }),
    search: (id, signal) => apiGet<SearchSnapshot>(`/api/search/${enc(id)}`, signal),
    retryIndexer: (searchId, indexerId) =>
      apiPost<SearchSnapshot>(`/api/search/${enc(searchId)}/indexers/${enc(indexerId)}/retry`),
    grab: (req) => apiPost<Job>('/api/search/grab', req),
    recentSearches: (signal) => apiGet<RecentSearch[]>('/api/search/recent', signal),
    savedSearches: (signal) => apiGet<SavedSearch[]>('/api/search/saved', signal),
    saveSearch: (input) => apiPost<SavedSearch>('/api/search/saved', input),
    deleteSavedSearch: (id) => apiDelete(`/api/search/saved/${enc(id)}`),

    servers: (signal) => apiGet<Server[]>('/api/servers', signal),
    createServer: (input) => apiPost<Server>('/api/servers', input),
    updateServer: (id, input) => apiPut<Server>(`/api/servers/${enc(id)}`, input),
    deleteServer: (id) => apiDelete(`/api/servers/${enc(id)}`),
    testServer: (target) =>
      'id' in target
        ? apiPost<ServerTestResult>(`/api/servers/${enc(target.id)}/test`)
        : apiPost<ServerTestResult>('/api/servers/test', target.input),

    indexers: (signal) => apiGet<Indexer[]>('/api/indexers', signal),
    createIndexer: (input) => apiPost<Indexer>('/api/indexers', input),
    updateIndexer: (id, input) => apiPut<Indexer>(`/api/indexers/${enc(id)}`, input),
    deleteIndexer: (id) => apiDelete(`/api/indexers/${enc(id)}`),
    testIndexer: (target) =>
      'id' in target
        ? apiPost<IndexerTestResult>(`/api/indexers/${enc(target.id)}/test`)
        : apiPost<IndexerTestResult>('/api/indexers/test', target.input),

    categories: (signal) => apiGet<Category[]>('/api/categories', signal),
    createCategory: (input) => apiPost<Category>('/api/categories', input),
    updateCategory: (id, input) => apiPut<Category>(`/api/categories/${enc(id)}`, input),
    deleteCategory: (id) => apiDelete(`/api/categories/${enc(id)}`),
    paths: (signal) => apiGet<Paths>('/api/settings/paths', signal),
    updatePaths: (input) => apiPut<Paths>('/api/settings/paths', input),
    downloadSettings: (signal) => apiGet<DownloadSettings>('/api/settings/downloads', signal),
    updateDownloadSettings: (input) => apiPut<DownloadSettings>('/api/settings/downloads', input),

    subscribe: openEventStream,
  }
}

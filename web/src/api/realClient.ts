import type { ApiClient } from './ApiClient'
import { apiDelete, apiGet, apiPatch, apiPost, apiPostForm, apiPut, withQuery } from './client'
import { openEventStream } from './sse'
import type {
  AddNzbResult,
  AuthInfo,
  Category,
  DownloadSettings,
  SabnzbdSettings,
  HistoryPage,
  Indexer,
  IndexerTestResult,
  Job,
  JobDetail,
  LoginSettings,
  Paths,
  QueueSnapshot,
  RecentSearch,
  SavedSearch,
  SearchSnapshot,
  Server,
  Stats,
  ServerTestResult,
  Status,
  ToolStatus,
} from './types'

const enc = encodeURIComponent

export function createRealClient(opts: { onUnauthorized: () => void }): ApiClient {
  return {
    session: (signal) => apiGet<undefined>('/api/session', signal),
    authInfo: (signal) => apiGet<AuthInfo>('/api/auth', signal),
    login: (credentials) => apiPost<undefined>('/api/session', credentials),
    setupLogin: (input) => apiPost<undefined>('/api/setup/login', input),
    logout: () => apiDelete('/api/session'),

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
    sabnzbdSettings: (signal) => apiGet<SabnzbdSettings>('/api/settings/sabnzbd', signal),
    regenerateSabnzbdKey: () => apiPost<SabnzbdSettings>('/api/settings/sabnzbd/key'),
    loginSettings: (signal) => apiGet<LoginSettings>('/api/settings/login', signal),
    updateLoginSettings: (input) => apiPut<LoginSettings>('/api/settings/login', input),
    tools: (signal) => apiGet<ToolStatus[]>('/api/tools', signal),

    stats: (range, bucket, signal) =>
      apiGet<Stats>(withQuery('/api/stats', { range, bucket }), signal),
    resetStats: () => apiDelete('/api/stats'),

    subscribe: (onEvent, onConnection) =>
      openEventStream(onEvent, onConnection, {
        probe: (signal) => apiGet<undefined>('/api/session', signal),
        onUnauthorized: opts.onUnauthorized,
      }),
  }
}

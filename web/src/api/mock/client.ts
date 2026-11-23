// In-memory ApiClient for UI work (VITE_API_MOCK=1). Pick a screen state with
// ?mock=<empty|first-run|offline|disk-full|login-failed|slow>.

import type { ApiClient } from '../ApiClient'
import { ApiError } from '../client'
import type { ServerEvent } from '../types'
import { buildJobDetail } from './detail'
import * as queue from './queueOps'
import { readScenario, createState } from './scenarios'
import { getRun, retryIndexer, snapshotOf, startRun } from './searchRuns'
import * as settings from './settingsOps'
import { createSimulation } from './simulation'
import { newId, type MockContext } from './state'
import { buildStatus, emitStatus } from './status'

function sleep(ms: number, signal?: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    const abort = () => {
      clearTimeout(timer)
      reject(new DOMException('Aborted', 'AbortError'))
    }
    const timer = setTimeout(() => {
      signal?.removeEventListener('abort', abort)
      resolve()
    }, ms)
    if (signal?.aborted) {
      abort()
    }
    signal?.addEventListener('abort', abort, { once: true })
  })
}

export function createMockClient(): ApiClient {
  const scenario = readScenario(location.search)
  const state = createState(scenario)
  const listeners = new Set<(event: ServerEvent) => void>()
  const ctx: MockContext = {
    state,
    emit: (event) => {
      for (const listener of listeners) {
        listener(structuredClone(event))
      }
    },
  }
  const simulation = createSimulation(ctx)

  // Every call waits a little, fails when "offline" and returns a copy so
  // the query cache never shares objects with the mock state.
  const call = async <T>(fn: () => T, signal?: AbortSignal): Promise<T> => {
    await sleep(scenario === 'slow' ? 2000 : 120 + Math.random() * 230, signal)
    if (scenario === 'offline') {
      throw new ApiError(0, "Can't reach Downstream.")
    }
    return structuredClone(fn())
  }

  return {
    health: (signal) => call(() => ({ status: 'ok' }), signal),
    status: (signal) => call(() => buildStatus(state), signal),

    queue: (signal) =>
      call(
        () => ({
          jobs: [...state.jobs].sort((a, b) => a.position - b.position),
          paused: state.paused,
        }),
        signal,
      ),
    setQueuePaused: (paused) =>
      call(() => {
        queue.setQueuePaused(ctx, paused)
      }),
    updateJob: (id, patch) => call(() => queue.updateJob(ctx, id, patch)),
    deleteJob: (id) =>
      call(() => {
        queue.deleteJob(ctx, id)
      }),
    job: (id, signal) =>
      call(() => {
        const detail = buildJobDetail(state, id)
        if (!detail) {
          throw new ApiError(404, 'This job no longer exists.')
        }
        return detail
      }, signal),
    addNzb: (req) => call(() => queue.addNzb(ctx, req)),
    setSpeedLimit: (bytesPerSecond) =>
      call(() => {
        state.downloads.speedLimit = bytesPerSecond
        emitStatus(ctx)
      }),

    history: (query, signal) => call(() => queue.queryHistory(ctx, query), signal),
    retryJob: (id) => call(() => queue.retryJob(ctx, id)),
    deleteHistoryItem: (id) =>
      call(() => {
        queue.deleteHistoryItem(ctx, id)
      }),

    startSearch: (query, sort) => call(() => startRun(ctx, query, sort)),
    search: (id, signal) => call(() => snapshotOf(ctx, getRun(ctx, id)), signal),
    retryIndexer: (searchId, indexerId) => call(() => retryIndexer(ctx, searchId, indexerId)),
    grab: (req) => call(() => queue.grab(ctx, req)),
    recentSearches: (signal) => call(() => state.recent, signal),
    savedSearches: (signal) => call(() => state.saved, signal),
    saveSearch: (input) =>
      call(() => {
        const saved = { id: newId(state, 'saved'), ...input }
        state.saved.push(saved)
        return saved
      }),
    deleteSavedSearch: (id) =>
      call(() => {
        state.saved = state.saved.filter((s) => s.id !== id)
      }),

    servers: (signal) =>
      call(() => [...state.servers].sort((a, b) => a.priority - b.priority), signal),
    createServer: (input) => call(() => settings.createServer(ctx, input)),
    updateServer: (id, input) => call(() => settings.updateServer(ctx, id, input)),
    deleteServer: (id) =>
      call(() => {
        settings.deleteServer(ctx, id)
      }),
    testServer: (target) => call(() => settings.testServer(ctx, target)),

    indexers: (signal) => call(() => state.indexers, signal),
    createIndexer: (input) => call(() => settings.createIndexer(ctx, input)),
    updateIndexer: (id, input) => call(() => settings.updateIndexer(ctx, id, input)),
    deleteIndexer: (id) =>
      call(() => {
        settings.deleteIndexer(ctx, id)
      }),
    testIndexer: (target) => call(() => settings.testIndexer(ctx, target)),

    categories: (signal) => call(() => state.categories, signal),
    createCategory: (input) => call(() => settings.createCategory(ctx, input)),
    updateCategory: (id, input) => call(() => settings.updateCategory(ctx, id, input)),
    deleteCategory: (id) =>
      call(() => {
        settings.deleteCategory(ctx, id)
      }),
    paths: (signal) => call(() => state.paths, signal),
    updatePaths: (input) => call(() => settings.updatePaths(ctx, input)),
    downloadSettings: (signal) => call(() => state.downloads, signal),
    updateDownloadSettings: (input) =>
      call(() => {
        state.downloads = { ...input }
        emitStatus(ctx)
        return state.downloads
      }),

    subscribe: (onEvent, onConnection) => {
      if (scenario === 'offline') {
        onConnection('offline')
        return () => undefined
      }
      listeners.add(onEvent)
      onConnection('connected')
      const release = simulation.acquire()
      return () => {
        listeners.delete(onEvent)
        release()
      }
    },
  }
}

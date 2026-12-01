// In-memory ApiClient for UI work (VITE_API_MOCK=1). Pick a screen state with
// ?mock=<name>; scenarios.ts lists every name and input trigger.

import type { ApiClient } from '../ApiClient'
import { ApiError } from '../client'
import type { ConnectionState, ServerEvent } from '../types'
import { buildJobDetail } from './detail'
import * as login from './loginOps'
import * as queue from './queueOps'
import { readScenario, createState } from './scenarios'
import { getRun, retryIndexer, snapshotOf, startRun } from './searchRuns'
import * as settings from './settingsOps'
import { createSimulation } from './simulation'
import * as stats from './statsOps'
import type { MockContext } from './state'
import { buildStatus, emitStatus } from './status'

// The events that carry `seq` (docs/api.md, Events).
const numberedEvents = new Set<ServerEvent['type']>([
  'job.updated',
  'job.removed',
  'queue.paused',
  'queue.changed',
])

// The middleware's 401 text (internal/api/api.go).
const msgUnauthorized = 'missing or invalid API key'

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
  // Streams opened while logged out wait for a login, like an EventSource
  // that the daemon answers with 401.
  const waiting = new Set<(state: ConnectionState) => void>()
  const ctx: MockContext = {
    state,
    emit: (event) => {
      // The daemon numbers every event, also those no stream receives.
      state.seq += 1
      if (!state.loggedIn) {
        return
      }
      const sent = (
        numberedEvents.has(event.type)
          ? { ...event, data: { ...event.data, seq: state.seq } }
          : event
      ) as ServerEvent // UnnumberedEvent plus seq is the ServerEvent of the same type.
      for (const listener of listeners) {
        listener(structuredClone(sent))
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
  // Every route but the session ones needs a login (internal/api/api.go),
  // unless the login is off.
  const authed = <T>(fn: () => T, signal?: AbortSignal): Promise<T> =>
    call(() => {
      if (!state.loggedIn && state.login.mode !== 'off') {
        throw new ApiError(401, msgUnauthorized)
      }
      return fn()
    }, signal)

  return {
    session: (signal) => authed(() => undefined, signal),
    authInfo: (signal) => call(() => ({ mode: state.login.mode }), signal),
    login: (credentials) =>
      call(() => {
        login.checkLogin(state, credentials)
        state.loggedIn = true
        for (const onConnection of waiting) {
          onConnection('connected')
        }
        waiting.clear()
      }),
    setupLogin: (input) =>
      call(() => {
        login.setupLogin(state, input)
      }),
    logout: () =>
      call(() => {
        state.loggedIn = false
      }),

    status: (signal) => authed(() => buildStatus(state), signal),

    queue: (signal) => {
      // Like the daemon, read the queue when the request arrives and answer
      // after the delay: events sent meanwhile are newer than the answer.
      const snapshot = structuredClone({
        jobs: [...state.jobs].sort((a, b) => a.position - b.position),
        paused: state.paused,
        seq: state.seq,
      })
      return authed(() => snapshot, signal)
    },
    setQueuePaused: (paused) =>
      authed(() => {
        queue.setQueuePaused(ctx, paused)
      }),
    updateJob: (id, patch) => authed(() => queue.updateJob(ctx, id, patch)),
    deleteJob: (id) =>
      authed(() => {
        queue.deleteJob(ctx, id)
      }),
    job: (id, signal) =>
      authed(() => {
        const detail = buildJobDetail(state, id)
        if (!detail) {
          // docs/api.md names no text for GET /api/jobs/{id}, which also
          // serves finished jobs; Go answers "not found" until M5 T3 (G4).
          throw new ApiError(404, 'This job no longer exists.')
        }
        return detail
      }, signal),
    addNzb: (req) => authed(() => queue.addNzb(ctx, req)),
    history: (query, signal) => authed(() => queue.queryHistory(ctx, query), signal),
    retryJob: (id, opts) => authed(() => queue.retryJob(ctx, id, opts?.stage)),
    deleteHistoryItem: (id) =>
      authed(() => {
        queue.deleteHistoryItem(ctx, id)
      }),

    startSearch: (query, sort) => authed(() => startRun(ctx, query, sort)),
    search: (id, signal) => authed(() => snapshotOf(ctx, getRun(ctx, id)), signal),
    retryIndexer: (searchId, indexerId) => authed(() => retryIndexer(ctx, searchId, indexerId)),
    grab: (req) => authed(() => queue.grab(ctx, req)),
    recentSearches: (signal) => authed(() => state.recent, signal),
    savedSearches: (signal) => authed(() => state.saved, signal),

    servers: (signal) =>
      authed(() => [...state.servers].sort((a, b) => a.priority - b.priority), signal),
    createServer: (input) => authed(() => settings.createServer(ctx, input)),
    updateServer: (id, input) => authed(() => settings.updateServer(ctx, id, input)),
    deleteServer: (id) =>
      authed(() => {
        settings.deleteServer(ctx, id)
      }),
    testServer: (target) => authed(() => settings.testServer(ctx, target)),

    indexers: (signal) => authed(() => state.indexers, signal),
    createIndexer: (input) => authed(() => settings.createIndexer(ctx, input)),
    updateIndexer: (id, input) => authed(() => settings.updateIndexer(ctx, id, input)),
    deleteIndexer: (id) =>
      authed(() => {
        settings.deleteIndexer(ctx, id)
      }),
    testIndexer: (target) => authed(() => settings.testIndexer(ctx, target)),

    categories: (signal) => authed(() => state.categories, signal),
    createCategory: (input) => authed(() => settings.createCategory(ctx, input)),
    updateCategory: (id, input) => authed(() => settings.updateCategory(ctx, id, input)),
    deleteCategory: (id) =>
      authed(() => {
        settings.deleteCategory(ctx, id)
      }),
    paths: (signal) => authed(() => state.paths, signal),
    updatePaths: (input) => authed(() => settings.updatePaths(ctx, input)),
    downloadSettings: (signal) => authed(() => state.downloads, signal),
    updateDownloadSettings: (input) =>
      authed(() => {
        // internal/api/settings.go putDownloadSettings: negative is 400,
        // 0 means no limit.
        if (input.speedLimit !== null && input.speedLimit < 0) {
          throw new ApiError(400, 'speedLimit must not be negative.')
        }
        state.downloads = { ...input, speedLimit: input.speedLimit || null }
        emitStatus(ctx)
        return state.downloads
      }),
    sabnzbdSettings: (signal) => authed(() => state.sabnzbd, signal),
    regenerateSabnzbdKey: () =>
      authed(() => {
        const bytes = crypto.getRandomValues(new Uint8Array(16))
        const apiKey = Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('')
        state.sabnzbd = { apiKey }
        return state.sabnzbd
      }),
    loginSettings: (signal) => authed(() => login.loginSettings(state), signal),
    updateLoginSettings: (input) => authed(() => login.updateLoginSettings(state, input)),
    tools: (signal) => authed(() => settings.tools, signal),

    stats: (range, bucket, signal) =>
      authed(() => stats.buildStats(state, range, bucket), signal),
    resetStats: () =>
      authed(() => {
        stats.resetStats(state)
      }),

    subscribe: (onEvent, onConnection) => {
      if (scenario === 'offline') {
        onConnection('offline')
        return () => undefined
      }
      listeners.add(onEvent)
      if (state.loggedIn) {
        onConnection('connected')
      } else {
        onConnection('connecting')
        waiting.add(onConnection)
      }
      // Like sse.ts, a hidden tab holds no stream: events sent meanwhile are
      // lost, and showing the tab again reports a new connection.
      const onVisibilityChange = () => {
        if (document.hidden) {
          listeners.delete(onEvent)
        } else if (!listeners.has(onEvent)) {
          listeners.add(onEvent)
          if (state.loggedIn) {
            onConnection('connected')
          }
        }
      }
      document.addEventListener('visibilitychange', onVisibilityChange)
      const release = simulation.acquire()
      return () => {
        document.removeEventListener('visibilitychange', onVisibilityChange)
        listeners.delete(onEvent)
        waiting.delete(onConnection)
        release()
      }
    },
  }
}

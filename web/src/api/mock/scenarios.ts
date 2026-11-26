import {
  createCategories,
  createIndexers,
  createPaths,
  createServers,
  initialFreeBytes,
} from './infra'
import { buildHistory, buildQueue } from './queueFixtures'
import { createRng, GB } from './rng'
import type { JobSource } from '../types'
import type { MockState, Scenario } from './state'

const scenarios: readonly Scenario[] = [
  'normal',
  'empty',
  'first-run',
  'offline',
  'disk-full',
  'login-failed',
  'slow',
  'logged-out',
  'job-paused',
  'large-queue',
]

/** Reads ?mock=<name> once; anything unknown means "normal". */
export function readScenario(search: string): Scenario {
  const name = new URLSearchParams(search).get('mock')
  return scenarios.find((s) => s === name) ?? 'normal'
}

export function createState(scenario: Scenario): MockState {
  const now = Date.now()
  const history =
    scenario === 'empty'
      ? {
          items: [],
          failureOutput: new Map<string, string>(),
          sources: new Map<string, JobSource>(),
        }
      : buildHistory(now)
  const freeBytes = scenario === 'disk-full' ? Math.round(1.2 * GB) : initialFreeBytes
  const state: MockState = {
    scenario,
    loggedIn: scenario !== 'logged-out',
    jobs: scenario === 'empty' ? [] : buildQueue(now),
    paused: scenario === 'disk-full',
    history: history.items,
    failureOutput: history.failureOutput,
    historySources: history.sources,
    stageStarts: new Map(),
    servers: createServers(),
    indexers: createIndexers(),
    categories: createCategories(),
    paths: createPaths(freeBytes),
    downloads: { speedLimit: null, cleanupAfterSuccess: true },
    freeBytes,
    recent: [
      { query: 'the expanse s02', at: new Date(now - 3_600_000).toISOString() },
      { query: 'dune part two 2160p', at: new Date(now - 86_400_000).toISOString() },
      { query: 'severance s02 res:2160p', at: new Date(now - 3 * 86_400_000).toISOString() },
    ],
    saved: [
      { id: 'saved-1', name: 'New 4K movies', query: 'res:2160p source:bluray age:<7d cat:movies' },
      { id: 'saved-2', name: 'NTb releases', query: 'group:NTb cat:tv age:<2d' },
    ],
    searches: new Map(),
    grabbed: new Set(),
    speedHistory: [],
    nextId: 1000,
  }
  if (scenario === 'first-run') {
    state.servers = []
    state.indexers = []
  }
  if (scenario === 'login-failed') {
    const eweka = state.servers.find((s) => s.id === 'srv-eweka')
    if (eweka) {
      eweka.status = 'login-failed'
    }
  }
  if (scenario === 'job-paused') {
    pauseForMissingFolder(state)
  }
  if (scenario === 'large-queue') {
    growQueue(state, 600)
  }
  const rng = createRng(5)
  const downloading = state.jobs.some((j) => j.state === 'downloading') && !state.paused
  state.speedHistory = Array.from({ length: 60 }, () =>
    downloading ? Math.round(rng.float(34, 40) * 1024 * 1024) : 0,
  )
  return state
}

/**
 * The engine pauses a job on its own when its files change on disk
 * (docs/api.md, Status, job-paused). The reason text is not in Go yet (M5
 * T3); this follows the example in docs/api.md.
 */
function pauseForMissingFolder(state: MockState): void {
  const job = state.jobs.find((j) => j.state === 'queued')
  if (job) {
    job.state = 'paused'
    job.pausedReason = 'Its folder was removed from the disk.'
  }
}

/** Fills the queue up to `size` queued jobs to measure large queues (M5 T5). */
function growQueue(state: MockState, size: number): void {
  const base = state.jobs.filter((j) => j.state === 'queued')
  for (let i = state.jobs.length; i < size && base.length > 0; i++) {
    const src = base[i % base.length]
    if (src) {
      state.jobs.push({
        ...src,
        id: `job-${String(i + 1)}`,
        position: i,
        name: `${src.name}.${String(i)}`,
      })
    }
  }
}

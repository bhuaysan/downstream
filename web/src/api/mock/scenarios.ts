// Mock scenarios, picked with ?mock=<name> (VITE_API_MOCK=1, `pnpm dev:mock`).
// Anything unknown or missing is "normal".
//
//   normal            Busy queue, a month of history, four indexers (Brackwater
//                     times out on every search), every server ok.
//   empty             Empty queue, history and statistics: the empty states.
//   first-run         No servers and no indexers, no statistics: the setup prompts.
//   offline           Every call fails with status 0 and the event stream is
//                     offline: the offline banner and disabled actions.
//   disk-full         1.2 GB free and the queue paused: the disk-full banner.
//   login-failed      Eweka's login failed: the server warning.
//   slow              Every call takes 2 s: loading states and skeletons.
//   logged-out        Starts at the login screen of mode "password".
//   login-apikey      Starts at the login screen of mode "apikey": only the
//                     API key form, Settings > Login offers to set a user.
//   login-off         Login is off: no login screen, no "Log out".
//   login-setup       Fresh install (mode "setup", no servers or indexers):
//                     opens the first-run setup, whose first step is Login.
//   job-paused        The engine paused one job whose folder vanished: the
//                     job-paused banner with "Resume job".
//   large-queue       600 jobs in the queue: the windowed list.
//   indexer-failing   Kestrel fails each new search with "Could not reach
//                     Kestrel."; retrying the indexer succeeds.
//   grab-502          Grabbing a search result is 502: every source failed.
//   grab-503          Grabbing a search result is 503: Downstream is starting
//                     or stopping.
//   search-expired    Searches run, but GET of the search, retrying an
//                     indexer and grabbing are 404 "This search has expired.
//                     Run it again."
//   history-no-retry  The newest history item failed with damaged articles
//                     and has no retry (empty retryStages).
//
// Triggers from what you type, in every scenario:
//   Login key         "" or "wrong" is rejected; any other key logs in.
//   Login password    user "admin" with the password "downstream" logs in (the
//                     mock's stored user, also in "normal"); anything else is
//                     rejected; the password "ratelimit" answers 429.
//   Server test       name or host with "bad" (login rejected), "busy" (no
//                     free connection), "partial" (fewer connections); host
//                     with "tls" (TLS failed), "down"/"unreach" (unreachable).
//   Indexer test      URL with "bad" (key rejected), "html"/"notnewznab" (not
//                     Newznab), "down"/"unreach" (unreachable).
//   Add NZB file      not .nzb/.nzb.gz or "bad" in the name (not valid),
//                     over 100 MB (too large).
//   Add NZB URL       "bad" anywhere (web page, not an NZB), "missing"/"404"
//                     in the path (HTTP 404).

import {
  createCategories,
  createIndexers,
  createPaths,
  createServers,
  initialFreeBytes,
} from './infra'
import { buildHistory, buildQueue } from './queueFixtures'
import { isPostProcessing } from '../../lib/jobState'
import { createRng, GB } from './rng'
import { createStatsDays } from './statsOps'
import type { JobSource } from '../types'
import type { MockLogin, MockState, Scenario } from './state'

const scenarios: readonly Scenario[] = [
  'normal',
  'empty',
  'first-run',
  'offline',
  'disk-full',
  'login-failed',
  'slow',
  'logged-out',
  'login-apikey',
  'login-off',
  'login-setup',
  'job-paused',
  'large-queue',
  'indexer-failing',
  'grab-502',
  'grab-503',
  'search-expired',
  'history-no-retry',
]

/** Reads ?mock=<name> once; anything unknown means "normal". */
export function readScenario(search: string): Scenario {
  const name = new URLSearchParams(search).get('mock')
  return scenarios.find((s) => s === name) ?? 'normal'
}

/** A fixed placeholder key; the real one is random. */
const mockSabnzbdKey = '0123456789abcdef0123456789abcdef'

function initialLogin(scenario: Scenario): MockLogin {
  switch (scenario) {
    case 'login-apikey':
      return { mode: 'apikey', username: '', password: '' }
    case 'login-off':
      return { mode: 'off', username: '', password: '' }
    case 'login-setup':
      return { mode: 'setup', username: '', password: '' }
    default:
      return { mode: 'password', username: 'admin', password: 'downstream' }
  }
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
    loggedIn: !['logged-out', 'login-apikey', 'login-setup'].includes(scenario),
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
    sabnzbd: { apiKey: mockSabnzbdKey },
    login: initialLogin(scenario),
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
    stats: createStatsDays(now, ['empty', 'first-run', 'login-setup'].includes(scenario)),
    nextId: 1000,
    seq: 0,
  }
  if (scenario === 'first-run' || scenario === 'login-setup') {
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
  if (scenario === 'history-no-retry') {
    addDamagedFailure(state, now)
  }
  // Fixture jobs already in post-processing entered their stage a short
  // while ago, not when they were added.
  for (const job of state.jobs) {
    if (isPostProcessing(job.state)) {
      state.stageStarts.set(job.id, { [job.state]: new Date(now - 90_000).toISOString() })
    }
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

/**
 * A job that failed with damaged articles before extracting: a download
 * retry would fetch the same damaged articles again, so the daemon offers
 * no retry (docs/api.md, History, retryStages).
 */
function addDamagedFailure(state: MockState, now: number): void {
  const id = 'job-damaged'
  const sizeBytes = 14 * GB
  state.history.unshift({
    id,
    name: 'Night.Train.2019.1080p.BluRay.x264-DAMAGED',
    category: 'Movies',
    status: 'failed',
    sizeBytes,
    finishedAt: new Date(now - 20 * 60_000).toISOString(),
    durationSeconds: 1260,
    outputPath: null,
    failureReason:
      'Download failed: 1,204 articles are damaged on every server, more than par2 can repair.',
    failedStage: 'downloading',
    retryStages: [],
  })
  state.historySources.set(id, 'search')
  state.failureOutput.set(
    id,
    'segment 41877: CRC mismatch (Eweka)\nsegment 41877: CRC mismatch (Blocknews)',
  )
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

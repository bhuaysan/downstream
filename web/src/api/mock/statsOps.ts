// Mock of GET and DELETE /api/stats: a fixed history of daily records that is
// summed into the contract's response (docs/api.md, Statistics).

import { ApiError } from '../client'
import type {
  JobState,
  Stats,
  StatsBucket,
  StatsCategory,
  StatsFailure,
  StatsIndexer,
  StatsRange,
  StatsServer,
} from '../types'
import { createRng, GB } from './rng'
import type { MockState } from './state'

interface Part {
  bytes: number
  articles: number
  missing: number
}

/** What the daemon recorded on one local calendar day. */
export interface StatsDay {
  date: string
  servers: Record<string, Part>
  categories: Record<string, { jobs: number; bytes: number }>
  indexers: Record<
    string,
    {
      searches: number
      errors: number
      latencyMs: number
      grabs: number
      completed: number
      failed: number
    }
  >
  failures: Partial<Record<JobState, number>>
  completed: number
  failed: number
  downloadSecs: number
  repaired: number
  verify: { jobs: number; secs: number }
  repair: { jobs: number; secs: number }
  extract: { jobs: number; secs: number }
}

const ranges: readonly StatsRange[] = ['7d', '30d', '90d', '1y', 'all']
const buckets: readonly StatsBucket[] = ['day', 'week', 'month']
const rangeDays: Record<StatsRange, number | null> = { '7d': 7, '30d': 30, '90d': 90, '1y': 365, all: null }
const historyDays = 300
/** The server that was removed again; its stats stay by name. */
/**
 * A removed server that had the same name as a live one. Fixture keys are
 * unique, the name sent to the UI is the part before the separator.
 */
const sep = '\u0001'
const goneServer = `Eweka${sep}removed`
const serverName = (key: string): string => key.split(sep)[0] ?? key
const goneServerDays = 110

const pad = (n: number): string => String(n).padStart(2, '0')

function dayKey(d: Date): string {
  return `${String(d.getFullYear())}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}

function parseDay(key: string): Date {
  const [y = 0, m = 1, d = 1] = key.split('-').map(Number)
  return new Date(y, m - 1, d, 12)
}

function addDays(d: Date, n: number): Date {
  const next = new Date(d)
  next.setDate(next.getDate() + n)
  return next
}

/** The first day of the day's bucket; weeks start on Monday. */
function bucketStart(d: Date, bucket: StatsBucket): string {
  if (bucket === 'month') {
    return `${String(d.getFullYear())}-${pad(d.getMonth() + 1)}-01`
  }
  if (bucket === 'week') {
    return dayKey(addDays(d, -((d.getDay() + 6) % 7)))
  }
  return dayKey(d)
}

/** `historyDays` days of plausible activity ending today; empty for a fresh install. */
export function createStatsDays(now: number, empty: boolean): StatsDay[] {
  if (empty) {
    return []
  }
  const rng = createRng(13)
  const today = new Date(now)
  today.setHours(12, 0, 0, 0)
  const days: StatsDay[] = []
  for (let i = historyDays - 1; i >= 0; i--) {
    const date = addDays(today, -i)
    const weekend = date.getDay() === 0 || date.getDay() === 6
    // A few quiet days and a few heavy ones.
    const load = rng.chance(0.12) ? 0 : weekend ? rng.float(0.8, 2.2) : rng.float(0.2, 1.4)
    const total = Math.round(load * 45 * GB)
    const split: [string, number][] = [
      ['Eweka', 0.62],
      ['Blocknews', 0.3],
    ]
    if (i >= historyDays - goneServerDays) {
      split[0] = ['Eweka', 0.42]
      split.push([goneServer, 0.2])
    } else {
      split.push(['Tweaknews Block', 0.08])
    }
    const servers: StatsDay['servers'] = {}
    for (const [name, share] of split) {
      const bytes = Math.round(total * share * rng.float(0.85, 1.15))
      const articles = Math.round(bytes / 740_000)
      servers[name] = { bytes, articles, missing: Math.round(articles * rng.float(0.002, 0.03)) }
    }
    const jobs = total === 0 ? 0 : Math.max(1, Math.round(load * 3))
    const failed = rng.chance(0.18) ? 1 : 0
    const completed = Math.max(0, jobs - failed)
    const mix: [string, number][] = [
      ['TV', 0.5],
      ['Movies', 0.32],
      ['Music', 0.08],
      ['Default', 0.1],
    ]
    const categories: StatsDay['categories'] = {}
    if (jobs > 0) {
      for (const [name, share] of mix) {
        if (rng.chance(0.7)) {
          categories[name] = {
            jobs: Math.max(1, Math.round(jobs * share)),
            bytes: Math.round(total * share),
          }
        }
      }
    }
    const searches = rng.int(0, 9)
    const indexers: StatsDay['indexers'] = {}
    if (searches > 0) {
      const tv = Math.ceil(searches / 2)
      indexers['Altitude'] = {
        searches: tv,
        errors: rng.chance(0.1) ? 1 : 0,
        latencyMs: tv * rng.int(280, 520),
        grabs: Math.min(completed + failed, 2),
        completed: Math.min(completed, 2),
        failed: Math.min(failed, 1),
      }
      indexers['Kestrel'] = {
        searches: searches - tv + 1,
        errors: rng.chance(0.35) ? 1 : 0,
        latencyMs: (searches - tv + 1) * rng.int(600, 1500),
        grabs: Math.max(0, completed - 2),
        completed: Math.max(0, completed - 2),
        failed: 0,
      }
    }
    const stages: JobState[] = ['downloading', 'verifying', 'repairing', 'extracting']
    const failures: StatsDay['failures'] = failed > 0 ? { [rng.pick(stages)]: 1 } : {}
    const repaired = rng.chance(0.15) ? 1 : 0
    days.push({
      date: dayKey(date),
      servers,
      categories,
      indexers,
      failures,
      completed,
      failed,
      downloadSecs: Math.round(total / (rng.float(28, 44) * 1024 * 1024)),
      repaired: Math.min(repaired, completed),
      verify: { jobs: completed, secs: completed * rng.int(40, 140) },
      repair: { jobs: Math.min(repaired, completed), secs: repaired * rng.int(120, 480) },
      extract: { jobs: completed, secs: completed * rng.int(60, 300) },
    })
  }
  return days
}

function sum(values: number[]): number {
  return values.reduce((a, b) => a + b, 0)
}

/** Seconds averaged over the jobs that ran the stage; null when none did. */
function avg(days: StatsDay[], stage: 'verify' | 'repair' | 'extract'): number | null {
  const jobs = sum(days.map((d) => d[stage].jobs))
  return jobs === 0 ? null : Math.round(sum(days.map((d) => d[stage].secs)) / jobs)
}

const rangeError = 'range must be 7d, 30d, 90d, 1y or all, and bucket day, week or month.'

export function buildStats(
  state: MockState,
  rangeParam: string,
  bucketParam: string | undefined,
): Stats {
  const range = ranges.find((r) => r === rangeParam)
  const bucket = bucketParam === undefined ? undefined : buckets.find((b) => b === bucketParam)
  if (!range) {
    throw new ApiError(400, rangeError)
  }
  if (bucketParam !== undefined && !bucket) {
    throw new ApiError(400, rangeError)
  }
  const use: StatsBucket =
    bucket ?? (range === '7d' || range === '30d' ? 'day' : range === '90d' ? 'week' : 'month')
  const all = state.stats
  const today = new Date()
  today.setHours(12, 0, 0, 0)
  const to = dayKey(today)
  const count = rangeDays[range]
  const from = count === null ? null : dayKey(addDays(today, -(count - 1)))
  const days = from === null ? all : all.filter((d) => d.date >= from)
  const since = all[0]?.date ?? null

  const rangeBytes = sum(days.flatMap((d) => Object.values(d.servers).map((s) => s.bytes)))
  const completed = sum(days.map((d) => d.completed))
  const failed = sum(days.map((d) => d.failed))
  const downloaded = sum(days.map((d) => sum(Object.values(d.servers).map((s) => s.bytes))))
  const downloadSecs = sum(days.map((d) => d.downloadSecs))

  const series = new Map<string, Map<string, number>>()
  const start = from ?? since
  if (start !== null) {
    for (let d = parseDay(start); dayKey(d) <= to; d = addDays(d, 1)) {
      const key = bucketStart(d, use)
      if (!series.has(key)) {
        series.set(key, new Map())
      }
    }
  }
  for (const day of days) {
    const entry = series.get(bucketStart(parseDay(day.date), use))
    for (const [server, part] of Object.entries(day.servers)) {
      entry?.set(server, (entry.get(server) ?? 0) + part.bytes)
    }
  }

  const serverTotals = new Map<string, Part>()
  for (const day of days) {
    for (const [name, part] of Object.entries(day.servers)) {
      const t = serverTotals.get(name) ?? { bytes: 0, articles: 0, missing: 0 }
      serverTotals.set(name, {
        bytes: t.bytes + part.bytes,
        articles: t.articles + part.articles,
        missing: t.missing + part.missing,
      })
    }
  }
  const servers: StatsServer[] = [...serverTotals]
    .map(([name, t]) => ({
      name: serverName(name),
      deleted: name.includes(sep) || !state.servers.some((s) => s.name === serverName(name)),
      ...t,
      share: rangeBytes === 0 ? 0 : t.bytes / rangeBytes,
    }))
    .sort((a, b) => b.bytes - a.bytes)

  const indexerTotals = new Map<string, StatsIndexer & { latency: number }>()
  for (const day of days) {
    for (const [name, v] of Object.entries(day.indexers)) {
      const t = indexerTotals.get(name) ?? {
        name,
        deleted: !state.indexers.some((i) => i.name === name),
        searches: 0,
        errors: 0,
        avgLatencyMs: null,
        grabs: 0,
        completed: 0,
        failed: 0,
        latency: 0,
      }
      t.searches += v.searches
      t.errors += v.errors
      t.latency += v.latencyMs
      t.grabs += v.grabs
      t.completed += v.completed
      t.failed += v.failed
      indexerTotals.set(name, t)
    }
  }
  const indexers: StatsIndexer[] = [...indexerTotals.values()]
    .map(({ latency, ...t }) => ({
      ...t,
      avgLatencyMs: t.searches === 0 ? null : Math.round(latency / t.searches),
    }))
    .sort((a, b) => b.searches - a.searches)

  const categoryTotals = new Map<string, StatsCategory>()
  for (const day of days) {
    for (const [name, v] of Object.entries(day.categories)) {
      const t = categoryTotals.get(name) ?? { name, jobs: 0, bytes: 0 }
      categoryTotals.set(name, { name, jobs: t.jobs + v.jobs, bytes: t.bytes + v.bytes })
    }
  }
  const failureTotals = new Map<JobState, number>()
  for (const day of days) {
    for (const [stage, n] of Object.entries(day.failures) as [JobState, number][]) {
      failureTotals.set(stage, (failureTotals.get(stage) ?? 0) + n)
    }
  }
  const failures: StatsFailure[] = [...failureTotals]
    .map(([stage, jobs]) => ({ stage, jobs }))
    .sort((a, b) => b.jobs - a.jobs)

  const finished = completed + failed
  const repaired = sum(days.map((d) => d.repaired))
  return {
    range,
    bucket: use,
    from,
    to,
    since,
    totals: {
      lifetimeBytes: sum(
        all.map((d) => sum(Object.values(d.servers).map((s) => s.bytes))),
      ),
      rangeBytes,
      jobsCompleted: completed,
      jobsFailed: failed,
      successRate: finished === 0 ? null : completed / finished,
      avgSpeedBps: downloadSecs === 0 ? null : Math.round(downloaded / downloadSecs),
      articles: sum(servers.map((s) => s.articles)),
      missingArticles: sum(servers.map((s) => s.missing)),
    },
    series: [...series]
      .sort(([a], [b]) => (a < b ? -1 : 1))
      .map(([bucketKey, byServer]) => ({
        bucket: bucketKey,
        bytes: sum([...byServer.values()]),
        byServer: [...byServer].map(([server, bytes]) => ({ server: serverName(server), bytes })),
      })),
    servers,
    indexers,
    categories: [...categoryTotals.values()].sort((a, b) => b.bytes - a.bytes),
    failures,
    postproc: {
      jobs: finished,
      repaired,
      repairRate: finished === 0 ? null : repaired / finished,
      avgVerifySecs: avg(days, 'verify'),
      avgRepairSecs: avg(days, 'repair'),
      avgExtractSecs: avg(days, 'extract'),
    },
  }
}

/** DELETE /api/stats: the quota used of block accounts is not touched. */
export function resetStats(state: MockState): void {
  state.stats = []
}

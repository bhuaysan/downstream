import type { Stats, StatsBucket, StatsRange } from '../../api/types'
import type { BarDatum, BarSeries } from '../../components/charts/BarChart'

export const ranges: { id: StatsRange; label: string; long: string }[] = [
  { id: '7d', label: '7 days', long: 'last 7 days' },
  { id: '30d', label: '30 days', long: 'last 30 days' },
  { id: '90d', label: '90 days', long: 'last 90 days' },
  { id: '1y', label: '1 year', long: 'last year' },
  { id: 'all', label: 'All time', long: 'all time' },
]

/** Servers named in the chart; the rest share one "Other" series. */
const namedSeries = 3
const tones = ['mid', 'far', 'ink-2'] as const
const otherKey = '\u0000other'

/** A server's key: its index in `stats.servers`. Names are not unique. */
export const serverKey = (index: number): string => `s${String(index)}`

/**
 * Display names by index. A removed server reads "Name (removed)"; two with
 * the same label get " (2)", " (3)" in order so they stay apart.
 */
export function serverLabels(servers: Stats['servers']): string[] {
  const seen = new Map<string, number>()
  return servers.map((s) => {
    const base = s.deleted ? `${s.name} (removed)` : s.name
    const n = (seen.get(base) ?? 0) + 1
    seen.set(base, n)
    return n === 1 ? base : `${base} (${String(n)})`
  })
}

/** "42%", and "<1%" for a share that would round to nothing. */
export function formatPercent(fraction: number): string {
  const pct = fraction * 100
  return pct > 0 && pct < 1 ? '<1%' : `${String(Math.round(pct))}%`
}

/** 420 ms, 1.4 s. */
export function formatLatency(ms: number): string {
  return ms < 1000 ? `${String(Math.round(ms))} ms` : `${(ms / 1000).toFixed(1)} s`
}

export const formatCount = (n: number): string => n.toLocaleString()

const parseDay = (key: string): Date => {
  const [y = 0, m = 1, d = 1] = key.split('-').map(Number)
  return new Date(y, m - 1, d)
}

function tick(key: string, bucket: StatsBucket): string {
  return parseDay(key).toLocaleDateString(
    undefined,
    bucket === 'month' ? { month: 'short', year: '2-digit' } : { day: 'numeric', month: 'short' },
  )
}

function title(key: string, bucket: StatsBucket): string {
  const date = parseDay(key)
  if (bucket === 'month') {
    return date.toLocaleDateString(undefined, { month: 'long', year: 'numeric' })
  }
  const full = date.toLocaleDateString(undefined, {
    weekday: bucket === 'day' ? 'short' : undefined,
    day: 'numeric',
    month: 'short',
    year: 'numeric',
  })
  return bucket === 'week' ? `Week of ${full}` : full
}

/**
 * The chart's series and bars: the biggest servers, the rest as "Other".
 * `byServer` only has names, so the n-th entry of a name in a bucket belongs
 * to the n-th server of that name in `servers` (never merged).
 */
export function chartData(stats: Stats): { series: BarSeries[]; data: BarDatum[] } {
  const labels = serverLabels(stats.servers)
  const series: BarSeries[] = stats.servers.slice(0, namedSeries).map((_, i) => ({
    key: serverKey(i),
    label: labels[i] ?? '',
    tone: tones[i] ?? 'mid',
  }))
  if (stats.servers.length > namedSeries) {
    series.push({ key: otherKey, label: 'Other servers', tone: 'edge' })
  }
  const named = new Set(series.map((s) => s.key))
  const indexesByName = new Map<string, number[]>()
  stats.servers.forEach((s, i) => {
    indexesByName.set(s.name, [...(indexesByName.get(s.name) ?? []), i])
  })
  const data = stats.series.map((p) => {
    const values: Record<string, number> = {}
    const used = new Map<string, number>()
    for (const { server, bytes } of p.byServer) {
      const turn = used.get(server) ?? 0
      used.set(server, turn + 1)
      const index = indexesByName.get(server)?.[turn]
      const own = index === undefined ? otherKey : serverKey(index)
      const key = named.has(own) ? own : otherKey
      values[key] = (values[key] ?? 0) + bytes
    }
    return {
      key: p.bucket,
      tick: tick(p.bucket, stats.bucket),
      title: title(p.bucket, stats.bucket),
      values,
    }
  })
  return { series, data }
}

/** A sentence of the chart's content for screen readers and the caption. */
export function chartLabel(stats: Stats): string {
  const per = { day: 'day', week: 'week', month: 'month' }[stats.bucket]
  return `Downloaded per ${per}, by server`
}

export const sinceText = (since: string): string =>
  parseDay(since).toLocaleDateString(undefined, { day: 'numeric', month: 'long', year: 'numeric' })

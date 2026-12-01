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

export const serverLabel = (s: { name: string; deleted: boolean }): string =>
  s.deleted ? `${s.name} (removed)` : s.name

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

/** The chart's series and bars: the biggest servers by name, the rest as "Other". */
export function chartData(stats: Stats): { series: BarSeries[]; data: BarDatum[] } {
  const named = stats.servers.slice(0, namedSeries)
  const series: BarSeries[] = named.map((s, i) => ({
    key: s.name,
    label: serverLabel(s),
    tone: tones[i] ?? 'mid',
  }))
  const hasOther = stats.servers.length > namedSeries
  if (hasOther) {
    series.push({ key: otherKey, label: 'Other servers', tone: 'edge' })
  }
  const keys = new Set(named.map((s) => s.name))
  const data = stats.series.map((p) => {
    const values: Record<string, number> = {}
    for (const { server, bytes } of p.byServer) {
      const key = keys.has(server) ? server : otherKey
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

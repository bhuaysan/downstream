import type { Stats } from '../../api/types'
import { formatBytes, formatSpeed } from '../../lib/format'
import { formatCount, formatPercent } from './statsView'

function Kpi(props: { label: string; value: string; note?: string }) {
  return (
    <div className="min-w-0">
      <dt className="text-label text-mute">{props.label}</dt>
      <dd className="mt-1 text-query font-medium text-ink tabular-nums">{props.value}</dd>
      {props.note && <dd className="text-small text-mute">{props.note}</dd>}
    </div>
  )
}

/** The four headline numbers; "range" names the period of the last three. */
export function StatsKpis({ stats, range }: { stats: Stats; range: string }) {
  const t = stats.totals
  const jobs = t.jobsCompleted + t.jobsFailed
  return (
    <dl className="grid grid-cols-4 gap-x-8 gap-y-6 max-[1099px]:grid-cols-2">
      <Kpi label="Downloaded, all time" value={formatBytes(t.lifetimeBytes)} />
      <Kpi label={`Downloaded, ${range}`} value={formatBytes(t.rangeBytes)} />
      <Kpi
        label="Success rate"
        value={t.successRate === null ? '–' : formatPercent(t.successRate)}
        note={
          jobs === 0
            ? 'No finished jobs'
            : `${formatCount(t.jobsCompleted)} completed, ${formatCount(t.jobsFailed)} failed`
        }
      />
      <Kpi
        label="Average speed"
        value={t.avgSpeedBps === null ? '–' : formatSpeed(t.avgSpeedBps)}
        note="While downloading"
      />
    </dl>
  )
}

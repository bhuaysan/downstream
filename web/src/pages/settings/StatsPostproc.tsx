import type { Stats } from '../../api/types'
import { HBarList } from '../../components/charts/HBarList'
import { formatDuration } from '../../lib/format'
import { formatCount, formatPercent } from './statsView'

const none = '–'
const secs = (v: number | null): string => (v === null ? none : formatDuration(v))
const stageName = (stage: string): string => stage.charAt(0).toUpperCase() + stage.slice(1)

function Figure(props: { label: string; value: string; note?: string }) {
  return (
    <div>
      <dt className="text-label text-mute">{props.label}</dt>
      <dd className="text-title text-ink tabular-nums">{props.value}</dd>
      {props.note && <dd className="text-small text-mute">{props.note}</dd>}
    </div>
  )
}

/** Repair rate and stage times of finished jobs. */
export function PostprocBlock({ postproc }: { postproc: Stats['postproc'] }) {
  return (
    <dl className="grid grid-cols-2 gap-x-8 gap-y-4 min-[1100px]:grid-cols-4">
      <Figure
        label="Repair rate"
        value={postproc.repairRate === null ? none : formatPercent(postproc.repairRate)}
        note={`${formatCount(postproc.repaired)} of ${formatCount(postproc.jobs)} jobs`}
      />
      <Figure label="Verify, average" value={secs(postproc.avgVerifySecs)} />
      <Figure label="Repair, average" value={secs(postproc.avgRepairSecs)} />
      <Figure label="Extract, average" value={secs(postproc.avgExtractSecs)} />
    </dl>
  )
}

/** Failed jobs by the stage they failed in. */
export function FailuresByStage({ failures }: { failures: Stats['failures'] }) {
  if (failures.length === 0) {
    return <p className="text-small text-mute">No failed jobs in this range.</p>
  }
  return (
    <HBarList
      label="Failed jobs by stage"
      tone="fail"
      formatValue={(n) => `${formatCount(n)} ${n === 1 ? 'job' : 'jobs'}`}
      items={failures.map((f) => ({ key: f.stage, label: stageName(f.stage), value: f.jobs }))}
    />
  )
}

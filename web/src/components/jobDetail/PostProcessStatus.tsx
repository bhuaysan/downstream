import type { Job, StageTiming } from '../../api/types'
import { formatBytes, formatDuration } from '../../lib/format'
import { percent, stateLabels } from '../../lib/jobState'
import { ProgressBar } from '../ui/ProgressBar'
import { elapsedSeconds, liveProgress } from './stageTiming'

interface Props {
  job: Job
  /** The running stage from the detail; may lag behind job.state for a moment. */
  stage: StageTiming | undefined
  now: number
}

/** Which post-processing stage runs, how far it is and how long it has taken so far. */
export function PostProcessStatus({ job, stage, now }: Props) {
  const label = stateLabels[job.state]
  const current = stage?.stage === job.state ? stage : undefined
  const progress = current ? liveProgress(job, current) : (job.stageProgress ?? undefined)
  return (
    <div className="flex flex-col gap-2">
      <ProgressBar value={progress} label={label} />
      <p className="flex flex-wrap gap-x-3 text-xs text-muted">
        <span className="text-fg">{label}</span>
        <span className="font-mono">{progress === undefined ? 'working' : percent(progress)}</span>
        {current && (
          <span>
            for <span className="font-mono">{formatDuration(elapsedSeconds(current, now))}</span>
          </span>
        )}
        <span className="font-mono">{formatBytes(job.sizeBytes)}</span>
      </p>
      <p className="text-xs text-subtle">{label} can take several minutes on large downloads.</p>
    </div>
  )
}

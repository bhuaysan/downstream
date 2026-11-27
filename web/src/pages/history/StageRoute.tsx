import type { JobState, StageTiming } from '../../api/types'
import { cn } from '../../lib/cn'
import { formatDuration } from '../../lib/format'
import { stateLabels } from '../../lib/jobState'

/** Every stage a job can pass, in order; the last one is the outcome. */
const route: JobState[] = [
  'queued',
  'downloading',
  'verifying',
  'repairing',
  'extracting',
  'cleaning',
  'completed',
]

interface Props {
  failed: boolean
  /** The stage a failed job failed in; null when none was recorded. */
  failedStage: JobState | null
  /** Stage times from the job detail; undefined while it loads. */
  stages: StageTiming[] | undefined
}

/** Seconds spent in each stage; a stage that ran more than once is summed. */
function timeByStage(stages: StageTiming[]): Map<JobState, number> {
  const times = new Map<JobState, number>()
  for (const s of stages) {
    times.set(s.stage, (times.get(s.stage) ?? 0) + (s.durationSeconds ?? 0))
  }
  return times
}

/** A passed stage's time; a blank line while the times load, so nothing jumps. */
function noteFor(times: Map<JobState, number> | undefined, stage: JobState): string {
  if (!times) {
    return '\u00a0'
  }
  const t = times.get(stage)
  return t === undefined ? 'skipped' : formatDuration(t)
}

/**
 * The stages of a finished job as one stepped bar: the stages it passed in
 * the first depth step with their times, the stage it failed in red, the
 * rest as plain track. On the phone only the failed stage keeps its words.
 */
export function StageRoute({ failed: jobFailed, failedStage, stages }: Props) {
  const times = stages ? timeByStage(stages) : undefined
  const failedAt = jobFailed && failedStage ? route.indexOf(failedStage) : -1
  // A failure in a stage the route does not show (none recorded, or paused)
  // marks no stage as passed, so the bar never claims the job completed.
  const end = failedAt >= 0 ? failedAt : jobFailed ? 0 : route.length
  return (
    <ol aria-label="Stages" className="mt-3 mb-5 grid grid-cols-7 gap-[3px] max-[759px]:gap-0.5">
      {route.map((stage, i) => {
        const failed = i === failedAt
        const past = i < end
        // The outcome step has no time of its own, and the daemon does not
        // time the wait in the queue (stage times start at downloading).
        const note = failed
          ? 'failed'
          : past && stage !== 'completed' && stage !== 'queued'
            ? noteFor(times, stage)
            : ''
        return (
          <li
            key={stage}
            aria-current={failed ? 'step' : undefined}
            className={cn(
              'min-w-0 text-label leading-[1.35] text-mute',
              failed && 'font-medium text-ink',
            )}
          >
            <span
              aria-hidden="true"
              className={cn(
                'block h-3',
                i === 0 && 'rounded-l-part',
                i === route.length - 1 && 'rounded-r-part',
                failed ? 'bg-fail' : past ? 'bg-far' : 'bg-hair',
                'min-[760px]:mb-2',
              )}
            />
            <span
              className={cn(
                'block',
                !failed && 'max-[759px]:sr-only',
                failed && 'max-[759px]:mt-1.5',
              )}
            >
              {stateLabels[stage]}
              {note && <span className="block font-normal text-mute">{note}</span>}
            </span>
          </li>
        )
      })}
    </ol>
  )
}

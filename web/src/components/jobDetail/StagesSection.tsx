import type { Job, StageLogEntry, StageTiming } from '../../api/types'
import { cn } from '../../lib/cn'
import { formatDuration } from '../../lib/format'
import { stateLabels } from '../../lib/jobState'
import { ProgressBar } from '../ui/ProgressBar'
import { Section } from './Section'
import { elapsedSeconds, isIdle, liveProgress, runningStage, workStages } from './stageTiming'

const levelStyle: Record<StageLogEntry['level'], string> = {
  info: 'text-subtle',
  warn: 'text-warn',
  error: 'text-danger',
}

interface Props {
  job: Job
  stages: StageTiming[]
  now: number
}

export function StagesSection({ job, stages: allStages, now }: Props) {
  const stages = workStages(allStages)
  if (stages.length === 0) {
    return null
  }
  const running = runningStage(job, stages)
  const longest = Math.max(1, ...stages.map((s) => s.durationSeconds ?? 0))
  return (
    <Section title="Stages">
      <ol className="flex flex-col gap-2">
        {stages.map((s, i) => {
          const current = s === running
          const failed = job.state === 'failed' && i === stages.length - 1
          return (
            <li
              key={`${String(i)}-${s.stage}`}
              aria-current={current ? 'step' : undefined}
              className="grid grid-cols-[6rem_minmax(0,1fr)_4.5rem] items-center gap-3 text-xs"
            >
              <span className={current ? 'font-medium text-fg' : 'text-muted'}>
                {stateLabels[s.stage]}
              </span>
              {current ? (
                <CurrentStage job={job} stage={s} now={now} />
              ) : (
                <>
                  <span aria-hidden="true" className="h-1.5 overflow-hidden rounded-full bg-raised">
                    <span
                      className={cn(
                        'block h-full rounded-full',
                        failed ? 'bg-danger' : 'bg-subtle',
                      )}
                      style={{ width: `${String(barWidth(s.durationSeconds, longest))}%` }}
                    />
                  </span>
                  <span className="text-right font-mono text-muted">
                    {failed
                      ? 'failed'
                      : s.durationSeconds === null
                        ? '–'
                        : formatDuration(s.durationSeconds)}
                  </span>
                </>
              )}
            </li>
          )
        })}
      </ol>
    </Section>
  )
}

/** A finished stage's bar, relative to the longest stage; at least a sliver. */
function barWidth(seconds: number | null, longest: number): number {
  return Math.max(2, Math.round(((seconds ?? 0) / longest) * 100))
}

/**
 * The stage without a duration: live progress and how long it has run so
 * far, or a still bar while the job is paused or waiting in the queue.
 */
function CurrentStage({ job, stage, now }: { job: Job; stage: StageTiming; now: number }) {
  const idle = isIdle(job.state)
  const progress = liveProgress(job, stage)
  return (
    <>
      <ProgressBar
        value={idle ? (progress ?? 0) : progress}
        tone={idle ? 'muted' : 'info'}
        label={`${stateLabels[stage.stage]} progress`}
      />
      <span className="text-right font-mono text-muted">
        {idle ? stateLabels[job.state].toLowerCase() : formatDuration(elapsedSeconds(stage, now))}
      </span>
    </>
  )
}

function timeOf(iso: string): string {
  return new Date(iso).toLocaleTimeString([], { hour12: false })
}

export function LogSection({ log }: { log: StageLogEntry[] }) {
  return (
    <details className="group rounded-lg border border-line">
      <summary className="cursor-pointer px-3 py-2 text-sm text-muted hover:text-fg">
        Stage log ({log.length})
      </summary>
      {log.length === 0 ? (
        <p className="border-t border-line px-3 py-2 text-xs text-subtle">Nothing logged yet.</p>
      ) : (
        <ul className="max-h-64 overflow-y-auto border-t border-line px-3 py-2">
          {log.map((l, i) => (
            <li key={i} className="flex gap-3 py-0.5 text-xs">
              <span className="shrink-0 font-mono text-subtle">{timeOf(l.at)}</span>
              <span className={cn('w-10 shrink-0 font-mono', levelStyle[l.level])}>{l.level}</span>
              <span className="min-w-0 break-words">{l.message}</span>
            </li>
          ))}
        </ul>
      )}
    </details>
  )
}

import { Link } from '@tanstack/react-router'
import type { ReactNode, Ref } from 'react'

import { useQueue, useStatus } from '../../api/queries'
import type { Status, StatusWarning, WarningKind } from '../../api/types'
import { breakName } from '../../lib/breakName'
import { cn } from '../../lib/cn'
import { formatBytes, formatClock, formatDuration, formatSpeed } from '../../lib/format'
import { useQueuePause } from '../useQueuePause'
import { Button } from '../ui/Button'
import { Icon } from '../ui/Icon'
import { State, type StateKind } from '../ui/State'
import { Band } from './Band'
import { activeSummary, bandValue, currentJob, isRunning, jobStateWord, runLine, totals } from './jobView'
import { sortWarnings, warningsInRunBar } from './warningOrder'
import { useSheet } from './sheetContext'

interface Props {
  ref: Ref<HTMLElement>
  offline: boolean
  lastSeen: number | null
  /** On the Queue page the run bar has no "Open queue". */
  onQueuePage: boolean
}

// Desktop: pause, state, the current job over its band (from 320 px),
// speed, queue summary, "Open queue". Under 1100 px the summary goes; on
// the phone only pause, the job with a one-line state and the opener stay.
const grid =
  'grid-cols-[40px_216px_minmax(0,1fr)_auto_auto_auto] max-[1099px]:grid-cols-[40px_176px_minmax(0,1fr)_auto_auto] max-[759px]:grid-cols-[44px_minmax(0,1fr)_44px]'

/** The floating bar over the bottom of every page: what is running now. */
export function RunBar({ ref, offline, lastSeen, onQueuePage }: Props) {
  const { data: status } = useStatus()
  const { data: queue } = useQueue()
  const sheet = useSheet()
  const pause = useQueuePause()

  const jobs = queue?.jobs ?? []
  const paused = status?.paused ?? queue?.paused ?? false
  const t = totals(jobs)
  const cur = currentJob(queue) ?? (paused ? jobs[0] : undefined)
  const sheetOpen = sheet.state.open

  let stateKind: StateKind
  let stateWord: string
  let stateLine: string
  let now: ReactNode
  let speed: ReactNode = null

  if (offline) {
    stateKind = 'idle'
    stateWord = lastSeen === null ? 'Not connected' : `Last seen ${formatClock(lastSeen)}`
    stateLine = lastSeen === null ? "Downstream can't be reached" : 'Connection lost'
    speed = <Speed value="Unknown" line="until Downstream answers" />
  } else if (!queue || !status) {
    stateKind = 'idle'
    stateWord = 'Connecting'
    stateLine = 'Loading the queue'
  } else if (!cur) {
    stateKind = 'idle'
    stateWord = 'Nothing running'
    stateLine = jobs.length === 0 ? 'Queue is empty' : `${String(t.waiting)} waiting`
  } else if (paused) {
    stateKind = 'paused'
    stateWord = 'Paused'
    stateLine = 'All downloads'
    speed = <Speed value={formatSpeed(0)} line="Queue paused" limit={status.speedLimit} />
  } else {
    ;[stateKind, stateWord] = jobStateWord(cur, paused)
    stateLine = runLine(cur)
    speed = (
      <Speed
        value={formatSpeed(status.speed)}
        limit={status.speedLimit}
        line={
          status.etaSeconds !== null ? `Queue done in ${formatDuration(status.etaSeconds)}` : ''
        }
      />
    )
  }

  if (cur) {
    now = (
      <>
        <div className="text-body font-medium text-ink">{breakName(cur.name)}</div>
        <Band
          value={bandValue(cur)}
          running={!offline && isRunning(cur, paused)}
          label={`${cur.name}, ${stateWord}`}
          className="mt-2 max-[759px]:mt-1.5"
        />
      </>
    )
  } else if (!queue || !status) {
    now = null
  } else if (offline) {
    now = (
      <div className="text-body text-ink-2">
        {lastSeen === null
          ? 'Nothing to show until Downstream answers.'
          : jobs.length === 0
            ? 'The queue was empty when last seen.'
            : 'Nothing was running when last seen.'}
      </div>
    )
  } else {
    now = (
      <div className="text-body text-ink-2">
        {jobs.length === 0
          ? 'Grab something in Search, or add an NZB.'
          : jobs.every((j) => j.state === 'paused')
            ? 'Every job in the queue is paused.'
            : 'Waiting for the next job to start.'}
      </div>
    )
  }

  return (
    <section
      ref={ref}
      aria-label="Current download"
      inert={offline}
      className={cn(
        'fixed inset-x-4 bottom-4 z-40 grid min-h-[68px] items-center gap-x-4 rounded-surface border border-hair surface-rise px-4 py-3 transition-shadow duration-(--motion-slow)',
        'max-[759px]:inset-x-2 max-[759px]:bottom-[calc(68px+env(safe-area-inset-bottom))] max-[759px]:min-h-16 max-[759px]:gap-x-3 max-[759px]:py-2.5 max-[759px]:pr-2.5 max-[759px]:pl-3',
        grid,
        !sheetOpen && 'shadow-run',
      )}
    >
      <Button
        aria-label={paused ? 'Resume all downloads' : 'Pause all downloads'}
        disabled={pause.disabled || !status}
        onClick={() => {
          pause.setPaused(!paused)
        }}
        className="size-10 rounded-full px-0 pointer-coarse:size-11 max-[759px]:size-11"
      >
        <Icon name={paused ? 'play' : 'pause'} size={18} strokeWidth={2} />
      </Button>

      <div className="min-w-0 max-[759px]:hidden">
        <State state={stateKind}>{stateWord}</State>
        <small className="mt-0.5 block truncate text-small text-mute">{stateLine}</small>
      </div>

      {/* A grabbed release lands here when the summary is hidden (useFlight). */}
      <div data-flight-target="now" className="min-w-0">
        {now}
        <small className="mt-1 hidden truncate text-label text-mute max-[759px]:block">
          {stateWord} · {stateLine}
        </small>
      </div>

      <div className="ml-4 whitespace-nowrap max-[759px]:hidden">{speed}</div>

      <div
        data-flight-target="summary"
        className={cn(
          'mx-2 text-small whitespace-nowrap text-ink-2 max-[1099px]:hidden',
          !status && 'invisible',
        )}
      >
        {activeSummary(t)}
        <small className="mt-0.5 block text-small text-mute">
          {formatBytes(status?.queueLeftBytes ?? 0)} left
        </small>
      </div>

      {!onQueuePage && (
        <Button
          variant="outline"
          aria-expanded={sheetOpen}
          aria-controls="queue-sheet"
          disabled={offline}
          onClick={() => {
            if (sheetOpen) {
              sheet.close()
            } else {
              sheet.openQueue()
            }
          }}
          className="max-[759px]:size-11 max-[759px]:border-transparent max-[759px]:bg-(--btn) max-[759px]:px-0"
        >
          <span className="max-[759px]:sr-only">{sheetOpen ? 'Close queue' : 'Open queue'}</span>
          <Icon
            name="chevronUp"
            className={cn(
              'transition-transform duration-(--motion-slow)',
              sheetOpen && 'rotate-180',
            )}
          />
        </Button>
      )}

      {!offline && status && <Warnings status={status} />}

      <p role="status" className="sr-only">
        {status ? (paused ? 'All downloads paused.' : 'Downloads running.') : ''}
      </p>
    </section>
  )
}

// The speed, with the limit beside it when one is set (it links to where
// it is changed), and the line under it. Below 1100 px the limit is left
// out, like the queue summary, so the current job's name keeps its room.
function Speed(props: { value: string; line: string; limit?: number | null }) {
  const { value, line, limit = null } = props
  return (
    <>
      <b className="text-title font-medium text-ink">{value}</b>
      {limit !== null && (
        <Link
          to="/settings/$section"
          params={{ section: 'downloads' }}
          title="Change the speed limit"
          className="ml-2 text-small text-mute underline max-[1099px]:hidden decoration-hair underline-offset-3 hover:text-ink hover:decoration-current"
        >
          limit {formatSpeed(limit)}
        </Link>
      )}
      {line && <small className="mt-0.5 block text-small text-mute">{line}</small>}
    </>
  )
}

const words: Record<WarningKind, [StateKind, string]> = {
  'disk-full': ['failed', 'Disk almost full'],
  'disk-low': ['waiting', 'Disk space low'],
  'server-login-failed': ['waiting', 'Server login failed'],
  'server-unreachable': ['waiting', 'Server unreachable'],
  'server-quota-low': ['waiting', 'Block running low'],
  'server-quota-used-up': ['waiting', 'Block used up'],
  'no-server': ['waiting', 'No news server'],
  'job-paused': ['paused', 'Paused by Downstream'],
}

function Warnings({ status }: { status: Status }) {
  const pause = useQueuePause()
  const list = sortWarnings(status.warnings)
  if (list.length === 0) {
    return null
  }
  const more = list.length - warningsInRunBar
  return (
    <div className="col-[2/-1] mt-2.5 flex flex-col gap-2 border-t border-hair pt-2.5 text-small text-ink-2 max-[759px]:col-[1/-1]">
      {list.slice(0, warningsInRunBar).map((w, i) => (
        <WarningLine
          key={`${w.kind}-${w.subjectId ?? String(i)}`}
          warning={w}
          action={
            w.kind === 'disk-full' && status.paused ? (
              <Button
                size="sm"
                disabled={pause.disabled}
                onClick={() => {
                  pause.setPaused(false)
                }}
              >
                Resume
              </Button>
            ) : (
              <WarningLink warning={w} />
            )
          }
        />
      ))}
      {more > 0 && (
        <Link to="/queue" className="self-start text-mute underline hover:text-ink">
          {more === 1 ? '1 more warning' : `${String(more)} more warnings`} on the Queue page
        </Link>
      )}
    </div>
  )
}

function WarningLine({ warning, action }: { warning: StatusWarning; action: ReactNode }) {
  const [kind, word] = words[warning.kind]
  return (
    <div
      role={warning.kind === 'disk-full' ? 'alert' : 'status'}
      className="flex flex-wrap items-center gap-x-3.5 gap-y-1.5"
    >
      <State state={kind} className="font-medium text-ink">
        {word}
      </State>
      <span className="min-w-0">{warning.message}</span>
      {action}
    </div>
  )
}

const link = 'text-ink underline decoration-mute underline-offset-3 hover:decoration-current'

function WarningLink({ warning }: { warning: StatusWarning }) {
  switch (warning.kind) {
    case 'server-login-failed':
    case 'server-unreachable':
      return (
        <Link to="/settings/$section" params={{ section: 'servers' }} className={link}>
          Check the server
        </Link>
      )
    case 'server-quota-low':
    case 'server-quota-used-up':
      return (
        <Link to="/settings/$section" params={{ section: 'servers' }} className={link}>
          Update the block
        </Link>
      )
    case 'no-server':
      return (
        <Link to="/settings/$section" params={{ section: 'servers' }} className={link}>
          Add a server
        </Link>
      )
    case 'disk-low':
    case 'disk-full':
      return (
        <Link to="/settings/$section" params={{ section: 'paths' }} className={link}>
          Check the paths
        </Link>
      )
    case 'job-paused':
      return warning.subjectId === null ? null : (
        <Link to="/queue/$jobId" params={{ jobId: warning.subjectId }} className={link}>
          Open the job
        </Link>
      )
  }
}

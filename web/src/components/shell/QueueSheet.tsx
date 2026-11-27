import { Link } from '@tanstack/react-router'
import { useEffect, useRef } from 'react'

import { useQueue, useStatus } from '../../api/queries'
import type { Job } from '../../api/types'
import { breakName } from '../../lib/breakName'
import { cn } from '../../lib/cn'
import { formatBytes } from '../../lib/format'
import { canTogglePause } from '../../lib/jobState'
import { AddNzbForm } from '../AddNzbForm'
import { useJobActions } from '../useJobActions'
import { Button } from '../ui/Button'
import { buttonClasses } from '../ui/buttonClasses'
import { Icon } from '../ui/Icon'
import { State } from '../ui/State'
import { Band } from './Band'
import { bandValue, isRunning, jobLine, jobStateWord, totals } from './jobView'
import { useSheet } from './sheetContext'

/** The sheet lists this many jobs; the Queue page has the rest. */
const listed = 50

// Pulls up out of the run bar: closed, it is clipped to the run bar's
// footprint at the bottom; open, it reaches up to 16 px under the top bar.
// The run bar stays on top of its lower edge. As in the prototype it opens
// a little slower (--motion-travel) than it closes (--motion-slow), and the
// content fades in once the sheet is mostly up. Both are CSS transitions,
// so a click on "Open queue" midway reverses the move from where it is.
// With reduced motion it simply appears and disappears.
export function QueueSheet() {
  const sheet = useSheet()
  const { open, mode, session, initial } = sheet.state
  const ref = useRef<HTMLElement>(null)

  // Focus moves in once the sheet is visible: the link field in Add NZB,
  // the heading otherwise.
  useEffect(() => {
    if (!open) {
      return
    }
    const frame = requestAnimationFrame(() => {
      const el = ref.current
      const target =
        (mode === 'add' ? el?.querySelector<HTMLElement>('[data-autofocus]') : null) ??
        el?.querySelector<HTMLElement>('#queue-sheet-title')
      target?.focus({ preventScroll: true })
    })
    return () => {
      cancelAnimationFrame(frame)
    }
  }, [open, mode, session])

  return (
    <>
      <div
        aria-hidden="true"
        onClick={sheet.close}
        className={cn(
          'fixed inset-x-0 top-(--shell-top,48px) bottom-0 z-[35] bg-scrim transition-opacity duration-(--motion-slow)',
          open ? 'opacity-100' : 'pointer-events-none opacity-0',
        )}
      />
      <section
        ref={ref}
        id="queue-sheet"
        role="dialog"
        aria-modal="true"
        aria-labelledby="queue-sheet-title"
        inert={!open}
        className={cn(
          'fixed inset-x-4 top-[calc(var(--shell-top,48px)+16px)] bottom-4 z-[39] flex flex-col overflow-hidden rounded-surface border border-hair surface-rise',
          // Opening shows it at once (focus can move in on the next frame);
          // closing keeps it visible until the clip has run down.
          'ease-out',
          'max-[759px]:inset-x-2 max-[759px]:top-[calc(var(--shell-top,48px)+8px)] max-[759px]:bottom-[calc(68px+env(safe-area-inset-bottom))]',
          open
            ? 'visible transition-[clip-path] duration-(--motion-travel) [clip-path:inset(0_0_0_0_round_8px)]'
            : 'invisible transition-[clip-path,visibility] duration-(--motion-slow) [clip-path:inset(calc(100%_-_var(--runbar-h,68px))_0_0_0_round_8px)]',
        )}
      >
        <div
          className={cn(
            'min-h-0 flex-1 overflow-y-auto px-4 pt-5 pb-[calc(var(--runbar-h,68px)+24px)] transition-opacity',
            open ? 'opacity-100 delay-120 duration-(--motion-slow)' : 'opacity-0',
          )}
        >
          <SheetHeader mode={mode} onClose={sheet.close} onLeave={sheet.leave} />
          {mode === 'add' && (
            <AddNzbForm key={session} initial={initial} onDone={sheet.showQueue} />
          )}
          <SheetJobs onLeave={sheet.leave} />
        </div>
      </section>
    </>
  )
}

function SheetHeader(props: { mode: 'queue' | 'add'; onClose: () => void; onLeave: () => void }) {
  const { mode, onClose, onLeave } = props
  const { data: queue } = useQueue()
  const { data: status } = useStatus()
  const t = totals(queue?.jobs ?? [])
  return (
    <div className="sticky -top-5 z-[1] -mx-4 -mt-5 flex flex-wrap items-center justify-between gap-x-4 gap-y-2 surface-rise px-4 pt-5 pb-3">
      <h2 id="queue-sheet-title" tabIndex={-1} className="text-title">
        {mode === 'add' ? 'Add NZB' : 'Queue'}
      </h2>
      <div className="flex items-center gap-2">
        <span className="mr-2 text-small text-mute max-[759px]:hidden">
          {String(t.active)} active · {String(t.waiting)} waiting ·{' '}
          {formatBytes(status?.queueLeftBytes ?? 0)} left
        </span>
        <Link to="/queue" onClick={onLeave} className={buttonClasses('outline', 'sm')}>
          Job details
        </Link>
        <Button
          variant="ghost"
          aria-label="Close"
          onClick={onClose}
          className="size-8 px-0 pointer-coarse:size-11"
        >
          <Icon name="close" />
        </Button>
      </div>
    </div>
  )
}

function SheetJobs({ onLeave }: { onLeave: () => void }) {
  const { data: queue } = useQueue()
  const actions = useJobActions()
  const jobs = queue?.jobs ?? []
  const paused = queue?.paused ?? false
  if (!queue) {
    return null
  }
  if (jobs.length === 0) {
    return <p className="py-4 text-small text-mute">The queue is empty.</p>
  }
  const rest = jobs.length - listed
  return (
    <>
      <ul aria-label="Jobs" className="flex flex-col">
        {jobs.slice(0, listed).map((job) => (
          <SheetJobRow
            key={job.id}
            job={job}
            line={jobLine(job, jobs, paused)}
            queuePaused={paused}
            onTogglePause={actions.togglePause}
            onLeave={onLeave}
          />
        ))}
      </ul>
      {rest > 0 && (
        <p className="pt-3 text-small text-mute">
          {String(rest)} more {rest === 1 ? 'job' : 'jobs'}.{' '}
          <Link
            to="/queue"
            onClick={onLeave}
            className="text-ink underline decoration-mute underline-offset-3"
          >
            Open the Queue page
          </Link>
        </p>
      )}
    </>
  )
}

interface RowProps {
  job: Job
  line: string
  queuePaused: boolean
  onTogglePause: (job: Job) => Promise<void>
  onLeave: () => void
}

// One job: name, band (not for queued jobs), state word with its line and
// the category. The whole row opens the job; pause sits above that link.
function SheetJobRow({ job, line, queuePaused, onTogglePause, onLeave }: RowProps) {
  const [kind, word] = jobStateWord(job, queuePaused)
  const isPaused = job.state === 'paused'
  return (
    <li className="relative -mx-3 grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-4 rounded-control px-3 py-3.5 transition-colors hover:bg-page">
      <div className="min-w-0">
        <div className={cn('text-body', isPaused ? 'text-ink-2' : 'text-ink')}>
          {breakName(job.name)}
        </div>
        {job.state !== 'queued' && (
          <Band
            value={bandValue(job)}
            running={isRunning(job, queuePaused)}
            label={`${job.name}, ${word}`}
            className="mt-2.5 mb-2"
          />
        )}
        <div className="flex flex-wrap items-center gap-x-3.5 gap-y-1 text-small text-mute">
          <State state={kind} className="text-ink-2">
            {word}
          </State>
          <span>{line}</span>
          <span>{job.category}</span>
        </div>
        {job.pausedReason && <p className="mt-1 text-small text-ink-2">{job.pausedReason}</p>}
      </div>
      <Link
        to="/queue/$jobId"
        params={{ jobId: job.id }}
        onClick={onLeave}
        aria-label={`Details for ${job.name}`}
        className="absolute inset-0 rounded-control focus-visible:outline-offset-[-2px]"
      />
      <div className="relative z-[1] self-start">
        {canTogglePause(job) && (
          <Button
            variant="ghost"
            aria-label={`${isPaused ? 'Resume' : 'Pause'} ${job.name}`}
            onClick={() => void onTogglePause(job)}
            className="size-8 px-0 pointer-coarse:size-11"
          >
            <Icon name={isPaused ? 'play' : 'pause'} />
          </Button>
        )}
      </div>
    </li>
  )
}

import { Link } from '@tanstack/react-router'
import type { ReactNode } from 'react'

import type { Job, StatusWarning, WarningKind } from '../../api/types'
import { useAddNzbDialog } from '../../components/addNzbContext'
import { Button } from '../../components/ui/Button'
import { buttonClasses } from '../../components/ui/buttonClasses'
import { Notice } from '../../components/ui/Notice'
import { Skeleton } from '../../components/ui/Skeleton'
import { sortWarnings, warningsInRunBar } from '../../components/shell/warningOrder'
import type { StateKind } from '../../components/ui/State'
import { breakName } from '../../lib/breakName'

export function QueueSkeleton() {
  return (
    <div aria-busy="true" aria-label="Loading the queue" className="flex flex-col">
      {Array.from({ length: 6 }, (_, i) => (
        <div key={i} className="flex flex-col gap-2.5 border-t border-rise py-4">
          <Skeleton className="h-4 w-3/4" />
          <Skeleton className="h-2 w-full" />
          <Skeleton className="h-3 w-1/2" />
        </div>
      ))}
    </div>
  )
}

// The empty queue (proto.js initQueue, no jobs): a side column that says so
// and a drop zone. Files dropped anywhere on the page are added by the
// shell's drop overlay; the zone says where they can go.
export function QueueEmpty({ disabled, notices }: { disabled: boolean; notices: ReactNode }) {
  const addNzb = useAddNzbDialog()
  return (
    <div className="grid flex-1 grid-cols-[288px_minmax(0,1fr)] max-[759px]:grid-cols-1">
      <aside
        aria-label="Queue"
        className="border-r border-hair px-8 pt-6 max-[759px]:border-r-0 max-[759px]:px-4 max-[759px]:pt-4"
      >
        <h1 className="text-title text-ink">Queue</h1>
        <p className="mt-2 text-small text-mute">Nothing to download.</p>
      </aside>
      <section
        aria-label="Add something"
        className="px-8 pt-6 pb-(--shell-bottom) max-[759px]:px-4 max-[759px]:pt-4"
      >
        {notices}
        <div className="grid min-h-60 place-items-center gap-3 rounded-surface border border-dashed border-hair p-8 text-center text-mute max-[759px]:p-5">
          <div>
            <h3 className="text-title text-ink">
              Drop NZB files here, paste a link, or search for something
            </h3>
            <p className="mt-1.5 text-small">New jobs start right away.</p>
          </div>
          <div className="flex flex-wrap justify-center gap-2">
            <Button
              disabled={disabled}
              onClick={() => {
                addNzb.open()
              }}
            >
              Add NZB
            </Button>
            <Link to="/" className={buttonClasses('outline')}>
              Go to Search
            </Link>
          </div>
        </div>
      </section>
    </div>
  )
}

export function QueueError(props: {
  message: string
  /** The request never reached Downstream (ApiError status 0). */
  unreachable: boolean
  onRetry: () => void
}) {
  return (
    <Notice
      state="failed"
      title="Queue not loaded"
      role="alert"
      actions={
        <Button size="sm" icon="retry" onClick={props.onRetry}>
          Try again
        </Button>
      }
    >
      {props.unreachable
        ? `${props.message} The queue loads once the connection is back.`
        : props.message}
    </Notice>
  )
}

export function PausedNotice({ onResume, disabled }: { onResume: () => void; disabled: boolean }) {
  return (
    <Notice
      state="paused"
      title="All downloads are paused"
      role="status"
      actions={
        <Button size="sm" icon="play" disabled={disabled} onClick={onResume}>
          Resume
        </Button>
      }
    >
      Jobs keep their place. Post-processing goes on.
    </Notice>
  )
}

/** One notice per job the engine paused on its own (Job.pausedReason). */
export function EnginePausedNotice(props: { job: Job; disabled: boolean; onResume: () => void }) {
  return (
    <Notice
      state="paused"
      title="Paused by Downstream"
      role="status"
      actions={
        <Button size="sm" icon="play" disabled={props.disabled} onClick={props.onResume}>
          Resume job
        </Button>
      }
    >
      <span className="[overflow-wrap:anywhere]">
        {breakName(props.job.name)}: {props.job.pausedReason}
      </span>
    </Notice>
  )
}

const words: Record<Exclude<WarningKind, 'job-paused'>, [StateKind, string, string]> = {
  'disk-full': ['failed', 'Disk almost full', 'Free some space, then resume.'],
  'disk-low': [
    'waiting',
    'Disk space low',
    'Downloads keep running. Free some space before the queue grows.',
  ],
  'server-login-failed': [
    'waiting',
    'Server login failed',
    'Check the username and password in Settings.',
  ],
  'server-unreachable': ['waiting', 'Server unreachable', 'Downstream keeps trying.'],
  'server-quota-low': [
    'waiting',
    'Block almost used up',
    'Top up the block soon and update the amount in Settings.',
  ],
  'server-quota-used-up': [
    'waiting',
    'Block used up',
    'Downloads go on with your other servers. Top up the block and update the amount in Settings.',
  ],
  'no-server': ['waiting', 'No news server', 'Nothing can download until a server is added.'],
}

/**
 * The status warnings the run bar has no room for, most severe first.
 * Job-paused warnings show as the job's own notice instead.
 */
export function WarningNotices({ warnings }: { warnings: StatusWarning[] }) {
  const list = sortWarnings(warnings)
    .slice(warningsInRunBar)
    .filter((w) => w.kind !== 'job-paused')
  return list.map((w, i) => {
    if (w.kind === 'job-paused') {
      return null
    }
    const [state, title, next] = words[w.kind]
    const settings = w.kind === 'disk-full' || w.kind === 'disk-low' ? 'paths' : 'servers'
    return (
      <Notice
        key={`${w.kind}-${w.subjectId ?? String(i)}`}
        state={state}
        title={title}
        role={w.kind === 'disk-full' ? 'alert' : 'status'}
        actions={
          <Link
            to="/settings/$section"
            params={{ section: settings }}
            className={buttonClasses('secondary', 'sm')}
          >
            Open Settings
          </Link>
        }
      >
        <span className="[overflow-wrap:anywhere]">
          {w.message} <span className="text-mute">{next}</span>
        </span>
      </Notice>
    )
  })
}

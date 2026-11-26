import { useNavigate } from '@tanstack/react-router'

import type { StatusWarning, WarningKind } from '../../api/types'
import { useAddNzbDialog } from '../../components/addNzbContext'
import { Button } from '../../components/ui/Button'
import { EmptyState } from '../../components/ui/EmptyState'
import { Icon } from '../../components/ui/Icon'
import { Skeleton } from '../../components/ui/Skeleton'

export function QueueSkeleton() {
  return (
    <div
      className="flex flex-col gap-3 rounded-lg border border-line p-3"
      aria-busy="true"
      aria-label="Loading the queue"
    >
      {Array.from({ length: 6 }, (_, i) => (
        <div key={i} className="flex items-center gap-4">
          <Skeleton className="h-3.5 w-4" />
          <Skeleton className="h-3.5 flex-1" />
          <Skeleton className="h-3.5 w-20" />
          <Skeleton className="hidden h-1.5 w-32 md:block" />
          <Skeleton className="hidden h-3.5 w-24 sm:block" />
        </div>
      ))}
    </div>
  )
}

export function QueueEmpty({ disabled }: { disabled: boolean }) {
  const navigate = useNavigate()
  const addNzb = useAddNzbDialog()
  return (
    <EmptyState
      icon="upload"
      title="The queue is empty"
      actions={
        <>
          <Button
            variant="primary"
            icon="plus"
            shortcut="a"
            disabled={disabled}
            onClick={() => {
              addNzb.open()
            }}
          >
            Add NZB
          </Button>
          <Button
            icon="search"
            onClick={() => {
              void navigate({ to: '/' })
            }}
          >
            Go to search
          </Button>
        </>
      }
    >
      Drop NZB files here, paste a link, or search for something.
    </EmptyState>
  )
}

export function QueueError(props: {
  message: string
  /** The request never reached Downstream (ApiError status 0). */
  unreachable: boolean
  onRetry: () => void
}) {
  const { message, unreachable, onRetry } = props
  return (
    <div
      role="alert"
      className="flex flex-wrap items-center gap-3 rounded-lg border border-danger/40 bg-danger/10 px-4 py-3 text-sm"
    >
      <Icon name="alert" size={14} className="text-danger" />
      {unreachable ? (
        <span>
          {message} <span className="text-muted">The queue loads once the connection is back.</span>
        </span>
      ) : (
        <span>The queue could not be loaded: {message}</span>
      )}
      <Button size="sm" icon="retry" onClick={onRetry}>
        Try again
      </Button>
    </div>
  )
}

export function PausedBanner({ onResume, disabled }: { onResume: () => void; disabled: boolean }) {
  return (
    <div
      role="status"
      className="flex flex-wrap items-center gap-3 rounded-lg border border-warn/40 bg-warn/10 px-4 py-2.5 text-sm"
    >
      <Icon name="pause" size={14} className="text-warn" />
      <span>All downloads paused. Jobs keep their own state until you resume.</span>
      <Button size="sm" icon="play" shortcut="p" disabled={disabled} onClick={onResume}>
        Resume
      </Button>
    </div>
  )
}

const followUp: Record<WarningKind, { text: string; settings: boolean; severe: boolean }> = {
  'disk-full': {
    text: 'Downstream paused the queue so nothing is lost. Free some space, then resume.',
    settings: false,
    severe: true,
  },
  'disk-low': {
    text: 'Downloads keep running. Free some space before the queue grows.',
    settings: false,
    severe: false,
  },
  'no-server': {
    text: 'Nothing can download until a server is added.',
    settings: true,
    severe: true,
  },
  'server-login-failed': {
    text: 'Check the username and password in Settings.',
    settings: true,
    severe: false,
  },
  'server-unreachable': {
    text: 'Downstream keeps trying. If it stays down, check the host in Settings.',
    settings: true,
    severe: false,
  },
  'job-paused': {
    text: 'Check the files of the job, then resume it.',
    settings: false,
    severe: false,
  },
}

/** Warnings from the status stream: what happened, what Downstream did, what to do. */
export function WarningBanners(props: {
  warnings: StatusWarning[]
  paused: boolean
  onResume: () => void
  /** Jobs in the queue, so a job-paused warning only offers actions for a job that is there. */
  jobIds: string[] | undefined
  onResumeJob: (id: string) => void
  onShowJob: (id: string) => void
  disabled: boolean
}) {
  const navigate = useNavigate()
  return (
    <>
      {props.warnings.map((w) => {
        const info = followUp[w.kind]
        const pausedJob =
          w.kind === 'job-paused' && w.subjectId !== null && props.jobIds?.includes(w.subjectId)
            ? w.subjectId
            : null
        const tone = info.severe ? 'border-danger/40 bg-danger/10' : 'border-warn/40 bg-warn/10'
        return (
          <div
            key={`${w.kind}-${w.subjectId ?? ''}`}
            role={info.severe ? 'alert' : 'status'}
            className={`flex flex-wrap items-start gap-x-3 gap-y-2 rounded-lg border px-4 py-2.5 text-sm ${tone}`}
          >
            <Icon
              name="alert"
              size={14}
              className={`mt-[3px] shrink-0 ${info.severe ? 'text-danger' : 'text-warn'}`}
            />
            {/* Release names have no spaces: let them break anywhere, and push
                the buttons onto their own line on narrow screens. */}
            <span className="min-w-0 flex-1 basis-56 wrap-anywhere">
              {w.message} <span className="text-muted">{info.text}</span>
            </span>
            {w.kind === 'disk-full' && props.paused && (
              <Button
                size="sm"
                icon="play"
                shortcut="p"
                disabled={props.disabled}
                onClick={props.onResume}
              >
                Resume
              </Button>
            )}
            {pausedJob !== null && (
              <>
                <Button
                  size="sm"
                  icon="play"
                  disabled={props.disabled}
                  onClick={() => {
                    props.onResumeJob(pausedJob)
                  }}
                >
                  Resume job
                </Button>
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={() => {
                    props.onShowJob(pausedJob)
                  }}
                >
                  Show job
                </Button>
              </>
            )}
            {info.settings && (
              <Button
                size="sm"
                onClick={() => {
                  void navigate({ to: '/settings' })
                }}
              >
                Open Settings
              </Button>
            )}
          </div>
        )
      })}
    </>
  )
}

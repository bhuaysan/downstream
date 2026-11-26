import { Link } from '@tanstack/react-router'

import { useStatus } from '../api/queries'
import type { JobState } from '../api/types'
import { useConnection } from '../api/useConnection'
import { cn } from '../lib/cn'
import { formatBytes, formatDuration, formatSpeed } from '../lib/format'
import { SpeedSparkline } from './SpeedSparkline'
import { useQueuePause } from './useQueuePause'
import { Icon } from './ui/Icon'
import { Kbd } from './ui/Kbd'

const stageLabel: Partial<Record<JobState, string>> = {
  downloading: 'downloading',
  verifying: 'verifying',
  repairing: 'repairing',
  extracting: 'extracting',
  cleaning: 'cleaning up',
}

// The always-visible line at the bottom: speed, what is happening, queue
// size and ETA, pause, free space, warnings and the connection.
export function StatusLine() {
  const { data: status } = useStatus()
  const connection = useConnection()
  const pause = useQueuePause()

  const warning = status?.warnings[0]
  const stage = status?.currentStage ? stageLabel[status.currentStage] : undefined

  return (
    <footer className="flex h-[34px] shrink-0 items-center gap-5 overflow-hidden border-t border-line bg-bg px-4 font-mono text-xs whitespace-nowrap text-muted md:px-6">
      <ConnectionDot state={connection} />
      {status ? (
        <>
          <span className="flex items-center gap-2">
            <span className="text-fg">↓ {formatSpeed(status.paused ? 0 : status.speed)}</span>
            <SpeedSparkline
              samples={status.speedHistory}
              limit={status.speedLimit}
              className="hidden sm:block"
            />
          </span>
          {status.paused ? (
            <span className="text-warn">paused</span>
          ) : (
            stage && <span className="text-info">{stage}</span>
          )}
          <span className="hidden sm:inline">
            {status.jobsActive} active · {formatBytes(status.queueLeftBytes)} left
            {status.etaSeconds !== null && ` · ${formatDuration(status.etaSeconds)}`}
          </span>
          {status.speedLimit !== null && (
            <Link
              to="/settings/$section"
              params={{ section: 'downloads' }}
              title="Change the speed limit"
              className="hidden underline decoration-line-strong underline-offset-2 hover:text-fg md:inline"
            >
              limit {formatSpeed(status.speedLimit)}
            </Link>
          )}
          <button
            type="button"
            disabled={pause.disabled}
            onClick={() => {
              pause.setPaused(!status.paused)
            }}
            className="inline-flex items-center gap-1.5 rounded-sm px-1 hover:text-fg disabled:opacity-45 disabled:hover:text-muted"
          >
            <Icon name={status.paused ? 'play' : 'pause'} size={12} />
            {status.paused ? 'resume' : 'pause'}
            <Kbd className="h-4 min-w-4 text-[10px]">p</Kbd>
          </button>
          <span className="ml-auto flex items-center gap-5">
            {warning && (
              <span
                className={cn(
                  'flex items-center gap-1.5',
                  warning.kind === 'disk-full' ? 'text-danger' : 'text-warn',
                )}
              >
                <Icon name="alert" size={12} />
                {warning.kind === 'no-server' ? (
                  <Link
                    to="/welcome"
                    className="max-w-[40ch] truncate font-sans underline underline-offset-2 hover:text-fg"
                  >
                    {warning.message}
                  </Link>
                ) : warning.kind === 'job-paused' && warning.subjectId !== null ? (
                  <Link
                    to="/queue/$jobId"
                    params={{ jobId: warning.subjectId }}
                    className="max-w-[40ch] truncate font-sans underline underline-offset-2 hover:text-fg"
                  >
                    {warning.message}
                  </Link>
                ) : (
                  <span className="max-w-[40ch] truncate font-sans">{warning.message}</span>
                )}
              </span>
            )}
            {status.freeBytes !== null && (
              <span className="hidden lg:inline">{formatBytes(status.freeBytes)} free</span>
            )}
          </span>
        </>
      ) : (
        <span>{connection === 'offline' ? 'no connection' : 'connecting…'}</span>
      )}
    </footer>
  )
}

function ConnectionDot({ state }: { state: ReturnType<typeof useConnection> }) {
  const label = {
    connecting: 'Connecting to Downstream',
    connected: 'Connected to Downstream',
    reconnecting: 'Reconnecting to Downstream',
    offline: "Can't reach Downstream",
  }[state]
  return (
    <span
      role="img"
      aria-label={label}
      title={label}
      className={cn(
        'size-2 shrink-0 rounded-full',
        state === 'connected' && 'bg-ok',
        state === 'connecting' && 'border-[1.5px] border-line-strong',
        state === 'reconnecting' && 'border-[1.5px] border-dashed border-warn',
        state === 'offline' && 'rounded-[2px] bg-danger',
      )}
    />
  )
}

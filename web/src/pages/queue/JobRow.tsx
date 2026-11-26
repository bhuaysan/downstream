import { memo, useCallback } from 'react'

import type { Category, Job } from '../../api/types'
import { StatusDot } from '../../components/ui/Badge'
import { Icon } from '../../components/ui/Icon'
import { Kbd } from '../../components/ui/Kbd'
import { ProgressBar } from '../../components/ui/ProgressBar'
import { Td, Tr } from '../../components/ui/Table'
import { breakName } from '../../lib/breakName'
import { cn } from '../../lib/cn'
import { formatBytes, formatDuration, formatSpeed } from '../../lib/format'
import {
  canTogglePause,
  dotFor,
  isPostProcessing,
  jobProgress,
  missingLabel,
  percent,
  stateLabels,
} from '../../lib/jobState'
import { RowMenu } from './RowMenu'
import type { RowHandlers } from './rowHandlers'

interface Props {
  job: Job
  count: number
  focused: boolean
  checked: boolean
  flash: boolean
  disabled: boolean
  queuePaused: boolean
  categories: Category[]
  handlers: RowHandlers
  menuOpen: boolean
  /** Opens the menu of the job with this id, or closes it with null. */
  onMenu: (id: string | null) => void
}

/** Memoised: on a queue tick only the rows whose job changed render again. */
export const JobRow = memo(function JobRow(props: Props) {
  const { job, count, focused, checked, flash, disabled, categories, handlers, onMenu } = props
  // Stable, so an open menu does not re-run its effects on every progress tick.
  const onMenuOpenChange = useCallback(
    (open: boolean) => {
      onMenu(open ? job.id : null)
    },
    [onMenu, job.id],
  )
  const progress = jobProgress(job)
  const missing = missingLabel(job)
  // A job that was downloading when the whole queue paused is not running.
  const held = props.queuePaused && job.state === 'downloading'
  const muted = held || job.state === 'paused' || job.state === 'queued'
  // Paused by the engine itself because its files changed on disk.
  const stopped = job.state === 'paused' && job.pausedReason !== null
  const dot = held ? 'waiting' : dotFor(job.state)
  const label = held ? 'Waiting' : stopped ? 'Paused by Downstream' : stateLabels[job.state]
  return (
    <Tr
      id={`job-${job.id}`}
      selected={focused || checked}
      flash={flash}
      onClick={() => {
        handlers.onFocus(job.id)
      }}
      className="group cursor-default"
    >
      <Td className="w-8 pr-0">
        <input
          type="checkbox"
          checked={checked}
          onChange={() => {
            handlers.onCheck(job.id)
          }}
          aria-label={`Select ${job.name}`}
          className="size-3.5 accent-accent"
        />
      </Td>
      <Td mono muted className="hidden w-8 px-1 text-right sm:table-cell">
        {job.position + 1}
      </Td>
      <Td wrap className="w-full max-w-0 py-2">
        <button
          type="button"
          onClick={() => {
            handlers.onOpen(job)
          }}
          title={job.name}
          className={cn(
            'block max-w-full text-left font-mono text-xs [overflow-wrap:anywhere] hover:underline lg:truncate lg:whitespace-nowrap lg:[&_wbr]:hidden',
            muted && 'text-muted',
          )}
        >
          {breakName(job.name)}
        </button>
        {stopped && (
          <p className="mt-0.5 flex items-center gap-1 text-xs text-warn">
            <Icon name="alert" size={12} />
            {job.pausedReason}
          </p>
        )}
        {missing && (
          <p className="mt-0.5 flex items-center gap-1 text-xs text-warn">
            <Icon name="alert" size={12} />
            {missing}
          </p>
        )}
        <div className="mt-1.5 flex items-center gap-2 text-xs xl:hidden">
          <span
            className={cn(
              'inline-flex shrink-0 items-center gap-1.5 lg:hidden',
              stopped && 'text-warn',
            )}
          >
            <StatusDot state={dot} />
            {label}
          </span>
          <ProgressBar
            value={progress.value}
            tone={progress.tone}
            label={`${job.name} progress`}
            className="flex-1"
          />
          <span className="font-mono text-2xs text-muted">{percent(progress.value)}</span>
        </div>
      </Td>
      <Td muted className="hidden xl:table-cell">
        {job.category}
      </Td>
      <Td className="hidden lg:table-cell">
        <span className="inline-flex items-center gap-2">
          <StatusDot state={dot} />
          <span className={stopped ? 'text-warn' : muted ? 'text-muted' : undefined}>{label}</span>
        </span>
      </Td>
      <Td className="hidden w-36 xl:table-cell">
        <span className="flex w-32 items-center gap-2">
          <ProgressBar
            value={progress.value}
            tone={progress.tone}
            label={`${job.name} progress`}
            className="flex-1"
          />
          <span className="w-9 text-right font-mono text-2xs text-muted">
            {percent(progress.value)}
          </span>
        </span>
      </Td>
      <Td mono muted className="hidden text-right sm:table-cell">
        <span className="block">
          {isPostProcessing(job.state) ? formatBytes(job.sizeBytes) : sizeLabel(job)}
        </span>
        {job.state === 'downloading' && job.speed > 0 && (
          <span className="block text-2xs">
            {formatSpeed(job.speed)}
            {job.etaSeconds !== null && ` · ${formatDuration(job.etaSeconds)}`}
          </span>
        )}
      </Td>
      <Td className="text-right">
        <span className="inline-flex items-center gap-1.5">
          <span
            className={cn(
              'items-center gap-2 max-sm:hidden',
              focused ? 'inline-flex' : 'invisible group-focus-within:visible group-hover:visible',
            )}
          >
            {focused && (
              <span
                aria-hidden="true"
                className="hidden items-center gap-1 text-xs text-muted 2xl:inline-flex"
              >
                open <Kbd>⏎</Kbd>
              </span>
            )}
            {canTogglePause(job) && (
              <button
                type="button"
                disabled={disabled}
                aria-label={`${job.state === 'paused' ? 'Resume' : 'Pause'} ${job.name}`}
                onClick={(e) => {
                  e.stopPropagation()
                  handlers.onTogglePause(job)
                }}
                className="inline-flex size-7 items-center justify-center rounded-md border border-line-strong text-fg hover:bg-raised disabled:opacity-45"
              >
                <Icon name={job.state === 'paused' ? 'play' : 'pause'} size={14} />
              </button>
            )}
          </span>
          <RowMenu
            job={job}
            count={count}
            categories={categories}
            handlers={handlers}
            open={props.menuOpen}
            onOpenChange={onMenuOpenChange}
            disabled={disabled}
          />
        </span>
      </Td>
    </Tr>
  )
})

function sizeLabel(job: Job): string {
  return `${formatBytes(job.doneBytes)} / ${formatBytes(job.sizeBytes)}`
}

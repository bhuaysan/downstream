import { Link } from '@tanstack/react-router'
import { memo, useCallback, useEffect } from 'react'

import type { Category, Job } from '../../api/types'
import { Band } from '../../components/shell/Band'
import { bandValue, isRunning, jobStateWord } from '../../components/shell/jobView'
import { Button } from '../../components/ui/Button'
import { Icon } from '../../components/ui/Icon'
import { State } from '../../components/ui/State'
import { breakName } from '../../lib/breakName'
import { cn } from '../../lib/cn'
import { canTogglePause } from '../../lib/jobState'
import { RowMenu } from './RowMenu'
import { rowLinkId } from './rowLinkId'
import type { RowHandlers } from './rowHandlers'

/** Where the open job's row is marked: always, or only beside the detail on wide screens. */
export type OpenMark = 'always' | 'wide' | null

interface Props {
  job: Job
  /** The line under the state word, from jobView.jobLine. */
  line: string
  count: number
  /** The row the list's Tab stop sits on. */
  tabStop: boolean
  /** Keyboard focus should move here (j, k, back from the detail). */
  focusRequested: boolean
  onFocused: () => void
  open: OpenMark
  checked: boolean
  /** Some job is selected: every checkbox shows. */
  selecting: boolean
  flash: boolean
  disabled: boolean
  queuePaused: boolean
  /** Opening another job replaces the history entry instead of adding one. */
  replace: boolean
  categories: Category[]
  handlers: RowHandlers
  menuOpen: boolean
  /** Opens the menu of the job with this id, or closes it with null. */
  onMenu: (id: string | null) => void
}

// One job as in the prototype (proto.js jobRow): the name, its depth band
// (not for queued jobs), the state word with its line and the category.
// The whole row is a link to the job; the checkbox, pause and menu sit
// above it. Memoised: a queue tick re-renders only the rows that changed.
export const JobRow = memo(function JobRow(props: Props) {
  const { job, open, checked, handlers, onMenu } = props
  const onMenuOpenChange = useCallback(
    (isOpen: boolean) => {
      onMenu(isOpen ? job.id : null)
    },
    [onMenu, job.id],
  )
  // A row far down the list only exists once the window scrolled to it, so
  // the row takes focus itself when it renders with the request.
  const { focusRequested, onFocused } = props
  useEffect(() => {
    if (focusRequested) {
      const link = document.getElementById(rowLinkId(job.id))
      link?.focus({ preventScroll: true })
      // Back from the detail the list shows at the top: bring the row into view.
      const row = link?.parentElement?.getBoundingClientRect()
      if (row && (row.top < 0 || row.bottom > window.innerHeight)) {
        link?.parentElement?.scrollIntoView({ block: 'center' })
      }
      // A hidden list cannot take focus: keep the request until it shows.
      if (link !== null && document.activeElement === link) {
        onFocused()
      }
    }
  }, [focusRequested, onFocused, job.id])
  const [kind, word] = jobStateWord(job, props.queuePaused)
  const isPaused = job.state === 'paused'
  return (
    <li
      data-job={job.id}
      className={cn(
        'group/row relative -mx-3 grid grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-x-3 rounded-control border-t border-rise px-3 py-3.5 transition-colors',
        'hover:border-transparent hover:bg-rise [&:hover+li]:border-transparent',
        // The open job: raised, plus a bar at its left edge so it does not rest on colour alone.
        open === 'always' &&
          'border-transparent bg-rise before:absolute before:inset-y-3 before:left-0 before:w-[3px] before:rounded-r-part before:bg-ink-2 [&+li]:border-transparent',
        open === 'wide' &&
          'min-[1100px]:border-transparent min-[1100px]:bg-rise min-[1100px]:before:absolute min-[1100px]:before:inset-y-3 min-[1100px]:before:left-0 min-[1100px]:before:w-[3px] min-[1100px]:before:rounded-r-part min-[1100px]:before:bg-ink-2 min-[1100px]:[&+li]:border-transparent',
        props.flash && 'animate-flash',
      )}
    >
      <span
        className={cn(
          'relative z-[1] flex self-start pt-0.5',
          // Hidden until hovered, focused or something is selected; touch always shows it.
          !props.selecting &&
            'pointer-fine:opacity-0 pointer-fine:group-focus-within/row:opacity-100 pointer-fine:group-hover/row:opacity-100',
        )}
      >
        <input
          type="checkbox"
          checked={checked}
          onChange={() => {
            handlers.onCheck(job.id)
          }}
          aria-label={`Select ${job.name}`}
          className="size-[15px] pointer-coarse:size-5"
        />
      </span>
      <div className="min-w-0">
        <div
          className={cn('text-body [overflow-wrap:anywhere]', isPaused ? 'text-ink-2' : 'text-ink')}
        >
          {breakName(job.name)}
        </div>
        {job.state !== 'queued' && (
          <Band
            value={bandValue(job)}
            running={isRunning(job, props.queuePaused)}
            label={`${job.name}, ${word}`}
            className="mt-2.5 mb-2"
          />
        )}
        <div
          className={cn(
            'flex flex-wrap items-center gap-x-3.5 gap-y-1 text-small text-mute',
            job.state === 'queued' && 'mt-1',
          )}
        >
          <State state={kind} className="text-ink-2">
            {word}
          </State>
          <span>{props.line}</span>
          <span>{job.category}</span>
        </div>
        {job.pausedReason && <p className="mt-1 text-small text-ink-2">{job.pausedReason}</p>}
      </div>
      <Link
        id={rowLinkId(job.id)}
        to="/queue/$jobId"
        params={{ jobId: job.id }}
        replace={props.replace}
        tabIndex={props.tabStop ? 0 : -1}
        data-row-link=""
        aria-current={open === 'always' ? 'page' : undefined}
        aria-label={`Details for ${job.name}, ${word}`}
        onFocus={() => {
          handlers.onFocus(job.id)
        }}
        className="absolute inset-0 rounded-control focus-visible:outline-offset-[-2px]"
      />
      <div className="relative z-[1] flex items-center gap-1 self-start">
        {canTogglePause(job) && (
          <Button
            variant="ghost"
            disabled={props.disabled}
            aria-label={`${isPaused ? 'Resume' : 'Pause'} ${job.name}`}
            onClick={() => {
              handlers.onTogglePause(job)
            }}
            className="size-8 px-0 pointer-coarse:size-11"
          >
            <Icon name={isPaused ? 'play' : 'pause'} />
          </Button>
        )}
        <RowMenu
          job={job}
          count={props.count}
          categories={props.categories}
          handlers={handlers}
          open={props.menuOpen}
          onOpenChange={onMenuOpenChange}
          disabled={props.disabled}
        />
      </div>
    </li>
  )
})

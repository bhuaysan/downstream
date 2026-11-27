import type { KeyboardEvent } from 'react'

import type { Category, Job } from '../../api/types'
import { jobLine } from '../../components/shell/jobView'
import { JobRow, type OpenMark } from './JobRow'
import type { RowHandlers } from './rowHandlers'
import { WindowedList } from './WindowedList'

interface Props {
  jobs: Job[]
  /** The row the Tab stop sits on; the open job or the first one when null. */
  focusedId: string | null
  /** Move keyboard focus to this row once it is rendered; cleared by onFocused. */
  focusRequest: string | null
  onFocused: () => void
  /** The job the detail column shows, and how its row is marked. */
  openId: string | null
  openMark: OpenMark
  checked: ReadonlySet<string>
  flashing: ReadonlySet<string>
  disabled: boolean
  queuePaused: boolean
  /** Opening a row replaces the history entry (a job is open already). */
  replace: boolean
  categories: Category[]
  handlers: RowHandlers
  menuFor: string | null
  onMenu: (id: string | null) => void
}

/** Keys on these belong to the control, not to the list; the row link is the list's own. */
const control = 'button, input, select, textarea, [role="menuitem"], a:not([data-row-link])'

export function JobList(props: Props) {
  const { jobs, checked, disabled, handlers, focusRequest } = props
  const stopId = props.focusedId ?? props.openId
  const index = Math.max(
    0,
    jobs.findIndex((j) => j.id === stopId),
  )
  const current = jobs[index]

  const onKeyDown = (e: KeyboardEvent<HTMLUListElement>) => {
    const onControl = e.target instanceof Element && e.target.closest(control) !== null
    if (!current || onControl || e.ctrlKey || e.metaKey || e.altKey) {
      return
    }
    const step = (delta: number) => {
      const next = jobs[Math.min(Math.max(index + delta, 0), jobs.length - 1)]
      if (next) {
        handlers.onFocusRow(next.id)
      }
    }
    const arrow = e.key.startsWith('Arrow')
    if (e.key === 'j' || e.key === 'ArrowDown') {
      e.preventDefault()
      if (e.shiftKey && arrow) {
        if (!disabled) {
          handlers.onMove(current, 'down')
        }
      } else {
        step(1)
      }
    } else if (e.key === 'k' || e.key === 'ArrowUp') {
      e.preventDefault()
      if (e.shiftKey && arrow) {
        if (!disabled) {
          handlers.onMove(current, 'up')
        }
      } else {
        step(-1)
      }
    } else if (e.key === 'Home' || e.key === 'End') {
      e.preventDefault()
      const edge = e.key === 'Home' ? jobs[0] : jobs.at(-1)
      if (edge) {
        handlers.onFocusRow(edge.id)
      }
    } else if (e.key === ' ') {
      e.preventDefault()
      if (!disabled) {
        handlers.onTogglePause(current)
      }
    } else if (e.key === 'o' || e.key === 'ArrowRight') {
      // Enter is the link's own key.
      e.preventDefault()
      handlers.onOpen(current)
    } else if (e.key === 'x') {
      e.preventDefault()
      handlers.onCheck(current.id)
    } else if (e.key === 'Delete') {
      e.preventDefault()
      if (!disabled) {
        const selected = jobs.filter((j) => checked.has(j.id))
        handlers.onDelete(selected.length > 0 ? selected : [current])
      }
    }
  }

  return (
    <WindowedList
      items={jobs}
      rowKey={(job) => job.id}
      activeKey={focusRequest ?? props.focusedId}
      aria-label="Jobs. j and k move, Enter opens, Space pauses, x selects, Delete removes."
      onKeyDown={onKeyDown}
      className="flex flex-col"
      renderRow={(job) => (
        <JobRow
          key={job.id}
          job={job}
          line={jobLine(job, jobs, props.queuePaused)}
          count={jobs.length}
          tabStop={job.id === current?.id}
          focusRequested={job.id === focusRequest}
          onFocused={props.onFocused}
          open={job.id === props.openId ? props.openMark : null}
          checked={checked.has(job.id)}
          selecting={checked.size > 0}
          flash={props.flashing.has(job.id)}
          disabled={disabled}
          queuePaused={props.queuePaused}
          replace={props.replace}
          categories={props.categories}
          handlers={handlers}
          menuOpen={props.menuFor === job.id}
          onMenu={props.onMenu}
        />
      )}
    />
  )
}

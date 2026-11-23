import { useEffect, type KeyboardEvent, type Ref } from 'react'

import type { Category, Job } from '../../api/types'
import { Table, Th, THead } from '../../components/ui/Table'
import { JobRow } from './JobRow'
import type { RowHandlers } from './rowHandlers'

interface Props {
  jobs: Job[]
  focusedId: string | null
  checked: ReadonlySet<string>
  flashing: ReadonlySet<string>
  disabled: boolean
  queuePaused: boolean
  categories: Category[]
  handlers: RowHandlers
  menuFor: string | null
  onMenu: (id: string | null) => void
  containerRef: Ref<HTMLDivElement>
}

const interactive = 'button, input, a, select, textarea, [role="menuitem"]'

export function QueueTable(props: Props) {
  const { jobs, focusedId, checked, flashing, disabled, categories, handlers, containerRef } = props
  const index = Math.max(
    0,
    jobs.findIndex((j) => j.id === focusedId),
  )
  const current = jobs[index]

  useEffect(() => {
    if (focusedId) {
      document.getElementById(`job-${focusedId}`)?.scrollIntoView({ block: 'nearest' })
    }
  }, [focusedId])

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    // Keys typed on a button, checkbox or menu belong to that control.
    const onControl = e.target instanceof Element && e.target.closest(interactive) !== null
    if (!current || onControl || e.ctrlKey || e.metaKey || e.altKey) {
      return
    }
    const step = (delta: number) => {
      const next = jobs[Math.min(Math.max(index + delta, 0), jobs.length - 1)]
      if (next) {
        handlers.onFocus(next.id)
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
    } else if (e.key === ' ') {
      e.preventDefault()
      if (!disabled) {
        handlers.onTogglePause(current)
      }
    } else if (e.key === 'Enter' || e.key === 'o' || e.key === 'ArrowRight') {
      e.preventDefault()
      handlers.onOpen(current)
    } else if (e.key === 'x') {
      e.preventDefault()
      handlers.onCheck(current.id)
    } else if (e.key === 'Delete') {
      e.preventDefault()
      const selected = jobs.filter((j) => checked.has(j.id))
      handlers.onDelete(selected.length > 0 ? selected : [current])
    }
  }

  return (
    <div
      ref={containerRef}
      tabIndex={0}
      role="group"
      aria-activedescendant={current ? `job-${current.id}` : undefined}
      onKeyDown={onKeyDown}
      aria-label="Queue. j and k move, Space pauses, Enter opens details, x selects, Delete removes."
      className="rounded-lg focus-visible:outline-offset-4"
    >
      <Table className="overflow-visible!">
        <THead>
          <tr>
            <Th className="w-8">
              <span className="sr-only">Select</span>
            </Th>
            <Th className="hidden w-8 px-1 text-right sm:table-cell">#</Th>
            <Th className="w-full">Name</Th>
            <Th className="hidden xl:table-cell">Category</Th>
            <Th className="hidden lg:table-cell">State</Th>
            <Th className="hidden xl:table-cell">Progress</Th>
            <Th className="hidden text-right sm:table-cell">Size</Th>
            <Th>
              <span className="sr-only">Actions</span>
            </Th>
          </tr>
        </THead>
        <tbody>
          {jobs.map((job) => (
            <JobRow
              key={job.id}
              job={job}
              count={jobs.length}
              focused={job.id === current?.id}
              checked={checked.has(job.id)}
              flash={flashing.has(job.id)}
              disabled={disabled}
              queuePaused={props.queuePaused}
              categories={categories}
              handlers={handlers}
              menuOpen={props.menuFor === job.id}
              onMenuOpenChange={(open) => {
                props.onMenu(open ? job.id : null)
              }}
            />
          ))}
        </tbody>
      </Table>
    </div>
  )
}

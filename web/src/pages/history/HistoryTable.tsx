import { useEffect, type KeyboardEvent, type Ref } from 'react'

import type { HistoryItem } from '../../api/types'
import { primaryRetry } from '../../components/jobDetail/retryLabels'
import { Table, Th, THead } from '../../components/ui/Table'
import { HistoryRow } from './HistoryRow'
import type { RowHandlers } from './rowHandlers'

interface Props {
  items: HistoryItem[]
  focusedId: string | null
  flashing: ReadonlySet<string>
  disabled: boolean
  handlers: RowHandlers
  menuFor: string | null
  onMenu: (id: string | null) => void
  containerRef: Ref<HTMLDivElement>
}

const interactive = 'button, input, a, select, textarea, [role="menuitem"]'

export function HistoryTable(props: Props) {
  const { items, focusedId, flashing, disabled, handlers, containerRef } = props
  const index = Math.max(
    0,
    items.findIndex((i) => i.id === focusedId),
  )
  const current = items[index]

  useEffect(() => {
    if (focusedId) {
      document.getElementById(`history-${focusedId}`)?.scrollIntoView({ block: 'nearest' })
    }
  }, [focusedId])

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    // Keys typed on a button or menu belong to that control.
    const onControl = e.target instanceof Element && e.target.closest(interactive) !== null
    if (!current || onControl || e.ctrlKey || e.metaKey || e.altKey) {
      return
    }
    const step = (delta: number) => {
      const next = items[Math.min(Math.max(index + delta, 0), items.length - 1)]
      if (next) {
        handlers.onFocus(next.id)
      }
    }
    if (e.key === 'j' || e.key === 'ArrowDown') {
      e.preventDefault()
      step(1)
    } else if (e.key === 'k' || e.key === 'ArrowUp') {
      e.preventDefault()
      step(-1)
    } else if (e.key === 'Enter' || e.key === 'o' || e.key === 'ArrowRight') {
      e.preventDefault()
      handlers.onOpen(current)
    } else if (e.key === 'r') {
      e.preventDefault()
      const stage = primaryRetry(current.retryStages)
      if (stage && !disabled) {
        handlers.onRetry(current, stage)
      }
    } else if (e.key === 'Delete') {
      e.preventDefault()
      if (!disabled) {
        handlers.onDelete(current)
      }
    }
  }

  return (
    <div
      ref={containerRef}
      tabIndex={0}
      role="group"
      aria-activedescendant={current ? `history-${current.id}` : undefined}
      onKeyDown={onKeyDown}
      aria-label="History. j and k move, Enter opens details, r retries a failed job, Delete removes the entry."
      className="rounded-surface focus-visible:outline-offset-4"
    >
      <Table className="overflow-visible!">
        <THead>
          <tr>
            <Th className="w-full">Name</Th>
            <Th className="hidden xl:table-cell">Category</Th>
            <Th className="hidden lg:table-cell">Status</Th>
            <Th className="hidden text-right sm:table-cell">Size</Th>
            <Th className="hidden text-right sm:table-cell">Finished</Th>
            <Th className="hidden text-right lg:table-cell">Duration</Th>
            <Th>
              <span className="sr-only">Actions</span>
            </Th>
          </tr>
        </THead>
        <tbody>
          {items.map((item) => (
            <HistoryRow
              key={item.id}
              item={item}
              focused={item.id === current?.id}
              flash={flashing.has(item.id)}
              disabled={disabled}
              handlers={handlers}
              menuOpen={props.menuFor === item.id}
              onMenuOpenChange={(open) => {
                props.onMenu(open ? item.id : null)
              }}
            />
          ))}
        </tbody>
      </Table>
    </div>
  )
}

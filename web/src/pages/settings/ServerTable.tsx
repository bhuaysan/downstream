import { useEffect, type KeyboardEvent } from 'react'

import type { Server } from '../../api/types'
import { Table, Th, THead } from '../../components/ui/Table'
import { ServerRow, type ServerRowHandlers } from './ServerRow'

interface Props {
  servers: Server[]
  focusedId: string | null
  disabled: boolean
  handlers: ServerRowHandlers
}

const interactive = 'button, input, a, select, textarea, [role="menuitem"]'

export function ServerTable({ servers, focusedId, disabled, handlers }: Props) {
  const index = Math.max(
    0,
    servers.findIndex((s) => s.id === focusedId),
  )
  const current = servers[index]

  useEffect(() => {
    if (focusedId) {
      document.getElementById(`server-${focusedId}`)?.scrollIntoView({ block: 'nearest' })
    }
  }, [focusedId])

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const onControl = e.target instanceof Element && e.target.closest(interactive) !== null
    if (!current || onControl || e.ctrlKey || e.metaKey || e.altKey) {
      return
    }
    const step = (delta: number) => {
      const next = servers[Math.min(Math.max(index + delta, 0), servers.length - 1)]
      if (next) {
        handlers.onFocus(next.id)
      }
    }
    const arrow = e.key.startsWith('Arrow')
    if (e.key === 'j' || e.key === 'ArrowDown') {
      e.preventDefault()
      if (e.shiftKey && arrow) {
        if (!disabled) {
          handlers.onMove(current, 1)
        }
      } else {
        step(1)
      }
    } else if (e.key === 'k' || e.key === 'ArrowUp') {
      e.preventDefault()
      if (e.shiftKey && arrow) {
        if (!disabled) {
          handlers.onMove(current, -1)
        }
      } else {
        step(-1)
      }
    } else if (e.key === 'Enter' || e.key === 'o') {
      e.preventDefault()
      handlers.onEdit(current)
    } else if (e.key === 'Delete' && !disabled) {
      e.preventDefault()
      handlers.onDelete(current)
    }
  }

  return (
    <div
      tabIndex={0}
      role="group"
      aria-activedescendant={current ? `server-${current.id}` : undefined}
      onKeyDown={onKeyDown}
      aria-label="Servers in the order they are tried. j and k move, Shift with the arrow keys changes the order, Enter edits, Delete removes."
      className="rounded-surface focus-visible:outline-offset-4"
    >
      <Table className="overflow-visible!">
        <THead>
          <tr>
            <Th className="w-8 px-1 text-right">
              <span className="sr-only">Order</span>
              <span aria-hidden="true">#</span>
            </Th>
            <Th className="w-full">Name</Th>
            <Th className="hidden md:table-cell">Host</Th>
            <Th className="hidden lg:table-cell">TLS</Th>
            <Th className="hidden text-right sm:table-cell">Connections</Th>
            <Th className="hidden sm:table-cell">Status</Th>
            <Th className="hidden xl:table-cell">Last test</Th>
            <Th>
              <span className="sr-only">Actions</span>
            </Th>
          </tr>
        </THead>
        <tbody>
          {servers.map((server, i) => (
            <ServerRow
              key={server.id}
              server={server}
              index={i}
              count={servers.length}
              focused={server.id === current?.id}
              disabled={disabled}
              handlers={handlers}
            />
          ))}
        </tbody>
      </Table>
    </div>
  )
}

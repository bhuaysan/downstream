import { useRef } from 'react'

import { useUpdateServer } from '../../api/settingsMutations'
import type { Server } from '../../api/types'
import { useToast } from '../../components/ui/toastContext'
import { inputFromServer } from './serverForm'

/** Reordering saved servers without the form. `servers` is in priority order. */
export function useServerActions(servers: Server[]) {
  const toast = useToast()
  const update = useUpdateServer()
  // A move renumbers from the list as rendered. A second move before the
  // first one's refetch lands would start from stale priorities and could
  // give two servers the same one, so moves are ignored while one is pending.
  // The buttons stay enabled so keyboard focus does not drop off them.
  const moving = useRef(false)

  /** Swaps a server with its neighbour by renumbering priorities to 0..n-1. */
  const move = async (server: Server, delta: -1 | 1) => {
    if (moving.current) {
      return
    }
    const order = [...servers]
    const from = order.findIndex((s) => s.id === server.id)
    const to = from + delta
    const other = order[to]
    if (from < 0 || !other) {
      return
    }
    order[to] = server
    order[from] = other
    const changed = order.flatMap((s, priority) =>
      s.priority === priority ? [] : [{ s, priority }],
    )
    moving.current = true
    try {
      // allSettled: the guard must hold until every update has finished, even
      // when one of them fails early.
      const results = await Promise.allSettled(
        changed.map(({ s, priority }) =>
          update.mutateAsync({ id: s.id, input: { ...inputFromServer(s), priority } }),
        ),
      )
      const failed = results.find((r) => r.status === 'rejected')
      if (failed) {
        throw failed.reason
      }
    } catch (e) {
      toast.show({
        tone: 'error',
        title: `Could not move ${server.name}`,
        detail: e instanceof Error ? e.message : undefined,
      })
    } finally {
      moving.current = false
    }
  }

  return { move }
}

import { useUpdateServer } from '../../api/settingsMutations'
import type { Server } from '../../api/types'
import { useToast } from '../../components/ui/toastContext'
import { inputFromServer } from './serverForm'

/** Reordering saved servers without the form. `servers` is in priority order. */
export function useServerActions(servers: Server[]) {
  const toast = useToast()
  const update = useUpdateServer()

  /** Swaps a server with its neighbour by renumbering priorities to 0..n-1. */
  const move = async (server: Server, delta: -1 | 1) => {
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
    try {
      await Promise.all(
        changed.map(({ s, priority }) =>
          update.mutateAsync({ id: s.id, input: { ...inputFromServer(s), priority } }),
        ),
      )
    } catch (e) {
      toast.show({
        tone: 'error',
        title: `Could not move ${server.name}`,
        detail: e instanceof Error ? e.message : undefined,
      })
    }
  }

  return { move }
}

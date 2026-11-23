import { useTestServer, useUpdateServer } from '../../api/settingsMutations'
import type { Server } from '../../api/types'
import { useToast } from '../../components/ui/toastContext'
import { inputFromServer } from './serverForm'

/** Actions on saved servers that do not need the form. `servers` is in priority order. */
export function useServerActions(servers: Server[]) {
  const toast = useToast()
  const update = useUpdateServer()
  const test = useTestServer()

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

  const runTest = async (server: Server) => {
    try {
      const r = await test.mutateAsync({ id: server.id })
      toast.show(
        r.ok
          ? {
              tone: 'success',
              title: `${server.name} works`,
              detail: `Connected and logged in with ${String(r.connections ?? 0)} connections.`,
            }
          : { tone: 'error', title: `${server.name} failed the test`, detail: r.message },
      )
    } catch (e) {
      toast.show({
        tone: 'error',
        title: 'The test could not run',
        detail: e instanceof Error ? e.message : undefined,
      })
    }
  }

  return { move, runTest, testing: test.isPending }
}

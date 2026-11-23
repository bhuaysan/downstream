import { useEffect, useRef, useState } from 'react'

import type { HistoryItem } from '../../api/types'

/**
 * Ids of entries that just arrived at the top of the list, for one second,
 * so the row can flash once. Paging in older entries or changing a filter
 * does not count.
 */
export function useNewFlash(items: HistoryItem[]): ReadonlySet<string> {
  const previous = useRef<string[]>([])
  const [flashing, setFlashing] = useState<ReadonlySet<string>>(new Set())
  const timer = useRef<number | undefined>(undefined)

  useEffect(
    () => () => {
      window.clearTimeout(timer.current)
    },
    [],
  )

  useEffect(() => {
    const before = previous.current
    const ids = items.map((i) => i.id)
    previous.current = ids
    const anchor = before[0]
    const at = anchor === undefined ? -1 : ids.indexOf(anchor)
    if (at <= 0) {
      return
    }
    const known = new Set(before)
    const arrived = ids.slice(0, at).filter((id) => !known.has(id))
    if (arrived.length > 0) {
      setFlashing(new Set(arrived))
      window.clearTimeout(timer.current)
      timer.current = window.setTimeout(() => {
        setFlashing(new Set())
      }, 1000)
    }
  }, [items])

  return flashing
}

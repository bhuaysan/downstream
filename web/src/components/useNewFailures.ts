import { useRouterState } from '@tanstack/react-router'
import { useEffect, useState } from 'react'

import { useHistory } from '../api/queries'

const key = 'downstream.history.seenFailed'

function readSeen(): number {
  try {
    return Number(localStorage.getItem(key) ?? 0)
  } catch {
    // Storage is blocked: every failure counts as new, which only shows a badge.
    return 0
  }
}

/**
 * Failed jobs added since the user last looked at History, for the badge on
 * its navigation item. "Seen" is a per-browser convenience in localStorage.
 */
export function useNewFailures(): number {
  const { data } = useHistory({ status: 'failed', limit: 1 })
  const failed = data?.pages[0]?.failedCount ?? 0
  const onHistory = useRouterState({ select: (s) => s.location.pathname.startsWith('/history') })
  const [seen, setSeen] = useState(readSeen)

  // Looking at History marks every failure as seen.
  if (onHistory && data && failed !== seen) {
    setSeen(failed)
  }
  useEffect(() => {
    try {
      localStorage.setItem(key, String(seen))
    } catch {
      // Storage is blocked: the badge comes back on the next load.
    }
  }, [seen])

  return onHistory ? 0 : Math.max(0, failed - seen)
}

import { useState } from 'react'

import type { SearchResult, SearchSnapshot } from '../../api/types'

/**
 * Results must not jump under the cursor while indexers are still
 * answering. The first results that arrive are pinned in their order; later
 * ones wait as "pending" until the user shows them or the search finishes.
 */
export function useStableResults(snapshot: SearchSnapshot | undefined) {
  const [pinned, setPinned] = useState<{ searchId: string; ids: string[] } | null>(null)

  const results = snapshot?.results ?? []
  const running = snapshot?.running ?? false

  // A finished search drops its pin, so a retry that runs the search again
  // pins what is shown then. Otherwise the old pin hides every result that
  // arrived after it.
  if (pinned !== null && !running) {
    setPinned(null)
  }

  // Adjusting state while rendering (not in an effect) avoids a frame with
  // the unpinned order.
  if (snapshot && running && results.length > 0 && pinned?.searchId !== snapshot.id) {
    setPinned({ searchId: snapshot.id, ids: results.map((r) => r.id) })
  }

  if (!snapshot || !running || pinned?.searchId !== snapshot.id) {
    return { shown: results, pending: 0, showAll: () => undefined }
  }

  const byId = new Map(results.map((r) => [r.id, r]))
  const shown = pinned.ids
    .map((id) => byId.get(id))
    .filter((r): r is SearchResult => r !== undefined)
  return {
    shown,
    pending: results.length - shown.length,
    showAll: () => {
      setPinned({ searchId: snapshot.id, ids: results.map((r) => r.id) })
    },
  }
}

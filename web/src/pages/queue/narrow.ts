import { useSyncExternalStore } from 'react'

/** Below this the job detail replaces the list (proto.css, medium widths). */
export const narrowQuery = '(max-width: 1099px)'

function subscribe(onChange: () => void): () => void {
  const media = window.matchMedia(narrowQuery)
  media.addEventListener('change', onChange)
  return () => {
    media.removeEventListener('change', onChange)
  }
}

/** True while the list and the detail take turns instead of sitting side by side. */
export function useNarrow(): boolean {
  return useSyncExternalStore(subscribe, () => window.matchMedia(narrowQuery).matches)
}

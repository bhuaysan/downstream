import { useEffect, useRef, useState } from 'react'

const savedMs = 2500

/**
 * Edits on top of the stored value, for the forms that live on the page
 * (paths, downloads). No edits means the form shows what is stored, so there
 * is nothing to sync when the data refreshes.
 */
export function usePageForm<T>(stored: T | undefined) {
  const [edits, setEdits] = useState<T | null>(null)
  const [justSaved, setJustSaved] = useState(false)
  const timer = useRef<number | undefined>(undefined)

  useEffect(() => {
    return () => {
      window.clearTimeout(timer.current)
    }
  }, [])

  const value = edits ?? stored
  const dirty =
    edits !== null && stored !== undefined && JSON.stringify(edits) !== JSON.stringify(stored)

  return {
    value,
    dirty,
    justSaved,
    edit: (next: T) => {
      setJustSaved(false)
      setEdits(next)
    },
    discard: () => {
      setEdits(null)
    },
    /** Call after a successful save: drops the edits and shows "Saved" briefly. */
    saved: () => {
      setEdits(null)
      setJustSaved(true)
      window.clearTimeout(timer.current)
      timer.current = window.setTimeout(() => {
        setJustSaved(false)
      }, savedMs)
    },
  }
}

import { useEffect, useRef, useState } from 'react'

import type { Job, JobState } from '../../api/types'

/** Ids of jobs whose state just changed, for one second, so the row can flash once. */
export function useStateFlash(jobs: Job[] | undefined): ReadonlySet<string> {
  const previous = useRef(new Map<string, JobState>())
  const [flashing, setFlashing] = useState<ReadonlySet<string>>(new Set())
  const timer = useRef<number | undefined>(undefined)

  useEffect(
    () => () => {
      window.clearTimeout(timer.current)
    },
    [],
  )

  useEffect(() => {
    if (!jobs) {
      return
    }
    const changed = jobs
      .filter((j) => {
        const before = previous.current.get(j.id)
        return before !== undefined && before !== j.state
      })
      .map((j) => j.id)
    previous.current = new Map(jobs.map((j) => [j.id, j.state]))
    if (changed.length > 0) {
      setFlashing(new Set(changed))
      window.clearTimeout(timer.current)
      timer.current = window.setTimeout(() => {
        setFlashing(new Set())
      }, 1000)
    }
  }, [jobs])

  return flashing
}

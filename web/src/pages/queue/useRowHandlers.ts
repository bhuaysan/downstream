import { useLayoutEffect, useMemo, useRef } from 'react'

import type { Job } from '../../api/types'
import type { useJobActions } from '../../components/useJobActions'
import type { RowHandlers } from './rowHandlers'

interface Deps {
  jobs: Job[] | undefined
  actions: ReturnType<typeof useJobActions>
  setFocusedId: (id: string) => void
  requestFocus: (id: string) => void
  toggleChecked: (id: string) => void
  open: (job: Job) => void
  setDeleting: (jobs: Job[]) => void
}

/**
 * Row callbacks that keep their identity across queue and status ticks, so
 * memoised rows only re-render when their own job changes. They call the
 * latest page state through a ref.
 */
export function useRowHandlers(deps: Deps): RowHandlers {
  const latest = useRef(deps)
  useLayoutEffect(() => {
    latest.current = deps
  })
  return useMemo<RowHandlers>(
    () => ({
      onFocus: (id) => {
        latest.current.setFocusedId(id)
      },
      onFocusRow: (id) => {
        latest.current.setFocusedId(id)
        latest.current.requestFocus(id)
      },
      onCheck: (id) => {
        latest.current.toggleChecked(id)
      },
      onOpen: (job) => {
        latest.current.open(job)
      },
      onTogglePause: (job) => void latest.current.actions.togglePause(job),
      onMove: (job, to) =>
        void latest.current.actions.move(job, to, latest.current.jobs?.length ?? 0),
      onCategory: (job, category) => void latest.current.actions.setCategory(job, category),
      onDelete: (jobs) => {
        latest.current.setDeleting(jobs)
      },
    }),
    [],
  )
}

import type { Job } from '../../api/types'
import type { MoveTarget } from '../../components/useJobActions'

/** What a queue row can ask for. The page wires these to the mutations. */
export interface RowHandlers {
  /** A row link got focus: it becomes the list's Tab stop. */
  onFocus: (id: string) => void
  /** Move keyboard focus to this row (j, k, Home, End). */
  onFocusRow: (id: string) => void
  onCheck: (id: string) => void
  onOpen: (job: Job) => void
  onTogglePause: (job: Job) => void
  onMove: (job: Job, to: MoveTarget) => void
  onCategory: (job: Job, category: string) => void
  onDelete: (jobs: Job[]) => void
}

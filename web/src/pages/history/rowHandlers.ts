import type { HistoryItem, RetryStage } from '../../api/types'

/** What a history row can ask for. The page wires these to the mutations. */
export interface RowHandlers {
  onFocus: (id: string) => void
  onOpen: (item: HistoryItem) => void
  onRetry: (item: HistoryItem, stage: RetryStage) => void
  onDelete: (item: HistoryItem) => void
}

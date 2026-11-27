import { useQueue, useStatus } from '../../api/queries'

/**
 * When Downstream last sent the status or the queue (a fetch or an event),
 * in ms since the epoch; null when nothing has arrived yet. Shown while
 * offline as "Last seen".
 */
export function useLastSeen(): number | null {
  const status = useStatus()
  const queue = useQueue()
  const at = Math.max(status.dataUpdatedAt, queue.dataUpdatedAt)
  return at > 0 ? at : null
}

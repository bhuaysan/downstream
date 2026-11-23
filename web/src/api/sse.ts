import type { ConnectionState, ServerEvent } from './types'

const eventTypes: ServerEvent['type'][] = [
  'status',
  'job.updated',
  'job.removed',
  'queue.paused',
  'history.added',
  'search.snapshot',
]

const offlineAfterMs = 10_000
const reopenAfterMs = 3_000

/**
 * Opens GET /api/events. EventSource retries on its own after a drop; when
 * the browser gives up (readyState CLOSED) we open a fresh one. The stream is
 * reported offline once it has been down for more than ten seconds.
 */
export function openEventStream(
  onEvent: (event: ServerEvent) => void,
  onConnection: (state: ConnectionState) => void,
): () => void {
  let source: EventSource | null = null
  let offlineTimer: ReturnType<typeof setTimeout> | undefined
  let reopenTimer: ReturnType<typeof setTimeout> | undefined
  let down = false
  let closed = false

  const open = () => {
    const es = new EventSource('/api/events')
    source = es
    es.onopen = () => {
      clearTimeout(offlineTimer)
      down = false
      onConnection('connected')
    }
    es.onerror = () => {
      if (!down) {
        down = true
        onConnection('reconnecting')
        offlineTimer = setTimeout(() => {
          onConnection('offline')
        }, offlineAfterMs)
      }
      if (es.readyState === EventSource.CLOSED && !closed) {
        reopenTimer = setTimeout(open, reopenAfterMs)
      }
    }
    for (const type of eventTypes) {
      es.addEventListener(type, (message) => {
        // The server sends the payload that belongs to `type` as JSON. A
        // broken event is dropped: the next one, or the refetch after a
        // reconnect, brings the cache back in line.
        let data: unknown
        try {
          data = JSON.parse((message as MessageEvent<string>).data)
        } catch (err) {
          console.warn(`Dropped a malformed ${type} event`, err)
          return
        }
        onEvent({ type, data } as ServerEvent)
      })
    }
  }
  open()

  return () => {
    closed = true
    clearTimeout(offlineTimer)
    clearTimeout(reopenTimer)
    source?.close()
  }
}

import { isUnauthorized } from './auth'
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

export interface StreamAuth {
  /** Resolves when the session is valid, rejects with an ApiError otherwise. */
  probe: (signal: AbortSignal) => Promise<unknown>
  onUnauthorized: () => void
}

/**
 * What to do once the probe answered after the stream closed. Only a 401
 * means the session is gone; success, an unreachable daemon (status 0) and
 * 5xx all mean "try the stream again".
 */
export function afterProbe(err: unknown): 'login' | 'reopen' {
  return isUnauthorized(err) ? 'login' : 'reopen'
}

/**
 * Opens GET /api/events. EventSource retries on its own after a drop; when
 * the browser gives up (readyState CLOSED) we open a fresh one. The stream is
 * reported offline once it has been down for more than ten seconds. When the
 * browser gives up, the session is probed first: a 401 sends the user to the
 * login instead of reopening.
 */
export function openEventStream(
  onEvent: (event: ServerEvent) => void,
  onConnection: (state: ConnectionState) => void,
  auth: StreamAuth,
): () => void {
  let source: EventSource | null = null
  let offlineTimer: ReturnType<typeof setTimeout> | undefined
  let reopenTimer: ReturnType<typeof setTimeout> | undefined
  let down = false
  let closed = false
  const probeAbort = new AbortController()

  const probeThenReopen = () => {
    auth.probe(probeAbort.signal).then(
      () => {
        reopenSoon()
      },
      (err: unknown) => {
        if (closed) {
          return
        }
        if (afterProbe(err) === 'login') {
          clearTimeout(offlineTimer)
          auth.onUnauthorized()
        } else {
          reopenSoon()
        }
      },
    )
  }

  const reopenSoon = () => {
    if (!closed) {
      reopenTimer = setTimeout(open, reopenAfterMs)
    }
  }

  const open = () => {
    const es = new EventSource('/api/events')
    source = es
    es.onopen = () => {
      clearTimeout(offlineTimer)
      clearTimeout(reopenTimer)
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
        probeThenReopen()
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
    probeAbort.abort()
    clearTimeout(offlineTimer)
    clearTimeout(reopenTimer)
    source?.close()
  }
}

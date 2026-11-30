import { isUnauthorized } from './auth'
import type { ConnectionState, ServerEvent } from './types'

const eventTypes: ServerEvent['type'][] = [
  'status',
  'job.updated',
  'job.removed',
  'queue.paused',
  'queue.changed',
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
 *
 * A hidden tab holds no stream: browsers allow only six HTTP/1.1 connections
 * per origin, so background tabs would block the visible one. The stream
 * closes on purpose when the tab hides (no offline state) and opens again
 * when it shows. Its `connected` event then makes the caller refetch, as
 * after any reconnect.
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

  // Closes the stream without reporting it: close() fires no error event.
  const stopStream = () => {
    clearTimeout(offlineTimer)
    clearTimeout(reopenTimer)
    down = false
    source?.close()
    source = null
  }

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
    clearTimeout(reopenTimer)
    if (!closed && !document.hidden) {
      reopenTimer = setTimeout(open, reopenAfterMs)
    }
  }

  const open = () => {
    // One stream at a time: a visible tab may already have opened one while
    // a reopen timer or probe was still pending.
    if (closed || source !== null || document.hidden) {
      return
    }
    clearTimeout(reopenTimer)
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
        if (source === es) {
          source = null
        }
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
  const onVisibilityChange = () => {
    if (closed) {
      return
    }
    if (document.hidden) {
      stopStream()
    } else {
      open()
    }
  }
  document.addEventListener('visibilitychange', onVisibilityChange)
  open()

  return () => {
    closed = true
    document.removeEventListener('visibilitychange', onVisibilityChange)
    probeAbort.abort()
    stopStream()
  }
}

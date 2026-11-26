import { useEffect, useState } from 'react'

/**
 * The current time in milliseconds, ticking once a second while `active`.
 * Only the clock ticks; the job data itself arrives over the event stream.
 */
export function useNow(active: boolean): number {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    if (!active) {
      return
    }
    const timer = window.setInterval(() => {
      setNow(Date.now())
    }, 1000)
    return () => {
      window.clearInterval(timer)
    }
  }, [active])
  return now
}

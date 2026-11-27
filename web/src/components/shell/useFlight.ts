import { useCallback, useEffect, useRef } from 'react'

// The one authored move (direction contract, Form): a grabbed release's
// name lifts off its row and curves down into the run bar, where the queue
// summary settles. Timing and path follow the approved prototype
// (.impeccable/reference/d2-prototype/proto.js, grab()): 760 ms, x leads and
// y follows. The run bar marks where a flight lands with data-flight-target;
// the first visible one wins (the summary on wide screens, the current job
// below 1100 px and on the phone).
const flightMs = 760
const flightEasing = 'cubic-bezier(.33,.6,.25,1)'
const settleMs = 480
const easeOut = 'cubic-bezier(.16,1,.3,1)'

const ghostClasses =
  'pointer-events-none fixed z-[45] -mt-1.5 -ml-2.5 origin-[0_50%] overflow-hidden rounded-control border border-hair surface-rise px-2.5 py-1.5 text-body leading-[1.3] text-ellipsis whitespace-nowrap text-ink'

function reducedMotion(): boolean {
  return window.matchMedia('(prefers-reduced-motion: reduce)').matches
}

function landingTarget(): HTMLElement | null {
  for (const name of ['summary', 'now']) {
    const el = document.querySelector<HTMLElement>(`[data-flight-target="${name}"]`)
    if (el && el.getClientRects().length > 0) {
      return el
    }
  }
  return null
}

/**
 * Returns fly(from, text): a copy of `from` travels into the run bar in a
 * fixed layer, and the promise resolves when it has landed. Escape lands
 * every flight at once; leaving the page drops them. With reduced motion,
 * or with nothing to fly from or to, it resolves at once without moving.
 */
export function useFlight() {
  const flights = useRef(new Set<Animation>())

  useEffect(() => {
    const live = flights.current
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        live.forEach((a) => {
          a.finish()
        })
      }
    }
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('keydown', onKey)
      live.forEach((a) => {
        a.cancel()
      })
    }
  }, [])

  return useCallback((from: Element | null, text: string): Promise<void> => {
    const target = landingTarget()
    if (!from || !target || reducedMotion()) {
      return Promise.resolve()
    }
    const a = from.getBoundingClientRect()
    const b = target.getBoundingClientRect()
    const ghost = document.createElement('div')
    ghost.className = ghostClasses
    ghost.setAttribute('aria-hidden', 'true')
    ghost.textContent = text
    ghost.style.left = `${String(a.left)}px`
    ghost.style.top = `${String(a.top)}px`
    // At most as wide as the name on its row; a long name ends in an ellipsis.
    ghost.style.maxWidth = `${String(Math.max(a.width, 160) + 20)}px`
    document.body.append(ghost)
    const g = ghost.getBoundingClientRect()
    const s = Math.max(0.45, Math.min(1, b.width / g.width))
    const dx = b.left - a.left
    const dy = b.top + b.height / 2 - g.height / 2 - a.top
    const anim = ghost.animate(
      [
        { transform: 'translate(0, 0) scale(1)', opacity: 1 },
        {
          transform: `translate(${String(dx * 0.45)}px, ${String(dy * 0.22 - 18)}px) scale(${String((1 + s) / 2)})`,
          opacity: 1,
          offset: 0.45,
        },
        {
          transform: `translate(${String(dx * 0.94)}px, ${String(dy * 0.96)}px) scale(${String(s)})`,
          opacity: 1,
          offset: 0.86,
        },
        {
          transform: `translate(${String(dx)}px, ${String(dy)}px) scale(${String(s * 0.9)})`,
          opacity: 0,
        },
      ],
      { duration: flightMs, easing: flightEasing },
    )
    flights.current.add(anim)
    return new Promise((resolve) => {
      const end = (landed: boolean) => {
        ghost.remove()
        flights.current.delete(anim)
        if (landed && target.isConnected) {
          // The summary takes the release in: a short settle, no bounce.
          target.animate(
            [
              { opacity: 0.35, translate: '0 6px' },
              { opacity: 1, translate: '0 0' },
            ],
            { duration: settleMs, easing: easeOut },
          )
        }
        resolve()
      }
      anim.onfinish = () => {
        end(true)
      }
      anim.oncancel = () => {
        end(false)
      }
    })
  }, [])
}

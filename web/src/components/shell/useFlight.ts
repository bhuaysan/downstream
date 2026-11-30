import { useCallback, useEffect, useRef } from 'react'

// The one authored move (direction contract, Form): a grabbed release's
// name curves from its row down into the run bar, where the queue summary
// settles. The path follows the approved prototype
// (proto.js, grab(), in the D2 prototype; see tag v0.0.4): x leads and y
// follows. Unlike the prototype, the name travels in --motion-travel and
// then fades out in 120 ms while the summary settles, so it does not linger
// over the run bar's text. The run bar marks where a flight lands with
// data-flight-target; the first visible one wins (the summary on wide
// screens, the current job below 1100 px and on the phone).
const travelMs = 460
const travelEasing = 'cubic-bezier(.33,.6,.25,1)'
const fadeMs = 120
const settleMs = 480
const easeOut = 'cubic-bezier(.16,1,.3,1)'
/** A long one-line name is cut to this width before it flies. */
const maxGhostWidth = 360

const ghostClasses =
  'pointer-events-none fixed z-[45] -mt-1.5 -ml-2.5 origin-top-left overflow-hidden rounded-control border border-hair surface-rise px-2.5 py-1.5 text-body leading-[1.3] text-ellipsis whitespace-nowrap text-ink'

function reducedMotion(): boolean {
  return window.matchMedia('(prefers-reduced-motion: reduce)').matches
}

function landingTarget(): HTMLElement | null {
  for (const name of ['summary', 'now']) {
    const el = document.querySelector<HTMLElement>(`[data-flight-target="${name}"]`)
    if (el && el.getClientRects().length > 0 && getComputedStyle(el).visibility !== 'hidden') {
      return el
    }
  }
  return null
}

const px = (n: number) => `${String(n)}px`

/**
 * Returns fly(from, text): a copy of `from` travels into the run bar in a
 * fixed layer, and the promise resolves when it arrives. Escape or hiding
 * the tab lands every flight at once; leaving the page drops them. With
 * reduced motion, or with nothing to fly from or to, it resolves at once
 * without moving.
 */
export function useFlight() {
  const flights = useRef(new Set<Animation>())

  useEffect(() => {
    const live = flights.current
    const landAll = () => {
      live.forEach((a) => {
        a.finish()
      })
    }
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        landAll()
      }
    }
    // A hidden tab stops animation frames; land at once so the toast is not held back.
    const onVisibility = () => {
      if (document.hidden) {
        landAll()
      }
    }
    document.addEventListener('keydown', onKey)
    document.addEventListener('visibilitychange', onVisibility)
    return () => {
      document.removeEventListener('keydown', onKey)
      document.removeEventListener('visibilitychange', onVisibility)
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
    ghost.style.left = px(a.left)
    ghost.style.top = px(a.top)
    const lineHeight = parseFloat(getComputedStyle(from).lineHeight)
    if (a.height > (Number.isNaN(lineHeight) ? 24 : lineHeight * 1.5)) {
      // A wrapped name (the phone) flies as it stands, so the first frame
      // covers it exactly: the same nodes (breakName's <wbr> break points),
      // the same text width (20 px padding and a 1 px border each side).
      ghost.append(...Array.from(from.cloneNode(true).childNodes))
      ghost.style.width = px(a.width + 22)
      ghost.style.whiteSpace = 'normal'
      ghost.style.overflowWrap = 'anywhere'
    } else {
      ghost.textContent = text
      ghost.style.maxWidth = px(Math.min(Math.max(a.width, 160), maxGhostWidth) + 20)
    }
    document.body.append(ghost)
    const g = ghost.getBoundingClientRect()
    // Shrinks to fit inside the target, centred on it.
    const s = Math.max(0.3, Math.min(1, b.width / g.width, b.height / g.height))
    const dx = b.left + (b.width - g.width * s) / 2 - g.left
    const dy = b.top + (b.height - g.height * s) / 2 - g.top
    const flight = ghost.animate(
      [
        { transform: 'translate(0, 0) scale(1)' },
        {
          transform: `translate(${px(dx * 0.45)}, ${px(dy * 0.22 - 18)}) scale(${String((1 + s) / 2)})`,
          offset: 0.45,
        },
        { transform: `translate(${px(dx)}, ${px(dy)}) scale(${String(s)})` },
      ],
      { duration: travelMs, easing: travelEasing, fill: 'forwards' },
    )
    flights.current.add(flight)
    return new Promise((resolve) => {
      const done = () => {
        ghost.remove()
        resolve()
      }
      // finished settles as soon as finish() or cancel() is called; the
      // finish and cancel events wait for a frame, which a hidden tab never gets.
      const land = () => {
        flights.current.delete(flight)
        if (!target.isConnected || document.hidden) {
          done()
          return
        }
        // Arrived: the summary takes the release in while the name fades.
        target.animate(
          [
            { opacity: 0.35, translate: '0 6px' },
            { opacity: 1, translate: '0 0' },
          ],
          { duration: settleMs, easing: easeOut },
        )
        const fade = ghost.animate([{ opacity: 1 }, { opacity: 0 }], {
          duration: fadeMs,
          easing: easeOut,
          fill: 'forwards',
        })
        flights.current.add(fade)
        const gone = () => {
          flights.current.delete(fade)
          ghost.remove()
        }
        fade.finished.then(gone, gone)
        resolve()
      }
      const drop = () => {
        flights.current.delete(flight)
        done()
      }
      flight.finished.then(land, drop)
    })
  }, [])
}

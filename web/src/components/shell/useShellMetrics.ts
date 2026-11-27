import { useLayoutEffect, type RefObject } from 'react'

/** Gap between the run bar and anything that must stay clear of it (toasts). */
const toastGap = 12
/** Extra room under page content, so its last line never sits under the run bar. */
const contentGap = 32

/**
 * Publishes the shell's measured edges as CSS variables on <html>, for the
 * pages, the sheet and the toast region:
 *   --shell-top     height of the top bar plus the offline banner
 *   --runbar-h      height of the run bar (it grows with warnings)
 *   --runbar-clear  distance from the window bottom to just above the run bar
 *   --shell-bottom  bottom padding a page needs so the run bar never covers it
 */
export function useShellMetrics(
  top: RefObject<HTMLElement | null>,
  runbar: RefObject<HTMLElement | null>,
) {
  useLayoutEffect(() => {
    const root = document.documentElement
    const update = () => {
      const topEl = top.current
      const runEl = runbar.current
      root.style.setProperty('--shell-top', `${String(topEl?.offsetHeight ?? 48)}px`)
      if (runEl) {
        const fromBottom = Math.max(0, window.innerHeight - runEl.getBoundingClientRect().top)
        root.style.setProperty('--runbar-h', `${String(runEl.offsetHeight)}px`)
        root.style.setProperty('--runbar-clear', `${String(fromBottom + toastGap)}px`)
        root.style.setProperty('--shell-bottom', `${String(fromBottom + contentGap)}px`)
      }
    }
    update()
    const observer = new ResizeObserver(update)
    if (top.current) {
      observer.observe(top.current)
    }
    if (runbar.current) {
      observer.observe(runbar.current)
    }
    window.addEventListener('resize', update)
    return () => {
      observer.disconnect()
      window.removeEventListener('resize', update)
      for (const name of ['--shell-top', '--runbar-h', '--runbar-clear', '--shell-bottom']) {
        root.style.removeProperty(name)
      }
    }
  }, [top, runbar])
}

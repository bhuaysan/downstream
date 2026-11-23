import { useEffect, useRef } from 'react'

/**
 * Global keyboard shortcuts. Keys are single keys ("/", "p", "?") or
 * two-key sequences ("g s"). Shortcuts never fire while typing in a field;
 * Esc is left to the focused element. Modifier combinations are ignored,
 * and nothing fires while a dialog or drawer is open, so a shortcut can
 * never act behind it or skip its unsaved-changes check.
 */
export function useHotkeys(bindings: Record<string, () => void>) {
  const ref = useRef(bindings)

  useEffect(() => {
    ref.current = bindings
  })

  useEffect(() => {
    let prefix: string | null = null
    let prefixTimer: number | undefined

    const onKeyDown = (e: KeyboardEvent) => {
      if (
        e.ctrlKey ||
        e.metaKey ||
        e.altKey ||
        e.defaultPrevented ||
        isTyping(e.target) ||
        document.querySelector('dialog[open]') !== null
      ) {
        return
      }
      const key = e.key
      const map = ref.current
      if (prefix !== null) {
        const combo = `${prefix} ${key}`
        prefix = null
        window.clearTimeout(prefixTimer)
        const action = map[combo]
        if (action) {
          e.preventDefault()
          action()
        }
        return
      }
      if (Object.keys(map).some((k) => k.startsWith(`${key} `))) {
        prefix = key
        prefixTimer = window.setTimeout(() => {
          prefix = null
        }, 1200)
        return
      }
      const action = map[key]
      if (action) {
        e.preventDefault()
        action()
      }
    }

    window.addEventListener('keydown', onKeyDown)
    return () => {
      window.removeEventListener('keydown', onKeyDown)
      window.clearTimeout(prefixTimer)
    }
  }, [])
}

function isTyping(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) {
    return false
  }
  return (
    target.isContentEditable ||
    target instanceof HTMLInputElement ||
    target instanceof HTMLTextAreaElement ||
    target instanceof HTMLSelectElement
  )
}

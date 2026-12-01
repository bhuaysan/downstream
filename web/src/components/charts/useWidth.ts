import { useEffect, useRef, useState } from 'react'

/** The pixel width of an element, kept up to date; 0 until it is measured. */
export function useWidth<T extends HTMLElement>() {
  const ref = useRef<T>(null)
  const [width, setWidth] = useState(0)
  useEffect(() => {
    const el = ref.current
    if (!el) {
      return
    }
    setWidth(el.clientWidth)
    const observer = new ResizeObserver(() => {
      setWidth(el.clientWidth)
    })
    observer.observe(el)
    return () => {
      observer.disconnect()
    }
  }, [])
  return [ref, width] as const
}

import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react'

interface Props<T> {
  items: readonly T[]
  rowKey: (item: T) => string
  /** Must return exactly one `<tr>`. */
  renderRow: (item: T) => ReactNode
  /** Columns of the table, for the spacer rows. */
  colSpan: number
  /** Key of the focused row; it is scrolled into view when it changes. */
  activeKey: string | null
  /** Lists up to this length render every row. */
  windowAbove?: number
  /** Height of a row that was never measured, until some rows are. */
  estimate?: number
  /** Rows rendered above and below the visible part. */
  overscan?: number
}

/** The part of the list that is on screen, in px from the top of the tbody. */
interface View {
  top: number
  height: number
}

/** The nearest scrolling ancestor; null means the window scrolls. */
function findScroller(el: HTMLElement): HTMLElement | null {
  for (let p = el.parentElement; p; p = p.parentElement) {
    const overflow = getComputedStyle(p).overflowY
    if (overflow === 'auto' || overflow === 'scroll' || overflow === 'overlay') {
      return p
    }
  }
  return null
}

function viewportOf(scroller: HTMLElement | null): View {
  if (!scroller) {
    return { top: 0, height: window.innerHeight }
  }
  return { top: scroller.getBoundingClientRect().top, height: scroller.clientHeight }
}

function scrollBy(scroller: HTMLElement | null, delta: number): void {
  if (scroller) {
    scroller.scrollTop += delta
  } else {
    window.scrollBy(0, delta)
  }
}

/** The rendered item rows, without the spacers. */
function itemRows(body: HTMLTableSectionElement): HTMLTableRowElement[] {
  return Array.from(body.rows).filter((r) => !r.hasAttribute('data-spacer'))
}

/** Index of the row that contains y: offsets[i] <= y < offsets[i + 1], clamped to the list. */
function rowAt(offsets: readonly number[], y: number): number {
  let lo = 0
  let hi = offsets.length - 2
  while (lo < hi) {
    const mid = (lo + hi + 1) >> 1
    if ((offsets[mid] ?? 0) <= y) {
      lo = mid
    } else {
      hi = mid - 1
    }
  }
  return Math.max(lo, 0)
}

/**
 * The `<tbody>` of a table that may hold hundreds of rows. Up to
 * `windowAbove` items it renders every row. Above that it renders only the
 * rows in the scroll container's viewport plus `overscan` on each side, with
 * a spacer row above and below that stands in for the rest. Rows are
 * measured as they render (names wrap, phones show fewer columns); rows
 * never rendered count with the average measured height.
 */
export function WindowedRows<T>(props: Props<T>) {
  const { items, rowKey, renderRow, colSpan, activeKey } = props
  const { windowAbove = 100, estimate = 37, overscan = 8 } = props
  const windowed = items.length > windowAbove

  const bodyRef = useRef<HTMLTableSectionElement>(null)
  const scrollerRef = useRef<HTMLElement | null>(null)
  const [view, setView] = useState<View>({ top: 0, height: window.innerHeight })
  const [heights, setHeights] = useState<ReadonlyMap<string, number>>(new Map())

  const keys = items.map(rowKey)
  const measured = [...heights.values()]
  const fallback =
    measured.length > 0 ? measured.reduce((sum, h) => sum + h, 0) / measured.length : estimate
  const offsets = [0]
  for (const key of keys) {
    offsets.push((offsets[offsets.length - 1] ?? 0) + (heights.get(key) ?? fallback))
  }
  const total = offsets[offsets.length - 1] ?? 0

  const start = windowed ? Math.max(0, rowAt(offsets, view.top) - overscan) : 0
  const end = windowed
    ? Math.min(items.length, rowAt(offsets, view.top + view.height) + 1 + overscan)
    : items.length

  // What the effects below need from the latest render.
  const layout = useRef({ keys, offsets, start, windowed })
  useLayoutEffect(() => {
    layout.current = { keys, offsets, start, windowed }
  })

  // Viewport tracking: scroll and resize of the scroll container, and size
  // changes of the list itself (rows added, removed or re-wrapped).
  useLayoutEffect(() => {
    const body = bodyRef.current
    if (!windowed || !body) {
      return
    }
    const scroller = findScroller(body)
    scrollerRef.current = scroller
    let frame = 0
    const update = () => {
      frame = 0
      const viewport = viewportOf(scroller)
      const top = Math.round(viewport.top - body.getBoundingClientRect().top)
      setView((v) =>
        v.top === top && v.height === viewport.height ? v : { top, height: viewport.height },
      )
    }
    const schedule = () => {
      if (frame === 0) {
        frame = requestAnimationFrame(update)
      }
    }
    const target = scroller ?? window
    target.addEventListener('scroll', schedule, { passive: true })
    window.addEventListener('resize', schedule)
    // Fires once right after observe(), before the first paint.
    const observer = new ResizeObserver(update)
    observer.observe(body)
    if (scroller) {
      observer.observe(scroller)
    }
    return () => {
      cancelAnimationFrame(frame)
      observer.disconnect()
      target.removeEventListener('scroll', schedule)
      window.removeEventListener('resize', schedule)
    }
  }, [windowed])

  // Row measurement: one observer for every rendered row, so a row that
  // re-wraps is measured again without a re-render. Declared before the
  // effect that observes the rows so the observer exists in the same commit.
  const rowObserver = useRef<ResizeObserver | null>(null)
  const rowKeys = useRef(new Map<Element, string>())
  useLayoutEffect(() => {
    if (!windowed) {
      return
    }
    const observed = rowKeys.current
    const observer = new ResizeObserver((entries) => {
      setHeights((prev) => {
        let next: Map<string, number> | null = null
        for (const entry of entries) {
          const key = observed.get(entry.target)
          const height = entry.target.getBoundingClientRect().height
          if (key !== undefined && height > 0 && prev.get(key) !== height) {
            next ??= new Map(prev)
            next.set(key, height)
          }
        }
        return next ?? prev
      })
    })
    rowObserver.current = observer
    return () => {
      observer.disconnect()
      observed.clear()
      rowObserver.current = null
    }
  }, [windowed])

  useLayoutEffect(() => {
    const body = bodyRef.current
    const observer = rowObserver.current
    if (!body || !observer) {
      return
    }
    const rows = itemRows(body)
    const current = new Set<Element>(rows)
    for (const el of rowKeys.current.keys()) {
      if (!current.has(el)) {
        observer.unobserve(el)
        rowKeys.current.delete(el)
      }
    }
    rows.forEach((row, i) => {
      const key = layout.current.keys[layout.current.start + i]
      if (key !== undefined && !rowKeys.current.has(row)) {
        rowKeys.current.set(row, key)
        observer.observe(row)
      }
    })
  })

  // Keep the focused row on screen. A row outside the rendered window does
  // not exist yet: scroll to its computed offset and it renders. Only a
  // change of focus scrolls, not every re-render or reorder.
  useEffect(() => {
    const body = bodyRef.current
    if (activeKey === null || !body) {
      return
    }
    const { keys: currentKeys, offsets: currentOffsets, start: first } = layout.current
    const index = currentKeys.indexOf(activeKey)
    if (index < 0) {
      return
    }
    const row = index >= first ? itemRows(body)[index - first] : undefined
    if (row) {
      row.scrollIntoView({ block: 'nearest' })
      return
    }
    if (!layout.current.windowed) {
      return
    }
    const scroller = scrollerRef.current
    const viewport = viewportOf(scroller)
    const bodyTop = body.getBoundingClientRect().top - viewport.top
    const rowTop = bodyTop + (currentOffsets[index] ?? 0)
    const rowBottom = bodyTop + (currentOffsets[index + 1] ?? 0)
    if (rowTop < 0) {
      scrollBy(scroller, rowTop)
    } else if (rowBottom > viewport.height) {
      scrollBy(scroller, rowBottom - viewport.height)
    }
  }, [activeKey])

  const spacer = (height: number, key: string) =>
    height > 0 ? (
      <tr key={key} aria-hidden="true" data-spacer="" style={{ height }}>
        <td colSpan={colSpan} className="p-0" />
      </tr>
    ) : null

  return (
    <tbody ref={bodyRef}>
      {spacer(offsets[start] ?? 0, 'spacer-top')}
      {items.slice(start, end).map(renderRow)}
      {spacer(total - (offsets[end] ?? total), 'spacer-bottom')}
    </tbody>
  )
}

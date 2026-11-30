import { useEffect, useRef, type ReactNode } from 'react'

import { cn } from '../../lib/cn'

export interface MenuItem {
  label: string
  hint?: string
  onSelect: () => void
}

interface Props {
  open: boolean
  onOpenChange: (open: boolean) => void
  label: string
  items: MenuItem[]
  /** The button that opens the menu; receives the props it must spread. */
  trigger: (props: {
    'aria-haspopup': 'menu'
    'aria-expanded': boolean
    onClick: () => void
  }) => ReactNode
}

// A small dropdown menu: arrow keys move, Enter picks, Esc or a click
// outside closes. Focus moves to the first item when it opens and back to
// where it was (the trigger or the list that opened it) when it closes from
// the keyboard or a pick.
export function Menu({ open, onOpenChange, label, items, trigger }: Props) {
  const ref = useRef<HTMLDivElement>(null)
  // Where focus was when the menu opened: the trigger, or a list that opened
  // it from the keyboard (Shift+Enter in search results).
  const returnTo = useRef<HTMLElement | null>(null)
  // Callers often pass an inline onOpenChange; keeping the latest one in a
  // ref lets the effect below run only when `open` changes. Otherwise every
  // re-render (a running search streams results) would refocus the first item.
  const onOpenChangeRef = useRef(onOpenChange)
  useEffect(() => {
    onOpenChangeRef.current = onOpenChange
  })

  useEffect(() => {
    if (!open) {
      return
    }
    returnTo.current = document.activeElement instanceof HTMLElement ? document.activeElement : null
    ref.current?.querySelector<HTMLElement>('[role="menuitem"]')?.focus()
    const onPointer = (e: PointerEvent) => {
      if (!ref.current?.contains(e.target as Node)) {
        onOpenChangeRef.current(false)
      }
    }
    document.addEventListener('pointerdown', onPointer)
    return () => {
      document.removeEventListener('pointerdown', onPointer)
    }
  }, [open])

  const close = () => {
    onOpenChange(false)
    const target = returnTo.current?.isConnected
      ? returnTo.current
      : ref.current?.querySelector<HTMLElement>('[aria-haspopup="menu"]')
    target?.focus()
  }

  const move = (delta: number) => {
    const nodes = Array.from(ref.current?.querySelectorAll<HTMLElement>('[role="menuitem"]') ?? [])
    const index = nodes.indexOf(document.activeElement as HTMLElement)
    nodes[(index + delta + nodes.length) % nodes.length]?.focus()
  }

  return (
    <div ref={ref} className="relative inline-flex">
      {trigger({
        'aria-haspopup': 'menu',
        'aria-expanded': open,
        onClick: () => {
          onOpenChange(!open)
        },
      })}
      {open && (
        <div
          role="menu"
          aria-label={label}
          onKeyDown={(e) => {
            e.stopPropagation()
            if (e.key === 'ArrowDown') {
              e.preventDefault()
              move(1)
            } else if (e.key === 'ArrowUp') {
              e.preventDefault()
              move(-1)
            } else if (e.key === 'Escape' || e.key === 'Tab') {
              close()
            }
          }}
          className="absolute top-full right-0 z-30 mt-1 min-w-48 surface-rise rounded-surface border border-hair p-1"
        >
          {items.map((item) => (
            <button
              key={item.label}
              type="button"
              role="menuitem"
              onClick={() => {
                close()
                item.onSelect()
              }}
              className={cn(
                'group flex min-h-8 w-full items-center justify-between gap-6 rounded-control px-2.5 text-left text-small text-ink pointer-coarse:min-h-11',
                'hover:bg-hair focus-visible:bg-hair focus-visible:-outline-offset-2',
              )}
            >
              {item.label}
              {item.hint && (
                <span className="text-label text-mute group-hover:text-ink-2 group-focus-visible:text-ink-2">
                  {item.hint}
                </span>
              )}
            </button>
          ))}
        </div>
      )}
    </div>
  )
}

import { useEffect, useRef, type ReactNode } from 'react'

import { cn } from '../../lib/cn'
import { Icon } from './Icon'

interface Props {
  open: boolean
  onClose: () => void
  title: string
  children: ReactNode
  footer?: ReactNode
  /** "dialog" is centred; "drawer" slides in from the right (full screen on phones). */
  variant?: 'dialog' | 'drawer'
}

// Built on the native <dialog>: focus trapping, Esc and the top layer come free.
export function Dialog({ open, onClose, title, children, footer, variant = 'dialog' }: Props) {
  const ref = useRef<HTMLDialogElement>(null)

  useEffect(() => {
    const el = ref.current
    if (!el) {
      return
    }
    if (open && !el.open) {
      el.showModal()
    } else if (!open && el.open) {
      el.close()
    }
  }, [open])

  return (
    <dialog
      ref={ref}
      aria-label={title}
      onClose={onClose}
      onClick={(e) => {
        // A click on the backdrop lands on the <dialog> element itself.
        if (e.target === e.currentTarget) {
          onClose()
        }
      }}
      className={cn(
        'border-line-strong bg-surface p-0 text-fg backdrop:bg-black/50',
        variant === 'dialog'
          ? 'm-auto w-[min(520px,calc(100vw-2rem))] rounded-lg border shadow-[0_24px_64px_-16px_rgb(0_0_0/0.5)]'
          : 'm-0 ml-auto h-dvh max-h-none w-full max-w-full border-l sm:w-[min(560px,90vw)]',
      )}
    >
      <div className="flex h-full flex-col">
        <header className="flex items-center justify-between gap-4 border-b border-line px-5 py-3.5">
          <h2 className="text-md font-medium">{title}</h2>
          <button
            type="button"
            aria-label="Close"
            onClick={onClose}
            className="-mr-1.5 rounded-sm p-1.5 text-subtle hover:bg-raised hover:text-fg"
          >
            <Icon name="close" />
          </button>
        </header>
        <div className="min-h-0 flex-1 overflow-y-auto px-5 py-4">{children}</div>
        {footer && (
          <footer className="flex justify-end gap-2 border-t border-line px-5 py-3">
            {footer}
          </footer>
        )}
      </div>
    </dialog>
  )
}

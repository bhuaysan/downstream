import { useEffect, useRef, type ReactNode } from 'react'

import { cn } from '../../lib/cn'
import { Icon } from './Icon'

interface Props {
  open: boolean
  onClose: () => void
  title: string
  children: ReactNode
  footer?: ReactNode
  /**
   * "dialog" is centred; "drawer" comes in from the right (full screen on
   * phones); "sheet" rises from the bottom edge (inset on wider screens).
   */
  variant?: 'dialog' | 'drawer' | 'sheet'
}

// The surface is the page tone with a hairline over the scrim: no shadow,
// the scrim already separates it. It fades and lifts in with the short ease-out.
const variants = {
  dialog:
    'm-auto max-h-[calc(100dvh-2rem)] w-[min(520px,calc(100vw-2rem))] rounded-surface border starting:translate-y-2',
  drawer:
    'm-0 ml-auto h-dvh max-h-none w-full max-w-full border-l sm:w-[min(560px,90vw)] starting:translate-x-4',
  sheet:
    'mx-0 mt-auto mb-0 max-h-[78dvh] w-full max-w-full rounded-t-surface border-t md:mx-4 md:mb-4 md:w-[calc(100%-2rem)] md:rounded-surface md:border starting:translate-y-6',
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
        'border-hair bg-page p-0 text-ink-2 transition-[opacity,translate] duration-(--motion-slow) backdrop:bg-scrim starting:opacity-0',
        variants[variant],
      )}
    >
      <div className="flex h-full max-h-[inherit] flex-col">
        <header className="flex items-center justify-between gap-4 px-5 pt-4 pb-2">
          <h2 className="text-title">{title}</h2>
          <button
            type="button"
            aria-label="Close"
            onClick={onClose}
            className="-mr-2 inline-flex size-8 items-center justify-center rounded-control text-mute transition-colors hover:bg-rise hover:text-ink pointer-coarse:size-11"
          >
            <Icon name="close" />
          </button>
        </header>
        <div className="min-h-0 flex-1 overflow-y-auto px-5 py-3">{children}</div>
        {footer && (
          <footer className="flex flex-wrap justify-end gap-2 border-t border-rise px-5 py-4">
            {footer}
          </footer>
        )}
      </div>
    </dialog>
  )
}

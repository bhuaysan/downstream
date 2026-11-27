import { useEffect, useRef, type ReactNode } from 'react'

interface Props {
  id: string
  label: string
  /** Reported to the section so it can ask before edits are lost. */
  dirty: boolean
  onDirtyChange: (dirty: boolean) => void
  /** Esc: close, which asks first when there are edits. */
  onClose: () => void
  onSubmit: () => void
  children: ReactNode
}

// The raised editor that opens under a row. It scrolls into view clear of
// the run bar and moves focus to its first field when it opens.
export function EditorForm({ id, label, dirty, onDirtyChange, onClose, onSubmit, children }: Props) {
  const ref = useRef<HTMLFormElement>(null)

  useEffect(() => {
    const form = ref.current
    form?.scrollIntoView({ block: 'nearest' })
    form?.querySelector<HTMLElement>('input:not([disabled]), select, textarea')?.focus({
      preventScroll: true,
    })
  }, [])

  useEffect(() => {
    onDirtyChange(dirty)
  }, [dirty, onDirtyChange])

  return (
    <form
      ref={ref}
      id={id}
      aria-label={label}
      noValidate
      onSubmit={(e) => {
        e.preventDefault()
        onSubmit()
      }}
      onKeyDown={(e) => {
        if (e.key === 'Escape' && !e.defaultPrevented) {
          e.preventDefault()
          onClose()
        }
      }}
      className="enter-reveal mb-4 flex scroll-mt-[calc(var(--shell-top,48px)+16px)] scroll-mb-(--shell-bottom) flex-col gap-4 rounded-surface surface-rise p-5 max-[759px]:p-4"
    >
      {children}
    </form>
  )
}

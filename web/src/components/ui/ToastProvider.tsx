import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'

import { cn } from '../../lib/cn'
import { Icon } from './Icon'
import { ToastContext, type ToastApi, type ToastInput } from './toastContext'

interface Toast extends ToastInput {
  id: number
}

// Success and info toasts leave on their own; errors stay until dismissed.
const autoDismissMs = 5000
const maxVisible = 4

export function ToastProvider({ children }: { children: ReactNode }) {
  const [toasts, setToasts] = useState<Toast[]>([])
  const nextId = useRef(1)

  const dismiss = useCallback((id: number) => {
    setToasts((list) => list.filter((t) => t.id !== id))
  }, [])

  const api = useMemo<ToastApi>(
    () => ({
      show: (input) => {
        const id = nextId.current++
        setToasts((list) => [...list, { ...input, id }].slice(-maxVisible))
      },
    }),
    [],
  )

  return (
    <ToastContext.Provider value={api}>
      {children}
      {/* Always mounted so screen readers announce toasts as they are added.
          It sits just above the run bar (--runbar-clear, set by the shell),
          which is above the tab bar on phones. */}
      <div
        role="region"
        aria-label="Notifications"
        aria-live="polite"
        className="pointer-events-none fixed right-4 bottom-[var(--runbar-clear,1rem)] z-50 flex w-[min(380px,calc(100vw-2rem))] flex-col gap-2"
      >
        {toasts.map((t) => (
          <ToastItem key={t.id} toast={t} onDismiss={dismiss} />
        ))}
      </div>
    </ToastContext.Provider>
  )
}

function ToastItem({ toast, onDismiss }: { toast: Toast; onDismiss: (id: number) => void }) {
  const { id, tone } = toast
  useEffect(() => {
    if (tone === 'error') {
      return
    }
    const timer = window.setTimeout(() => {
      onDismiss(id)
    }, autoDismissMs)
    return () => {
      window.clearTimeout(timer)
    }
  }, [id, tone, onDismiss])

  const icon = tone === 'error' ? 'alert' : tone === 'success' ? 'check' : 'info'
  return (
    <div
      role={tone === 'error' ? 'alert' : undefined}
      className="pointer-events-auto flex surface-rise items-start gap-3 rounded-surface border border-hair p-3 transition-[opacity,translate] duration-(--motion-slow) starting:translate-y-2 starting:opacity-0"
    >
      <Icon
        name={icon}
        className={cn(
          'mt-0.5 shrink-0',
          tone === 'error' ? 'text-fail' : tone === 'success' ? 'text-done' : 'text-mute',
        )}
      />
      <div className="min-w-0 flex-1">
        <p className="text-small font-medium break-words text-ink">{toast.title}</p>
        {toast.detail && <p className="mt-0.5 text-small break-words text-mute">{toast.detail}</p>}
        {toast.action && (
          <button
            type="button"
            onClick={() => {
              toast.action?.onClick()
              onDismiss(id)
            }}
            className="mt-2 rounded-part text-small font-medium text-ink underline decoration-mute underline-offset-3 hover:decoration-current"
          >
            {toast.action.label}
          </button>
        )}
      </div>
      <button
        type="button"
        aria-label="Dismiss"
        onClick={() => {
          onDismiss(id)
        }}
        className="-m-1 inline-flex size-7 items-center justify-center rounded-control text-mute transition-colors hover:bg-hair hover:text-ink pointer-coarse:size-11"
      >
        <Icon name="close" size={14} />
      </button>
    </div>
  )
}

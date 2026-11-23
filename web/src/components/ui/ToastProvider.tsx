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
          On phones it sits above the status line and the tab bar. */}
      <div
        role="region"
        aria-label="Notifications"
        aria-live="polite"
        className="pointer-events-none fixed right-4 bottom-24 z-50 flex w-[min(380px,calc(100vw-2rem))] flex-col gap-2 md:bottom-12"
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
      className="pointer-events-auto flex items-start gap-3 rounded-lg border border-line-strong bg-surface p-3 shadow-[0_8px_24px_-8px_rgb(0_0_0/0.35)]"
    >
      <Icon
        name={icon}
        className={cn(
          'mt-0.5 shrink-0',
          tone === 'error' ? 'text-danger' : tone === 'success' ? 'text-ok' : 'text-info',
        )}
      />
      <div className="min-w-0 flex-1">
        <p className="text-sm font-medium break-words text-fg">{toast.title}</p>
        {toast.detail && <p className="mt-0.5 text-xs break-words text-muted">{toast.detail}</p>}
        {toast.action && (
          <button
            type="button"
            onClick={() => {
              toast.action?.onClick()
              onDismiss(id)
            }}
            className="mt-2 text-xs font-medium text-fg underline decoration-line-strong underline-offset-2 hover:decoration-fg"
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
        className="-m-1 rounded-sm p-1 text-subtle hover:text-fg"
      >
        <Icon name="close" size={14} />
      </button>
    </div>
  )
}

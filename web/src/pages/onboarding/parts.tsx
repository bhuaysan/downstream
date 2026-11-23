import type { ReactNode } from 'react'

import { Icon } from '../../components/ui/Icon'
import { cn } from '../../lib/cn'

export type StepId = 'welcome' | 'server' | 'indexer' | 'done'

const steps: { id: Exclude<StepId, 'welcome'>; label: string }[] = [
  { id: 'server', label: 'Server' },
  { id: 'indexer', label: 'Indexer' },
  { id: 'done', label: 'Done' },
]

// "Server · Indexer · Done": the current step is bold with a filled dot,
// finished steps carry a check, so the position never rests on colour.
export function Progress({ current }: { current: Exclude<StepId, 'welcome'> }) {
  const at = steps.findIndex((s) => s.id === current)
  return (
    <ol aria-label="Setup progress" className="flex items-center gap-4 text-sm">
      {steps.map((s, i) => (
        <li
          key={s.id}
          aria-current={i === at ? 'step' : undefined}
          className={cn(
            'flex items-center gap-1.5',
            i === at ? 'font-medium text-fg' : 'text-muted',
          )}
        >
          {i < at ? (
            <Icon name="check" size={12} />
          ) : (
            <span
              aria-hidden="true"
              className={cn(
                'size-2 rounded-full',
                i === at ? 'bg-accent' : 'border border-line-strong',
              )}
            />
          )}
          {s.label}
          {i < at && <span className="sr-only"> (finished)</span>}
        </li>
      ))}
      <li className="ml-auto font-mono text-xs text-muted">
        {at + 1} of {steps.length}
      </li>
    </ol>
  )
}

export function StepHeading({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <div className="flex flex-col gap-2">
      <h1 className="text-xl font-medium text-balance">{title}</h1>
      {children && <p className="max-w-[60ch] text-muted">{children}</p>}
    </div>
  )
}

export function OfflineNote() {
  return (
    <p className="flex items-center gap-2 text-sm text-muted">
      <Icon name="alert" size={14} className="shrink-0 text-warn" />
      Can't reach Downstream. Testing and saving are paused until it is back.
    </p>
  )
}

/** A step that was already finished: shows what is saved instead of the form. */
export function SavedNote({ what, detail }: { what: string; detail: string }) {
  return (
    <div className="flex items-start gap-2 rounded-md border border-line px-3 py-2 text-sm">
      <Icon name="check" size={14} className="mt-0.5 shrink-0 text-ok" />
      <div className="flex min-w-0 flex-col gap-0.5">
        <p className="font-medium">{what} is saved.</p>
        <p className="truncate font-mono text-xs text-muted">{detail}</p>
      </div>
    </div>
  )
}

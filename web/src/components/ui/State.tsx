import type { ReactNode } from 'react'

import { cn } from '../../lib/cn'

export type StateKind = 'ok' | 'running' | 'waiting' | 'failed' | 'idle' | 'paused'

// Every state has its own shape, so it reads without colour:
// done is a filled dot, running a frost ring, waiting a dashed ring,
// failed a square, idle a plain ring, paused two bars.
const shapes: Record<StateKind, string> = {
  ok: 'rounded-full bg-done',
  running: 'rounded-full border-2 border-frost',
  waiting: 'rounded-full border-[1.5px] border-dashed border-wait',
  failed: 'rounded-[1px] bg-fail',
  idle: 'rounded-full border-[1.5px] border-mute',
  paused: 'w-2 border-x-[3px] border-wait',
}

/** The shape alone, for places where the word sits elsewhere. */
export function StatusDot({ state, className }: { state: StateKind; className?: string }) {
  return (
    <span
      aria-hidden="true"
      className={cn('inline-block size-[9px] shrink-0', shapes[state], className)}
    />
  )
}

interface StateProps {
  state: StateKind
  children: ReactNode
  className?: string
  /** Let a long state line wrap (a notice title on a phone). */
  wrap?: boolean
}

/** A state word with its shape: "Downloading", "Failed", "Paused". */
export function State({ state, children, className, wrap = false }: StateProps) {
  return (
    <span
      className={cn(
        'inline-flex items-center gap-2 text-small',
        !wrap && 'whitespace-nowrap',
        className,
      )}
    >
      <StatusDot state={state} />
      {children}
    </span>
  )
}

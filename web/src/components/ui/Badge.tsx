import type { ReactNode } from 'react'

import { cn } from '../../lib/cn'

export type Tone = 'neutral' | 'accent' | 'info' | 'warn' | 'danger' | 'ok'

const tones: Record<Tone, string> = {
  neutral: 'text-muted border-line-strong',
  accent: 'text-accent border-accent/40',
  info: 'text-info border-info/40',
  warn: 'text-warn border-warn/40',
  danger: 'text-danger border-danger/40',
  ok: 'text-ok border-ok/40',
}

interface Props {
  tone?: Tone
  children: ReactNode
  className?: string
}

// Outlined tag for release attributes and states. Colour never carries the
// meaning alone: the label always says it.
export function Badge({ tone = 'neutral', children, className }: Props) {
  return (
    <span
      className={cn(
        'inline-flex h-5 items-center rounded-sm border px-1.5 text-2xs font-medium whitespace-nowrap',
        tones[tone],
        className,
      )}
    >
      {children}
    </span>
  )
}

/** Small status dot. Waiting is dashed, failed is a filled square, so it reads without colour. */
export function StatusDot({ state }: { state: 'ok' | 'waiting' | 'failed' | 'idle' }) {
  const shape = {
    ok: 'rounded-full bg-accent',
    waiting: 'rounded-full border-[1.5px] border-dashed border-warn',
    failed: 'rounded-[2px] bg-danger',
    idle: 'rounded-full border-[1.5px] border-line-strong',
  }[state]
  return <span aria-hidden="true" className={cn('inline-block size-2 shrink-0', shape)} />
}

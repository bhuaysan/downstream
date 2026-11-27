import type { ReactNode } from 'react'

import { cn } from '../../lib/cn'

export type Tone = 'neutral' | 'info' | 'warn' | 'danger' | 'ok'

// A quiet tag: a tonal fill and the label size, never a coloured pill.
// Only warn, danger and ok colour the word; info stays neutral because
// frost is reserved for running work. The fill stays rise, where every tone
// keeps AA contrast. On a hovered or selected table row (also rise) the row
// sets --tag-edge, so the badge keeps its outline instead of vanishing.
const tones: Record<Tone, string> = {
  neutral: 'text-ink-2',
  info: 'text-ink-2',
  warn: 'text-wait',
  danger: 'text-fail',
  ok: 'text-done',
}

interface Props {
  tone?: Tone
  children: ReactNode
  className?: string
}

export function Badge({ tone = 'neutral', children, className }: Props) {
  return (
    <span
      className={cn(
        'inline-flex h-5 items-center rounded-part bg-rise px-1.5 shadow-[inset_0_0_0_1px_var(--tag-edge,transparent)] text-label font-medium whitespace-nowrap',
        tones[tone],
        className,
      )}
    >
      {children}
    </span>
  )
}

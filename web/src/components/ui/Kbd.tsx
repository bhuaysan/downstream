import type { ReactNode } from 'react'

import { cn } from '../../lib/cn'

interface Props {
  children: ReactNode
  className?: string
}

// A keycap. Every primary action shows its key; this is the app's signature.
export function Kbd({ children, className }: Props) {
  return (
    <kbd
      className={cn(
        'inline-flex h-5 min-w-5 items-center justify-center rounded-sm border border-line-strong px-1 font-mono text-2xs text-muted',
        className,
      )}
    >
      {children}
    </kbd>
  )
}

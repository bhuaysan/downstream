import type { ReactNode } from 'react'

import { cn } from '../../lib/cn'

interface Props {
  children: ReactNode
  className?: string
}

// A keycap for a keyboard shortcut, in the label size.
export function Kbd({ children, className }: Props) {
  return (
    <kbd
      className={cn(
        'inline-flex h-5 min-w-5 items-center justify-center rounded-part border border-hair px-1 font-sans text-label text-mute',
        className,
      )}
    >
      {children}
    </kbd>
  )
}

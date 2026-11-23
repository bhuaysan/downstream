import { useEffect, useRef, type ReactNode } from 'react'

import { Icon } from '../../components/ui/Icon'
import { cn } from '../../lib/cn'

// The outcome of "Test connection" / "Test", announced politely. The icon and
// the first words say pass or fail, so colour never carries it alone. It
// scrolls into view because the drawer can be taller than the screen.
export function TestResult({ ok, children }: { ok: boolean; children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => {
    ref.current?.scrollIntoView({ block: 'nearest' })
  }, [])
  return (
    <div
      ref={ref}
      role="status"
      className={cn(
        'flex items-start gap-2 rounded-md border px-3 py-2 text-sm',
        ok ? 'border-ok/40' : 'border-danger/40 bg-danger/10',
      )}
    >
      <Icon
        name={ok ? 'check' : 'alert'}
        size={14}
        className={cn('mt-0.5 shrink-0', ok ? 'text-ok' : 'text-danger')}
      />
      <div className="flex min-w-0 flex-col gap-1">{children}</div>
    </div>
  )
}

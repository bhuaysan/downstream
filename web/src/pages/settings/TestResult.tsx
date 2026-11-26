import { useEffect, useRef, type ReactNode } from 'react'

import { Icon } from '../../components/ui/Icon'
import { cn } from '../../lib/cn'

/** `warn` is a pass with a catch, such as fewer connections than asked for. */
export type TestTone = 'ok' | 'warn' | 'failed'

const styles: Record<TestTone, { box: string; icon: 'check' | 'alert'; color: string }> = {
  ok: { box: 'border-ok/40', icon: 'check', color: 'text-ok' },
  warn: { box: 'border-warn/40 bg-warn/10', icon: 'check', color: 'text-warn' },
  failed: { box: 'border-danger/40 bg-danger/10', icon: 'alert', color: 'text-danger' },
}

// The outcome of "Test connection" / "Test", announced politely. The icon and
// the daemon's message say pass or fail, so colour never carries it alone. It
// scrolls into view because the drawer can be taller than the screen.
export function TestResult({ tone, children }: { tone: TestTone; children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => {
    ref.current?.scrollIntoView({ block: 'nearest' })
  }, [])
  const style = styles[tone]
  return (
    <div
      ref={ref}
      role="status"
      className={cn('flex items-start gap-2 rounded-md border px-3 py-2 text-sm', style.box)}
    >
      <Icon name={style.icon} size={14} className={cn('mt-0.5 shrink-0', style.color)} />
      <div className="flex min-w-0 flex-col gap-1">{children}</div>
    </div>
  )
}

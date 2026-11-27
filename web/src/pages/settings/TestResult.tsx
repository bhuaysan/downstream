import { useEffect, useRef, type ReactNode } from 'react'

import { Icon } from '../../components/ui/Icon'
import { cn } from '../../lib/cn'

/** `warn` is a pass with a catch, such as fewer connections than asked for. */
export type TestTone = 'ok' | 'warn' | 'failed'

const styles: Record<TestTone, { box: string; icon: 'check' | 'alert'; color: string }> = {
  ok: { box: 'border-done/40', icon: 'check', color: 'text-done' },
  warn: { box: 'border-wait/40 bg-wait/10', icon: 'check', color: 'text-wait' },
  failed: { box: 'border-fail/40 bg-fail/10', icon: 'alert', color: 'text-fail' },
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
      className={cn(
        'flex items-start gap-2 rounded-control border px-3 py-2 text-small',
        style.box,
      )}
    >
      <Icon name={style.icon} size={14} className={cn('mt-0.5 shrink-0', style.color)} />
      <div className="flex min-w-0 flex-col gap-1">{children}</div>
    </div>
  )
}

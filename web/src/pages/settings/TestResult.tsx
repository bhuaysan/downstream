import { useEffect, useRef, type ReactNode } from 'react'

import { State, type StateKind } from '../../components/ui/State'

/** `warn` is a pass with a catch, such as fewer connections than asked for. */
export type TestTone = 'ok' | 'warn' | 'failed'

const words: Record<TestTone, [string, StateKind]> = {
  ok: ['Works', 'ok'],
  warn: ['Works, with a catch', 'waiting'],
  failed: ['Failed', 'failed'],
}

// The outcome of "Test connection" / "Test": a state word with its shape,
// then the daemon's message, on the line next to the button. It scrolls
// into view because the editor can be taller than the screen.
export function TestResult({ tone, children }: { tone: TestTone; children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => {
    ref.current?.scrollIntoView({ block: 'nearest' })
  }, [])
  const [word, state] = words[tone]
  return (
    <div
      ref={ref}
      role="status"
      className="flex min-w-0 scroll-mb-(--shell-bottom) flex-wrap items-baseline gap-x-2.5 gap-y-1 text-small text-ink-2"
    >
      <State state={state} className="font-medium text-ink">
        {word}
      </State>
      {children}
    </div>
  )
}

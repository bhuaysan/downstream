import { formatClock } from '../../lib/format'
import { State } from '../ui/State'

// Full width under the top bar while the event stream is offline. The page
// below keeps the last data it had, at full contrast, but read-only.
export function OfflineBanner({ lastSeen }: { lastSeen: number | null }) {
  return (
    <div
      role="status"
      className="flex min-h-11 items-center gap-4 border-b border-hair bg-rise px-8 py-2 text-small text-ink-2 max-[759px]:flex-wrap max-[759px]:gap-x-3 max-[759px]:gap-y-1 max-[759px]:px-4"
    >
      <State state="failed" className="font-medium text-ink">
        Can&apos;t reach Downstream
      </State>
      <span>
        Retrying every few seconds.{' '}
        {lastSeen === null
          ? 'Nothing has loaded yet; the page fills in once it is back.'
          : `What you see is from ${formatClock(lastSeen)} and stays read-only until it is back.`}
      </span>
    </div>
  )
}

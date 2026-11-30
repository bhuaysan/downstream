import { Link } from '@tanstack/react-router'

import { State } from '../ui/State'

// Full width under the top bar, like the offline banner, for as long as the
// login is off: anyone who reaches this address can use Downstream.
export function LoginOffBanner() {
  return (
    <div
      role="status"
      className="flex min-h-11 items-center gap-4 border-b border-hair bg-rise px-8 py-2 text-small text-ink-2 max-[759px]:flex-wrap max-[759px]:gap-x-3 max-[759px]:gap-y-1 max-[759px]:px-4"
    >
      <State state="waiting" className="font-medium text-ink">
        No login
      </State>
      <span>
        Anyone who can reach this address can add, change and delete downloads.{' '}
        <Link
          to="/settings/$section"
          params={{ section: 'login' }}
          className="text-ink underline decoration-mute underline-offset-3 hover:decoration-current"
        >
          Set up a login
        </Link>
      </span>
    </div>
  )
}

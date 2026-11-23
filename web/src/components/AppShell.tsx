import { Link, Outlet } from '@tanstack/react-router'

import { useServerEvents } from '../api/useServerEvents'
import { HealthIndicator } from './HealthIndicator'

const nav = [
  { to: '/', label: 'Queue' },
  { to: '/history', label: 'History' },
  { to: '/search', label: 'Search' },
  { to: '/settings', label: 'Settings' },
] as const

export function AppShell() {
  useServerEvents()

  return (
    <div className="flex min-h-screen bg-bg text-fg">
      <aside className="flex w-52 shrink-0 flex-col border-r border-line px-3 py-4">
        <div className="px-3 pb-6 text-lg font-semibold tracking-tight">Downstream</div>
        <nav className="flex flex-col gap-1">
          {nav.map((item) => (
            <Link
              key={item.to}
              to={item.to}
              activeOptions={{ exact: true }}
              className="rounded-md px-3 py-2 text-sm text-muted hover:bg-raised hover:text-fg"
              activeProps={{
                className: 'bg-raised font-medium text-fg',
              }}
            >
              {item.label}
            </Link>
          ))}
        </nav>
        <div className="mt-auto px-3">
          <HealthIndicator />
        </div>
      </aside>
      <main className="flex-1 px-8 py-6">
        <Outlet />
      </main>
    </div>
  )
}

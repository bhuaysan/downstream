import { Link, Outlet } from '@tanstack/react-router'

import { HealthIndicator } from './HealthIndicator'

const nav = [
  { to: '/', label: 'Queue' },
  { to: '/history', label: 'History' },
  { to: '/search', label: 'Search' },
  { to: '/settings', label: 'Settings' },
] as const

export function AppShell() {
  return (
    <div className="flex min-h-screen bg-zinc-50 text-zinc-900 dark:bg-zinc-950 dark:text-zinc-100">
      <aside className="flex w-52 shrink-0 flex-col border-r border-zinc-200 px-3 py-4 dark:border-zinc-800">
        <div className="px-3 pb-6 text-lg font-semibold tracking-tight">Downstream</div>
        <nav className="flex flex-col gap-1">
          {nav.map((item) => (
            <Link
              key={item.to}
              to={item.to}
              activeOptions={{ exact: true }}
              className="rounded-md px-3 py-2 text-sm text-zinc-600 hover:bg-zinc-200/60 dark:text-zinc-400 dark:hover:bg-zinc-800/60"
              activeProps={{
                className:
                  'bg-zinc-200 font-medium text-zinc-900 dark:bg-zinc-800 dark:text-zinc-100',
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

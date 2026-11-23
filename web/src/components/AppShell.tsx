import { Link, Outlet, useNavigate, useRouterState } from '@tanstack/react-router'
import { useEffect, useRef, useState, type JSX } from 'react'

import { useServers, useStatus } from '../api/queries'
import { useConnection } from '../api/useConnection'
import { useServerEvents } from '../api/useServerEvents'
import { focusQueryInput } from '../lib/focusQuery'
import { useHotkeys } from '../lib/useHotkeys'
import { rememberSetup, setupWasOffered } from '../pages/onboarding/skip'
import { AddNzbHost } from './AddNzbHost'
import { OfflineBanner } from './OfflineBanner'
import { ShortcutsDialog } from './ShortcutsDialog'
import { StatusLine } from './StatusLine'
import { ThemeToggle } from './ThemeToggle'
import { Icon, type IconName } from './ui/Icon'
import { Kbd } from './ui/Kbd'
import { useNewFailures } from './useNewFailures'
import { useQueuePause } from './useQueuePause'

const nav: {
  to: '/' | '/queue' | '/history' | '/settings'
  label: string
  keys: string
  icon: IconName
}[] = [
  { to: '/', label: 'Search', keys: 'g s', icon: 'search' },
  { to: '/queue', label: 'Queue', keys: 'g q', icon: 'arrowDown' },
  { to: '/history', label: 'History', keys: 'g h', icon: 'retry' },
  { to: '/settings', label: 'Settings', keys: 'g ,', icon: 'monitor' },
]

export function AppShell(): JSX.Element {
  useServerEvents()
  const navigate = useNavigate()
  const { data: status } = useStatus()
  const pause = useQueuePause()
  const newFailures = useNewFailures()
  const connection = useConnection()
  const [helpOpen, setHelpOpen] = useState(false)

  const onboarding = useRouterState({ select: (s) => s.location.pathname }) === '/welcome'
  const { data: servers } = useServers()
  const offered = useRef(false)

  // No server yet: offer the setup once per session, unless it was skipped.
  useEffect(() => {
    if (servers === undefined || offered.current) {
      return
    }
    offered.current = true
    if (servers.length === 0 && !setupWasOffered()) {
      rememberSetup('offered')
      void navigate({ to: '/welcome' })
    }
  }, [servers, navigate])

  useHotkeys(
    onboarding
      ? {}
      : {
          '/': () => {
            void navigate({ to: '/', search: true })
            focusQueryInput()
          },
          'g s': () => void navigate({ to: '/' }),
          'g q': () => void navigate({ to: '/queue' }),
          'g h': () => void navigate({ to: '/history' }),
          'g ,': () => void navigate({ to: '/settings' }),
          p: () => {
            if (status) {
              pause.setPaused(!status.paused)
            }
          },
          '?': () => {
            setHelpOpen(true)
          },
        },
  )

  // The first-run setup is full screen, without the rail and status line.
  if (onboarding) {
    return <Outlet />
  }

  return (
    <AddNzbHost>
      <div className="flex h-dvh flex-col bg-bg text-fg">
        <div className="flex min-h-0 flex-1">
          <aside className="hidden w-[196px] shrink-0 flex-col border-r border-line px-2.5 py-4 md:flex">
            <div className="px-2.5 pb-6 font-mono text-[15px] font-medium">
              <span className="text-accent">~/</span>downstream
            </div>
            <nav aria-label="Main" className="flex flex-col gap-0.5">
              {nav.map((item) => (
                <Link
                  key={item.to}
                  to={item.to}
                  activeOptions={{ exact: item.to === '/', includeSearch: false }}
                  className="group flex items-center justify-between rounded-md px-2.5 py-1.5 text-base transition-colors hover:bg-raised hover:text-fg"
                  activeProps={{ className: 'bg-raised text-fg', 'aria-current': 'page' }}
                  inactiveProps={{ className: 'text-muted' }}
                >
                  <span className="flex items-baseline gap-2">
                    {item.label}
                    {item.to === '/queue' && status && status.jobsActive > 0 && (
                      <span className="font-mono text-xs text-muted">{status.jobsActive}</span>
                    )}
                    {item.to === '/history' && newFailures > 0 && (
                      <span className="font-mono text-xs text-danger">
                        {newFailures}
                        <span className="sr-only"> new failed</span>
                      </span>
                    )}
                  </span>
                  <span aria-hidden="true" className="font-mono text-2xs text-subtle">
                    {item.keys}
                  </span>
                </Link>
              ))}
            </nav>
            <div className="mt-auto flex flex-col items-start gap-3 px-2.5">
              <button
                type="button"
                onClick={() => {
                  setHelpOpen(true)
                }}
                className="flex items-center gap-1.5 text-xs text-subtle hover:text-fg"
              >
                <Kbd>?</Kbd> shortcuts
              </button>
              <ThemeToggle />
            </div>
          </aside>
          <main className="min-w-0 flex-1 overflow-y-auto">
            {connection === 'offline' && <OfflineBanner />}
            <Outlet />
          </main>
        </div>
        <StatusLine />
        <nav
          aria-label="Main"
          className="grid grid-cols-4 border-t border-line bg-surface md:hidden"
        >
          {nav.map((item) => (
            <Link
              key={item.to}
              to={item.to}
              activeOptions={{ exact: item.to === '/', includeSearch: false }}
              className="flex flex-col items-center gap-0.5 py-2 text-2xs"
              activeProps={{ className: 'text-accent', 'aria-current': 'page' }}
              inactiveProps={{ className: 'text-muted' }}
            >
              <Icon name={item.icon} />
              {item.label}
            </Link>
          ))}
        </nav>
        <ShortcutsDialog
          open={helpOpen}
          onClose={() => {
            setHelpOpen(false)
          }}
        />
      </div>
    </AddNzbHost>
  )
}

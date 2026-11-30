import { Outlet, useNavigate, useRouterState } from '@tanstack/react-router'
import { useEffect, useRef, useState, type CSSProperties } from 'react'

import { useAuthInfo, useServers, useStatus } from '../../api/queries'
import { useConnection } from '../../api/useConnection'
import { useServerEvents } from '../../api/useServerEvents'
import { focusQueryInput } from '../../lib/focusQuery'
import { useHotkeys } from '../../lib/useHotkeys'
import { rememberSetup, setupWasOffered } from '../../pages/onboarding/skip'
import { ShortcutsDialog } from '../ShortcutsDialog'
import { useNewFailures } from '../useNewFailures'
import { useQueuePause } from '../useQueuePause'
import { LoginOffBanner } from './LoginOffBanner'
import { OfflineBanner } from './OfflineBanner'
import { QueueSheet } from './QueueSheet'
import { RunBar } from './RunBar'
import { SheetHost } from './SheetHost'
import { useSheet } from './sheetContext'
import { TabBar } from './TabBar'
import { TopBar } from './TopBar'
import { useLastSeen } from './useLastSeen'
import { useShellMetrics } from './useShellMetrics'

// Offline nothing on the page claims to be running now: frost steps down to mid.
const offlineStyle = { '--frost': 'var(--mid)' } as CSSProperties

/**
 * The logged-in app: top bar, the page, the run bar floating over its
 * bottom, the queue sheet and, on the phone, the tab bar. The first-run
 * setup is full screen without any of it. On a fresh install (`setup`) the
 * setup runs before the first login, so nothing that needs one is mounted;
 * its Outlet keeps its place, so the step survives the login.
 */
export function Shell({ setup }: { setup: boolean }) {
  const onboarding = useRouterState({ select: (s) => s.location.pathname }) === '/welcome'
  return (
    <>
      {!setup && <ShellData />}
      {onboarding ? (
        <Outlet />
      ) : setup ? null : (
        <SheetHost>
          <ShellLayout />
        </SheetHost>
      )}
    </>
  )
}

// The event stream, and the offer of the first-run setup once a login exists.
function ShellData() {
  useServerEvents()
  const navigate = useNavigate()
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

  return null
}

function ShellLayout() {
  const navigate = useNavigate()
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const { data: status } = useStatus()
  const pause = useQueuePause()
  const newFailures = useNewFailures()
  const connection = useConnection()
  const offline = connection === 'offline'
  const lastSeen = useLastSeen()
  const loginOff = useAuthInfo().data?.mode === 'off'
  const sheet = useSheet()
  const sheetOpen = sheet.state.open
  const [helpOpen, setHelpOpen] = useState(false)

  const top = useRef<HTMLDivElement>(null)
  const runbar = useRef<HTMLElement>(null)
  useShellMetrics(top, runbar)

  useHotkeys({
    '/': () => {
      sheet.close()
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
  })

  // While the queue is paused the held job still counts as active, but it is
  // not running: the count then loses its frost, like when offline.
  const counts = {
    active: status?.jobsActive ?? 0,
    newFailures,
    stale: offline || (status?.paused ?? false),
    offline,
  }

  return (
    <div className="min-h-dvh bg-page text-ink-2">
      <a
        href="#main"
        inert={sheetOpen}
        className="fixed top-2 left-8 z-[60] -translate-y-[200%] rounded-control bg-ink px-3.5 py-2 text-small text-page focus:translate-y-0"
      >
        Skip to content
      </a>
      <div ref={top} inert={sheetOpen} className="sticky top-0 z-30">
        <TopBar counts={counts} conn={connection} />
        {offline && <OfflineBanner lastSeen={lastSeen} />}
        {loginOff && <LoginOffBanner />}
      </div>
      <main
        id="main"
        tabIndex={-1}
        inert={sheetOpen || offline}
        style={offline ? offlineStyle : undefined}
        className="flex min-h-[calc(100dvh-var(--shell-top,48px))] flex-col"
      >
        <Outlet />
      </main>
      {/* The floor: page ground from the window bottom to 12 px above the run
          bar, so the page ends above the bar instead of running under it. */}
      <div aria-hidden className="fixed inset-x-0 bottom-0 z-[31] h-(--runbar-clear) bg-page" />
      <QueueSheet />
      <RunBar
        ref={runbar}
        offline={offline}
        lastSeen={lastSeen}
        onQueuePage={pathname.startsWith('/queue')}
      />
      <TabBar counts={counts} inert={sheetOpen} />
      <ShortcutsDialog
        open={helpOpen}
        onClose={() => {
          setHelpOpen(false)
        }}
      />
    </div>
  )
}

import { Link } from '@tanstack/react-router'

import type { ConnectionState } from '../../api/types'
import { Logo } from '../Logo'
import { ThemeToggle } from '../ThemeToggle'
import { Button } from '../ui/Button'
import { State, type StateKind } from '../ui/State'
import { SectionLinks, type SectionCounts } from './SectionLinks'
import { useSheet } from './sheetContext'

// Shown only while the event stream is not open: the bar stays quiet when
// all is well, but stale data never looks live.
const connection: Record<Exclude<ConnectionState, 'connected'>, [StateKind, string]> = {
  connecting: ['idle', 'Connecting'],
  reconnecting: ['waiting', 'Reconnecting'],
  offline: ['failed', 'Offline'],
}

// 48 px, edge to edge: wordmark, the sections in the middle, then the
// connection (only while it is not open), the theme and Add NZB. Narrower
// windows drop the theme choice below 1000 px (it stays in Settings ›
// Appearance) and the connection word between 760 and 999 px (the shape
// stays; the phone bar has room for it again), then the section icons; on
// the phone the sections move to the tab bar.
export function TopBar({ counts, conn }: { counts: SectionCounts; conn: ConnectionState }) {
  const sheet = useSheet()
  return (
    <header className="grid h-12 grid-cols-[1fr_auto_1fr] items-center gap-6 border-b border-hair bg-deep px-8 text-small text-mute max-[1099px]:grid-cols-[auto_1fr_auto] max-[759px]:grid-cols-[1fr_auto] max-[759px]:gap-2 max-[759px]:px-4">
      <Link
        to="/"
        className="flex items-center gap-2 justify-self-start rounded-part text-title font-semibold tracking-[-0.01em] text-ink no-underline"
      >
        <Logo className="size-5 shrink-0" />
        Downstream
      </Link>
      <nav
        aria-label="Sections"
        className="flex gap-0.5 justify-self-center rounded-surface bg-page p-[3px] max-[759px]:hidden"
      >
        <SectionLinks counts={counts} kind="bar" />
      </nav>
      <div className="flex items-center justify-end gap-5 max-[759px]:gap-1">
        {/* Always mounted, so a change of state is announced. */}
        <span role="status" className="contents">
          {conn !== 'connected' && (
            <State state={connection[conn][0]} className="max-[759px]:mr-2">
              <span className="min-[760px]:max-[999px]:sr-only">{connection[conn][1]}</span>
            </State>
          )}
        </span>
        <ThemeToggle className="max-[999px]:hidden" />
        <Button
          variant="outline"
          size="sm"
          icon="plus"
          disabled={conn === 'offline'}
          onClick={() => {
            sheet.openAdd()
          }}
          className="max-[759px]:size-11 max-[759px]:border-transparent max-[759px]:px-0"
        >
          <span className="max-[759px]:sr-only">Add NZB</span>
        </Button>
      </div>
    </header>
  )
}

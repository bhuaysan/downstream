import { Link } from '@tanstack/react-router'

import type { ConnectionState } from '../../api/types'
import { ThemeToggle } from '../ThemeToggle'
import { Button } from '../ui/Button'
import { SectionLinks, type SectionCounts } from './SectionLinks'
import { useSheet } from './sheetContext'

// 48 px, edge to edge: wordmark, the sections in the middle, then the
// theme and Add NZB. Narrower windows drop the section icons; on the phone
// the sections move to the tab bar and the theme choice to Settings
// (Appearance). A lost connection shows in the offline banner and the run bar.
export function TopBar({ counts, conn }: { counts: SectionCounts; conn: ConnectionState }) {
  const sheet = useSheet()
  return (
    <header className="grid h-12 grid-cols-[1fr_auto_1fr] items-center gap-6 border-b border-hair bg-deep px-8 text-small text-mute max-[1099px]:grid-cols-[auto_1fr_auto] max-[759px]:grid-cols-[1fr_auto] max-[759px]:gap-2 max-[759px]:px-4">
      <Link
        to="/"
        className="justify-self-start rounded-part text-title font-semibold tracking-[-0.01em] text-ink no-underline"
      >
        Downstream
      </Link>
      <nav
        aria-label="Sections"
        className="flex gap-0.5 justify-self-center rounded-surface bg-page p-[3px] max-[759px]:hidden"
      >
        <SectionLinks counts={counts} kind="bar" />
      </nav>
      <div className="flex items-center justify-end gap-5 max-[759px]:gap-1">
        <ThemeToggle className="max-[759px]:hidden" />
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

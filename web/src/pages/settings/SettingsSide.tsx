import { Link } from '@tanstack/react-router'
import { useState } from 'react'

import { useAuthInfo, useCategories, useIndexers, useServers } from '../../api/queries'
import { ShortcutsDialog } from '../../components/ShortcutsDialog'
import { ThemeToggle } from '../../components/ThemeToggle'
import { Kbd } from '../../components/ui/Kbd'
import { cn } from '../../lib/cn'
import { sections, type SectionId } from './sections'
import { useLogout } from './useLogout'

interface Props {
  current: SectionId
  className?: string
}

const row =
  'flex min-h-10 w-full items-center justify-between gap-3 rounded-control px-3 text-left text-ink-2 transition-colors hover:bg-rise pointer-coarse:min-h-11'

/** Counts for the sections that hold a list; undefined while loading. */
function useCounts(): Partial<Record<SectionId, number>> {
  return {
    servers: useServers().data?.length,
    indexers: useIndexers().data?.length,
    categories: useCategories().data?.length,
  }
}

// The settings column: sections with their counts, then the things that
// belong to this browser rather than to the daemon (theme, shortcuts, log out).
export function SettingsSide({ current, className }: Props) {
  const counts = useCounts()
  const logout = useLogout()
  const loginOff = useAuthInfo().data?.mode === 'off'
  const [shortcuts, setShortcuts] = useState(false)

  return (
    <aside
      aria-label="Settings sections"
      className={cn(
        'flex flex-col gap-6 border-r border-hair pt-6 pr-6 pb-(--shell-bottom) pl-8',
        'min-[760px]:sticky min-[760px]:top-(--shell-top) min-[760px]:min-h-[calc(100dvh-var(--shell-top,48px))] min-[760px]:self-start',
        'max-[759px]:border-r-0 max-[759px]:px-4 max-[759px]:pt-4',
        className,
      )}
    >
      <nav aria-labelledby="settings-side-h">
        <h2 id="settings-side-h" className="flex min-h-10 items-center text-title font-medium text-ink">
          Settings
        </h2>
        <ul className="mt-1 -mx-3 flex flex-col gap-0.5">
          {sections.map((s) => {
            // On wide screens /settings shows Servers, so it is the current
            // one there; the phone shows this list instead and marks nothing.
            const shown = s.id === current
            return (
              <li key={s.id}>
                <Link
                  to="/settings/$section"
                  params={{ section: s.id }}
                  aria-current={shown ? 'page' : undefined}
                  className={cn(
                    row,
                    shown && 'min-[760px]:bg-rise min-[760px]:font-medium min-[760px]:text-ink',
                  )}
                >
                  {s.label}
                  {counts[s.id] !== undefined && (
                    <span className="text-small font-normal text-mute">{counts[s.id]}</span>
                  )}
                </Link>
              </li>
            )
          })}
        </ul>
      </nav>

      <div className="-mx-3 flex flex-col gap-0.5 border-t border-hair pt-4">
        <div className={cn(row, 'hover:bg-transparent')}>
          <span>Appearance</span>
          <ThemeToggle />
        </div>
        <button
          type="button"
          className={row}
          onClick={() => {
            setShortcuts(true)
          }}
        >
          Keyboard shortcuts
          <Kbd>?</Kbd>
        </button>
        {!loginOff && (
          <button
            type="button"
            className={row}
            aria-busy={logout.isPending || undefined}
            disabled={logout.isPending}
            onClick={() => {
              logout.mutate()
            }}
          >
            Log out
          </button>
        )}
      </div>

      <p className="max-w-[28ch] text-small text-mute">
        The listen address, data folder and API key are startup settings in config.yaml.
      </p>

      <ShortcutsDialog
        open={shortcuts}
        onClose={() => {
          setShortcuts(false)
        }}
      />
    </aside>
  )
}

import { Link } from '@tanstack/react-router'

import { Icon } from '../../components/ui/Icon'
import { LogoutButton } from './LogoutButton'
import { sections, type SectionId } from './sections'

interface Props {
  current: SectionId
  /** False on /settings: phones then show the section list instead of a section. */
  explicit: boolean
}

export function SettingsNav({ current, explicit }: Props) {
  return (
    <>
      <nav
        aria-label="Settings sections"
        className="hidden gap-1 border-b border-line pb-3 md:flex"
      >
        {sections.map((s) => (
          <Link
            key={s.id}
            to="/settings/$section"
            params={{ section: s.id }}
            aria-current={s.id === current ? 'page' : undefined}
            className={
              s.id === current
                ? 'rounded-md bg-raised px-3 py-1.5 text-base text-fg'
                : 'rounded-md px-3 py-1.5 text-base text-muted transition-colors hover:bg-raised hover:text-fg'
            }
          >
            {s.label}
          </Link>
        ))}
        <LogoutButton className="ml-auto self-center" />
      </nav>
      {!explicit && (
        <nav aria-label="Settings section list" className="md:hidden">
          <p className="mb-3 text-lg font-medium">Settings</p>
          <ul className="divide-y divide-line rounded-lg border border-line">
            {sections.map((s) => (
              <li key={s.id}>
                <Link
                  to="/settings/$section"
                  params={{ section: s.id }}
                  className="flex items-center justify-between gap-3 px-4 py-3 hover:bg-raised/50"
                >
                  <span className="flex flex-col">
                    <span className="text-base text-fg">{s.label}</span>
                    <span className="text-xs text-muted">{s.blurb}</span>
                  </span>
                  <Icon name="chevronRight" className="text-subtle" />
                </Link>
              </li>
            ))}
          </ul>
          <LogoutButton className="mt-3" />
        </nav>
      )}
    </>
  )
}

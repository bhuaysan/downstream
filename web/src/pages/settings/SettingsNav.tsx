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
        className="hidden gap-1 border-b border-hair pb-3 md:flex"
      >
        {sections.map((s) => (
          <Link
            key={s.id}
            to="/settings/$section"
            params={{ section: s.id }}
            aria-current={s.id === current ? 'page' : undefined}
            className={
              s.id === current
                ? 'rounded-control bg-rise px-3 py-1.5 text-body text-ink'
                : 'rounded-control px-3 py-1.5 text-body text-mute transition-colors hover:bg-rise hover:text-ink'
            }
          >
            {s.label}
          </Link>
        ))}
        <LogoutButton className="ml-auto self-center" />
      </nav>
      {!explicit && (
        <nav aria-label="Settings section list" className="md:hidden">
          <p className="mb-3 text-title font-medium">Settings</p>
          <ul className="divide-y divide-hair rounded-surface border border-hair">
            {sections.map((s) => (
              <li key={s.id}>
                <Link
                  to="/settings/$section"
                  params={{ section: s.id }}
                  className="flex items-center justify-between gap-3 px-4 py-3 hover:bg-rise/50"
                >
                  <span className="flex flex-col">
                    <span className="text-body text-ink">{s.label}</span>
                    <span className="text-label text-mute">{s.blurb}</span>
                  </span>
                  <Icon name="chevronRight" className="text-mute" />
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

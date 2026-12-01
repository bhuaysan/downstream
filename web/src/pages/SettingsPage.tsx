import { Link, useRouterState } from '@tanstack/react-router'
import type { JSX } from 'react'

import { buttonClasses } from '../components/ui/buttonClasses'
import { Icon } from '../components/ui/Icon'
import { cn } from '../lib/cn'
import { AppsSection } from './settings/AppsSection'
import { CategoriesSection } from './settings/CategoriesSection'
import { DownloadsSection } from './settings/DownloadsSection'
import { IndexersSection } from './settings/IndexersSection'
import { LoginSection } from './settings/LoginSection'
import { PathsSection } from './settings/PathsSection'
import { sectionFromPath, type SectionId } from './settings/sections'
import { ServersSection } from './settings/ServersSection'
import { SettingsSide } from './settings/SettingsSide'
import { StatsSection } from './settings/StatsSection'

const bodies: Record<SectionId, () => JSX.Element> = {
  servers: ServersSection,
  indexers: IndexersSection,
  categories: CategoriesSection,
  paths: PathsSection,
  downloads: DownloadsSection,
  login: LoginSection,
  apps: AppsSection,
  stats: StatsSection,
}

// Two columns divided by a hairline: the settings column and the open
// section. On the phone /settings is the section list and /settings/<id>
// the section with a way back.
export function SettingsPage(): JSX.Element {
  // Read from the pathname: the typed route API loops back through the router types.
  const { id, explicit } = sectionFromPath(useRouterState({ select: (s) => s.location.pathname }))
  const Body = bodies[id]
  return (
    <div className="grid flex-1 grid-cols-1 min-[760px]:grid-cols-[288px_minmax(0,1fr)]">
      <h1 className="sr-only">Settings</h1>
      <SettingsSide current={id} className={explicit ? 'max-[759px]:hidden' : undefined} />
      <div
        className={cn(
          'min-w-0 px-8 pt-6 pb-(--shell-bottom) max-[759px]:px-4 max-[759px]:pt-4',
          !explicit && 'max-[759px]:hidden',
        )}
      >
        <Link to="/settings" className={buttonClasses('outline', 'sm', 'mb-3 min-[760px]:hidden')}>
          <Icon name="chevronRight" size={14} className="rotate-180" />
          Settings
        </Link>
        <Body key={id} />
      </div>
    </div>
  )
}

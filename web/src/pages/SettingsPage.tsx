import { Link, useRouterState } from '@tanstack/react-router'
import type { JSX } from 'react'

import { Icon } from '../components/ui/Icon'
import { AppsSection } from './settings/AppsSection'
import { CategoriesSection } from './settings/CategoriesSection'
import { DownloadsSection } from './settings/DownloadsSection'
import { IndexersSection } from './settings/IndexersSection'
import { PathsSection } from './settings/PathsSection'
import { sectionFromPath, type SectionId } from './settings/sections'
import { ServersSection } from './settings/ServersSection'
import { SettingsNav } from './settings/SettingsNav'
import { ToolsSection } from './settings/ToolsSection'

const bodies: Record<SectionId, () => JSX.Element> = {
  servers: ServersSection,
  indexers: IndexersSection,
  categories: CategoriesSection,
  paths: PathsSection,
  downloads: DownloadsSection,
  apps: AppsSection,
  tools: ToolsSection,
}

export function SettingsPage(): JSX.Element {
  // Read from the pathname: the typed route API loops back through the router types.
  const { id, explicit } = sectionFromPath(useRouterState({ select: (s) => s.location.pathname }))
  const Body = bodies[id]
  return (
    <div className="flex flex-1 flex-col gap-5 px-4 pt-5 pb-(--shell-bottom) md:px-6">
      <h1 className="sr-only">Settings</h1>
      <SettingsNav current={id} explicit={explicit} />
      <div className={explicit ? 'flex flex-1 flex-col gap-4' : 'hidden flex-1 flex-col md:flex'}>
        <Link
          to="/settings"
          className="inline-flex items-center gap-1.5 text-small text-mute hover:text-ink md:hidden"
        >
          <Icon name="chevronRight" size={14} className="rotate-180" />
          Settings
        </Link>
        <div className="flex max-w-[56rem] flex-1 flex-col">
          <Body />
        </div>
      </div>
    </div>
  )
}

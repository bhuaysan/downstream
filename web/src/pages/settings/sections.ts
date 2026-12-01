export const sections = [
  { id: 'servers', label: 'Servers' },
  { id: 'indexers', label: 'Indexers' },
  { id: 'categories', label: 'Categories' },
  { id: 'paths', label: 'Paths' },
  { id: 'downloads', label: 'Downloads' },
  { id: 'login', label: 'Login' },
  { id: 'apps', label: 'Apps' },
  { id: 'stats', label: 'Statistics' },
] as const

export type SectionId = (typeof sections)[number]['id']

/**
 * The section in /settings/<id>. `explicit` is false on /settings, which
 * shows Servers on wide screens and the section list on the phone. The tools
 * live inside Downloads; /settings/tools still leads there.
 */
export function sectionFromPath(pathname: string): { id: SectionId; explicit: boolean } {
  const segment = /^\/settings\/([^/]+)/.exec(pathname)?.[1]
  if (segment === 'tools') {
    return { id: 'downloads', explicit: true }
  }
  const found = sections.find((s) => s.id === segment)
  return found ? { id: found.id, explicit: true } : { id: 'servers', explicit: false }
}

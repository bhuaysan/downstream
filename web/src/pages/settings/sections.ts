export const sections = [
  { id: 'servers', label: 'Servers', blurb: 'Where articles are downloaded from' },
  { id: 'indexers', label: 'Indexers', blurb: 'Where search looks for releases' },
  { id: 'categories', label: 'Categories', blurb: 'Folders and indexer category mapping' },
  { id: 'paths', label: 'Paths', blurb: 'Download, completed and watch folders' },
  { id: 'downloads', label: 'Downloads', blurb: 'Speed limit, cleanup and appearance' },
  { id: 'apps', label: 'Apps', blurb: 'Connect Sonarr, Radarr, Lidarr and Prowlarr' },
  { id: 'tools', label: 'Tools', blurb: 'par2, unrar and 7z for repair and unpack' },
] as const

export type SectionId = (typeof sections)[number]['id']

/** The section in /settings/<id>. `explicit` is false on /settings, which shows Servers. */
export function sectionFromPath(pathname: string): { id: SectionId; explicit: boolean } {
  const segment = /^\/settings\/([^/]+)/.exec(pathname)?.[1]
  const found = sections.find((s) => s.id === segment)
  return found ? { id: found.id, explicit: true } : { id: 'servers', explicit: false }
}

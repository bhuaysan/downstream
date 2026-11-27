import { SectionLinks, type SectionCounts } from './SectionLinks'

// Below 760 px the sections leave the top bar for this bar at the bottom edge.
export function TabBar({ counts, inert }: { counts: SectionCounts; inert: boolean }) {
  return (
    <nav
      aria-label="Sections"
      inert={inert}
      className="fixed inset-x-0 bottom-0 z-[41] hidden h-[calc(60px+env(safe-area-inset-bottom))] grid-cols-4 border-t border-hair bg-deep pb-[env(safe-area-inset-bottom)] max-[759px]:grid"
    >
      <SectionLinks counts={counts} kind="tab" />
    </nav>
  )
}

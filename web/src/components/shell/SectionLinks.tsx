import { Link } from '@tanstack/react-router'

import { Icon } from '../ui/Icon'
import { navItems, type NavItem } from './nav'
import { NavCount } from './NavCount'

export interface SectionCounts {
  /** Jobs running now (Status.jobsActive). */
  active: number
  /** Failed jobs since History was last opened. */
  newFailures: number
  /** Offline or paused: the active jobs are not running now, so the count is not frost. */
  stale: boolean
  offline: boolean
}

function Count({
  item,
  counts,
  className,
}: {
  item: NavItem
  counts: SectionCounts
  className?: string
}) {
  if (item.to === '/queue' && counts.active > 0) {
    return (
      <NavCount
        count={counts.active}
        running={!counts.stale}
        label={
          counts.offline ? 'active when last seen' : counts.stale ? 'active, paused' : 'running'
        }
        className={className}
      />
    )
  }
  if (item.to === '/history' && counts.newFailures > 0) {
    return (
      <NavCount
        count={counts.newFailures}
        running={false}
        label={counts.newFailures === 1 ? 'new failure' : 'new failures'}
        className={className}
      />
    )
  }
  return null
}

const styles = {
  // The segmented control in the middle of the top bar.
  bar: {
    link: 'flex h-7 items-center gap-2 rounded-control px-3.5 text-small transition-colors hover:text-ink',
    active: 'bg-rise font-medium text-ink',
    icon: 'max-[919px]:hidden',
    count: '',
  },
  // The phone tab bar: icon over the word, the count on the icon's corner.
  tab: {
    link: 'relative flex flex-col items-center justify-center gap-1 text-label',
    active: 'font-medium text-ink',
    icon: '',
    count: 'absolute top-1.5 left-[calc(50%+6px)]',
  },
}

export function SectionLinks({ counts, kind }: { counts: SectionCounts; kind: 'bar' | 'tab' }) {
  const s = styles[kind]
  return (
    <>
      {navItems.map((item) => (
        <Link
          key={item.to}
          to={item.to}
          activeOptions={{ exact: item.to === '/', includeSearch: false }}
          className={s.link}
          activeProps={{ className: s.active, 'aria-current': 'page' }}
          inactiveProps={{ className: 'text-mute' }}
        >
          <Icon name={item.icon} size={kind === 'tab' ? 22 : 16} className={s.icon || undefined} />
          {item.label}
          <Count item={item} counts={counts} className={s.count || undefined} />
        </Link>
      ))}
    </>
  )
}

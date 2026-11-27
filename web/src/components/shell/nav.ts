import type { IconName } from '../ui/Icon'

export interface NavItem {
  to: '/' | '/queue' | '/history' | '/settings'
  label: string
  icon: IconName
}

/** The four sections, in the top bar and in the phone tab bar. */
export const navItems: readonly NavItem[] = [
  { to: '/', label: 'Search', icon: 'search' },
  { to: '/queue', label: 'Queue', icon: 'queue' },
  { to: '/history', label: 'History', icon: 'clock' },
  { to: '/settings', label: 'Settings', icon: 'sliders' },
]

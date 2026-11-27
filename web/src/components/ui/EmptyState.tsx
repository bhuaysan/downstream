import type { ReactNode } from 'react'

import { Icon, type IconName } from './Icon'

interface Props {
  icon?: IconName
  title: string
  children?: ReactNode
  actions?: ReactNode
}

// An empty page or list says what is missing and what to do next,
// left-aligned on the page with no frame around it.
export function EmptyState({ icon, title, children, actions }: Props) {
  return (
    <div className="flex max-w-[640px] flex-col items-start gap-2 py-10">
      {icon && <Icon name={icon} size={20} className="mb-1 text-mute" />}
      <h2 className="text-title [overflow-wrap:anywhere]">{title}</h2>
      {children && <div className="max-w-[60ch] text-body text-mute">{children}</div>}
      {actions && <div className="mt-3 flex flex-wrap gap-2">{actions}</div>}
    </div>
  )
}

import type { ReactNode } from 'react'

import { Icon, type IconName } from './Icon'

interface Props {
  icon: IconName
  title: string
  children?: ReactNode
  actions?: ReactNode
}

export function EmptyState({ icon, title, children, actions }: Props) {
  return (
    <div className="flex flex-col items-center gap-3 rounded-lg border border-dashed border-line-strong px-6 py-12 text-center">
      <Icon name={icon} size={20} className="text-subtle" />
      <h3 className="text-md font-medium text-fg">{title}</h3>
      {children && <div className="max-w-[52ch] text-sm text-muted">{children}</div>}
      {actions && <div className="mt-2 flex flex-wrap justify-center gap-2">{actions}</div>}
    </div>
  )
}

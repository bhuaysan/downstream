import { useState } from 'react'

import { Icon } from '../../components/ui/Icon'
import { Menu, type MenuItem } from '../../components/ui/Menu'

interface Props {
  label: string
  items: MenuItem[]
  disabled?: boolean
}

export function RowActions({ label, items, disabled = false }: Props) {
  const [open, setOpen] = useState(false)
  return (
    <Menu
      open={open}
      onOpenChange={setOpen}
      label={label}
      items={items}
      trigger={(t) => (
        <button
          type="button"
          aria-label={label}
          disabled={disabled}
          {...t}
          className="h-7 rounded-md border border-transparent px-1.5 text-muted hover:bg-raised hover:text-fg disabled:opacity-45"
        >
          <Icon name="more" size={16} />
        </button>
      )}
    />
  )
}

import type { HistoryItem } from '../../api/types'
import { primaryRetry, retryLabels } from '../../components/jobDetail/retryLabels'
import { Icon } from '../../components/ui/Icon'
import { Menu, type MenuItem } from '../../components/ui/Menu'
import type { RowHandlers } from './rowHandlers'

interface Props {
  item: HistoryItem
  handlers: RowHandlers
  open: boolean
  onOpenChange: (open: boolean) => void
  disabled: boolean
}

function menuItems(item: HistoryItem, h: RowHandlers, disabled: boolean): MenuItem[] {
  const items: MenuItem[] = [
    {
      label: 'Open details',
      hint: '⏎',
      onSelect: () => {
        h.onOpen(item)
      },
    },
  ]
  if (!disabled) {
    const primary = primaryRetry(item.retryStages)
    for (const stage of item.retryStages) {
      items.push({
        label: retryLabels[stage],
        hint: stage === primary ? 'r' : undefined,
        onSelect: () => {
          h.onRetry(item, stage)
        },
      })
    }
    items.push({
      label: 'Delete entry…',
      hint: 'Del',
      onSelect: () => {
        h.onDelete(item)
      },
    })
  }
  return items
}

export function RowMenu({ item, handlers, open, onOpenChange, disabled }: Props) {
  return (
    <Menu
      open={open}
      onOpenChange={onOpenChange}
      label={`Actions for ${item.name}`}
      items={menuItems(item, handlers, disabled)}
      trigger={(t) => (
        <button
          type="button"
          aria-label={`Actions for ${item.name}`}
          {...t}
          className="h-7 rounded-control border border-transparent px-1.5 text-mute hover:bg-rise hover:text-ink"
        >
          <Icon name="more" size={16} />
        </button>
      )}
    />
  )
}

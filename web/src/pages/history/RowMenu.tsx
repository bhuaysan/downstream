import type { HistoryItem } from '../../api/types'
import { retryLabels, retryStageFor } from '../../components/jobDetail/retryStage'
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
  if (item.status === 'failed' && !disabled) {
    const stage = retryStageFor(item.failedStage)
    items.push({
      label: retryLabels[stage],
      hint: 'r',
      onSelect: () => {
        h.onRetry(item, stage)
      },
    })
    if (stage !== 'download') {
      items.push({
        label: 'Retry from download',
        onSelect: () => {
          h.onRetry(item, 'download')
        },
      })
    }
  }
  if (!disabled) {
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
          className="h-7 rounded-md border border-transparent px-1.5 text-muted hover:bg-raised hover:text-fg"
        >
          <Icon name="more" size={16} />
        </button>
      )}
    />
  )
}

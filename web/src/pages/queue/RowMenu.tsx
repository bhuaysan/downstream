import type { Category, Job } from '../../api/types'
import { Icon } from '../../components/ui/Icon'
import { Menu, type MenuItem } from '../../components/ui/Menu'
import type { MoveTarget } from '../../components/useJobActions'
import { canTogglePause } from '../../lib/jobState'
import type { RowHandlers } from './rowHandlers'

interface Props {
  job: Job
  count: number
  categories: Category[]
  handlers: RowHandlers
  open: boolean
  onOpenChange: (open: boolean) => void
  disabled: boolean
}

function menuItems(job: Job, count: number, categories: Category[], h: RowHandlers): MenuItem[] {
  const items: MenuItem[] = [
    {
      label: 'Open details',
      hint: '⏎',
      onSelect: () => {
        h.onOpen(job)
      },
    },
  ]
  if (canTogglePause(job)) {
    items.push({
      label: job.state === 'paused' ? 'Resume' : 'Pause',
      hint: 'Space',
      onSelect: () => {
        h.onTogglePause(job)
      },
    })
  }
  const moves: [MoveTarget, string, boolean][] = [
    ['top', 'Move to top', job.position > 0],
    ['up', 'Move up', job.position > 0],
    ['down', 'Move down', job.position < count - 1],
    ['bottom', 'Move to bottom', job.position < count - 1],
  ]
  for (const [to, label, possible] of moves) {
    if (possible) {
      items.push({
        label,
        onSelect: () => {
          h.onMove(job, to)
        },
      })
    }
  }
  for (const c of categories) {
    if (c.name !== job.category) {
      items.push({
        label: `Category: ${c.name}`,
        onSelect: () => {
          h.onCategory(job, c.name)
        },
      })
    }
  }
  items.push({
    label: 'Delete…',
    hint: 'Del',
    onSelect: () => {
      h.onDelete([job])
    },
  })
  return items
}

export function RowMenu({ job, count, categories, handlers, open, onOpenChange, disabled }: Props) {
  return (
    <Menu
      open={open}
      onOpenChange={onOpenChange}
      label={`Actions for ${job.name}`}
      items={menuItems(job, count, categories, handlers)}
      trigger={(t) => (
        <button
          type="button"
          aria-label={`Actions for ${job.name}`}
          disabled={disabled}
          {...t}
          className="inline-flex size-8 items-center justify-center rounded-control text-mute transition-colors hover:bg-(--btn) hover:text-ink disabled:opacity-50 pointer-coarse:size-11"
        >
          <Icon name="more" size={16} />
        </button>
      )}
    />
  )
}

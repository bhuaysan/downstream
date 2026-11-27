import type { Job } from '../../api/types'
import { Button } from '../../components/ui/Button'
import { canTogglePause } from '../../lib/jobState'

/** Actions for the selected jobs; sticks under the top bar while the list scrolls. */
export function BulkBar(props: {
  selected: Job[]
  disabled: boolean
  onPause: () => void
  onResume: () => void
  onTop: () => void
  onDelete: () => void
  onClear: () => void
}) {
  const { selected, disabled } = props
  return (
    <div
      role="toolbar"
      aria-label="Actions for selected jobs"
      className="sticky top-[calc(var(--shell-top)+8px)] z-[2] mb-3 flex surface-rise flex-wrap items-center gap-2 rounded-control px-4 py-2 text-small"
    >
      <span className="mr-2 font-medium text-ink">{selected.length} selected</span>
      <Button
        size="sm"
        icon="pause"
        disabled={disabled || !selected.some((j) => canTogglePause(j) && j.state !== 'paused')}
        onClick={props.onPause}
      >
        Pause
      </Button>
      <Button
        size="sm"
        icon="play"
        disabled={disabled || !selected.some((j) => j.state === 'paused')}
        onClick={props.onResume}
      >
        Resume
      </Button>
      <Button size="sm" icon="arrowUp" disabled={disabled} onClick={props.onTop}>
        Move to top
      </Button>
      <Button
        size="sm"
        variant="danger"
        icon="trash"
        shortcut="Del"
        disabled={disabled}
        onClick={props.onDelete}
      >
        Delete…
      </Button>
      <Button size="sm" variant="ghost" icon="close" className="ml-auto" onClick={props.onClear}>
        Clear
      </Button>
    </div>
  )
}

import type { Job } from '../../api/types'
import { Button } from '../../components/ui/Button'
import { formatBytes } from '../../lib/format'
import { canTogglePause } from '../../lib/jobState'

export function QueueHeader(props: {
  jobs: Job[] | undefined
  paused: boolean
  disabled: boolean
  onTogglePaused: () => void
  onAdd: () => void
}) {
  const { jobs } = props
  const total = jobs?.reduce((sum, j) => sum + j.sizeBytes, 0) ?? 0
  return (
    <div className="flex flex-wrap items-center justify-between gap-3">
      <p className="font-mono text-sm text-muted">
        {jobs === undefined
          ? ''
          : `${String(jobs.length)} ${jobs.length === 1 ? 'job' : 'jobs'} · ${formatBytes(total)} total`}
      </p>
      <div className="flex items-center gap-2">
        <Button
          size="sm"
          icon={props.paused ? 'play' : 'pause'}
          shortcut="p"
          disabled={props.disabled}
          onClick={props.onTogglePaused}
        >
          {props.paused ? 'Resume all' : 'Pause all'}
        </Button>
        <Button
          size="sm"
          variant="primary"
          icon="plus"
          shortcut="a"
          disabled={props.disabled}
          onClick={props.onAdd}
        >
          Add NZB
        </Button>
      </div>
    </div>
  )
}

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
      className="flex flex-wrap items-center gap-2 rounded-lg border border-accent/40 bg-raised px-3 py-2"
    >
      <span className="mr-2 text-sm font-medium">{selected.length} selected</span>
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
        Delete
      </Button>
      <Button size="sm" variant="ghost" icon="close" className="ml-auto" onClick={props.onClear}>
        Clear selection
      </Button>
    </div>
  )
}

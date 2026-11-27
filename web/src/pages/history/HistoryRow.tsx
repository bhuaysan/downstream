import type { HistoryItem } from '../../api/types'
import { State } from '../../components/ui/State'
import { breakName } from '../../lib/breakName'
import { cn } from '../../lib/cn'
import { formatBytes, formatDuration } from '../../lib/format'
import { finishedLabel } from './finishedLabel'

/** The column grid shared by the header and the rows. Below 1100 px the category moves
 *  under the name, so the table fits beside the filter column; one column on the phone. */
export const rowGrid =
  'grid grid-cols-[minmax(0,1fr)_96px_72px_132px_120px] items-center gap-x-4 max-[1099px]:grid-cols-[minmax(0,1fr)_72px_112px_112px] max-[759px]:grid-cols-[minmax(0,1fr)_auto] max-[759px]:gap-x-3'

interface Props {
  item: HistoryItem
  open: boolean
  flash: boolean
  detailId: string
  onToggle: () => void
}

const exactTime = new Intl.DateTimeFormat('en-GB', { dateStyle: 'medium', timeStyle: 'short' })

export function HistoryRow({ item, open, flash, detailId, onToggle }: Props) {
  const failed = item.status === 'failed'
  const when = finishedLabel(item.finishedAt)
  return (
    <div
      data-row
      className={cn(
        rowGrid,
        '-mx-3 min-h-14 border-t border-rise px-3 py-2 transition-colors max-[759px]:min-h-[72px] max-[759px]:py-3',
        'hover:rounded-control hover:border-t-transparent hover:bg-rise',
        '[&:hover+[data-row]]:border-t-transparent',
        open && 'rounded-control border-t-transparent bg-rise',
        flash && 'animate-flash',
      )}
    >
      <div className="min-w-0">
        <button
          type="button"
          data-rowbtn={item.id}
          aria-expanded={open}
          aria-controls={open ? detailId : undefined}
          onClick={onToggle}
          className="block w-full rounded-part text-left text-body leading-[1.3] text-ink [overflow-wrap:anywhere] decoration-hair underline-offset-3 hover:underline"
        >
          {breakName(item.name)}
        </button>
        <p className="mt-1 text-label text-mute min-[1100px]:hidden">
          {item.category}
          <span className="min-[760px]:hidden">
            {' · '}
            {formatBytes(item.sizeBytes)} · {when}
          </span>
        </p>
      </div>
      <span className="truncate text-mute max-[1099px]:hidden">{item.category}</span>
      <span className="text-right text-mute max-[759px]:hidden">{formatBytes(item.sizeBytes)}</span>
      <span className="text-mute max-[759px]:hidden">
        <time dateTime={item.finishedAt} title={exactTime.format(new Date(item.finishedAt))}>
          {when}
        </time>
        <small className="block text-label">took {formatDuration(item.durationSeconds)}</small>
      </span>
      <span>
        <State state={failed ? 'failed' : 'ok'} className="text-body">
          {failed ? 'Failed' : 'Completed'}
        </State>
      </span>
    </div>
  )
}

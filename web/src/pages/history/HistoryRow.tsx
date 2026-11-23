import type { HistoryItem } from '../../api/types'
import { retryLabels, retryStageFor } from '../../components/jobDetail/retryStage'
import { StatusDot } from '../../components/ui/Badge'
import { Icon } from '../../components/ui/Icon'
import { Kbd } from '../../components/ui/Kbd'
import { Td, Tr } from '../../components/ui/Table'
import { breakName } from '../../lib/breakName'
import { cn } from '../../lib/cn'
import { formatAge, formatBytes, formatDuration } from '../../lib/format'
import { RowMenu } from './RowMenu'
import type { RowHandlers } from './rowHandlers'

interface Props {
  item: HistoryItem
  focused: boolean
  flash: boolean
  disabled: boolean
  handlers: RowHandlers
  menuOpen: boolean
  onMenuOpenChange: (open: boolean) => void
}

const exactTime = new Intl.DateTimeFormat('en', { dateStyle: 'medium', timeStyle: 'short' })

export function HistoryRow({ item, focused, flash, disabled, handlers, ...menu }: Props) {
  const failed = item.status === 'failed'
  const stage = retryStageFor(item.failedStage)
  const label = failed ? 'Failed' : 'Completed'
  const finished = new Date(item.finishedAt)
  return (
    <Tr
      id={`history-${item.id}`}
      selected={focused}
      flash={flash}
      onClick={() => {
        handlers.onFocus(item.id)
      }}
      className="group cursor-default"
    >
      <Td wrap className="w-full max-w-0 py-2">
        <button
          type="button"
          onClick={() => {
            handlers.onOpen(item)
          }}
          title={item.name}
          className="block max-w-full text-left font-mono text-xs [overflow-wrap:anywhere] hover:underline lg:truncate lg:whitespace-nowrap lg:[&_wbr]:hidden"
        >
          {breakName(item.name)}
        </button>
        {item.failureReason && (
          <p className="mt-0.5 flex items-start gap-1 text-xs text-danger">
            <Icon name="alert" size={12} className="mt-0.5 shrink-0" />
            {item.failureReason}
          </p>
        )}
        <p className="mt-1.5 flex flex-wrap items-center gap-x-2 gap-y-1 text-xs lg:hidden">
          <span className="inline-flex items-center gap-1.5">
            <StatusDot state={failed ? 'failed' : 'ok'} />
            {label}
          </span>
          <span className="font-mono text-2xs text-muted sm:hidden">
            {formatBytes(item.sizeBytes)} · {formatAge(item.finishedAt)}
          </span>
        </p>
      </Td>
      <Td muted className="hidden xl:table-cell">
        {item.category}
      </Td>
      <Td className="hidden lg:table-cell">
        <span className="inline-flex items-center gap-2">
          <StatusDot state={failed ? 'failed' : 'ok'} />
          {label}
        </span>
      </Td>
      <Td mono muted className="hidden text-right sm:table-cell">
        {formatBytes(item.sizeBytes)}
      </Td>
      <Td mono muted className="hidden text-right sm:table-cell">
        <time dateTime={item.finishedAt} title={exactTime.format(finished)}>
          {formatAge(item.finishedAt)}
        </time>
      </Td>
      <Td mono muted className="hidden text-right lg:table-cell">
        {formatDuration(item.durationSeconds)}
      </Td>
      <Td className="text-right">
        <span className="inline-flex items-center gap-1.5">
          <span
            className={cn(
              'items-center gap-2 max-sm:hidden',
              focused ? 'inline-flex' : 'invisible group-focus-within:visible group-hover:visible',
            )}
          >
            {focused && (
              <span
                aria-hidden="true"
                className="hidden items-center gap-1 text-xs text-muted 2xl:inline-flex"
              >
                open <Kbd>⏎</Kbd>
                {failed && (
                  <>
                    retry <Kbd>r</Kbd>
                  </>
                )}
              </span>
            )}
            {failed && (
              <button
                type="button"
                disabled={disabled}
                aria-label={`${retryLabels[stage]} ${item.name}`}
                title={retryLabels[stage]}
                onClick={(e) => {
                  e.stopPropagation()
                  handlers.onRetry(item, stage)
                }}
                className="inline-flex size-7 items-center justify-center rounded-md border border-line-strong text-fg hover:bg-raised disabled:opacity-45"
              >
                <Icon name="retry" size={14} />
              </button>
            )}
          </span>
          <RowMenu
            item={item}
            handlers={handlers}
            open={menu.menuOpen}
            onOpenChange={menu.onMenuOpenChange}
            disabled={disabled}
          />
        </span>
      </Td>
    </Tr>
  )
}

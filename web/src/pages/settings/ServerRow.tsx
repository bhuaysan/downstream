import type { Server } from '../../api/types'
import { Icon } from '../../components/ui/Icon'
import { State } from '../../components/ui/State'
import { cn } from '../../lib/cn'
import { formatAge, formatBlockSize } from '../../lib/format'
import { EditToggle } from './EditorRow'
import { serverStates } from './states'
import type { InlineEditor } from './useInlineEditor'

export interface ServerRowHandlers {
  onFocus: (id: string) => void
  onMove: (server: Server, delta: -1 | 1) => void
}

interface Props {
  server: Server
  first: boolean
  last: boolean
  /** The row j and k point at; it shows while the list has keyboard focus. */
  current: boolean
  disabled: boolean
  editor: InlineEditor
  handlers: ServerRowHandlers
}

// Priority, name with host, state, usage, connections and the row's actions.
// The columns fold away as the window narrows; the state and the usage move
// under the name.
export const serverRowGrid =
  'grid items-center gap-x-4 grid-cols-[40px_minmax(0,1fr)_160px_150px_150px_auto] max-[1099px]:grid-cols-[40px_minmax(0,1fr)_160px_auto] max-[759px]:grid-cols-[28px_minmax(0,1fr)_auto]'

/** What is left of the block (if any) and this month's usage. */
function usageLines(server: Server): string[] {
  const month = `${formatBlockSize(server.usage.monthBytes)} this month`
  if (server.quotaBytes <= 0) {
    return [month]
  }
  const left = server.quotaBytes - server.quotaUsedBytes
  const block =
    left > 0
      ? `${formatBlockSize(left)} left of ${formatBlockSize(server.quotaBytes)}`
      : `${formatBlockSize(server.quotaBytes)} block used up`
  return [block, month]
}

export function ServerRow({ server, first, last, current, disabled, editor, handlers }: Props) {
  const [word, state] = serverStates[server.status]
  const details = [
    server.host,
    `port ${String(server.port)}`,
    ...(server.tls ? ['TLS'] : []),
  ].join(' · ')
  const usage = usageLines(server)
  const tested = server.lastTestedAt
    ? `tested ${formatAge(server.lastTestedAt)} ago`
    : 'never tested'
  const iconButton =
    'inline-flex size-8 items-center justify-center rounded-control text-mute transition-colors hover:bg-(--btn) hover:text-ink disabled:pointer-events-none disabled:opacity-35 pointer-coarse:size-11'
  return (
    <div
      id={`server-${server.id}`}
      onClick={() => {
        handlers.onFocus(server.id)
      }}
      className={cn(
        serverRowGrid,
        'min-h-16 border-t border-rise transition-colors max-[759px]:py-3',
        current && 'group-focus-visible:bg-rise',
      )}
    >
      <span className="text-right text-small text-mute" aria-label={`Priority ${String(server.priority)}`}>
        {server.priority}
      </span>
      <span className="min-w-0">
        <span className={cn('block truncate', server.enabled ? 'text-ink' : 'text-mute')}>
          {server.name}
        </span>
        <span className="block truncate text-small text-mute">{details}</span>
        <span className="block truncate text-small text-mute min-[1100px]:hidden">
          {usage.join(' · ')}
        </span>
        <State state={state} className="mt-1 min-[760px]:hidden">
          {word}
        </State>
      </span>
      <State state={state} className="max-[759px]:hidden">
        {word}
      </State>
      <span className="text-small text-mute max-[1099px]:hidden">
        {usage.map((line) => (
          <span key={line} className="block">
            {line}
          </span>
        ))}
      </span>
      <span className="text-small text-mute max-[1099px]:hidden">
        {server.enabled ? `${String(server.connections)} connections` : 'Not used'}
        <span className="block">{tested}</span>
      </span>
      <span className="flex items-center justify-end gap-1">
        <button
          type="button"
          aria-label={`Move ${server.name} up`}
          disabled={disabled || first}
          onClick={() => {
            handlers.onMove(server, -1)
          }}
          className={iconButton}
        >
          <Icon name="chevronUp" />
        </button>
        <button
          type="button"
          aria-label={`Move ${server.name} down`}
          disabled={disabled || last}
          onClick={() => {
            handlers.onMove(server, 1)
          }}
          className={iconButton}
        >
          <Icon name="chevronDown" />
        </button>
        <EditToggle editor={editor} id={server.id} name={server.name} className="ml-1" />
      </span>
    </div>
  )
}

import type { Server } from '../../api/types'
import { Icon } from '../../components/ui/Icon'
import { Td, Tr } from '../../components/ui/Table'
import { formatAge } from '../../lib/format'
import { RowActions } from './RowActions'
import { StatusCell } from './StatusCell'

export interface ServerRowHandlers {
  onFocus: (id: string) => void
  onEdit: (server: Server) => void
  onTest: (server: Server) => void
  onMove: (server: Server, delta: -1 | 1) => void
  onDelete: (server: Server) => void
}

interface Props {
  server: Server
  index: number
  count: number
  focused: boolean
  disabled: boolean
  handlers: ServerRowHandlers
}

const problems: Partial<Record<Server['status'], string>> = {
  'login-failed': 'Login failed. Downloads use your other servers.',
  unreachable: "Can't be reached. Downstream keeps retrying.",
}

export function ServerRow({ server, index, count, focused, disabled, handlers }: Props) {
  const problem = problems[server.status]
  const muted = !server.enabled
  const hostPort = `${server.host}:${String(server.port)}`
  return (
    <Tr
      id={`server-${server.id}`}
      selected={focused}
      onClick={() => {
        handlers.onFocus(server.id)
      }}
      className="cursor-default"
    >
      <Td muted className="w-8 pr-0 text-right">
        {index + 1}
      </Td>
      <Td wrap className="max-w-0 py-2">
        <button
          type="button"
          onClick={() => {
            handlers.onEdit(server)
          }}
          className={`block max-w-full truncate text-left font-medium hover:underline ${muted ? 'text-mute' : ''}`}
        >
          {server.name}
        </button>
        <p className="mt-0.5 truncate text-label text-mute md:hidden">{hostPort}</p>
        {problem && (
          <p className="mt-0.5 flex items-start gap-1 text-label text-fail">
            <Icon name="alert" size={12} className="mt-0.5 shrink-0" />
            {problem}
          </p>
        )}
        <p className="mt-1 text-label sm:hidden">
          <StatusCell status={server.status} />
        </p>
      </Td>
      <Td muted className="hidden md:table-cell">
        {hostPort}
      </Td>
      <Td muted className="hidden lg:table-cell">
        {server.tls ? 'TLS' : 'No TLS'}
      </Td>
      <Td muted className="hidden text-right sm:table-cell">
        {server.connections}
      </Td>
      <Td className="hidden sm:table-cell">
        <StatusCell status={server.status} />
      </Td>
      <Td muted className="hidden xl:table-cell">
        {server.lastTestedAt ? `${formatAge(server.lastTestedAt)} ago` : 'Never'}
      </Td>
      <Td className="text-right">
        <RowActions
          label={`Actions for ${server.name}`}
          disabled={disabled}
          items={[
            {
              label: 'Edit',
              hint: '⏎',
              onSelect: () => {
                handlers.onEdit(server)
              },
            },
            {
              label: 'Test connection',
              onSelect: () => {
                handlers.onTest(server)
              },
            },
            ...(index > 0
              ? [
                  {
                    label: 'Move up',
                    hint: '⇧↑',
                    onSelect: () => {
                      handlers.onMove(server, -1)
                    },
                  },
                ]
              : []),
            ...(index < count - 1
              ? [
                  {
                    label: 'Move down',
                    hint: '⇧↓',
                    onSelect: () => {
                      handlers.onMove(server, 1)
                    },
                  },
                ]
              : []),
            {
              label: 'Delete…',
              hint: 'Del',
              onSelect: () => {
                handlers.onDelete(server)
              },
            },
          ]}
        />
      </Td>
    </Tr>
  )
}

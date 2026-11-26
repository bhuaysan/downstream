import type { ToolStatus } from '../../api/types'
import { StatusDot } from '../../components/ui/Badge'
import { Icon } from '../../components/ui/Icon'
import { Table, Td, Th, THead, Tr } from '../../components/ui/Table'
import { SectionError, SectionHeader, SectionSkeleton } from './SettingsStates'
import { useTools } from './useTools'

function ToolRow({ tool }: { tool: ToolStatus }) {
  return (
    <Tr>
      <Td wrap className="max-w-0 py-2">
        <span className="font-mono font-medium">{tool.name}</span>
        {tool.message !== null && (
          <p className="mt-0.5 flex items-start gap-1 text-xs text-danger">
            <Icon name="alert" size={12} className="mt-0.5 shrink-0" />
            {tool.message}
          </p>
        )}
        {tool.path !== null && (
          <p className="mt-0.5 truncate font-mono text-2xs text-muted md:hidden">{tool.path}</p>
        )}
      </Td>
      <Td>
        <span className="inline-flex items-center gap-2">
          <StatusDot state={tool.available ? 'ok' : 'failed'} />
          {tool.available ? 'Found' : 'Missing'}
        </span>
      </Td>
      <Td mono muted className="hidden md:table-cell">
        {tool.path ?? '–'}
      </Td>
      <Td mono muted className="hidden lg:table-cell">
        {tool.version ?? '–'}
      </Td>
    </Tr>
  )
}

export function ToolsSection() {
  const query = useTools()
  return (
    <section className="flex flex-1 flex-col gap-4" aria-label="Tools">
      <SectionHeader
        title="Tools"
        description="The programs Downstream uses to repair and unpack downloads. They are looked up when Downstream starts: install a missing one and restart Downstream."
      />
      {query.data === undefined ? (
        query.isError ? (
          <SectionError
            what="tools"
            message={query.error.message}
            onRetry={() => void query.refetch()}
          />
        ) : (
          <SectionSkeleton label="tools" />
        )
      ) : (
        <Table>
          <THead>
            <tr>
              <Th className="w-full">Tool</Th>
              <Th>Status</Th>
              <Th className="hidden md:table-cell">Path</Th>
              <Th className="hidden lg:table-cell">Version</Th>
            </tr>
          </THead>
          <tbody>
            {query.data.map((t) => (
              <ToolRow key={t.name} tool={t} />
            ))}
          </tbody>
        </Table>
      )}
    </section>
  )
}

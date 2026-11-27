import type { ToolStatus } from '../../api/types'
import { State } from '../../components/ui/State'
import { Table, Td, Th, THead, Tr } from '../../components/ui/Table'
import { SectionError, SectionSkeleton } from './SettingsStates'
import { useTools } from './useTools'

function ToolRow({ tool }: { tool: ToolStatus }) {
  return (
    <Tr className="hover:bg-transparent">
      <Td className="pl-0 text-ink">{tool.name}</Td>
      <Td>
        <State state={tool.available ? 'ok' : 'failed'}>
          {tool.available ? 'Found' : 'Missing'}
        </State>
      </Td>
      <Td wrap className="w-full max-w-0 py-2 pr-0 text-ink-2">
        {tool.available ? (
          <>
            <span className="block truncate">{tool.version ?? 'Version unknown'}</span>
            <span className="block truncate text-small text-mute">{tool.path}</span>
          </>
        ) : (
          <span className="block">{tool.message ?? `${tool.name} is not installed.`}</span>
        )}
      </Td>
    </Tr>
  )
}

/** par2, unrar and 7z as the daemon found them at startup, inside Downloads. */
export function ToolsTable() {
  const query = useTools()
  return (
    <section aria-labelledby="tools-h" className="mt-10">
      <h2 id="tools-h" className="mb-1 text-title font-medium text-ink">
        Post-processing tools
      </h2>
      <p className="mb-4 max-w-[72ch] text-small text-mute">
        Found when Downstream started. It looks again after a restart, so install a missing tool
        and restart Downstream.
      </p>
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
              <Th className="pl-0">Tool</Th>
              <Th>Status</Th>
              <Th className="pr-0">Details</Th>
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

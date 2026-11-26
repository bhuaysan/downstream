import type { JobFile, ServerUsage } from '../../api/types'
import { formatBytes } from '../../lib/format'
import { Badge } from '../ui/Badge'
import { Table, Td, Th, THead, Tr } from '../ui/Table'
import { Section } from './Section'

const kindLabels: Record<JobFile['kind'], string> = {
  data: 'data',
  par2: 'par2 index',
  'par2-recovery': 'par2 volume',
}

function donePercent(file: JobFile): string {
  if (file.sizeBytes === 0) {
    return ''
  }
  return `${String(Math.round((file.doneBytes / file.sizeBytes) * 100))}%`
}

export function FilesSection({ files }: { files: JobFile[] }) {
  const held = files.filter((f) => f.heldBack).length
  return (
    <Section title={`Files (${String(files.length)})`}>
      {held > 0 && (
        <p className="mb-2 text-xs text-muted">
          {held} par2 {held === 1 ? 'volume is' : 'volumes are'} held back. Downstream fetches them
          only if a repair needs them.
        </p>
      )}
      <Table className="max-h-72 overflow-y-auto">
        <THead>
          <tr>
            <Th className="w-full">Name</Th>
            <Th className="hidden sm:table-cell">Kind</Th>
            <Th className="text-right">Size</Th>
            <Th className="text-right">Done</Th>
          </tr>
        </THead>
        <tbody>
          {files.map((f) => (
            <Tr key={f.name}>
              <Td mono wrap className="max-w-0 whitespace-nowrap" title={f.name}>
                <MiddleTruncate text={f.name} />
              </Td>
              <Td muted className="hidden sm:table-cell">
                {f.heldBack ? <Badge tone="warn">held back</Badge> : kindLabels[f.kind]}
              </Td>
              <Td mono muted className="text-right">
                {formatBytes(f.sizeBytes)}
              </Td>
              <Td mono muted className="text-right">
                {f.heldBack ? '' : donePercent(f)}
              </Td>
            </Tr>
          ))}
        </tbody>
      </Table>
    </Section>
  )
}

export function ServersSection({ servers }: { servers: ServerUsage[] }) {
  if (servers.length === 0) {
    return null
  }
  return (
    <Section title="Articles per server">
      <Table>
        <THead>
          <tr>
            <Th className="w-full">Server</Th>
            <Th className="text-right">Articles</Th>
            <Th className="text-right">Data</Th>
          </tr>
        </THead>
        <tbody>
          {servers.map((s) => (
            <Tr key={s.serverId}>
              <Td>{s.serverName}</Td>
              <Td mono muted className="text-right">
                {s.articles.toLocaleString('en')}
              </Td>
              <Td mono muted className="text-right">
                {formatBytes(s.bytes)}
              </Td>
            </Tr>
          ))}
        </tbody>
      </Table>
    </Section>
  )
}

/** Cuts the middle of a long file name so the part or volume suffix stays visible. */
function MiddleTruncate({ text }: { text: string }) {
  const tail = 16
  if (text.length <= tail * 2) {
    return <span className="block truncate">{text}</span>
  }
  return (
    <span className="flex min-w-0">
      <span className="truncate">{text.slice(0, -tail)}</span>
      <span className="shrink-0 max-sm:min-w-0 max-sm:truncate">{text.slice(-tail)}</span>
    </span>
  )
}

import type { Stats } from '../../api/types'
import { State } from '../../components/ui/State'
import { Table, Td, Th, THead, Tr } from '../../components/ui/Table'
import { formatBytes } from '../../lib/format'
import { formatCount, formatLatency, formatPercent, serverKey } from './statsView'

function Removed() {
  return (
    <State state="idle" className="ml-2 text-small text-mute">
      Removed
    </State>
  )
}

export function ServerStatsTable({ servers }: { servers: Stats['servers'] }) {
  return (
    <Table>
      <THead>
        <tr>
          <Th className="w-full pl-0">Server</Th>
          <Th className="text-right">Downloaded</Th>
          <Th className="text-right max-[759px]:hidden">Articles</Th>
          <Th className="text-right">Missing</Th>
          <Th className="pr-0 text-right">Share</Th>
        </tr>
      </THead>
      <tbody>
        {servers.map((s, i) => (
          <Tr key={serverKey(i)} className="hover:bg-transparent">
            <Td wrap className="max-w-0 pl-0 text-ink">
              <span className="block truncate">
                {s.name}
                {s.deleted && <Removed />}
              </span>
            </Td>
            <Td className="text-right text-ink-2 tabular-nums">{formatBytes(s.bytes)}</Td>
            <Td className="text-right text-ink-2 tabular-nums max-[759px]:hidden">
              {formatCount(s.articles)}
            </Td>
            <Td className="text-right text-ink-2 tabular-nums">
              {formatCount(s.missing)}
              {s.articles + s.missing > 0 && (
                <span className="ml-1 text-mute">
                  ({formatPercent(s.missing / (s.articles + s.missing))})
                </span>
              )}
            </Td>
            <Td className="pr-0 text-right text-ink-2 tabular-nums">{formatPercent(s.share)}</Td>
          </Tr>
        ))}
      </tbody>
    </Table>
  )
}

export function IndexerStatsTable({ indexers }: { indexers: Stats['indexers'] }) {
  return (
    <Table>
      <THead>
        <tr>
          <Th className="w-full pl-0">Indexer</Th>
          <Th className="text-right">Searches</Th>
          <Th className="text-right">Errors</Th>
          <Th className="text-right max-[759px]:hidden">Latency</Th>
          <Th className="text-right max-[759px]:hidden">Grabs</Th>
          <Th className="pr-0 text-right max-[1099px]:hidden">Completed / failed</Th>
        </tr>
      </THead>
      <tbody>
        {indexers.map((i) => (
          <Tr key={i.name} className="hover:bg-transparent">
            <Td wrap className="max-w-0 pl-0 text-ink">
              <span className="block truncate">
                {i.name}
                {i.deleted && <Removed />}
              </span>
            </Td>
            <Td className="text-right text-ink-2 tabular-nums">{formatCount(i.searches)}</Td>
            <Td className="text-right text-ink-2 tabular-nums">
              {i.searches === 0 ? '–' : formatPercent(i.errors / i.searches)}
            </Td>
            <Td className="text-right text-ink-2 tabular-nums max-[759px]:hidden">
              {i.avgLatencyMs === null ? '–' : formatLatency(i.avgLatencyMs)}
            </Td>
            <Td className="text-right text-ink-2 tabular-nums max-[759px]:hidden">
              {formatCount(i.grabs)}
            </Td>
            <Td className="pr-0 text-right text-ink-2 tabular-nums max-[1099px]:hidden">
              {formatCount(i.completed)} / {formatCount(i.failed)}
            </Td>
          </Tr>
        ))}
      </tbody>
    </Table>
  )
}

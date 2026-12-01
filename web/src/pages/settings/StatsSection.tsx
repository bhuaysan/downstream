import { useState, type ReactNode } from 'react'

import { useStats } from '../../api/queries'
import { useResetStats } from '../../api/settingsMutations'
import type { Stats, StatsRange } from '../../api/types'
import { useConnection } from '../../api/useConnection'
import { BarChart } from '../../components/charts/BarChart'
import { HBarList } from '../../components/charts/HBarList'
import { Button } from '../../components/ui/Button'
import { EmptyState } from '../../components/ui/EmptyState'
import { useToast } from '../../components/ui/toastContext'
import { formatBytes } from '../../lib/format'
import { ConfirmDialog } from './ConfirmDialog'
import { SectionError, SectionHead, SectionSkeleton } from './SettingsStates'
import { PostprocBlock, FailuresByStage } from './StatsPostproc'
import { StatsKpis } from './StatsKpis'
import { StatsRangePicker } from './StatsRangePicker'
import { IndexerStatsTable, ServerStatsTable } from './StatsTables'
import { chartData, chartLabel, formatCount, ranges, sinceText } from './statsView'

function Block(props: { id: string; title: string; children: ReactNode }) {
  return (
    <section aria-labelledby={props.id} className="mt-10 min-w-0">
      <h3 id={props.id} className="mb-4 text-body font-medium text-ink">
        {props.title}
      </h3>
      {props.children}
    </section>
  )
}

function TimeChart({ stats }: { stats: Stats }) {
  const { series, data } = chartData(stats)
  if (stats.totals.rangeBytes === 0) {
    return <p className="text-small text-mute">No downloads in this range.</p>
  }
  return <BarChart data={data} series={series} formatValue={formatBytes} label={chartLabel(stats)} />
}

function Breakdowns({ stats }: { stats: Stats }) {
  return (
    <div className="grid grid-cols-2 gap-x-12 max-[1099px]:grid-cols-1">
      <Block id="stats-categories-h" title="By category">
        {stats.categories.length === 0 ? (
          <p className="text-small text-mute">No jobs in this range.</p>
        ) : (
          <HBarList
            label="Downloaded by category"
            formatValue={formatBytes}
            items={stats.categories.map((c) => ({
              key: c.name,
              label: c.name,
              value: c.bytes,
              detail: `${formatCount(c.jobs)} ${c.jobs === 1 ? 'job' : 'jobs'}`,
            }))}
          />
        )}
      </Block>
      <Block id="stats-searches-h" title="Searches by indexer">
        {stats.indexers.length === 0 ? (
          <p className="text-small text-mute">No searches in this range.</p>
        ) : (
          <HBarList
            label="Searches by indexer"
            formatValue={formatCount}
            items={stats.indexers.map((i) => ({
              key: i.name,
              label: i.deleted ? `${i.name} (removed)` : i.name,
              value: i.searches,
              detail: `${formatCount(i.grabs)} ${i.grabs === 1 ? 'grab' : 'grabs'}`,
            }))}
          />
        )}
      </Block>
    </div>
  )
}

function StatsBody({ stats, range }: { stats: Stats; range: StatsRange }) {
  const long = ranges.find((r) => r.id === range)?.long ?? range
  return (
    <>
      <StatsKpis stats={stats} range={long} />
      <Block id="stats-over-time-h" title="Downloaded over time">
        <TimeChart stats={stats} />
      </Block>
      <Breakdowns stats={stats} />
      <Block id="stats-servers-h" title="Servers">
        {stats.servers.length === 0 ? (
          <p className="text-small text-mute">No downloads in this range.</p>
        ) : (
          <ServerStatsTable servers={stats.servers} />
        )}
      </Block>
      <Block id="stats-indexers-h" title="Indexers">
        {stats.indexers.length === 0 ? (
          <p className="text-small text-mute">No searches in this range.</p>
        ) : (
          <IndexerStatsTable indexers={stats.indexers} />
        )}
      </Block>
      <div className="grid grid-cols-2 gap-x-12 max-[1099px]:grid-cols-1">
        <Block id="stats-postproc-h" title="Post-processing">
          <PostprocBlock postproc={stats.postproc} />
        </Block>
        <Block id="stats-failures-h" title="Failures by stage">
          <FailuresByStage failures={stats.failures} />
        </Block>
      </div>
    </>
  )
}

function ResetButton({ disabled }: { disabled: boolean }) {
  const [asking, setAsking] = useState(false)
  const reset = useResetStats()
  const toast = useToast()
  const confirm = () => {
    setAsking(false)
    reset.mutate(undefined, {
      onSuccess: () => {
        toast.show({ tone: 'success', title: 'Statistics reset' })
      },
      onError: (e) => {
        toast.show({ tone: 'error', title: 'Could not reset the statistics', detail: e.message })
      },
    })
  }
  return (
    <>
      <Button
        icon="trash"
        disabled={disabled || reset.isPending}
        onClick={() => {
          setAsking(true)
        }}
      >
        Reset statistics
      </Button>
      <ConfirmDialog
        open={asking && !disabled}
        title="Reset all statistics?"
        confirmLabel="Reset statistics"
        danger
        onConfirm={confirm}
        onCancel={() => {
          setAsking(false)
        }}
      >
        This clears the totals, the charts and the per-server, per-indexer and per-category
        figures. Your history, queue and downloaded files stay. The data used on block accounts is
        not cleared, so quotas stay correct.
      </ConfirmDialog>
    </>
  )
}

export function StatsSection() {
  const [range, setRange] = useState<StatsRange>('30d')
  const query = useStats(range)
  const offline = useConnection() === 'offline'
  const stats = query.data
  return (
    <section aria-labelledby="stats-h" className="max-w-[1088px]">
      <SectionHead
        id="stats-h"
        title="Statistics"
        action={<ResetButton disabled={offline || stats?.since == null} />}
        lead={
          stats?.since
            ? `What Downstream has downloaded and searched since ${sinceText(stats.since)}. Kept after history is cleared.`
            : 'What Downstream has downloaded and searched, kept after history is cleared.'
        }
      />
      <StatsRangePicker value={range} onChange={setRange} />
      <p className="mt-6 text-small text-mute" role="status">
        {stats?.since ? `Showing ${ranges.find((r) => r.id === range)?.long ?? ''}` : ''}
      </p>
      <div className="mt-2" aria-busy={query.isFetching}>
        {stats === undefined ? (
          query.isError ? (
            <SectionError
              what="statistics"
              message={query.error.message}
              onRetry={() => void query.refetch()}
            />
          ) : (
            <SectionSkeleton label="statistics" />
          )
        ) : stats.since === null ? (
          <EmptyState icon="info" title="No statistics yet">
            Downstream records what it downloads, which servers and indexers it uses and how
            post-processing goes. Finish a download or run a search and the first figures appear
            here.
          </EmptyState>
        ) : (
          <StatsBody stats={stats} range={range} />
        )}
      </div>
    </section>
  )
}

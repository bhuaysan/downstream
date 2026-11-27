import type { JobDetail } from '../../api/types'
import { formatBytes, formatDuration, formatSpeed } from '../../lib/format'
import { stateLabels } from '../../lib/jobState'
import { Button } from '../ui/Button'
import { Icon } from '../ui/Icon'
import { useToast } from '../ui/toastContext'
import { Section } from './Section'
import { workStages } from './stageTiming'

/** Why a job failed, in plain words, with the raw tool output folded away. */
export function FailureSection({ detail }: { detail: JobDetail }) {
  const stage = workStages(detail.stages).at(-1)?.stage
  return (
    <Section title="What went wrong">
      <div role="alert" className="rounded-surface border border-fail/40 bg-fail/10 px-4 py-3">
        {stage && (
          <p className="mb-1 flex items-center gap-1.5 text-label text-mute">
            <Icon name="alert" size={12} className="text-fail" />
            Failed while {stateLabels[stage].toLowerCase()}
          </p>
        )}
        <p className="text-small">
          {detail.failureReason ?? 'No reason was recorded for this failure.'}
        </p>
      </div>
      {detail.failureOutput && (
        <details className="mt-2 rounded-surface border border-hair">
          <summary className="cursor-pointer px-3 py-2 text-small text-mute hover:text-ink">
            Raw tool output
          </summary>
          <pre className="max-h-64 overflow-auto border-t border-hair px-3 py-2 text-label break-all whitespace-pre-wrap">
            {detail.failureOutput}
          </pre>
        </details>
      )}
    </Section>
  )
}

/** Where the finished files are, plus size, time and average speed. */
export function OutputSection({ detail }: { detail: JobDetail }) {
  const toast = useToast()
  const { job, outputPath } = detail
  const timed = detail.stages.some((s) => s.durationSeconds !== null)
  const total = detail.stages.reduce((sum, s) => sum + (s.durationSeconds ?? 0), 0)
  const download = detail.stages.find((s) => s.stage === 'downloading')?.durationSeconds ?? 0
  const copy = (path: string) => {
    const failed = () => {
      toast.show({
        tone: 'error',
        title: 'Could not copy the path',
        detail: 'Select it and copy it by hand.',
      })
    }
    // The clipboard API only exists on HTTPS or localhost; a daemon reached
    // over plain HTTP on the home network has none.
    if (!window.isSecureContext) {
      failed()
      return
    }
    navigator.clipboard.writeText(path).then(() => {
      toast.show({ tone: 'success', title: 'Path copied' })
    }, failed)
  }
  return (
    <Section title="Output">
      {outputPath && (
        <div className="flex items-start gap-2">
          <code className="min-w-0 flex-1 rounded-control border border-hair bg-page px-2 py-1.5 text-label break-all">
            {outputPath}
          </code>
          <Button
            size="sm"
            icon="copy"
            onClick={() => {
              copy(outputPath)
            }}
          >
            Copy path
          </Button>
        </div>
      )}
      <dl className="mt-3 grid grid-cols-3 gap-3 text-label">
        <Stat label="Size" value={formatBytes(job.sizeBytes)} />
        <Stat label="Took" value={timed ? formatDuration(total) : '–'} />
        <Stat
          label="Average speed"
          value={download > 0 ? formatSpeed(job.sizeBytes / download) : '–'}
        />
      </dl>
    </Section>
  )
}

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <div>
      <dt className="text-mute">{label}</dt>
      <dd className="text-small">{value}</dd>
    </div>
  )
}

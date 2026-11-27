import { Link } from '@tanstack/react-router'
import { useEffect, useRef, useState, type ReactNode } from 'react'

import { useJob } from '../../api/queries'
import type { HistoryItem, JobDetail, JobState, RetryStage } from '../../api/types'
import { noRetryHint, retryLabels } from '../../components/jobDetail/retryLabels'
import { Button } from '../../components/ui/Button'
import { buttonClasses } from '../../components/ui/buttonClasses'
import { Checkbox } from '../../components/ui/Choice'
import { State } from '../../components/ui/State'
import { breakName } from '../../lib/breakName'
import { cn } from '../../lib/cn'
import { formatBytes, formatDuration, formatSpeed } from '../../lib/format'
import { stateLabels } from '../../lib/jobState'
import { StageRoute } from './StageRoute'

interface Props {
  item: HistoryItem
  /** Offline: nothing can be changed. */
  disabled: boolean
  /** The inline delete confirmation is open. */
  confirming: boolean
  /** A retry (its stage) or a delete (null stage) is running for this entry. */
  busy: { stage: RetryStage | null } | null
  onConfirmChange: (open: boolean) => void
  onRetry: (stage: RetryStage) => Promise<void>
  onDelete: (deleteFiles: boolean) => Promise<void>
}

const failedWords: Partial<Record<JobState, string>> = {
  queued: 'Download failed',
  downloading: 'Download failed',
  verifying: 'Verify failed',
  repairing: 'Repair failed',
  extracting: 'Extract failed',
  cleaning: 'Cleanup failed',
}

/**
 * The failure reason as a state word and a sentence. The daemon writes
 * most reasons as "Repair failed: needs 140 more blocks"; one without that
 * prefix gets its word from the stage it failed in.
 */
function splitReason(item: HistoryItem): { word: string; text: string } {
  const reason = item.failureReason ?? 'No reason was recorded for this failure.'
  const colon = reason.indexOf(': ')
  if (colon > 0 && colon <= 40) {
    const rest = reason.slice(colon + 2)
    return { word: reason.slice(0, colon), text: rest.charAt(0).toUpperCase() + rest.slice(1) }
  }
  const word = (item.failedStage && failedWords[item.failedStage]) ?? 'Failed'
  return { word, text: reason }
}

/** Size over the time spent downloading; unknown until the detail is in. */
function averageSpeed(item: HistoryItem, detail: JobDetail | undefined): string {
  const seconds = detail?.stages
    .filter((s) => s.stage === 'downloading')
    .reduce((sum, s) => sum + (s.durationSeconds ?? 0), 0)
  return seconds ? formatSpeed(item.sizeBytes / seconds) : '–'
}

/** The inline detail under an opened history row. */
export function HistoryDetail(props: Props) {
  const { item, busy } = props
  // Offline, or a retry or delete already running: nothing else may start.
  const disabled = props.disabled || busy !== null
  const detail = useJob(item.id).data
  const failed = item.status === 'failed'
  // Holds the "Delete entry…" button, so Cancel can give it focus back.
  const deleteRef = useRef<HTMLSpanElement>(null)

  const facts: [string, string][] = failed
    ? [
        ['Failed at', item.failedStage ? stateLabels[item.failedStage] : '–'],
        ['Size', formatBytes(item.sizeBytes)],
        ['Ran for', formatDuration(item.durationSeconds)],
        ['Category', item.category],
      ]
    : [
        ['Final path', item.outputPath ?? '–'],
        ['Size', formatBytes(item.sizeBytes)],
        ['Took', formatDuration(item.durationSeconds)],
        ['Average speed', averageSpeed(item, detail)],
      ]

  const deleteButton = (size: 'sm' | 'md') => (
    <span ref={deleteRef} className="contents">
      <Button
        size={size}
        variant="outline"
        disabled={disabled}
        aria-expanded={props.confirming}
        onClick={() => {
          props.onConfirmChange(true)
        }}
      >
        Delete entry…
      </Button>
    </span>
  )

  return (
    <div className="pt-1 pb-7">
      <StageRoute failed={failed} failedStage={item.failedStage} stages={detail?.stages} />
      {failed && (
        <FailureBox
          item={item}
          output={detail?.failureOutput ?? null}
          disabled={disabled}
          busyStage={busy?.stage ?? null}
          onRetry={props.onRetry}
          deleteButton={deleteButton('md')}
        />
      )}
      <dl className="mb-5 grid grid-cols-4 gap-x-6 gap-y-3 border-y border-rise py-4 max-[759px]:grid-cols-2">
        {facts.map(([label, value]) => (
          // The path gets a row of its own, so it breaks at its slashes, not every few letters.
          <div key={label} className={cn('min-w-0', label === 'Final path' && 'col-span-full')}>
            <dt className="text-label font-medium text-mute">{label}</dt>
            <dd className="mt-0.5 text-body text-ink [overflow-wrap:anywhere]">
              {label === 'Final path' ? breakName(value) : value}
            </dd>
          </div>
        ))}
      </dl>
      {!failed && (
        <div className="flex flex-wrap gap-2">
          {item.outputPath && <CopyPath path={item.outputPath} />}
          {deleteButton('sm')}
        </div>
      )}
      {props.confirming && (
        <DeleteConfirm
          disabled={disabled}
          deleting={busy !== null && busy.stage === null}
          onCancel={() => {
            props.onConfirmChange(false)
            deleteRef.current?.querySelector('button')?.focus()
          }}
          onDelete={props.onDelete}
        />
      )}
    </div>
  )
}

function FailureBox(props: {
  item: HistoryItem
  output: string | null
  disabled: boolean
  busyStage: RetryStage | null
  onRetry: (stage: RetryStage) => Promise<void>
  deleteButton: ReactNode
}) {
  const { item, output, disabled } = props
  const { word, text } = splitReason(item)
  return (
    <div className="mb-5 surface-rise rounded-surface px-5 py-4 max-[759px]:px-4">
      <State state="failed" className="mb-1.5 text-body font-medium text-ink">
        {word}
      </State>
      <p className="max-w-[68ch] text-ink-2">{text}</p>
      {item.retryStages.length === 0 && (
        <p className="mt-2.5 max-w-[68ch] text-small text-mute">{noRetryHint}</p>
      )}
      <div className="mt-3.5 flex flex-wrap gap-2">
        {item.retryStages.map((stage) => (
          <Button
            key={stage}
            loading={props.busyStage === stage}
            disabled={disabled}
            onClick={() => {
              void props.onRetry(stage)
            }}
          >
            {retryLabels[stage]}
          </Button>
        ))}
        {item.retryStages.length === 0 && (
          <Link to="/" search={{ q: item.name }} className={buttonClasses('secondary', 'md')}>
            Search again
          </Link>
        )}
        {props.deleteButton}
      </div>
      {output && (
        <details className="mt-3.5 text-small">
          <summary className="w-max cursor-pointer rounded-part text-mute hover:text-ink">
            Tool output
          </summary>
          <pre
            tabIndex={0}
            aria-label="Tool output"
            className="mt-2 max-h-72 overflow-auto rounded-control bg-deep px-3.5 py-3 font-sans text-small text-ink-2 [overflow-wrap:anywhere] whitespace-pre-wrap"
          >
            {output}
          </pre>
        </details>
      )}
    </div>
  )
}

function CopyPath({ path }: { path: string }) {
  const [state, setState] = useState<'idle' | 'copied' | 'failed'>('idle')
  useEffect(() => {
    if (state === 'idle') {
      return
    }
    const timer = window.setTimeout(() => {
      setState('idle')
    }, 1600)
    return () => {
      window.clearTimeout(timer)
    }
  }, [state])
  const copy = () => {
    // The clipboard API only exists on HTTPS or localhost; a daemon reached
    // over plain HTTP on the home network has none.
    if (!window.isSecureContext) {
      setState('failed')
      return
    }
    navigator.clipboard.writeText(path).then(
      () => {
        setState('copied')
      },
      () => {
        setState('failed')
      },
    )
  }
  return (
    <>
      <Button size="sm" icon={state === 'copied' ? 'check' : 'copy'} onClick={copy}>
        {state === 'copied' ? 'Copied' : 'Copy path'}
      </Button>
      <span role="status" className="sr-only">
        {state === 'copied' ? 'Path copied.' : ''}
      </span>
      {state === 'failed' && (
        <span role="alert" className="self-center text-small text-mute">
          Could not copy. Select the path above and copy it by hand.
        </span>
      )}
    </>
  )
}

function DeleteConfirm(props: {
  disabled: boolean
  deleting: boolean
  onCancel: () => void
  onDelete: (deleteFiles: boolean) => Promise<void>
}) {
  const [withFiles, setWithFiles] = useState(false)
  const cancelRef = useRef<HTMLButtonElement>(null)
  useEffect(() => {
    cancelRef.current?.focus()
  }, [])
  return (
    <div
      role="group"
      aria-label="Delete this entry"
      onKeyDown={(e) => {
        if (e.key === 'Escape') {
          e.stopPropagation()
          props.onCancel()
        }
      }}
      className="mt-3 flex flex-wrap items-center gap-x-3 gap-y-2 rounded-control bg-deep px-3 py-2.5 text-small"
    >
      <span className="text-ink">Delete this entry?</span>
      <Checkbox
        label="Also delete its files"
        checked={withFiles}
        onChange={(e) => {
          setWithFiles(e.target.checked)
        }}
      />
      <Button
        size="sm"
        variant="danger"
        loading={props.deleting}
        disabled={props.disabled}
        onClick={() => {
          void props.onDelete(withFiles)
        }}
      >
        Delete entry
      </Button>
      <button
        ref={cancelRef}
        type="button"
        onClick={props.onCancel}
        className="rounded-part text-small text-mute underline decoration-hair underline-offset-3 hover:text-ink"
      >
        Cancel
      </button>
    </div>
  )
}

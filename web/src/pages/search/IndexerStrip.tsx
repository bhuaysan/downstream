import type { IndexerSearchStatus } from '../../api/types'
import { StatusDot } from '../../components/ui/Badge'

interface Props {
  indexers: IndexerSearchStatus[]
  shown: number
  total: number
  onRetry: (indexerId: string) => void
  disabled: boolean
}

// One line under the prompt: each indexer's state, then the result count.
// An indexer still searching after another one has answered is slow, and
// says so.
export function IndexerStrip({ indexers, shown, total, onRetry, disabled }: Props) {
  const someAnswered = indexers.some((ix) => ix.state !== 'searching')
  return (
    <div
      className="flex flex-wrap items-center gap-x-5 gap-y-1 text-sm text-muted"
      aria-live="polite"
    >
      {indexers.map((ix) => (
        <span key={ix.indexerId} className="flex items-center gap-1.5">
          <StatusDot
            state={ix.state === 'done' ? 'ok' : ix.state === 'searching' ? 'waiting' : 'failed'}
          />
          <span
            className={ix.state === 'failed' || ix.state === 'timeout' ? 'text-danger' : undefined}
          >
            {ix.indexerName.toLowerCase()}
          </span>
          {ix.state === 'done' && <span className="font-mono text-xs">{ix.resultCount}</span>}
          {ix.state === 'searching' && (
            <span className="text-xs">{someAnswered ? 'still searching' : 'searching'}</span>
          )}
          {(ix.state === 'failed' || ix.state === 'timeout') && (
            <>
              <span className="text-xs text-danger">
                {ix.state === 'timeout' ? 'timed out' : 'failed'}
              </span>
              <button
                type="button"
                disabled={disabled}
                onClick={() => {
                  onRetry(ix.indexerId)
                }}
                className="text-xs text-fg underline decoration-line-strong underline-offset-2 hover:decoration-fg disabled:opacity-45"
              >
                retry
              </button>
            </>
          )}
        </span>
      ))}
      {total > 0 && (
        <span className="ml-auto font-mono text-xs">
          {shown === total
            ? `${String(total)} results`
            : `${String(shown)} of ${String(total)} results`}
        </span>
      )}
    </div>
  )
}

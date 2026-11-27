import type { IndexerSearchStatus } from '../../api/types'
import { StatusDot } from '../../components/ui/State'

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
      className="flex flex-wrap items-center gap-x-5 gap-y-1 text-small text-mute"
      aria-live="polite"
    >
      {indexers.map((ix) => (
        <span key={ix.indexerId} className="flex items-center gap-1.5">
          <StatusDot
            state={ix.state === 'done' ? 'ok' : ix.state === 'searching' ? 'waiting' : 'failed'}
          />
          <span
            className={ix.state === 'failed' || ix.state === 'timeout' ? 'text-fail' : undefined}
          >
            {ix.indexerName.toLowerCase()}
          </span>
          {ix.state === 'done' && <span className="text-label">{ix.resultCount}</span>}
          {ix.state === 'searching' && (
            <span className="text-label">{someAnswered ? 'still searching' : 'searching'}</span>
          )}
          {(ix.state === 'failed' || ix.state === 'timeout') && (
            <>
              <span className="text-label text-fail">
                {ix.state === 'timeout' ? 'timed out' : 'failed'}
              </span>
              <button
                type="button"
                disabled={disabled}
                onClick={() => {
                  onRetry(ix.indexerId)
                }}
                className="text-label text-ink underline decoration-hair underline-offset-2 hover:decoration-ink disabled:opacity-45"
              >
                retry
              </button>
            </>
          )}
        </span>
      ))}
      {total > 0 && (
        <span className="ml-auto text-label">
          {shown === total
            ? `${String(total)} results`
            : `${String(shown)} of ${String(total)} results`}
        </span>
      )}
    </div>
  )
}

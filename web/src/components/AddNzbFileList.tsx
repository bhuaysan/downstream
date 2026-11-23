import type { AddNzbResult } from '../api/types'
import { formatBytes } from '../lib/format'
import { Badge } from './ui/Badge'
import { Icon } from './ui/Icon'

export type ResultItem = AddNzbResult['items'][number]

interface Props {
  files: File[]
  results: ReadonlyMap<string, ResultItem>
  onRemove: (file: File) => void
}

/** The chosen files, each with its outcome after a submit (added or the reason it failed). */
export function FileList({ files, results, onRemove }: Props) {
  if (files.length === 0) {
    return (
      <p className="rounded-lg border border-dashed border-line-strong px-4 py-6 text-center text-sm text-muted">
        Choose NZB files, or drop them anywhere in the window.
      </p>
    )
  }
  return (
    <ul className="flex flex-col rounded-lg border border-line">
      {files.map((f) => (
        <FileRow
          key={`${f.name}-${String(f.size)}`}
          file={f}
          result={results.get(f.name)}
          onRemove={() => {
            onRemove(f)
          }}
        />
      ))}
    </ul>
  )
}

function FileRow(props: { file: File; result: ResultItem | undefined; onRemove: () => void }) {
  const { file, result, onRemove } = props
  const added = result?.jobId != null
  return (
    <li className="flex items-start gap-3 border-b border-line px-3 py-2 last:border-b-0">
      <div className="min-w-0 flex-1">
        <p className="font-mono text-xs break-all">{file.name}</p>
        <p className="font-mono text-2xs text-muted">{formatBytes(file.size)}</p>
        {result?.error && (
          <p role="alert" className="mt-1 text-xs text-danger">
            {result.error}
          </p>
        )}
      </div>
      {added ? (
        <Badge tone="ok">Added</Badge>
      ) : (
        <button
          type="button"
          aria-label={`Remove ${file.name}`}
          onClick={onRemove}
          className="rounded-sm p-1 text-subtle hover:bg-raised hover:text-fg"
        >
          <Icon name="close" size={14} />
        </button>
      )}
    </li>
  )
}

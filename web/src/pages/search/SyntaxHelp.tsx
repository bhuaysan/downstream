import { Dialog } from '../../components/ui/Dialog'
import { operators } from './queryText'

const basics: [string, string][] = [
  ['the expanse', 'Words, in any order'],
  ['"the expanse"', 'Exact phrase'],
  ['-hevc', 'Leave out results with this word'],
  ['-"cam rip"', 'Leave out results with this phrase'],
  ['s02e05', 'Season and episode'],
  ['s02', 'A whole season'],
]

export function SyntaxHelp({
  open,
  onClose,
  onInsert,
}: {
  open: boolean
  onClose: () => void
  onInsert: (text: string) => void
}) {
  return (
    <Dialog open={open} onClose={onClose} title="Search syntax">
      <p className="mb-4 text-sm text-muted">
        Everything goes in the one search field. Click an example to add it to your search.
      </p>
      <dl className="grid grid-cols-[minmax(9rem,auto)_1fr] gap-x-4 gap-y-1.5 text-sm">
        {[...basics, ...operators.map((o): [string, string] => [o.example, o.description])].map(
          ([example, text]) => (
            <div key={example} className="contents">
              <dt>
                <button
                  type="button"
                  onClick={() => {
                    onInsert(example)
                    onClose()
                  }}
                  className="rounded-sm font-mono text-xs text-warn hover:underline"
                >
                  {example}
                </button>
              </dt>
              <dd className="text-muted">{text}</dd>
            </div>
          ),
        )}
      </dl>
    </Dialog>
  )
}

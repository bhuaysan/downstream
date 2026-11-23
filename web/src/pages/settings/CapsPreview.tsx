import { useState } from 'react'

import type { IndexerCaps } from '../../api/types'
import { Badge } from '../../components/ui/Badge'
import { Icon } from '../../components/ui/Icon'
import { capsSummary, searchTypeLabels } from './indexerForm'

// What the indexer supports: search types as tags, a one-line summary and an
// expandable category list.
export function CapsPreview({ caps }: { caps: IndexerCaps }) {
  const [open, setOpen] = useState(false)
  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-wrap gap-1.5">
        {caps.searchTypes.map((t) => (
          <Badge key={t} tone="accent">
            {searchTypeLabels[t]}
          </Badge>
        ))}
      </div>
      <p className="text-muted">{capsSummary(caps)}</p>
      <button
        type="button"
        aria-expanded={open}
        onClick={() => {
          setOpen(!open)
        }}
        className="inline-flex items-center gap-1 self-start text-xs text-muted hover:text-fg"
      >
        <Icon name={open ? 'chevronDown' : 'chevronRight'} size={12} />
        {open ? 'Hide categories' : 'Show categories'}
      </button>
      {open && (
        <ul className="max-h-56 overflow-y-auto rounded-md border border-line px-3 py-2 text-xs">
          {caps.categories.map((c) => (
            <li key={c.id} className="py-1">
              <span className="font-medium text-fg">
                <span className="font-mono text-muted">{c.id}</span> {c.name}
              </span>
              {c.subcategories.length > 0 && (
                <span className="mt-0.5 flex flex-wrap gap-x-3 gap-y-0.5 text-muted">
                  {c.subcategories.map((s) => (
                    <span key={s.id}>
                      <span className="font-mono">{s.id}</span> {s.name}
                    </span>
                  ))}
                </span>
              )}
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

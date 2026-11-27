import { useState } from 'react'

import type { IndexerCaps } from '../../api/types'
import { Icon } from '../../components/ui/Icon'
import { capsSummary } from './indexerForm'

// What the indexer supports: a one-line summary and an expandable category
// list, written as muted lines rather than tags.
export function CapsPreview({ caps }: { caps: IndexerCaps }) {
  const [open, setOpen] = useState(false)
  return (
    <div className="flex basis-full flex-col items-start gap-1.5">
      <span className="text-mute">{capsSummary(caps)}.</span>
      <button
        type="button"
        aria-expanded={open}
        onClick={() => {
          setOpen(!open)
        }}
        className="inline-flex items-center gap-1 rounded-part text-small text-mute hover:text-ink"
      >
        <Icon name={open ? 'chevronDown' : 'chevronRight'} size={12} />
        {open ? 'Hide categories' : 'Show categories'}
      </button>
      {open && (
        <ul className="flex flex-col gap-1 text-small">
          {caps.categories.map((c) => (
            <li key={c.id}>
              <span className="text-ink">
                {c.name} <span className="text-mute">{c.id}</span>
              </span>
              {c.subcategories.length > 0 && (
                <span className="block text-mute">
                  {c.subcategories.map((s) => `${s.name} ${String(s.id)}`).join(' · ')}
                </span>
              )}
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

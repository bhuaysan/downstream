import { useId } from 'react'

import type { Server } from '../../api/types'
import { Field, Input } from '../../components/ui/Field'
import { ProgressBar } from '../../components/ui/ProgressBar'
import { formatBlockSize } from '../../lib/format'
import { FieldGrid } from './editorGrid'
import { span } from './editorSpans'
import { gbBytes, type ServerDraft, type ServerField } from './serverForm'

interface Props {
  draft: ServerDraft
  /** The draft the editor opened with. */
  saved: ServerDraft
  /** The saved server, for its live count; null for a new one. */
  server: Server | null
  error: (key: ServerField) => string | undefined
  touch: (key: ServerField) => void
  onChange: (next: ServerDraft) => void
}

// The "Block account" part of the server editor (docs/api.md, Settings:
// block accounts). Sizes are decimal GB, as providers sell them.
export function BlockFields({ draft, saved, server, error, touch, onChange }: Props) {
  const headId = useId()
  const quota = gbBytes(draft.quota)
  const hasBlock = quota > 0
  // While the used field is unchanged, show the daemon's live count rather
  // than the rounded value the editor opened with.
  const usedEdited = draft.quotaUsed.trim() !== saved.quotaUsed.trim() || server === null
  const used = usedEdited ? gbBytes(draft.quotaUsed) : server.quotaUsedBytes
  return (
    <section aria-labelledby={headId} className="flex flex-col gap-3">
      <div>
        <h3 id={headId} className="text-small font-medium text-ink">
          Block account
        </h3>
        <p className="text-small text-mute">
          For a prepaid block of download volume. Downstream stops using the server when the block
          is used up.
        </p>
      </div>
      <FieldGrid>
        <div className={span.half}>
          <Field
            label="Block size (GB)"
            error={error('quota')}
            hint="Empty or 0 for a server without a block. 1 TB is 1000 GB."
          >
            {(f) => (
              <Input
                id={f.id}
                inputMode="decimal"
                aria-invalid={f.invalid}
                aria-describedby={f.describedBy}
                value={draft.quota}
                placeholder="0"
                onChange={(e) => {
                  onChange({ ...draft, quota: e.target.value })
                }}
                onBlur={() => {
                  touch('quota')
                }}
              />
            )}
          </Field>
        </div>
        {hasBlock && (
          <div className={span.half}>
            <Field
              label="Already used (GB)"
              error={error('quotaUsed')}
              hint="Copy it from your provider's account page to correct the count."
            >
              {(f) => (
                <Input
                  id={f.id}
                  inputMode="decimal"
                  aria-invalid={f.invalid}
                  aria-describedby={f.describedBy}
                  value={draft.quotaUsed}
                  placeholder="0"
                  onChange={(e) => {
                    onChange({ ...draft, quotaUsed: e.target.value })
                  }}
                  onBlur={() => {
                    touch('quotaUsed')
                  }}
                />
              )}
            </Field>
          </div>
        )}
        {hasBlock && !Number.isNaN(used) && (
          <div className={span.full}>
            <BlockLeft quota={quota} used={used} />
          </div>
        )}
      </FieldGrid>
      {hasBlock && (
        <p className="max-w-[60ch] text-small text-mute">
          Downstream adds what it downloads from this server. Its count is a little below your
          provider&apos;s, because replies for missing articles (430) and bodies it can&apos;t use
          are not counted.
        </p>
      )}
      {server && <UsageLine usage={server.usage} />}
    </section>
  )
}

function BlockLeft({ quota, used }: { quota: number; used: number }) {
  const left = Math.max(0, quota - used)
  const tone = left === 0 ? 'danger' : left * 10 < quota ? 'warn' : 'muted'
  return (
    <div className="flex flex-col gap-1.5">
      <ProgressBar value={left / quota} tone={tone} label="Block left" />
      <p className="text-small text-ink-2">
        {left === 0
          ? `The ${formatBlockSize(quota)} block is used up.`
          : `${formatBlockSize(left)} left of ${formatBlockSize(quota)}`}
      </p>
    </div>
  )
}

function UsageLine({ usage }: { usage: Server['usage'] }) {
  return (
    <p className="text-small text-mute">
      Downloaded from this server: {formatBlockSize(usage.todayBytes)} today,{' '}
      {formatBlockSize(usage.monthBytes)} this month, {formatBlockSize(usage.totalBytes)} in total.
    </p>
  )
}

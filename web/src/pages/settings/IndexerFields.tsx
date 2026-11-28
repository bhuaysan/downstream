import { useRef, useState } from 'react'

import { SecretInput } from '../../components/SecretInput'
import { Checkbox } from '../../components/ui/Choice'
import { Field, Input } from '../../components/ui/Field'
import { FieldGrid, GroupLabel } from './editorGrid'
import { span } from './editorSpans'
import { splitApiKey, type IndexerDraft, type IndexerField } from './indexerForm'

interface Props {
  draft: IndexerDraft
  /** True when a key is already stored (editing a saved indexer). */
  hasApiKey: boolean
  /** The "use in searches" box; onboarding leaves it out (a new indexer is used). */
  showEnabled?: boolean
  error: (key: IndexerField) => string | undefined
  touch: (key: IndexerField) => void
  onChange: (next: IndexerDraft) => void
}

export function IndexerFields({
  draft,
  hasApiKey,
  showEnabled = true,
  error,
  touch,
  onChange,
}: Props) {
  const [moved, setMoved] = useState(false)

  // A pasted URL with ?apikey=... is split at once; a typed one only when
  // the field is left, so the key is not cut apart while it is being typed.
  const pasted = useRef(false)
  const setUrl = (text: string, split: boolean) => {
    const parts = split ? splitApiKey(text) : null
    if (parts) {
      setMoved(true)
      onChange({ ...draft, url: parts.url, apiKey: parts.apiKey })
    } else {
      if (text.trim() === '') {
        setMoved(false)
      }
      onChange({ ...draft, url: text })
    }
  }

  return (
    <FieldGrid>
      <div className={span.third}>
        <Field label="Name" error={error('name')}>
          {(f) => (
            <Input
              id={f.id}
              aria-invalid={f.invalid}
              aria-describedby={f.describedBy}
              value={draft.name}
              placeholder="Altitude"
              autoComplete="off"
              onChange={(e) => {
                onChange({ ...draft, name: e.target.value })
              }}
              onBlur={() => {
                touch('name')
              }}
            />
          )}
        </Field>
      </div>
      <div className={span.twoThirds}>
        <Field
          label="URL"
          error={error('url')}
          hint={
            moved
              ? 'The API key in the URL was moved to the API key field.'
              : 'The Newznab API address of the indexer.'
          }
        >
          {(f) => (
            <Input
              id={f.id}
              type="url"
              aria-invalid={f.invalid}
              aria-describedby={f.describedBy}
              value={draft.url}
              placeholder="https://indexer.example/api"
              autoComplete="off"
              autoCapitalize="none"
              spellCheck={false}
              onPaste={() => {
                pasted.current = true
              }}
              onChange={(e) => {
                setUrl(e.target.value, pasted.current)
                pasted.current = false
              }}
              onBlur={() => {
                setUrl(draft.url, true)
                touch('url')
              }}
            />
          )}
        </Field>
      </div>
      <div className={span.twoThirds}>
        <Field
          label="API key"
          error={error('apiKey')}
          hint={
            hasApiKey
              ? 'Leave it empty to keep the stored key. It is never shown.'
              : 'Stored on the server and never shown again.'
          }
        >
          {(f) => (
            <SecretInput
              id={f.id}
              aria-invalid={f.invalid}
              aria-describedby={f.describedBy}
              autoComplete="new-password"
              value={draft.apiKey}
              placeholder={hasApiKey ? 'Stored key' : ''}
              onChange={(e) => {
                onChange({ ...draft, apiKey: e.target.value })
              }}
              onBlur={() => {
                touch('apiKey')
              }}
            />
          )}
        </Field>
      </div>
      {showEnabled && (
        <div className={`${span.third} flex flex-col gap-1.5`}>
          <GroupLabel>Search</GroupLabel>
          <Checkbox
            className="min-h-10"
            label="Use in searches"
            checked={draft.enabled}
            onChange={(e) => {
              onChange({ ...draft, enabled: e.target.checked })
            }}
          />
        </div>
      )}
    </FieldGrid>
  )
}

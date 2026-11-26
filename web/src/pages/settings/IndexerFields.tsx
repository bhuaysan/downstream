import { useRef, useState } from 'react'

import { Field, Input } from '../../components/ui/Field'
import { Switch } from '../../components/ui/Switch'
import { splitApiKey, type IndexerDraft, type IndexerField } from './indexerForm'

interface Props {
  draft: IndexerDraft
  /** True when a key is already stored (editing a saved indexer). */
  hasApiKey: boolean
  /** The enabled switch; onboarding leaves it out (a new indexer is enabled). */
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
    <>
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
            mono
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
      <Field
        label="API key"
        error={error('apiKey')}
        hint={
          hasApiKey
            ? 'The stored key is never shown. Leave this empty to keep it, or type a new one to replace it.'
            : 'Stored on the server and never shown again.'
        }
      >
        {(f) => (
          <Input
            id={f.id}
            mono
            type="password"
            aria-invalid={f.invalid}
            aria-describedby={f.describedBy}
            autoComplete="new-password"
            value={draft.apiKey}
            placeholder={hasApiKey ? 'Leave empty to keep the stored key' : ''}
            onChange={(e) => {
              onChange({ ...draft, apiKey: e.target.value })
            }}
            onBlur={() => {
              touch('apiKey')
            }}
          />
        )}
      </Field>
      {showEnabled && (
        <Switch
          checked={draft.enabled}
          onChange={(enabled) => {
            onChange({ ...draft, enabled })
          }}
          label="Enabled"
          description="A disabled indexer is kept but left out of searches."
        />
      )}
    </>
  )
}

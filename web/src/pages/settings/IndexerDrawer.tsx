import { useState } from 'react'

import { ApiError } from '../../api/client'
import { useCreateIndexer, useTestIndexer, useUpdateIndexer } from '../../api/settingsMutations'
import type { Indexer, IndexerTestResult } from '../../api/types'
import { Button } from '../../components/ui/Button'
import { Field, Input } from '../../components/ui/Field'
import { Switch } from '../../components/ui/Switch'
import { useToast } from '../../components/ui/toastContext'
import { CapsPreview } from './CapsPreview'
import { DrawerShell } from './DrawerShell'
import {
  draftFromIndexer,
  indexerInput,
  indexerTestText,
  splitApiKey,
  validateIndexer,
} from './indexerForm'
import { FormError } from './SettingsStates'
import { TestResult } from './TestResult'
import { useShownErrors } from './useShownErrors'

interface Props {
  /** The indexer being edited, or null for a new one. */
  indexer: Indexer | null
  offline: boolean
  onClose: () => void
}

export function IndexerDrawer({ indexer, offline, onClose }: Props) {
  const toast = useToast()
  const [initial] = useState(() => draftFromIndexer(indexer))
  const [draft, setDraft] = useState(initial)
  const [moved, setMoved] = useState(false)
  const [tested, setTested] = useState<{ key: string; result: IndexerTestResult } | null>(null)
  const [failure, setFailure] = useState<string | null>(null)
  const create = useCreateIndexer()
  const update = useUpdateIndexer()
  const test = useTestIndexer()
  const errors = validateIndexer(draft, indexer?.hasApiKey ?? false)
  const shown = useShownErrors(errors)

  const key = JSON.stringify([draft.url.trim(), draft.apiKey.trim()])
  const result = tested?.key === key ? tested.result : null
  const dirty = JSON.stringify(draft) !== JSON.stringify(initial)

  const setUrl = (text: string) => {
    const split = splitApiKey(text)
    setMoved(split !== null)
    setDraft(split ? { ...draft, url: split.url, apiKey: split.apiKey } : { ...draft, url: text })
  }

  const runTest = () => {
    if (errors.url !== undefined || errors.apiKey !== undefined) {
      shown.submit()
      return
    }
    // Testing the saved indexer is the only way to use a stored key.
    const useSaved = indexer && draft.apiKey.trim() === '' && draft.url.trim() === indexer.url
    test.mutate(useSaved ? { id: indexer.id } : { input: indexerInput(draft) }, {
      onSuccess: (r) => {
        setTested({ key, result: r })
      },
      onError: (e) => {
        toast.show({ tone: 'error', title: 'The test could not run', detail: e.message })
      },
    })
  }

  const submit = () => {
    if (!shown.submit()) {
      return
    }
    setFailure(null)
    const done = {
      onSuccess: () => {
        toast.show({ tone: 'success', title: `Saved ${draft.name.trim()}` })
        onClose()
      },
      onError: (e: Error) => {
        setFailure(e instanceof ApiError ? e.message : 'The server did not answer.')
      },
    }
    if (indexer) {
      update.mutate({ id: indexer.id, input: indexerInput(draft) }, done)
    } else {
      create.mutate(indexerInput(draft), done)
    }
  }

  return (
    <DrawerShell
      title={indexer ? `Edit ${indexer.name}` : 'Add an indexer'}
      dirty={dirty}
      offline={offline}
      onClose={onClose}
      footer={(close) => (
        <>
          <Button onClick={close}>Cancel</Button>
          <Button
            variant="primary"
            type="submit"
            form="indexer-form"
            loading={create.isPending || update.isPending}
            disabled={offline}
          >
            Save
          </Button>
        </>
      )}
    >
      <form
        id="indexer-form"
        noValidate
        className="flex flex-col gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          submit()
        }}
      >
        <FormError message={failure} />
        <Field label="Name" error={shown.error('name')}>
          {(f) => (
            <Input
              id={f.id}
              aria-invalid={f.invalid}
              aria-describedby={f.describedBy}
              value={draft.name}
              placeholder="Altitude"
              autoComplete="off"
              onChange={(e) => {
                setDraft({ ...draft, name: e.target.value })
              }}
              onBlur={() => {
                shown.touch('name')
              }}
            />
          )}
        </Field>
        <Field
          label="URL"
          error={shown.error('url')}
          hint={
            moved
              ? 'The API key was in the URL. It moved to the API key field and is not part of the URL.'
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
              onChange={(e) => {
                setUrl(e.target.value)
              }}
              onBlur={() => {
                shown.touch('url')
              }}
            />
          )}
        </Field>
        <Field
          label="API key"
          error={shown.error('apiKey')}
          hint={
            indexer?.hasApiKey
              ? 'The stored key is never shown. Type a new one to replace it.'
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
              placeholder={indexer?.hasApiKey ? 'Stored – leave empty to keep' : ''}
              onChange={(e) => {
                setDraft({ ...draft, apiKey: e.target.value })
              }}
              onBlur={() => {
                shown.touch('apiKey')
              }}
            />
          )}
        </Field>
        <Switch
          checked={draft.enabled}
          onChange={(enabled) => {
            setDraft({ ...draft, enabled })
          }}
          label="Enabled"
          description="A disabled indexer is kept but left out of searches."
        />
        <div className="flex flex-col gap-2 border-t border-line pt-4">
          <div>
            <Button
              icon="retry"
              loading={test.isPending}
              disabled={offline || test.isPending}
              onClick={runTest}
            >
              Test
            </Button>
          </div>
          {result && (
            <TestResult ok={result.ok}>
              {result.ok && result.caps ? (
                <>
                  <p className="font-medium">Works.</p>
                  <CapsPreview caps={result.caps} />
                </>
              ) : (
                <p>{indexerTestText(result, draft.name.trim())}</p>
              )}
            </TestResult>
          )}
        </div>
      </form>
    </DrawerShell>
  )
}

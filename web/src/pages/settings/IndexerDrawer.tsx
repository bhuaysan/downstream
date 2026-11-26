import { useState } from 'react'

import { ApiError } from '../../api/client'
import { useCreateIndexer, useTestIndexer, useUpdateIndexer } from '../../api/settingsMutations'
import type { Indexer, IndexerTestResult } from '../../api/types'
import { Button } from '../../components/ui/Button'
import { useToast } from '../../components/ui/toastContext'
import { DrawerShell } from './DrawerShell'
import { IndexerFields } from './IndexerFields'
import { draftFromIndexer, indexerInput, validateIndexer } from './indexerForm'
import { FormError } from './SettingsStates'
import { IndexerTestOutcome } from './TestOutcomes'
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
  // Testing the saved indexer by id is the only way to use the stored key.
  const keyless = draft.apiKey.trim() === ''
  const useSaved = indexer !== null && keyless && draft.url.trim() === indexer.url
  const needsKey = indexer?.hasApiKey === true && keyless && !useSaved

  const runTest = () => {
    if (errors.url !== undefined || errors.apiKey !== undefined) {
      shown.submit()
      return
    }
    test.mutate(indexer && useSaved ? { id: indexer.id } : { input: indexerInput(draft) }, {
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
        setFailure(e instanceof ApiError ? e.message : "Downstream didn't answer. Try again.")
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
        <IndexerFields
          draft={draft}
          hasApiKey={indexer?.hasApiKey ?? false}
          error={shown.error}
          touch={shown.touch}
          onChange={setDraft}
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
          {needsKey && !result && (
            <p className="text-xs text-muted">
              Type the API key again to test the changed URL. The stored key is only used for the
              saved URL.
            </p>
          )}
          {result && <IndexerTestOutcome result={result} />}
        </div>
      </form>
    </DrawerShell>
  )
}

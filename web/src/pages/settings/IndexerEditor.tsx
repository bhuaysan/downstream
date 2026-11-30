import { useState } from 'react'

import { ApiError } from '../../api/client'
import { useCreateIndexer, useTestIndexer, useUpdateIndexer } from '../../api/settingsMutations'
import type { Indexer, IndexerTestResult } from '../../api/types'
import { Button } from '../../components/ui/Button'
import { Notice } from '../../components/ui/Notice'
import { useToast } from '../../components/ui/toastContext'
import { EditorForm } from './EditorForm'
import { IndexerFields } from './IndexerFields'
import { draftFromIndexer, indexerInput, validateIndexer } from './indexerForm'
import { OfflineNote } from './OfflineNote'
import { SaveBar } from './SaveBar'
import { FormError } from './SettingsStates'
import { indexerProblems, indexerStates } from './states'
import { IndexerTestOutcome, TestRunError } from './TestOutcomes'
import type { InlineEditor } from './useInlineEditor'
import { useShownErrors } from './useShownErrors'
import { useTested } from './useTested'

interface Props {
  /** The indexer being edited, or null for a new one. */
  indexer: Indexer | null
  offline: boolean
  editor: InlineEditor
  onDelete: (indexer: Indexer) => void
}

export function IndexerEditor({ indexer, offline, editor, onDelete }: Props) {
  const toast = useToast()
  const [initial] = useState(() => draftFromIndexer(indexer))
  const [draft, setDraft] = useState(initial)
  const [failure, setFailure] = useState<string | null>(null)
  const create = useCreateIndexer()
  const update = useUpdateIndexer()
  const test = useTestIndexer()
  const errors = validateIndexer(draft, indexer?.hasApiKey ?? false)
  const shown = useShownErrors(errors)

  const key = JSON.stringify([draft.name.trim(), draft.url.trim(), draft.apiKey.trim()])
  const tested = useTested<IndexerTestResult>(key)
  const result = tested.result
  const dirty = JSON.stringify(draft) !== JSON.stringify(initial)
  // Testing the saved indexer by id is the only way to use the stored key.
  const keyless = draft.apiKey.trim() === ''
  const useSaved = indexer !== null && keyless && draft.url.trim() === indexer.url
  const needsKey = indexer?.hasApiKey === true && keyless && !useSaved
  const problem = indexer ? indexerProblems[indexer.status] : undefined

  const runTest = () => {
    // The API refuses a test without a name, so check it here first.
    if (errors.name !== undefined || errors.url !== undefined || errors.apiKey !== undefined) {
      shown.submit()
      return
    }
    test.mutate(indexer && useSaved ? { id: indexer.id } : { input: indexerInput(draft) }, {
      onSuccess: (r) => {
        tested.passed(r)
      },
      onError: tested.failed,
    })
  }

  const submit = () => {
    if (offline || !shown.submit()) {
      return
    }
    setFailure(null)
    const done = {
      onSuccess: () => {
        toast.show({ tone: 'success', title: `Saved ${draft.name.trim()}` })
        editor.done()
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
    <EditorForm
      id={editor.editorId(indexer?.id ?? 'new')}
      label={indexer ? `Edit ${indexer.name}` : 'New indexer'}
      dirty={dirty}
      onDirtyChange={editor.setDirty}
      onClose={() => {
        editor.request(null)
      }}
      onSubmit={submit}
    >
      <FormError message={failure} />
      {indexer && problem && (
        <Notice state="failed" title={indexerStates[indexer.status][0]}>
          {problem}
        </Notice>
      )}
      <IndexerFields
        draft={draft}
        hasApiKey={indexer?.hasApiKey ?? false}
        error={shown.error}
        touch={shown.touch}
        onChange={setDraft}
      />
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
        <Button loading={test.isPending} disabled={offline || test.isPending} onClick={runTest}>
          Test indexer
        </Button>
        {needsKey && !result && tested.error === null && (
          <span className="text-small text-mute">
            Type the API key again to test the changed URL.
          </span>
        )}
        {tested.error !== null && <TestRunError message={tested.error} />}
        {result && <IndexerTestOutcome result={result} />}
      </div>
      {offline && <OfflineNote />}
      <SaveBar
        dirty={dirty}
        saving={create.isPending || update.isPending}
        disabled={offline}
        saveWhenClean={indexer === null}
        saveLabel={indexer ? 'Save indexer' : 'Add indexer'}
        onDiscard={() => {
          setDraft(initial)
          setFailure(null)
        }}
        start={
          indexer && (
            <Button
              variant="danger"
              disabled={offline}
              onClick={() => {
                onDelete(indexer)
              }}
            >
              Delete indexer
            </Button>
          )
        }
      />
    </EditorForm>
  )
}

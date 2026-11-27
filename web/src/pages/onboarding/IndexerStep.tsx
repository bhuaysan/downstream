import { useState } from 'react'

import { ApiError } from '../../api/client'
import { useIndexers } from '../../api/queries'
import { useCreateIndexer, useTestIndexer } from '../../api/settingsMutations'
import type { IndexerTestResult } from '../../api/types'
import { Button } from '../../components/ui/Button'
import { IndexerFields } from '../settings/IndexerFields'
import { draftFromIndexer, hostOf, indexerInput, validateIndexer } from '../settings/indexerForm'
import { FormError } from '../settings/SettingsStates'
import { IndexerTestOutcome, TestRunError } from '../settings/TestOutcomes'
import { useShownErrors } from '../settings/useShownErrors'
import { useTested } from '../settings/useTested'
import { NotTested, OfflineNote, SavedNote } from './parts'
import { Actions, quietLink, SoloHeading } from './SoloLayout'

interface Props {
  offline: boolean
  onBack: () => void
  onNext: () => void
  onSkip: () => void
}

export function IndexerStep({ offline, onBack, onNext, onSkip }: Props) {
  const { data: indexers } = useIndexers()
  // Read once: after saving, the list changes before the step does.
  const [saved] = useState(() => indexers?.[0])
  const [draft, setDraft] = useState(() => draftFromIndexer(null))
  const [failure, setFailure] = useState<string | null>(null)
  const create = useCreateIndexer()
  const test = useTestIndexer()
  const errors = validateIndexer(draft, false)
  const shown = useShownErrors(errors)

  const key = JSON.stringify([draft.name.trim(), draft.url.trim(), draft.apiKey.trim()])
  const tested = useTested<IndexerTestResult>(key)
  const result = tested.result

  if (saved) {
    return (
      <section>
        <SoloHeading title="Your indexer" />
        <SavedNote what={saved.name} detail={hostOf(saved.url)} />
        <Actions>
          <Button variant="primary" onClick={onNext}>
            Continue
          </Button>
          <button type="button" className={quietLink} onClick={onBack}>
            Back
          </button>
        </Actions>
      </section>
    )
  }

  const runTest = () => {
    if (errors.url !== undefined || errors.apiKey !== undefined) {
      shown.submit()
      return
    }
    test.mutate(
      { input: indexerInput(draft) },
      {
        onSuccess: (r) => {
          tested.passed(r)
        },
        onError: tested.failed,
      },
    )
  }

  const submit = () => {
    if (offline || !shown.submit()) {
      return
    }
    setFailure(null)
    create.mutate(indexerInput(draft), {
      onSuccess: onNext,
      onError: (e) => {
        setFailure(e instanceof ApiError ? e.message : "Downstream didn't answer. Try again.")
      },
    })
  }

  return (
    <form
      noValidate
      onSubmit={(e) => {
        e.preventDefault()
        submit()
      }}
    >
      <SoloHeading title="Add an indexer">
        Search asks your indexers. Paste the API link from your indexer's profile page; Downstream
        moves the key into its own field.
      </SoloHeading>
      {failure !== null && (
          <div className="mb-5">
            <FormError message={failure} />
          </div>
        )}
      <div className="flex flex-col gap-4">
        <IndexerFields
          draft={draft}
          hasApiKey={false}
          showEnabled={false}
          error={shown.error}
          touch={shown.touch}
          onChange={setDraft}
        />
      </div>
      <div className="mt-5 flex flex-col gap-3">
        <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
          <Button loading={test.isPending} disabled={offline || test.isPending} onClick={runTest}>
            Test
          </Button>
          {!result && tested.error === null && !test.isPending && <NotTested />}
        </div>
        {tested.error !== null && <TestRunError message={tested.error} />}
        {result && <IndexerTestOutcome result={result} />}
      </div>
      {offline && <OfflineNote />}
      <Actions>
        <Button variant="primary" type="submit" loading={create.isPending} disabled={offline}>
          Save and continue
        </Button>
        <button type="button" className={quietLink} onClick={onSkip}>
          Skip, I'll add NZBs by hand
        </button>
        <button type="button" className={quietLink} onClick={onBack}>
          Back
        </button>
      </Actions>
    </form>
  )
}

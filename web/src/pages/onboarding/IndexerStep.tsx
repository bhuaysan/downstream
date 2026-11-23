import { useState } from 'react'

import { ApiError } from '../../api/client'
import { useIndexers } from '../../api/queries'
import { useCreateIndexer, useTestIndexer } from '../../api/settingsMutations'
import type { IndexerTestResult } from '../../api/types'
import { Button } from '../../components/ui/Button'
import { useToast } from '../../components/ui/toastContext'
import { IndexerFields } from '../settings/IndexerFields'
import { draftFromIndexer, hostOf, indexerInput, validateIndexer } from '../settings/indexerForm'
import { FormError } from '../settings/SettingsStates'
import { IndexerTestOutcome } from '../settings/TestOutcomes'
import { useShownErrors } from '../settings/useShownErrors'
import { OfflineNote, SavedNote, StepHeading } from './parts'

interface Props {
  offline: boolean
  onBack: () => void
  onNext: () => void
}

export function IndexerStep({ offline, onBack, onNext }: Props) {
  const toast = useToast()
  const { data: indexers } = useIndexers()
  // Read once: after saving, the list changes before the step does.
  const [saved] = useState(() => indexers?.[0])
  const [draft, setDraft] = useState(() => draftFromIndexer(null))
  const [tested, setTested] = useState<{ key: string; result: IndexerTestResult } | null>(null)
  const [failure, setFailure] = useState<string | null>(null)
  const create = useCreateIndexer()
  const test = useTestIndexer()
  const errors = validateIndexer(draft, false)
  const shown = useShownErrors(errors)

  const key = JSON.stringify([draft.url.trim(), draft.apiKey.trim()])
  const result = tested?.key === key ? tested.result : null

  if (saved) {
    return (
      <div className="flex flex-col gap-6">
        <StepHeading title="Your indexer" />
        <SavedNote what={saved.name} detail={hostOf(saved.url)} />
        <div className="flex items-center gap-3">
          <Button onClick={onBack}>Back</Button>
          <Button variant="primary" onClick={onNext} autoFocus>
            Continue
          </Button>
        </div>
      </div>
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
          setTested({ key, result: r })
        },
        onError: (e) => {
          toast.show({ tone: 'error', title: 'The test could not run', detail: e.message })
        },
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
      className="flex flex-col gap-5"
      onSubmit={(e) => {
        e.preventDefault()
        submit()
      }}
    >
      <StepHeading title="Add an indexer">
        An indexer is what search looks through. You can skip this and add NZB files by hand.
      </StepHeading>
      <FormError message={failure} />
      <IndexerFields
        draft={draft}
        hasApiKey={false}
        showEnabled={false}
        error={shown.error}
        touch={shown.touch}
        onChange={setDraft}
      />
      <div className="flex flex-col gap-2">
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
        {result && <IndexerTestOutcome result={result} name={draft.name.trim()} />}
      </div>
      {offline && <OfflineNote />}
      <div className="flex flex-wrap items-center gap-3 border-t border-line pt-5">
        <Button onClick={onBack}>Back</Button>
        <Button variant="primary" type="submit" loading={create.isPending} disabled={offline}>
          Continue
        </Button>
        <Button variant="ghost" onClick={onNext} className="sm:ml-auto">
          Skip
        </Button>
      </div>
    </form>
  )
}

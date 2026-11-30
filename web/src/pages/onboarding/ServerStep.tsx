import { useRef, useState } from 'react'

import { ApiError } from '../../api/client'
import { useServers } from '../../api/queries'
import { useCreateServer, useTestServer } from '../../api/settingsMutations'
import type { ServerTestResult } from '../../api/types'
import { Button } from '../../components/ui/Button'
import { ConfirmDialog } from '../settings/ConfirmDialog'
import { ServerFields } from '../settings/ServerFields'
import { connectionKey, newServerDraft, serverInput, validateServer } from '../settings/serverForm'
import { FormError } from '../settings/SettingsStates'
import { ServerTestOutcome, TestRunError } from '../settings/TestOutcomes'
import { useShownErrors } from '../settings/useShownErrors'
import { useTested } from '../settings/useTested'
import { NotTested, OfflineNote, SavedNote } from './parts'
import { Actions, quietLink, SoloHeading } from './SoloLayout'

interface Props {
  offline: boolean
  onBack: () => void
  onNext: () => void
}

export function ServerStep({ offline, onBack, onNext }: Props) {
  const { data: servers } = useServers()
  // Read once: after saving, the list changes before the step does.
  const [saved] = useState(() => servers?.[0])
  const [draft, setDraft] = useState(() =>
    newServerDraft(servers ? Math.max(-1, ...servers.map((s) => s.priority)) + 1 : 0),
  )
  const [asking, setAsking] = useState(false)
  const [failure, setFailure] = useState<string | null>(null)
  // isPending reaches the button a tick after mutate, so two clicks in the
  // same tick would both create; this flag closes that gap.
  const saving = useRef(false)
  const create = useCreateServer()
  const test = useTestServer()
  const errors = validateServer(draft)
  const shown = useShownErrors(errors)

  const key = connectionKey(draft)
  const tested = useTested<ServerTestResult>(key)
  const result = tested.result

  if (saved) {
    return (
      <section>
        <SoloHeading title="Your news server" />
        <SavedNote what={saved.name} detail={`${saved.host}:${String(saved.port)}`} />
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
    // The API refuses a test without a name, so check it here first.
    if (
      errors.name !== undefined ||
      errors.host !== undefined ||
      errors.port !== undefined ||
      errors.connections !== undefined
    ) {
      shown.submit()
      return
    }
    test.mutate(
      { input: serverInput(draft) },
      {
        onSuccess: (r) => {
          tested.passed(r)
        },
        onError: tested.failed,
      },
    )
  }

  const save = () => {
    setAsking(false)
    if (saving.current) {
      return
    }
    saving.current = true
    setFailure(null)
    create.mutate(serverInput(draft), {
      onSuccess: onNext,
      onError: (e) => {
        saving.current = false
        setFailure(e instanceof ApiError ? e.message : "Downstream didn't answer. Try again.")
      },
    })
  }

  const submit = () => {
    if (!shown.submit()) {
      return
    }
    if (result?.ok === true) {
      save()
    } else {
      setAsking(true)
    }
  }

  return (
    <>
      <form
        noValidate
        onSubmit={(e) => {
          e.preventDefault()
          if (!offline) {
            submit()
          }
        }}
      >
        <SoloHeading title="Add a news server">
          Use the account details from your Usenet provider.
        </SoloHeading>
        {failure !== null && (
          <div className="mb-5">
            <FormError message={failure} />
          </div>
        )}
        <div className="flex flex-col gap-4">
          <ServerFields
            draft={draft}
            hasPassword={false}
            showPriority={false}
            showEnabled={false}
            error={shown.error}
            touch={shown.touch}
            onChange={setDraft}
          />
        </div>
        <div className="mt-5 flex flex-col gap-3">
          <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
            <Button loading={test.isPending} disabled={offline || test.isPending} onClick={runTest}>
              Test connection
            </Button>
            {!result && tested.error === null && !test.isPending && <NotTested />}
          </div>
          {tested.error !== null && <TestRunError message={tested.error} />}
          {result && <ServerTestOutcome result={result} configured={Number(draft.connections)} />}
        </div>
        {offline && <OfflineNote />}
        <Actions>
          <Button variant="primary" type="submit" loading={create.isPending} disabled={offline}>
            Save and continue
          </Button>
          <button type="button" className={quietLink} onClick={onBack}>
            Back
          </button>
        </Actions>
      </form>
      <ConfirmDialog
        open={asking}
        title="Save without a working test?"
        confirmLabel="Save anyway"
        cancelLabel="Keep editing"
        onConfirm={save}
        onCancel={() => {
          setAsking(false)
        }}
      >
        {result && !result.ok
          ? 'The last test failed. Downloads may not work until the connection details are right.'
          : 'This server has not been tested with these details. Downloads may not work until they are right.'}
      </ConfirmDialog>
    </>
  )
}

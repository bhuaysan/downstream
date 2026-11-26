import { useState } from 'react'

import { ApiError } from '../../api/client'
import { useServers } from '../../api/queries'
import { useCreateServer, useTestServer } from '../../api/settingsMutations'
import type { ServerTestResult } from '../../api/types'
import { Button } from '../../components/ui/Button'
import { useToast } from '../../components/ui/toastContext'
import { ConfirmDialog } from '../settings/ConfirmDialog'
import { ServerFields } from '../settings/ServerFields'
import { connectionKey, newServerDraft, serverInput, validateServer } from '../settings/serverForm'
import { FormError } from '../settings/SettingsStates'
import { ServerTestOutcome } from '../settings/TestOutcomes'
import { useShownErrors } from '../settings/useShownErrors'
import { OfflineNote, SavedNote, StepHeading } from './parts'

interface Props {
  offline: boolean
  onBack: () => void
  onNext: () => void
}

export function ServerStep({ offline, onBack, onNext }: Props) {
  const toast = useToast()
  const { data: servers } = useServers()
  // Read once: after saving, the list changes before the step does.
  const [saved] = useState(() => servers?.[0])
  const [draft, setDraft] = useState(() =>
    newServerDraft(servers ? Math.max(-1, ...servers.map((s) => s.priority)) + 1 : 0),
  )
  const [tested, setTested] = useState<{ key: string; result: ServerTestResult } | null>(null)
  const [asking, setAsking] = useState(false)
  const [failure, setFailure] = useState<string | null>(null)
  const create = useCreateServer()
  const test = useTestServer()
  const errors = validateServer(draft)
  const shown = useShownErrors(errors)

  const key = connectionKey(draft)
  const result = tested?.key === key ? tested.result : null

  if (saved) {
    return (
      <div className="flex flex-col gap-6">
        <StepHeading title="Your news server" />
        <SavedNote what={saved.name} detail={`${saved.host}:${String(saved.port)}`} />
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
    if (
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
          setTested({ key, result: r })
        },
        onError: (e) => {
          toast.show({ tone: 'error', title: 'The test could not run', detail: e.message })
        },
      },
    )
  }

  const save = () => {
    setAsking(false)
    setFailure(null)
    create.mutate(serverInput(draft), {
      onSuccess: onNext,
      onError: (e) => {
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
        className="flex flex-col gap-5"
        onSubmit={(e) => {
          e.preventDefault()
          if (!offline) {
            submit()
          }
        }}
      >
        <StepHeading title="Add your news server">
          This is where articles are downloaded from. Use the details from your provider.
        </StepHeading>
        <FormError message={failure} />
        <ServerFields
          draft={draft}
          hasPassword={false}
          showPriority={false}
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
              Test connection
            </Button>
          </div>
          {result && <ServerTestOutcome result={result} configured={Number(draft.connections)} />}
        </div>
        {offline && <OfflineNote />}
        <div className="flex items-center gap-3 border-t border-line pt-5">
          <Button onClick={onBack}>Back</Button>
          <Button variant="primary" type="submit" loading={create.isPending} disabled={offline}>
            Continue
          </Button>
        </div>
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

import { useState } from 'react'

import { ApiError } from '../../api/client'
import { useCreateServer, useTestServer, useUpdateServer } from '../../api/settingsMutations'
import type { Server, ServerTestResult } from '../../api/types'
import { Button } from '../../components/ui/Button'
import { useToast } from '../../components/ui/toastContext'
import { ConfirmDialog } from './ConfirmDialog'
import { DrawerShell } from './DrawerShell'
import { ServerFields } from './ServerFields'
import {
  connectionKey,
  draftFromServer,
  newServerDraft,
  serverInput,
  serverTestText,
  validateServer,
} from './serverForm'
import { FormError } from './SettingsStates'
import { TestResult } from './TestResult'
import { useShownErrors } from './useShownErrors'

interface Props {
  /** The server being edited, or null for a new one. */
  server: Server | null
  /** Priority for a new server: after all the others. */
  nextPriority: number
  /** True when this is the first server: priority is hidden then. */
  first: boolean
  offline: boolean
  onClose: () => void
}

export function ServerDrawer({ server, nextPriority, first, offline, onClose }: Props) {
  const toast = useToast()
  const [initial] = useState(() =>
    server ? draftFromServer(server) : newServerDraft(nextPriority),
  )
  const [draft, setDraft] = useState(initial)
  const [tested, setTested] = useState<{ key: string; result: ServerTestResult } | null>(null)
  const [asking, setAsking] = useState(false)
  const [failure, setFailure] = useState<string | null>(null)
  const create = useCreateServer()
  const update = useUpdateServer()
  const test = useTestServer()
  const errors = validateServer(draft)
  const shown = useShownErrors(errors)

  const key = connectionKey(draft)
  const result = tested?.key === key ? tested.result : null
  const unchangedAndOk = server?.status === 'ok' && key === connectionKey(initial)
  const passes = result?.ok === true || unchangedAndOk
  const dirty = JSON.stringify(draft) !== JSON.stringify(initial)
  const saving = create.isPending || update.isPending

  const runTest = () => {
    if (errors.host !== undefined || errors.port !== undefined) {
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
    const done = {
      onSuccess: () => {
        toast.show({ tone: 'success', title: `Saved ${draft.name.trim()}` })
        onClose()
      },
      onError: (e: Error) => {
        setFailure(e instanceof ApiError ? e.message : 'The server did not answer.')
      },
    }
    if (server) {
      update.mutate({ id: server.id, input: serverInput(draft) }, done)
    } else {
      create.mutate(serverInput(draft), done)
    }
  }

  const submit = () => {
    if (!shown.submit()) {
      return
    }
    if (passes) {
      save()
    } else {
      setAsking(true)
    }
  }

  return (
    <>
      <DrawerShell
        title={server ? `Edit ${server.name}` : 'Add a server'}
        dirty={dirty}
        offline={offline}
        onClose={onClose}
        footer={(close) => (
          <>
            <Button onClick={close}>Cancel</Button>
            <Button
              variant="primary"
              type="submit"
              form="server-form"
              loading={saving}
              disabled={offline}
            >
              Save
            </Button>
          </>
        )}
      >
        <form
          id="server-form"
          noValidate
          className="flex flex-col gap-4"
          onSubmit={(e) => {
            e.preventDefault()
            submit()
          }}
        >
          <FormError message={failure} />
          <ServerFields
            draft={draft}
            hasPassword={server?.hasPassword ?? false}
            showPriority={!first}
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
                Test connection
              </Button>
            </div>
            {result && (
              <TestResult ok={result.ok}>
                {result.ok ? (
                  <>
                    <p className="font-medium">
                      Works. {result.connections ?? 0} connections could be opened.
                    </p>
                    {result.connections !== null &&
                      result.connections < Number(draft.connections) && (
                        <p className="text-muted">
                          You asked for {draft.connections}. Lower Connections to what the server
                          allows.
                        </p>
                      )}
                  </>
                ) : (
                  <p>{serverTestText(result, draft)}</p>
                )}
              </TestResult>
            )}
          </div>
        </form>
      </DrawerShell>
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

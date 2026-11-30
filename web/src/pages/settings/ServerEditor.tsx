import { useState } from 'react'

import { ApiError } from '../../api/client'
import { useCreateServer, useTestServer, useUpdateServer } from '../../api/settingsMutations'
import type { Server, ServerTestResult } from '../../api/types'
import { Button } from '../../components/ui/Button'
import { Notice } from '../../components/ui/Notice'
import { useToast } from '../../components/ui/toastContext'
import { BlockFields } from './BlockFields'
import { ConfirmDialog } from './ConfirmDialog'
import { EditorForm } from './EditorForm'
import { OfflineNote } from './OfflineNote'
import { SaveBar } from './SaveBar'
import { ServerFields } from './ServerFields'
import {
  connectionKey,
  draftFromServer,
  newServerDraft,
  serverInput,
  validateServer,
} from './serverForm'
import { FormError } from './SettingsStates'
import { serverProblems, serverStates } from './states'
import { ServerTestOutcome, TestRunError } from './TestOutcomes'
import type { InlineEditor } from './useInlineEditor'
import { useShownErrors } from './useShownErrors'
import { useTested } from './useTested'

interface Props {
  /** The server being edited, or null for a new one. */
  server: Server | null
  /** Priority for a new server: after all the others. */
  nextPriority: number
  offline: boolean
  editor: InlineEditor
  onDelete: (server: Server) => void
}

export function ServerEditor({ server, nextPriority, offline, editor, onDelete }: Props) {
  const toast = useToast()
  const [initial] = useState(() =>
    server ? draftFromServer(server) : newServerDraft(nextPriority),
  )
  const [draft, setDraft] = useState(initial)
  const [asking, setAsking] = useState(false)
  const [failure, setFailure] = useState<string | null>(null)
  const create = useCreateServer()
  const update = useUpdateServer()
  const test = useTestServer()
  const errors = validateServer(draft)
  const shown = useShownErrors(errors)

  const key = connectionKey(draft)
  const tested = useTested<ServerTestResult>(key)
  const result = tested.result
  const unchanged = key === connectionKey(initial)
  // A used-up block logged in fine before it was stopped, so correcting its
  // amount needs no new test.
  const passes =
    result?.ok === true ||
    ((server?.status === 'ok' || server?.status === 'quota-used-up') && unchanged)
  const dirty = JSON.stringify(draft) !== JSON.stringify(initial)
  const saving = create.isPending || update.isPending
  const target = server?.id ?? 'new'
  const problem = server ? serverProblems[server.status] : undefined

  // The stored password is only used when the saved server is tested by id,
  // so changed details need the password typed again (docs/api.md, open points).
  const needsPassword = server?.hasPassword === true && draft.password === '' && !unchanged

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
    test.mutate(server && unchanged ? { id: server.id } : { input: serverInput(draft) }, {
      onSuccess: (r) => {
        tested.passed(r)
      },
      onError: tested.failed,
    })
  }

  const save = () => {
    setAsking(false)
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
    if (server) {
      // The order is changed with the row's arrows while the editor is open,
      // so the draft's priority from when it opened may be out of date.
      update.mutate(
        { id: server.id, input: { ...serverInput(draft, initial), priority: server.priority } },
        done,
      )
    } else {
      create.mutate(serverInput(draft), done)
    }
  }

  const submit = () => {
    if (offline || !shown.submit()) {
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
      <EditorForm
        id={editor.editorId(target)}
        label={server ? `Edit ${server.name}` : 'New server'}
        dirty={dirty}
        onDirtyChange={editor.setDirty}
        onClose={() => {
          editor.request(null)
        }}
        onSubmit={submit}
      >
        <FormError message={failure} />
        {server && problem && (
          <Notice state="failed" title={serverStates[server.status][0]}>
            {problem}
          </Notice>
        )}
        <ServerFields
          draft={draft}
          hasPassword={server?.hasPassword ?? false}
          showPriority={false}
          savedConnections={server?.connections}
          error={shown.error}
          touch={shown.touch}
          onChange={setDraft}
        />
        <BlockFields
          draft={draft}
          saved={initial}
          server={server}
          error={shown.error}
          touch={shown.touch}
          onChange={setDraft}
        />
        <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
          <Button loading={test.isPending} disabled={offline || test.isPending} onClick={runTest}>
            Test connection
          </Button>
          {needsPassword && !result && tested.error === null && (
            <span className="text-small text-mute">
              Type the password again to test the changed details.
            </span>
          )}
          {tested.error !== null && <TestRunError message={tested.error} />}
          {result && <ServerTestOutcome result={result} configured={Number(draft.connections)} />}
        </div>
        {offline && <OfflineNote />}
        <SaveBar
          dirty={dirty}
          saving={saving}
          disabled={offline}
          saveWhenClean={server === null}
          saveLabel={server ? 'Save server' : 'Add server'}
          onDiscard={() => {
            setDraft(initial)
            setFailure(null)
          }}
          start={
            server && (
              <Button
                variant="danger"
                disabled={offline}
                onClick={() => {
                  onDelete(server)
                }}
              >
                Delete server
              </Button>
            )
          }
        />
      </EditorForm>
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

import { useState } from 'react'

import { ApiError } from '../../api/client'
import { useLoginSettings } from '../../api/queries'
import { useUpdateLoginSettings } from '../../api/settingsMutations'
import { useConnection } from '../../api/useConnection'
import { LeaveGuard } from './LeaveGuard'
import { LoginFields, LoginModeChoice, NoLoginWarning } from './LoginFields'
import { loginInput, storedLoginDraft, validateLogin } from './loginForm'
import { SaveBar } from './SaveBar'
import { FormError, SectionError, SectionHead, SectionSkeleton } from './SettingsStates'
import { usePageForm } from './usePageForm'
import { useShownErrors } from './useShownErrors'

function lead(mode: 'password' | 'off' | 'apikey'): string {
  if (mode === 'apikey') {
    return 'No user is set up, so the login still uses the API key. Set a user name and a password to log in with them. The API key keeps working as a fallback.'
  }
  return 'How this browser logs in to Downstream. The API key keeps working as a fallback, and the apps in Apps are not affected.'
}

export function LoginSection() {
  const query = useLoginSettings()
  const save = useUpdateLoginSettings()
  const offline = useConnection() === 'offline'
  const stored = query.data
  const form = usePageForm(stored ? storedLoginDraft(stored) : undefined)
  const [failure, setFailure] = useState<string | null>(null)
  const draft = form.value
  const errors = draft && stored ? validateLogin(draft, stored) : {}
  const shown = useShownErrors(errors)

  const submit = () => {
    if (!draft || offline || !shown.submit()) {
      return
    }
    setFailure(null)
    save.mutate(loginInput(draft), {
      onSuccess: form.saved,
      onError: (e) => {
        setFailure(e instanceof ApiError ? e.message : "Downstream didn't answer. Try again.")
      },
    })
  }

  return (
    <section aria-labelledby="login-h" className="max-w-[1088px]">
      <SectionHead id="login-h" title="Login" lead={stored ? lead(stored.mode) : undefined} />
      {draft === undefined ? (
        query.isError ? (
          <SectionError
            what="login settings"
            message={query.error.message}
            onRetry={() => void query.refetch()}
          />
        ) : (
          <SectionSkeleton label="login settings" />
        )
      ) : (
        <form
          noValidate
          className="flex max-w-[640px] flex-col gap-5"
          onSubmit={(e) => {
            e.preventDefault()
            submit()
          }}
        >
          <FormError message={failure} />
          <LoginModeChoice
            value={draft.mode}
            onChange={(mode) => {
              form.edit({ ...draft, mode })
            }}
          />
          {draft.mode === 'off' && <NoLoginWarning />}
          {draft.mode === 'password' && (
            <LoginFields
              draft={draft}
              hasPassword={stored?.mode === 'password'}
              error={shown.error}
              touch={shown.touch}
              onChange={form.edit}
            />
          )}
          <SaveBar
            dirty={form.dirty}
            saving={save.isPending}
            justSaved={form.justSaved}
            disabled={offline}
            saveLabel="Save login"
            onDiscard={() => {
              form.discard()
              setFailure(null)
            }}
          />
          <LeaveGuard dirty={form.dirty} />
        </form>
      )}
    </section>
  )
}

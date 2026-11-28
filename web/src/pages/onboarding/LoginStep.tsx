import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'

import { useAuthStore } from '../../api/auth'
import { ApiError } from '../../api/client'
import { queryKeys } from '../../api/queryKeys'
import type { LoginInput } from '../../api/types'
import { useApi } from '../../api/useApi'
import { Button } from '../../components/ui/Button'
import { LoginFields, LoginModeChoice, NoLoginWarning } from '../settings/LoginFields'
import { loginInput, validateLogin, type LoginDraft } from '../settings/loginForm'
import { FormError } from '../settings/SettingsStates'
import { useShownErrors } from '../settings/useShownErrors'
import { OfflineNote } from './parts'
import { Actions, quietLink, SoloHeading } from './SoloLayout'

const empty: LoginDraft = { mode: 'password', username: '', password: '', repeat: '' }
// Nothing is stored on a fresh install, so a password is always required.
const nothingStored = { mode: 'apikey', username: '' } as const

interface Props {
  offline: boolean
  onBack: () => void
  onNext: () => void
}

/** First step of a fresh install: POST /api/setup/login logs this browser in. */
export function LoginStep({ offline, onBack, onNext }: Props) {
  const client = useApi()
  const auth = useAuthStore()
  const qc = useQueryClient()
  const [draft, setDraft] = useState(empty)
  const [failure, setFailure] = useState<string | null>(null)
  const shown = useShownErrors(validateLogin(draft, nothingStored))

  const setup = useMutation({
    mutationFn: (input: LoginInput) => client.setupLogin(input),
    // The cookie is set: from here on the steps run logged in.
    onSuccess: () => {
      auth.set('in')
      void qc.invalidateQueries({ queryKey: queryKeys.authInfo })
      onNext()
    },
    onError: (e) => {
      // Another browser finished the setup: log in instead.
      if (e instanceof ApiError && e.status === 409) {
        auth.set('out')
        void qc.invalidateQueries({ queryKey: queryKeys.authInfo })
        return
      }
      setFailure(e instanceof ApiError ? e.message : "Downstream didn't answer. Try again.")
    },
    // Secrets are not kept after the request has answered.
    onSettled: () => {
      setDraft((d) => ({ ...d, password: '', repeat: '' }))
    },
  })

  const submit = () => {
    if (offline || setup.isPending || !shown.submit()) {
      return
    }
    setFailure(null)
    setup.mutate(loginInput(draft))
  }

  return (
    <form
      noValidate
      onSubmit={(e) => {
        e.preventDefault()
        submit()
      }}
    >
      <SoloHeading title="Choose how to log in">
        Anyone who can reach this address will need these to use Downstream. You can change them
        later in Settings.
      </SoloHeading>
      {failure !== null && (
        <div className="mb-5">
          <FormError message={failure} />
        </div>
      )}
      <div className="flex max-w-[480px] flex-col gap-4">
        <LoginModeChoice
          value={draft.mode}
          onChange={(mode) => {
            setDraft({ ...draft, mode })
          }}
        />
        {draft.mode === 'off' ? (
          <NoLoginWarning />
        ) : (
          <LoginFields
            draft={draft}
            hasPassword={false}
            error={shown.error}
            touch={shown.touch}
            onChange={setDraft}
          />
        )}
      </div>
      {offline && <OfflineNote />}
      <Actions>
        <Button variant="primary" type="submit" loading={setup.isPending} disabled={offline}>
          Save and continue
        </Button>
        <button type="button" className={quietLink} onClick={onBack}>
          Back
        </button>
      </Actions>
    </form>
  )
}

import { useState } from 'react'

import { ApiError } from '../../api/client'
import { useDownloadSettings } from '../../api/queries'
import { useUpdateDownloadSettings } from '../../api/settingsMutations'
import type { DownloadSettings } from '../../api/types'
import { useConnection } from '../../api/useConnection'
import { ThemeToggle } from '../../components/ThemeToggle'
import { Field, Input } from '../../components/ui/Field'
import { Switch } from '../../components/ui/Switch'
import { SectionError, FormError, SectionHeader, SectionSkeleton } from './SettingsStates'
import { UnsavedBar } from './UnsavedBar'
import { usePageForm } from './usePageForm'
import { useShownErrors } from './useShownErrors'

const MB = 1024 * 1024

interface Draft {
  limited: boolean
  /** Speed limit in MB/s, as typed. */
  mb: string
  cleanup: boolean
}

function storedDraft(s: DownloadSettings): Draft {
  return {
    limited: s.speedLimit !== null,
    mb: s.speedLimit === null ? '' : String(Math.round((s.speedLimit / MB) * 10) / 10),
    cleanup: s.cleanupAfterSuccess,
  }
}

function validate(d: Draft): Partial<Record<'mb', string>> {
  const mb = Number(d.mb)
  if (d.limited && !(d.mb.trim() !== '' && mb > 0 && mb <= 100_000)) {
    return { mb: 'Enter a speed above 0, like 25.' }
  }
  return {}
}

export function DownloadsSection() {
  const query = useDownloadSettings()
  const save = useUpdateDownloadSettings()
  const offline = useConnection() === 'offline'
  const form = usePageForm(query.data ? storedDraft(query.data) : undefined)
  const [failure, setFailure] = useState<string | null>(null)
  const draft = form.value
  const shown = useShownErrors(draft ? validate(draft) : {})

  const submit = () => {
    if (!draft || !shown.submit()) {
      return
    }
    setFailure(null)
    save.mutate(
      {
        speedLimit: draft.limited ? Math.round(Number(draft.mb) * MB) : null,
        cleanupAfterSuccess: draft.cleanup,
      },
      {
        onSuccess: form.saved,
        onError: (e) => {
          setFailure(e instanceof ApiError ? e.message : "Downstream didn't answer. Try again.")
        },
      },
    )
  }

  return (
    <section className="flex flex-1 flex-col gap-4" aria-label="Downloads">
      <SectionHeader
        title="Downloads"
        description="How fast Downstream downloads, what it deletes after a job succeeds, and how the app looks."
      />
      <div className="flex items-start justify-between gap-6 border-b border-line pb-5">
        <div className="flex flex-col gap-0.5">
          <h3 className="text-sm font-medium">Appearance</h3>
          <p className="text-xs text-muted">
            Follows your system unless you pick one. Applies at once and is kept in this browser.
          </p>
        </div>
        <ThemeToggle />
      </div>
      {draft === undefined ? (
        query.isError ? (
          <SectionError
            what="download settings"
            message={query.error.message}
            onRetry={() => void query.refetch()}
          />
        ) : (
          <SectionSkeleton label="download settings" />
        )
      ) : (
        <form
          noValidate
          className="flex flex-1 flex-col gap-5"
          onSubmit={(e) => {
            e.preventDefault()
            submit()
          }}
        >
          <FormError message={failure} />
          <Switch
            checked={draft.limited}
            onChange={(limited) => {
              form.edit({ ...draft, limited })
            }}
            label="Limit download speed"
            description="Keeps some bandwidth free for other things. Off downloads as fast as your servers allow."
          />
          {draft.limited && (
            <div className="max-w-48">
              <Field label="Speed limit (MB/s)" error={shown.error('mb')}>
                {(f) => (
                  <Input
                    id={f.id}
                    mono
                    inputMode="decimal"
                    aria-invalid={f.invalid}
                    aria-describedby={f.describedBy}
                    value={draft.mb}
                    placeholder="25"
                    onChange={(e) => {
                      form.edit({ ...draft, mb: e.target.value })
                    }}
                    onBlur={() => {
                      shown.touch('mb')
                    }}
                  />
                )}
              </Field>
            </div>
          )}
          <Switch
            checked={draft.cleanup}
            onChange={(cleanup) => {
              form.edit({ ...draft, cleanup })
            }}
            label="Clean up after success"
            description="Delete par2 files and archives once a job has been unpacked successfully."
          />
          <UnsavedBar
            dirty={form.dirty}
            saving={save.isPending}
            justSaved={form.justSaved}
            disabled={offline}
            onDiscard={() => {
              form.discard()
              setFailure(null)
            }}
          />
        </form>
      )}
    </section>
  )
}

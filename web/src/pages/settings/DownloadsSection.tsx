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
  /** Speed limit in MB/s, as typed. Empty or 0 means no limit. */
  mb: string
  cleanup: boolean
}

function storedDraft(s: DownloadSettings): Draft {
  return {
    mb: s.speedLimit === null ? '' : String(Math.round((s.speedLimit / MB) * 10) / 10),
    cleanup: s.cleanupAfterSuccess,
  }
}

/**
 * Bytes per second, or null for no limit. An untouched field sends the stored
 * value back as is: the field shows it rounded, and saving the rounded value
 * would change or drop a limit the user did not edit.
 */
function speedLimit(d: Draft, stored: DownloadSettings): number | null {
  if (d.mb === storedDraft(stored).mb) {
    return stored.speedLimit
  }
  const bytes = Math.round(Number(d.mb.trim() || '0') * MB)
  return bytes > 0 ? bytes : null
}

function validate(d: Draft): Partial<Record<'mb', string>> {
  const mb = Number(d.mb.trim() || '0')
  if (!Number.isFinite(mb) || mb < 0 || (mb > 0 && Math.round(mb * MB) === 0)) {
    return { mb: 'Enter a speed in MB/s, like 25, or leave it empty for no limit.' }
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
    if (!draft || !query.data || !shown.submit()) {
      return
    }
    setFailure(null)
    save.mutate(
      {
        speedLimit: speedLimit(draft, query.data),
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
          <div className="max-w-56">
            <Field
              label="Speed limit (MB/s)"
              error={shown.error('mb')}
              hint="Empty or 0 means no limit."
            >
              {(f) => (
                <Input
                  id={f.id}
                  mono
                  inputMode="decimal"
                  aria-invalid={f.invalid}
                  aria-describedby={f.describedBy}
                  value={draft.mb}
                  placeholder="No limit"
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

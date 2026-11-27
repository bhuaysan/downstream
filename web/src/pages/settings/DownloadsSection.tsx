import { useState } from 'react'

import { ApiError } from '../../api/client'
import { useDownloadSettings } from '../../api/queries'
import { useUpdateDownloadSettings } from '../../api/settingsMutations'
import type { DownloadSettings } from '../../api/types'
import { useConnection } from '../../api/useConnection'
import { Checkbox } from '../../components/ui/Choice'
import { Field, Input } from '../../components/ui/Field'
import { LeaveGuard } from './LeaveGuard'
import { SaveBar } from './SaveBar'
import { FormError, SectionError, SectionHead, SectionSkeleton } from './SettingsStates'
import { ToolsTable } from './ToolsTable'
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
    if (!draft || !query.data || offline || !shown.submit()) {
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
    <section aria-labelledby="downloads-h" className="max-w-[1088px]">
      <SectionHead
        id="downloads-h"
        title="Downloads"
        lead="How fast Downstream downloads and what it deletes once a job is done."
      />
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
          className="flex max-w-[640px] flex-col gap-5"
          onSubmit={(e) => {
            e.preventDefault()
            submit()
          }}
        >
          <FormError message={failure} />
          <Field
            label="Speed limit"
            error={shown.error('mb')}
            hint="Leave it empty or 0 for no limit."
          >
            {(f) => (
              <span className="flex items-center gap-2">
                <Input
                  id={f.id}
                  inputMode="decimal"
                  aria-invalid={f.invalid}
                  aria-describedby={f.describedBy}
                  value={draft.mb}
                  placeholder="No limit"
                  className="max-w-40"
                  onChange={(e) => {
                    form.edit({ ...draft, mb: e.target.value })
                  }}
                  onBlur={() => {
                    shown.touch('mb')
                  }}
                />
                <span className="text-mute">MB/s</span>
              </span>
            )}
          </Field>
          <fieldset className="flex min-w-0 flex-col">
            <legend className="mb-1.5 text-label font-medium text-mute">
              After a job completes
            </legend>
            <Checkbox
              className="min-h-10"
              label="Delete the par2 files and the archives once they are unpacked"
              checked={draft.cleanup}
              onChange={(e) => {
                form.edit({ ...draft, cleanup: e.target.checked })
              }}
            />
          </fieldset>
          <SaveBar
            dirty={form.dirty}
            saving={save.isPending}
            justSaved={form.justSaved}
            disabled={offline}
            saveLabel="Save"
            onDiscard={() => {
              form.discard()
              setFailure(null)
            }}
          />
          <LeaveGuard dirty={form.dirty} />
        </form>
      )}
      <ToolsTable />
    </section>
  )
}

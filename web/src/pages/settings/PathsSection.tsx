import { useState } from 'react'

import { ApiError } from '../../api/client'
import { usePaths } from '../../api/queries'
import { useUpdatePaths } from '../../api/settingsMutations'
import type { PathInfo, Paths } from '../../api/types'
import { useConnection } from '../../api/useConnection'
import { Field, Input } from '../../components/ui/Field'
import { State } from '../../components/ui/State'
import { formatBytes } from '../../lib/format'
import { LeaveGuard } from './LeaveGuard'
import { SaveBar } from './SaveBar'
import { FormError, SectionError, SectionHead, SectionSkeleton } from './SettingsStates'
import { usePageForm } from './usePageForm'
import { useShownErrors } from './useShownErrors'

interface Draft {
  incomplete: string
  completed: string
  watch: string
}

type PathField = keyof Draft

const absolute = /^([/\\]|[A-Za-z]:[/\\])/

function storedDraft(p: Paths): Draft {
  return { incomplete: p.incomplete.path, completed: p.completed.path, watch: p.watch?.path ?? '' }
}

function validate(d: Draft) {
  const errors: Partial<Record<PathField, string>> = {}
  for (const key of ['incomplete', 'completed'] as const) {
    const value = d[key].trim()
    if (value === '') {
      errors[key] = 'Enter a folder.'
    } else if (!absolute.test(value)) {
      errors[key] = 'Use a full path, starting with / (or a drive letter on Windows).'
    }
  }
  const watch = d.watch.trim()
  if (watch !== '' && !absolute.test(watch)) {
    errors.watch = 'Use a full path, starting with / (or a drive letter on Windows).'
  }
  if (!errors.completed && d.incomplete.trim() === d.completed.trim()) {
    errors.completed = 'Use a different folder from the download folder.'
  }
  return errors
}

const fields: { key: PathField; label: string; purpose: string }[] = [
  {
    key: 'incomplete',
    label: 'Incomplete folder',
    purpose: 'jobs are downloaded and repaired here',
  },
  {
    key: 'completed',
    label: 'Completed folder',
    purpose: 'each category gets a folder here',
  },
  {
    key: 'watch',
    label: 'Watch folder',
    purpose: 'NZB files dropped here are added to the queue; leave it empty to turn it off',
  },
]

// "Writable · 1.82 TB free · what the folder is for". A folder that was
// typed but not saved yet is checked when it is saved. The watch folder only
// needs write access to remove the NZBs it picked up, so read-only is a wait.
function PathStatus(props: { field: PathField; info: PathInfo | null; current: string; purpose: string }) {
  const { field, info, current, purpose } = props
  if (current.trim() === '') {
    return <span>Off · {purpose}</span>
  }
  if (info === null || info.path !== current.trim()) {
    return <span>Checked when you save · {purpose}</span>
  }
  const free = info.freeBytes === null ? 'free space unknown' : `${formatBytes(info.freeBytes)} free`
  if (!info.writable && field === 'watch') {
    return (
      <span>
        <State state="waiting" className="text-ink-2">
          Read-only
        </State>{' '}
        · Downstream picks up NZBs here but can&apos;t remove them after adding. Give it write
        access to the folder.
      </span>
    )
  }
  return (
    <span>
      {info.writable ? (
        <State state="ok" className="text-ink-2">
          Writable
        </State>
      ) : (
        <State state="failed" className="text-ink-2">
          Not writable
        </State>
      )}{' '}
      · {free} · {info.writable ? purpose : 'give Downstream write access to this folder'}
    </span>
  )
}

export function PathsSection() {
  const query = usePaths()
  const save = useUpdatePaths()
  const offline = useConnection() === 'offline'
  const stored = query.data ? storedDraft(query.data) : undefined
  const form = usePageForm(stored)
  const [failure, setFailure] = useState<string | null>(null)
  const draft = form.value
  const errors = draft ? validate(draft) : {}
  const shown = useShownErrors(errors)

  const submit = () => {
    if (!draft || offline || !shown.submit()) {
      return
    }
    setFailure(null)
    save.mutate(
      {
        incomplete: draft.incomplete.trim(),
        completed: draft.completed.trim(),
        watch: draft.watch.trim() === '' ? null : draft.watch.trim(),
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
    <section aria-labelledby="paths-h" className="max-w-[1088px]">
      <SectionHead
        id="paths-h"
        title="Paths"
        lead="Folders on the machine Downstream runs on."
      />
      {draft === undefined ? (
        query.isError ? (
          <SectionError
            what="paths"
            message={query.error.message}
            onRetry={() => void query.refetch()}
          />
        ) : (
          <SectionSkeleton label="paths" />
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
          {fields.map(({ key, label, purpose }) => (
            <Field
              key={key}
              label={label}
              error={shown.error(key)}
              hint={
                <PathStatus
                  field={key}
                  info={query.data?.[key] ?? null}
                  current={draft[key]}
                  purpose={purpose}
                />
              }
            >
              {(f) => (
                <Input
                  id={f.id}
                  aria-invalid={f.invalid}
                  aria-describedby={f.describedBy}
                  value={draft[key]}
                  placeholder={key === 'watch' ? 'Off' : undefined}
                  autoComplete="off"
                  autoCapitalize="none"
                  spellCheck={false}
                  onChange={(e) => {
                    form.edit({ ...draft, [key]: e.target.value })
                  }}
                  onBlur={() => {
                    shown.touch(key)
                  }}
                />
              )}
            </Field>
          ))}
          <SaveBar
            dirty={form.dirty}
            saving={save.isPending}
            justSaved={form.justSaved}
            disabled={offline}
            saveLabel="Save paths"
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

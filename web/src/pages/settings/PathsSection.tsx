import { useState } from 'react'

import { ApiError } from '../../api/client'
import { usePaths } from '../../api/queries'
import { useUpdatePaths } from '../../api/settingsMutations'
import type { PathInfo, Paths } from '../../api/types'
import { useConnection } from '../../api/useConnection'
import { Field, Input } from '../../components/ui/Field'
import { Icon } from '../../components/ui/Icon'
import { formatBytes } from '../../lib/format'
import { SectionError, FormError, SectionHeader, SectionSkeleton } from './SettingsStates'
import { UnsavedBar } from './UnsavedBar'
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

const fields: { key: PathField; label: string; hint: string }[] = [
  {
    key: 'incomplete',
    label: 'Download folder',
    hint: 'Files are written here while they download.',
  },
  {
    key: 'completed',
    label: 'Completed folder',
    hint: 'Finished jobs move to a category folder inside this one.',
  },
  {
    key: 'watch',
    label: 'Watch folder (optional)',
    hint: 'NZB files dropped here are added to the queue. Leave empty to turn it off.',
  },
]

function PathStatus({ info, current }: { info: PathInfo | null; current: string }) {
  if (current.trim() === '') {
    return null
  }
  if (info === null || info.path !== current.trim()) {
    return <span>Free space and write access are checked when you save.</span>
  }
  return (
    <span className="flex flex-wrap items-center gap-x-4 gap-y-1">
      <span className="text-muted">
        <span className="font-mono">
          {info.freeBytes === null ? 'Unknown' : formatBytes(info.freeBytes)}
        </span>{' '}
        free
      </span>
      {info.writable ? (
        <span className="inline-flex items-center gap-1 text-muted">
          <Icon name="check" size={12} className="text-ok" />
          Writable
        </span>
      ) : (
        <span className="inline-flex items-center gap-1 text-danger">
          <Icon name="alert" size={12} />
          Downstream can't write to this folder
        </span>
      )}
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
    if (!draft || !shown.submit()) {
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
    <section className="flex flex-1 flex-col gap-4" aria-label="Paths">
      <SectionHeader
        title="Paths"
        description="Where Downstream keeps files. Folders must exist on the machine that runs Downstream."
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
          className="flex flex-1 flex-col gap-5"
          onSubmit={(e) => {
            e.preventDefault()
            submit()
          }}
        >
          <FormError message={failure} />
          {fields.map(({ key, label, hint }) => (
            <Field
              key={key}
              label={label}
              error={shown.error(key)}
              hint={
                <span className="flex flex-col gap-1">
                  <span>{hint}</span>
                  <PathStatus info={query.data?.[key] ?? null} current={draft[key]} />
                </span>
              }
            >
              {(f) => (
                <Input
                  id={f.id}
                  mono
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

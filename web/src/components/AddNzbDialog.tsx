import { useRef, useState, type ChangeEvent } from 'react'

import { useAddNzb } from '../api/mutations'
import { useCategories } from '../api/queries'
import { useConnection } from '../api/useConnection'
import type { AddNzbInitial } from './addNzbContext'
import { FileList, type ResultItem } from './AddNzbFileList'
import { Button } from './ui/Button'
import { Dialog } from './ui/Dialog'
import { Field, Input, Select } from './ui/Field'
import { Switch } from './ui/Switch'
import { useToast } from './ui/toastContext'

type Mode = 'files' | 'url'

interface Props {
  open: boolean
  onClose: () => void
  initial: AddNzbInitial
}

/** Mount it fresh for every open (the host keys it) so the form starts empty. */
export function AddNzbDialog({ open, onClose, initial }: Props) {
  const toast = useToast()
  const add = useAddNzb()
  const categories = useCategories()
  const offline = useConnection() === 'offline'
  const fileInput = useRef<HTMLInputElement>(null)

  const [mode, setMode] = useState<Mode>(initial.url ? 'url' : 'files')
  const [files, setFiles] = useState<File[]>(initial.files ?? [])
  const [url, setUrl] = useState(initial.url ?? '')
  const [category, setCategory] = useState<string | null>(null)
  const [paused, setPaused] = useState(false)
  const [results, setResults] = useState<ReadonlyMap<string, ResultItem>>(new Map())
  const [failure, setFailure] = useState<string | null>(null)

  const list = categories.data ?? []
  const effectiveCategory = category ?? list.find((c) => c.isDefault)?.name ?? 'Default'
  const pending = files.filter((f) => !results.get(f.name)?.jobId)
  const canSubmit = !offline && (mode === 'files' ? pending.length > 0 : url.trim() !== '')

  const pick = (e: ChangeEvent<HTMLInputElement>) => {
    const picked = Array.from(e.target.files ?? [])
    e.target.value = ''
    setFiles((current) => [
      ...current,
      ...picked.filter((p) => !current.some((c) => c.name === p.name && c.size === p.size)),
    ])
  }

  const submit = () => {
    setFailure(null)
    const req =
      mode === 'files'
        ? { files: pending, category: effectiveCategory, paused }
        : { url: url.trim(), category: effectiveCategory, paused }
    add.mutate(req, {
      onSuccess: (res) => {
        setResults(
          (current) => new Map([...current, ...res.items.map((i) => [i.name, i] as const)]),
        )
        const added = res.items.filter((i) => i.error === null).length
        if (added > 0) {
          toast.show({
            tone: 'success',
            title:
              added === 1 ? 'Added 1 job to the queue' : `Added ${String(added)} jobs to the queue`,
            detail: paused ? 'Paused. Resume it from the queue.' : `In ${effectiveCategory}`,
          })
        }
        if (added === res.items.length) {
          onClose()
        }
      },
      onError: (err) => {
        setFailure(err.message)
      },
    })
  }

  const urlError =
    mode === 'url' ? (failure ?? [...results.values()][0]?.error ?? undefined) : undefined

  return (
    <Dialog
      open={open}
      onClose={onClose}
      title="Add NZB"
      footer={
        <>
          <Button onClick={onClose}>Close</Button>
          <Button
            type="submit"
            form="add-nzb-form"
            variant="primary"
            icon="plus"
            loading={add.isPending}
            disabled={!canSubmit}
          >
            {mode === 'files' && pending.length > 1 ? `Add ${String(pending.length)} files` : 'Add'}
          </Button>
        </>
      }
    >
      <form
        id="add-nzb-form"
        className="flex flex-col gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (canSubmit && !add.isPending) {
            submit()
          }
        }}
      >
        <div role="group" aria-label="Source" className="flex gap-2">
          {(['files', 'url'] as const).map((m) => (
            <Button
              key={m}
              size="sm"
              variant={mode === m ? 'secondary' : 'ghost'}
              aria-pressed={mode === m}
              className={mode === m ? 'border-accent' : undefined}
              onClick={() => {
                setMode(m)
                setFailure(null)
              }}
            >
              {m === 'files' ? 'NZB files' : 'Link'}
            </Button>
          ))}
        </div>

        {mode === 'files' ? (
          <div className="flex flex-col gap-2">
            <input
              ref={fileInput}
              type="file"
              multiple
              accept=".nzb,application/x-nzb"
              onChange={pick}
              className="sr-only"
              tabIndex={-1}
              aria-hidden="true"
            />
            <FileList
              files={files}
              results={results}
              onRemove={(f) => {
                setFiles((c) => c.filter((x) => x !== f))
              }}
            />
            <Button
              size="sm"
              icon="upload"
              className="self-start"
              onClick={() => fileInput.current?.click()}
            >
              Choose files
            </Button>
          </div>
        ) : (
          <Field
            label="Link to an NZB"
            hint="The link must point straight to the NZB file, not to a web page."
            error={urlError}
          >
            {({ id, describedBy, invalid }) => (
              <Input
                id={id}
                mono
                value={url}
                aria-describedby={describedBy}
                aria-invalid={invalid}
                placeholder="https://indexer.example/getnzb/…"
                onChange={(e) => {
                  setUrl(e.target.value)
                  setFailure(null)
                }}
              />
            )}
          </Field>
        )}

        <Field label="Category">
          {({ id }) => (
            <Select
              id={id}
              value={effectiveCategory}
              onChange={(e) => {
                setCategory(e.target.value)
              }}
            >
              {list.length === 0 && <option value={effectiveCategory}>{effectiveCategory}</option>}
              {list.map((c) => (
                <option key={c.id} value={c.name}>
                  {c.name}
                </option>
              ))}
            </Select>
          )}
        </Field>
        <Switch
          checked={paused}
          onChange={setPaused}
          label="Add paused"
          description="The job waits in the queue until you resume it."
        />
        {failure && mode === 'files' && (
          <p role="alert" className="text-sm text-danger">
            {failure}
          </p>
        )}
        {offline && (
          <p className="text-sm text-muted">
            Downstream can't be reached right now, so nothing can be added yet.
          </p>
        )}
      </form>
    </Dialog>
  )
}

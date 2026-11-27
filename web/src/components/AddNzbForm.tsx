import { useRef, useState, type ChangeEvent } from 'react'

import { ApiError } from '../api/client'
import { useAddNzb } from '../api/mutations'
import { useCategories } from '../api/queries'
import type { AddNzbResult } from '../api/types'
import { useConnection } from '../api/useConnection'
import type { AddNzbInitial } from './addNzbContext'
import { FileList, type ResultItem } from './AddNzbFileList'
import { Button } from './ui/Button'
import { Checkbox } from './ui/Choice'
import { Field, Input, Select } from './ui/Field'
import { useToast } from './ui/toastContext'

interface Props {
  initial: AddNzbInitial
  /** Every file and the link were added: the sheet goes back to the job list. */
  onDone: () => void
}

// The daemon answers one item per uploaded file, in upload order. A file
// without an item was not added: never count it as a success.
function missing(name: string): ResultItem {
  return {
    name,
    jobId: null,
    error: 'Downstream sent no result for this file. Check the queue, then try again.',
  }
}

/**
 * Add NZB inside the queue sheet: a drop zone with a file picker beside a
 * link field, the category and "Add paused". Files and a link can go in
 * one submit. Mount it fresh for every open (the sheet keys it) so the form
 * starts empty.
 */
export function AddNzbForm({ initial, onDone }: Props) {
  const toast = useToast()
  const add = useAddNzb()
  const categories = useCategories()
  const offline = useConnection() === 'offline'
  const fileInput = useRef<HTMLInputElement>(null)

  const [files, setFiles] = useState<File[]>(initial.files ?? [])
  const [url, setUrl] = useState(initial.url ?? '')
  const [category, setCategory] = useState<string | null>(null)
  const [paused, setPaused] = useState(false)
  const [results, setResults] = useState<ReadonlyMap<File, ResultItem>>(new Map())
  const [urlResult, setUrlResult] = useState<ResultItem | null>(null)
  // A whole-request failure (400, 413, 415, or status 0 when Downstream
  // could not be reached): nothing in that request was added.
  const [failure, setFailure] = useState<Error | null>(null)
  // Covers both requests of one submit; isPending drops between them.
  const [submitting, setSubmitting] = useState(false)

  const list = categories.data ?? []
  const effectiveCategory = category ?? list.find((c) => c.isDefault)?.name ?? 'Default'
  const pending = files.filter((f) => !results.get(f)?.jobId)
  const link = url.trim()
  const canSubmit = !submitting && !offline && (pending.length > 0 || link !== '')

  const pick = (e: ChangeEvent<HTMLInputElement>) => {
    const picked = Array.from(e.target.files ?? [])
    e.target.value = ''
    setFiles((current) => [
      ...current,
      ...picked.filter((p) => !current.some((c) => c.name === p.name && c.size === p.size)),
    ])
  }

  const submit = async () => {
    setFailure(null)
    setSubmitting(true)
    const sent = pending
    const outcomes: ResultItem[] = []
    let failed: Error | null = null
    try {
      if (sent.length > 0) {
        const res: AddNzbResult = await add.mutateAsync({
          files: sent,
          category: effectiveCategory,
          paused,
        })
        const items = sent.map((file, i) => res.items[i] ?? missing(file.name))
        outcomes.push(...items)
        setResults((current) => {
          const next = new Map(current)
          sent.forEach((file, i) => {
            const item = items[i]
            if (item) {
              next.set(file, item)
            }
          })
          return next
        })
      }
      if (link !== '') {
        const res = await add.mutateAsync({ url: link, category: effectiveCategory, paused })
        const item = res.items[0] ?? missing(link)
        outcomes.push(item)
        setUrlResult(item)
        // Added: clear the field so a retry for failed files cannot add it twice.
        if (item.error === null) {
          setUrl('')
        }
      }
    } catch (err) {
      failed = err instanceof Error ? err : new Error(String(err))
      setFailure(failed)
    }
    setSubmitting(false)
    const added = outcomes.filter((i) => i.error === null).length
    if (added > 0) {
      toast.show({
        tone: 'success',
        title:
          added === 1 ? 'Added 1 job to the queue' : `Added ${String(added)} jobs to the queue`,
        detail: paused ? 'Paused. Resume it from the queue.' : `In ${effectiveCategory}`,
      })
    }
    if (!failed && added === outcomes.length) {
      onDone()
    }
  }

  const unreachable = failure instanceof ApiError && failure.status === 0
  const fileOutcomes = files.map((f) => results.get(f)).filter((r) => r !== undefined)
  const addedCount = fileOutcomes.filter((r) => r.jobId !== null).length
  const failedCount = fileOutcomes.filter((r) => r.error !== null).length

  return (
    <form
      aria-label="Add NZB"
      className="grid gap-6 border-b border-hair pt-4 pb-6 min-[760px]:grid-cols-[minmax(0,1.2fr)_minmax(0,1fr)]"
      onSubmit={(e) => {
        e.preventDefault()
        if (canSubmit) {
          void submit()
        }
      }}
    >
      <div className="flex flex-col gap-3">
        <div className="grid min-h-40 place-items-center content-center gap-3 rounded-surface border border-dashed border-edge bg-page p-5 text-center text-mute">
          <div>
            <h3 className="text-title">Drop NZB files here</h3>
            <p className="text-small">Several at once are fine, anywhere in the window.</p>
          </div>
          <input
            ref={fileInput}
            type="file"
            multiple
            accept=".nzb,.gz,application/x-nzb"
            onChange={pick}
            className="sr-only"
            tabIndex={-1}
            aria-hidden="true"
          />
          <Button variant="outline" icon="upload" onClick={() => fileInput.current?.click()}>
            Choose files
          </Button>
        </div>
        {failedCount > 0 && (
          <p role="status" className="text-small">
            {addedCount} of {fileOutcomes.length} {fileOutcomes.length === 1 ? 'file' : 'files'}{' '}
            added.{' '}
            <span className="text-mute">
              {failedCount === 1 ? 'The file below says' : 'The files below say'} why{' '}
              {failedCount === 1 ? 'it was' : 'they were'} not added.
            </span>
          </p>
        )}
        {files.length > 0 && (
          <FileList
            files={files}
            results={results}
            onRemove={(f) => {
              setFiles((c) => c.filter((x) => x !== f))
            }}
          />
        )}
      </div>

      <div className="flex flex-col gap-4">
        <Field
          label="Or paste a link to an NZB"
          hint="A link from your indexer usually includes your key; Downstream never shows it again."
          error={urlResult?.error ?? undefined}
        >
          {({ id, describedBy, invalid }) => (
            <Input
              id={id}
              data-autofocus
              value={url}
              autoComplete="off"
              aria-describedby={describedBy}
              aria-invalid={invalid}
              placeholder="https://indexer.example/getnzb/…"
              className="bg-page"
              onChange={(e) => {
                setUrl(e.target.value)
                setUrlResult(null)
                setFailure(null)
              }}
            />
          )}
        </Field>
        <Field label="Category">
          {({ id }) => (
            <Select
              id={id}
              value={effectiveCategory}
              className="bg-page"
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
        <Checkbox
          label="Add paused"
          checked={paused}
          onChange={(e) => {
            setPaused(e.target.checked)
          }}
        />
        {failure && (
          <p role="alert" className="text-small text-fail">
            {failure.message}{' '}
            <span className="text-mute">
              {unreachable
                ? 'It was not added. Try again once the connection is back.'
                : 'It was not added.'}
            </span>
          </p>
        )}
        <div>
          <Button
            type="submit"
            variant="primary"
            icon="plus"
            loading={submitting}
            disabled={!canSubmit}
          >
            {pending.length > 1 ? `Add ${String(pending.length)} files` : 'Add to queue'}
          </Button>
        </div>
      </div>
    </form>
  )
}

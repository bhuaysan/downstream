import { useState } from 'react'

import { ApiError } from '../../api/client'
import { useCreateCategory, useUpdateCategory } from '../../api/settingsMutations'
import type { Category } from '../../api/types'
import { Badge } from '../../components/ui/Badge'
import { Button } from '../../components/ui/Button'
import { Field, Input } from '../../components/ui/Field'
import { Switch } from '../../components/ui/Switch'
import { useToast } from '../../components/ui/toastContext'
import {
  categoryInput,
  draftFromCategory,
  idGroup,
  parseIds,
  validateCategory,
} from './categoryForm'
import { DrawerShell } from './DrawerShell'
import { FormError } from './SettingsStates'
import { useShownErrors } from './useShownErrors'

interface Props {
  /** The category being edited, or null for a new one. */
  category: Category | null
  all: Category[]
  offline: boolean
  onDelete: (category: Category) => void
  onClose: () => void
}

export function CategoryDrawer({ category, all, offline, onDelete, onClose }: Props) {
  const toast = useToast()
  const [initial] = useState(() => draftFromCategory(category))
  const [draft, setDraft] = useState(initial)
  const [failure, setFailure] = useState<string | null>(null)
  const create = useCreateCategory()
  const update = useUpdateCategory()
  const errors = validateCategory(
    draft,
    all.filter((c) => c.id !== category?.id),
  )
  const shown = useShownErrors(errors)
  const dirty = JSON.stringify(draft) !== JSON.stringify(initial)
  const ids = parseIds(draft.ids)

  const submit = () => {
    if (!shown.submit()) {
      return
    }
    setFailure(null)
    const done = {
      onSuccess: () => {
        toast.show({ tone: 'success', title: `Saved ${draft.name.trim()}` })
        onClose()
      },
      onError: (e: Error) => {
        setFailure(e instanceof ApiError ? e.message : "Downstream didn't answer. Try again.")
      },
    }
    if (category) {
      update.mutate({ id: category.id, input: categoryInput(draft) }, done)
    } else {
      create.mutate(categoryInput(draft), done)
    }
  }

  return (
    <DrawerShell
      title={category ? `Edit ${category.name}` : 'Add a category'}
      dirty={dirty}
      offline={offline}
      onClose={onClose}
      footer={(close) => (
        <>
          {category && (
            <Button
              className="mr-auto"
              variant="danger"
              icon="trash"
              disabled={offline || category.isDefault}
              aria-describedby={category.isDefault ? 'default-delete-note' : undefined}
              onClick={() => {
                onDelete(category)
              }}
            >
              Delete
            </Button>
          )}
          <Button onClick={close}>Cancel</Button>
          <Button
            variant="primary"
            type="submit"
            form="category-form"
            loading={create.isPending || update.isPending}
            disabled={offline}
          >
            Save
          </Button>
        </>
      )}
    >
      <form
        id="category-form"
        noValidate
        className="flex flex-col gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          submit()
        }}
      >
        <FormError message={failure} />
        <Field
          label="Name"
          error={shown.error('name')}
          hint={category?.isDefault ? 'The Default category keeps its name.' : undefined}
        >
          {(f) => (
            <Input
              id={f.id}
              aria-invalid={f.invalid}
              aria-describedby={f.describedBy}
              value={draft.name}
              disabled={category?.isDefault}
              autoComplete="off"
              onChange={(e) => {
                setDraft({ ...draft, name: e.target.value })
              }}
              onBlur={() => {
                shown.touch('name')
              }}
            />
          )}
        </Field>
        <Field
          label="Folder"
          error={shown.error('folder')}
          hint="Inside the completed folder. Finished jobs of this category go here."
        >
          {(f) => (
            <Input
              id={f.id}
              mono
              aria-invalid={f.invalid}
              aria-describedby={f.describedBy}
              value={draft.folder}
              autoComplete="off"
              spellCheck={false}
              onChange={(e) => {
                setDraft({ ...draft, folder: e.target.value })
              }}
              onBlur={() => {
                shown.touch('folder')
              }}
            />
          )}
        </Field>
        <Field
          label="Indexer categories"
          error={shown.error('ids')}
          hint="Newznab category numbers, separated by commas. Releases in these categories land here."
        >
          {(f) => (
            <Input
              id={f.id}
              mono
              aria-invalid={f.invalid}
              aria-describedby={f.describedBy}
              value={draft.ids}
              placeholder="5000, 5030, 5040"
              autoComplete="off"
              spellCheck={false}
              onChange={(e) => {
                setDraft({ ...draft, ids: e.target.value })
              }}
              onBlur={() => {
                shown.touch('ids')
              }}
            />
          )}
        </Field>
        {ids.length > 0 && (
          <ul className="flex flex-wrap gap-1.5" aria-label="Mapped categories">
            {ids.map((id) => (
              <li key={id}>
                <Badge>
                  <span className="font-mono">{id}</span>
                  {idGroup(id) && <span className="ml-1">{idGroup(id)}</span>}
                </Badge>
              </li>
            ))}
          </ul>
        )}
        {category?.isDefault && (
          <p id="default-delete-note" className="text-xs text-muted">
            The Default category can't be deleted. Jobs from deleted categories move to it.
          </p>
        )}
        <Switch
          checked={draft.postProcess}
          onChange={(postProcess) => {
            setDraft({ ...draft, postProcess })
          }}
          label="Repair and unpack"
          description="Check jobs in this category with par2, repair them and unpack the archives. Off leaves the files as downloaded."
        />
      </form>
    </DrawerShell>
  )
}

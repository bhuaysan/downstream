import { useState } from 'react'

import { ApiError } from '../../api/client'
import { useCreateCategory, useUpdateCategory } from '../../api/settingsMutations'
import type { Category } from '../../api/types'
import { Button } from '../../components/ui/Button'
import { Checkbox } from '../../components/ui/Choice'
import { Field, Input } from '../../components/ui/Field'
import { useToast } from '../../components/ui/toastContext'
import {
  categoryInput,
  draftFromCategory,
  idGroup,
  parseIds,
  validateCategory,
} from './categoryForm'
import { EditorForm } from './EditorForm'
import { FieldGrid, GroupLabel } from './editorGrid'
import { span } from './editorSpans'
import { OfflineNote } from './OfflineNote'
import { SaveBar } from './SaveBar'
import { FormError } from './SettingsStates'
import type { InlineEditor } from './useInlineEditor'
import { useShownErrors } from './useShownErrors'

interface Props {
  /** The category being edited, or null for a new one. */
  category: Category | null
  offline: boolean
  editor: InlineEditor
  onDelete: (category: Category) => void
}

/** "5000 TV · 5030 TV": the ids as typed, each with its top-level group. */
function namedIds(ids: number[]): string {
  return ids.map((id) => [id, idGroup(id)].filter(Boolean).join(' ')).join(' · ')
}

export function CategoryEditor({ category, offline, editor, onDelete }: Props) {
  const toast = useToast()
  const [initial] = useState(() => draftFromCategory(category))
  const [draft, setDraft] = useState(initial)
  const [failure, setFailure] = useState<string | null>(null)
  const create = useCreateCategory()
  const update = useUpdateCategory()
  const errors = validateCategory(draft)
  const shown = useShownErrors(errors)
  const dirty = JSON.stringify(draft) !== JSON.stringify(initial)
  const ids = parseIds(draft.ids)
  const isDefault = category?.isDefault === true

  const submit = () => {
    if (offline || !shown.submit()) {
      return
    }
    setFailure(null)
    const done = {
      onSuccess: () => {
        toast.show({ tone: 'success', title: `Saved ${draft.name.trim()}` })
        editor.done()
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
    <EditorForm
      id={editor.editorId(category?.id ?? 'new')}
      label={category ? `Edit ${category.name}` : 'New category'}
      dirty={dirty}
      onDirtyChange={editor.setDirty}
      onClose={() => {
        editor.request(null)
      }}
      onSubmit={submit}
    >
      <FormError message={failure} />
      <FieldGrid>
        <div className={span.third}>
          <Field
            label="Name"
            error={shown.error('name')}
            hint={isDefault ? 'The Default category keeps its name.' : undefined}
          >
            {(f) => (
              <Input
                id={f.id}
                aria-invalid={f.invalid}
                aria-describedby={f.describedBy}
                value={draft.name}
                disabled={isDefault}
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
        </div>
        <div className={span.twoThirds}>
          <Field
            label="Folder"
            error={shown.error('folder')}
            hint="Inside the completed folder. Empty puts finished jobs straight into the completed folder."
          >
            {(f) => (
              <Input
                id={f.id}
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
        </div>
        <div className={span.twoThirds}>
          <Field
            label="Indexer categories"
            error={shown.error('ids')}
            hint={
              ids.length > 0
                ? namedIds(ids)
                : 'Newznab category numbers, separated by commas. Releases in these categories land here.'
            }
          >
            {(f) => (
              <Input
                id={f.id}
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
        </div>
        <div className={`${span.third} flex flex-col gap-1.5`}>
          <GroupLabel>Post-processing</GroupLabel>
          <Checkbox
            className="min-h-10"
            label="Repair and unpack"
            checked={draft.postProcess}
            onChange={(e) => {
              setDraft({ ...draft, postProcess: e.target.checked })
            }}
          />
        </div>
      </FieldGrid>
      {isDefault && (
        <p className="text-small text-mute">
          The Default category can&apos;t be deleted. Jobs from deleted categories move to it.
        </p>
      )}
      {offline && <OfflineNote />}
      <SaveBar
        dirty={dirty}
        saving={create.isPending || update.isPending}
        disabled={offline}
        saveWhenClean={category === null}
        saveLabel={category ? 'Save category' : 'Add category'}
        onDiscard={() => {
          setDraft(initial)
          setFailure(null)
        }}
        start={
          category &&
          !isDefault && (
            <Button
              variant="danger"
              disabled={offline}
              onClick={() => {
                onDelete(category)
              }}
            >
              Delete category
            </Button>
          )
        }
      />
    </EditorForm>
  )
}

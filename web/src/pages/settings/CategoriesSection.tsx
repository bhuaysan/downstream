import { Fragment, useState } from 'react'

import { useCategories } from '../../api/queries'
import { useDeleteCategory } from '../../api/settingsMutations'
import type { Category } from '../../api/types'
import { useConnection } from '../../api/useConnection'
import { State } from '../../components/ui/State'
import { Table, Td, Th, THead, Tr } from '../../components/ui/Table'
import { useToast } from '../../components/ui/toastContext'
import { idGroup } from './categoryForm'
import { CategoryEditor } from './CategoryEditor'
import { ConfirmDialog } from './ConfirmDialog'
import { AddButton, EditorRow, EditToggle } from './EditorRow'
import { NewItemHead } from './NewItemHead'
import { SectionError, SectionHead, SectionSkeleton } from './SettingsStates'
import { useInlineEditor } from './useInlineEditor'

const columns = 5

/** An empty folder puts finished jobs straight into the completed folder. */
const folderLabel = (c: Category): string => (c.folder === '' ? 'Completed folder' : `${c.folder}/`)

/** "TV" or "Movies, TV": the top-level groups of the mapped ids. */
function groups(ids: number[]): string {
  return [...new Set(ids.map(idGroup).filter(Boolean))].join(', ')
}

export function CategoriesSection() {
  const query = useCategories()
  const toast = useToast()
  const offline = useConnection() === 'offline'
  const remove = useDeleteCategory()
  const editor = useInlineEditor('categories')
  const [deleting, setDeleting] = useState<Category | null>(null)
  const categories = query.data ?? []
  const adding = editor.open === 'new'

  const confirmDelete = () => {
    const target = deleting
    setDeleting(null)
    if (!target) {
      return
    }
    remove.mutate(target.id, {
      onSuccess: () => {
        if (editor.open === target.id) {
          editor.done()
        }
        toast.show({ tone: 'success', title: `Deleted ${target.name}` })
      },
      onError: (e) => {
        toast.show({ tone: 'error', title: `Could not delete ${target.name}`, detail: e.message })
      },
    })
  }

  return (
    <section aria-labelledby="categories-h" className="max-w-[1088px]">
      <SectionHead
        id="categories-h"
        title="Categories"
        action={
          <AddButton editor={editor} disabled={offline || query.data === undefined}>
            Add category
          </AddButton>
        }
        lead="A grab picks its category from the indexer's category. Each category has its own folder under the completed folder."
      />
      {adding && (
        <>
          <NewItemHead
            label="New category"
            onClose={() => {
              editor.request(null)
            }}
          />
          <CategoryEditor
            key="new"
            category={null}
            offline={offline}
            editor={editor}
            onDelete={setDeleting}
          />
        </>
      )}
      {query.data === undefined ? (
        query.isError ? (
          <SectionError
            what="categories"
            message={query.error.message}
            onRetry={() => void query.refetch()}
          />
        ) : (
          <SectionSkeleton label="categories" />
        )
      ) : (
        <Table>
          <THead>
            <tr>
              <Th className="w-full pl-0">Category</Th>
              <Th className="max-[759px]:hidden">Folder</Th>
              <Th className="max-[1099px]:hidden">Indexer categories</Th>
              <Th className="max-[759px]:hidden">Post-processing</Th>
              <Th className="pr-0">
                <span className="sr-only">Actions</span>
              </Th>
            </tr>
          </THead>
          <tbody>
            {categories.map((c) => (
              <Fragment key={c.id}>
                <Tr className="hover:bg-transparent">
                  <Td wrap className="max-w-0 pl-0">
                    <span className="block truncate text-ink">{c.name}</span>
                    {c.isDefault && (
                      <span className="block text-small text-mute">
                        Always there; gets anything not matched
                      </span>
                    )}
                    <span className="block truncate text-small text-mute min-[760px]:hidden">
                      {folderLabel(c)} · {c.postProcess ? 'repair and unpack' : 'kept as downloaded'}
                    </span>
                  </Td>
                  <Td className="text-ink-2 max-[759px]:hidden">{folderLabel(c)}</Td>
                  <Td wrap className="min-w-52 text-ink-2 max-[1099px]:hidden">
                    {c.indexerCategories.length > 0 ? (
                      <>
                        {c.indexerCategories.join(', ')}
                        <span className="block text-small text-mute">
                          {groups(c.indexerCategories)}
                        </span>
                      </>
                    ) : (
                      <span className="text-mute">None</span>
                    )}
                  </Td>
                  <Td className="max-[759px]:hidden">
                    <State state={c.postProcess ? 'ok' : 'idle'}>
                      {c.postProcess ? 'Repair and unpack' : 'Kept as downloaded'}
                    </State>
                  </Td>
                  <Td className="pr-0 text-right">
                    <EditToggle editor={editor} id={c.id} name={c.name} />
                  </Td>
                </Tr>
                {editor.open === c.id && (
                  <EditorRow columns={columns}>
                    <CategoryEditor
                      category={c}
                      offline={offline}
                      editor={editor}
                      onDelete={setDeleting}
                    />
                  </EditorRow>
                )}
              </Fragment>
            ))}
          </tbody>
        </Table>
      )}
      {editor.dialogs}
      <ConfirmDialog
        open={deleting !== null && !offline}
        title={`Delete ${deleting?.name ?? 'this category'}?`}
        confirmLabel="Delete"
        danger
        onConfirm={confirmDelete}
        onCancel={() => {
          setDeleting(null)
        }}
      >
        Jobs in this category move to Default. Files already downloaded stay where they are.
      </ConfirmDialog>
    </section>
  )
}

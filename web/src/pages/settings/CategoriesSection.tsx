import { useState } from 'react'

import { useCategories } from '../../api/queries'
import { useDeleteCategory } from '../../api/settingsMutations'
import type { Category } from '../../api/types'
import { useConnection } from '../../api/useConnection'
import { Badge } from '../../components/ui/Badge'
import { Button } from '../../components/ui/Button'
import { Table, Td, Th, THead, Tr } from '../../components/ui/Table'
import { useToast } from '../../components/ui/toastContext'
import { CategoryDrawer } from './CategoryDrawer'
import { ConfirmDialog } from './ConfirmDialog'
import { RowActions } from './RowActions'
import { SectionError, SectionHeader, SectionSkeleton } from './SettingsStates'

type Editing = Category | 'new' | null

/** An empty folder puts finished jobs straight into the completed folder. */
const folderLabel = (c: Category): string => (c.folder === '' ? '(top level)' : c.folder)

export function CategoriesSection() {
  const query = useCategories()
  const toast = useToast()
  const offline = useConnection() === 'offline'
  const remove = useDeleteCategory()
  const [editing, setEditing] = useState<Editing>(null)
  const [deleting, setDeleting] = useState<Category | null>(null)
  const categories = query.data ?? []

  const confirmDelete = () => {
    const target = deleting
    setDeleting(null)
    if (!target) {
      return
    }
    remove.mutate(target.id, {
      onSuccess: () => {
        setEditing(null)
        toast.show({ tone: 'success', title: `Deleted ${target.name}` })
      },
      onError: (e) => {
        toast.show({ tone: 'error', title: `Could not delete ${target.name}`, detail: e.message })
      },
    })
  }

  return (
    <section className="flex flex-1 flex-col gap-4" aria-label="Categories">
      <SectionHeader
        title="Categories"
        description="A category picks the folder a finished job moves to and which indexer categories belong to it."
        actions={
          <Button
            variant="primary"
            icon="plus"
            disabled={offline || query.data === undefined}
            onClick={() => {
              setEditing('new')
            }}
          >
            Add category
          </Button>
        }
      />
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
        <Table className={offline ? 'opacity-60' : undefined}>
          <THead>
            <tr>
              <Th className="w-full">Name</Th>
              <Th className="hidden sm:table-cell">Folder</Th>
              <Th className="hidden md:table-cell">Indexer categories</Th>
              <Th className="hidden sm:table-cell">Repair and unpack</Th>
              <Th>
                <span className="sr-only">Actions</span>
              </Th>
            </tr>
          </THead>
          <tbody>
            {categories.map((c) => (
              <Tr key={c.id}>
                <Td wrap className="max-w-0 py-2">
                  <span className="flex items-center gap-2">
                    <button
                      type="button"
                      onClick={() => {
                        setEditing(c)
                      }}
                      className="truncate text-left font-medium hover:underline"
                    >
                      {c.name}
                    </button>
                    {c.isDefault && <Badge>Default</Badge>}
                  </span>
                  <p className="mt-0.5 truncate font-mono text-2xs text-muted sm:hidden">
                    {folderLabel(c)} · post-process {c.postProcess ? 'on' : 'off'}
                  </p>
                </Td>
                <Td mono muted className="hidden sm:table-cell">
                  {folderLabel(c)}
                </Td>
                <Td mono muted className="hidden md:table-cell">
                  {c.indexerCategories.length > 0 ? c.indexerCategories.join(', ') : 'None'}
                </Td>
                <Td className="hidden sm:table-cell">
                  <span className={c.postProcess ? undefined : 'text-muted'}>
                    {c.postProcess ? 'On' : 'Off'}
                  </span>
                </Td>
                <Td className="text-right">
                  <RowActions
                    label={`Actions for ${c.name}`}
                    disabled={offline}
                    items={[
                      {
                        label: 'Edit',
                        onSelect: () => {
                          setEditing(c)
                        },
                      },
                      ...(c.isDefault
                        ? []
                        : [
                            {
                              label: 'Delete…',
                              onSelect: () => {
                                setDeleting(c)
                              },
                            },
                          ]),
                    ]}
                  />
                </Td>
              </Tr>
            ))}
          </tbody>
        </Table>
      )}
      {editing !== null && (
        <CategoryDrawer
          key={editing === 'new' ? 'new' : editing.id}
          category={editing === 'new' ? null : editing}
          offline={offline}
          onDelete={setDeleting}
          onClose={() => {
            setEditing(null)
          }}
        />
      )}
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

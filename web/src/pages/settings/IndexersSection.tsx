import { useState } from 'react'

import { useIndexers } from '../../api/queries'
import { useDeleteIndexer, useTestIndexer } from '../../api/settingsMutations'
import type { Indexer } from '../../api/types'
import { useConnection } from '../../api/useConnection'
import { Button } from '../../components/ui/Button'
import { EmptyState } from '../../components/ui/EmptyState'
import { Icon } from '../../components/ui/Icon'
import { Table, Td, Th, THead, Tr } from '../../components/ui/Table'
import { useToast } from '../../components/ui/toastContext'
import { formatAge } from '../../lib/format'
import { ConfirmDialog } from './ConfirmDialog'
import { capsSummary, hostOf } from './indexerForm'
import { IndexerDrawer } from './IndexerDrawer'
import { RowActions } from './RowActions'
import { SectionError, SectionHeader, SectionSkeleton } from './SettingsStates'
import { StatusCell } from './StatusCell'

type Editing = Indexer | 'new' | null

const problems: Partial<Record<Indexer['status'], string>> = {
  'key-rejected': 'The API key was rejected.',
  unreachable: "Can't be reached. Searches skip it until it answers.",
}

export function IndexersSection() {
  const query = useIndexers()
  const toast = useToast()
  const offline = useConnection() === 'offline'
  const remove = useDeleteIndexer()
  const test = useTestIndexer()
  const [editing, setEditing] = useState<Editing>(null)
  const [deleting, setDeleting] = useState<Indexer | null>(null)
  const indexers = query.data ?? []

  const runTest = (indexer: Indexer) => {
    test.mutate(
      { id: indexer.id },
      {
        onSuccess: (r) => {
          toast.show(
            r.ok
              ? {
                  tone: 'success',
                  title: `${indexer.name} works`,
                  detail: r.caps ? `${r.message} ${capsSummary(r.caps)}.` : r.message,
                }
              : { tone: 'error', title: `${indexer.name} failed the test`, detail: r.message },
          )
        },
        onError: (e) => {
          toast.show({ tone: 'error', title: 'The test could not run', detail: e.message })
        },
      },
    )
  }

  const confirmDelete = () => {
    const target = deleting
    setDeleting(null)
    if (!target) {
      return
    }
    remove.mutate(target.id, {
      onSuccess: () => {
        toast.show({ tone: 'success', title: `Deleted ${target.name}` })
      },
      onError: (e) => {
        toast.show({ tone: 'error', title: `Could not delete ${target.name}`, detail: e.message })
      },
    })
  }

  const add = (
    <Button
      variant="primary"
      icon="plus"
      disabled={offline}
      onClick={() => {
        setEditing('new')
      }}
    >
      Add indexer
    </Button>
  )

  return (
    <section className="flex flex-1 flex-col gap-4" aria-label="Indexers">
      <SectionHeader
        title="Indexers"
        description="Search asks every enabled indexer at once. Each one needs its Newznab address and an API key."
        actions={indexers.length > 0 && add}
      />
      {query.data === undefined ? (
        query.isError ? (
          <SectionError
            what="indexers"
            message={query.error.message}
            onRetry={() => void query.refetch()}
          />
        ) : (
          <SectionSkeleton label="indexers" />
        )
      ) : indexers.length === 0 ? (
        <EmptyState icon="search" title="Add an indexer to search" actions={add}>
          Search looks for releases on your indexers, so it needs at least one. Without one you can
          still add NZB files by hand.
        </EmptyState>
      ) : (
        <Table className={offline ? 'opacity-60' : undefined}>
          <THead>
            <tr>
              <Th className="w-full">Name</Th>
              <Th className="hidden md:table-cell">Address</Th>
              <Th className="hidden sm:table-cell">Status</Th>
              <Th className="hidden lg:table-cell">Last search</Th>
              <Th>
                <span className="sr-only">Actions</span>
              </Th>
            </tr>
          </THead>
          <tbody>
            {indexers.map((i) => (
              <Tr key={i.id}>
                <Td wrap className="max-w-0 py-2">
                  <button
                    type="button"
                    onClick={() => {
                      setEditing(i)
                    }}
                    className={`block max-w-full truncate text-left font-medium hover:underline ${i.enabled ? '' : 'text-muted'}`}
                  >
                    {i.name}
                  </button>
                  <p className="mt-0.5 truncate font-mono text-2xs text-muted md:hidden">
                    {hostOf(i.url)}
                  </p>
                  {problems[i.status] && (
                    <p className="mt-0.5 flex items-start gap-1 text-xs text-danger">
                      <Icon name="alert" size={12} className="mt-0.5 shrink-0" />
                      <span>
                        {problems[i.status]}{' '}
                        {i.status === 'key-rejected' && (
                          <button
                            type="button"
                            onClick={() => {
                              setEditing(i)
                            }}
                            className="underline hover:text-fg"
                          >
                            Check the key
                          </button>
                        )}
                      </span>
                    </p>
                  )}
                  <p className="mt-1 text-xs sm:hidden">
                    <StatusCell status={i.status} />
                  </p>
                </Td>
                <Td mono muted className="hidden md:table-cell">
                  {hostOf(i.url)}
                </Td>
                <Td className="hidden sm:table-cell">
                  <StatusCell status={i.status} />
                </Td>
                <Td muted className="hidden lg:table-cell">
                  {i.lastSearchAt ? `${formatAge(i.lastSearchAt)} ago` : 'Never'}
                </Td>
                <Td className="text-right">
                  <RowActions
                    label={`Actions for ${i.name}`}
                    disabled={offline}
                    items={[
                      {
                        label: 'Edit',
                        onSelect: () => {
                          setEditing(i)
                        },
                      },
                      {
                        label: 'Test',
                        onSelect: () => {
                          runTest(i)
                        },
                      },
                      {
                        label: 'Delete…',
                        onSelect: () => {
                          setDeleting(i)
                        },
                      },
                    ]}
                  />
                </Td>
              </Tr>
            ))}
          </tbody>
        </Table>
      )}
      {editing !== null && (
        <IndexerDrawer
          key={editing === 'new' ? 'new' : editing.id}
          indexer={editing === 'new' ? null : editing}
          offline={offline}
          onClose={() => {
            setEditing(null)
          }}
        />
      )}
      <ConfirmDialog
        open={deleting !== null && !offline}
        title={`Delete ${deleting?.name ?? 'this indexer'}?`}
        confirmLabel="Delete"
        danger
        onConfirm={confirmDelete}
        onCancel={() => {
          setDeleting(null)
        }}
      >
        Searches stop using it. You can add it again with its address and API key.
      </ConfirmDialog>
    </section>
  )
}

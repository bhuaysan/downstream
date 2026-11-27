import { Fragment, useState } from 'react'

import { useIndexers } from '../../api/queries'
import { useDeleteIndexer } from '../../api/settingsMutations'
import type { Indexer } from '../../api/types'
import { useConnection } from '../../api/useConnection'
import { EmptyState } from '../../components/ui/EmptyState'
import { State } from '../../components/ui/State'
import { Table, Td, Th, THead, Tr } from '../../components/ui/Table'
import { useToast } from '../../components/ui/toastContext'
import { cn } from '../../lib/cn'
import { formatAge } from '../../lib/format'
import { ConfirmDialog } from './ConfirmDialog'
import { AddButton, EditorRow, EditToggle } from './EditorRow'
import { IndexerEditor } from './IndexerEditor'
import { hostOf } from './indexerForm'
import { NewItemHead } from './NewItemHead'
import { SectionError, SectionHead, SectionSkeleton } from './SettingsStates'
import { indexerStates } from './states'
import { useInlineEditor } from './useInlineEditor'

const columns = 4

export function IndexersSection() {
  const query = useIndexers()
  const toast = useToast()
  const offline = useConnection() === 'offline'
  const remove = useDeleteIndexer()
  const editor = useInlineEditor('indexers')
  const [deleting, setDeleting] = useState<Indexer | null>(null)
  const indexers = query.data ?? []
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

  const add = (
    <AddButton editor={editor} disabled={offline || query.data === undefined}>
      Add indexer
    </AddButton>
  )

  return (
    <section aria-labelledby="indexers-h" className="max-w-[1088px]">
      <SectionHead
        id="indexers-h"
        title="Indexers"
        action={indexers.length > 0 && add}
        lead="Search asks every indexer that is turned on at the same time. After you save a key, Downstream never shows it again."
      />
      {adding && (
        <>
          <NewItemHead
            label="New indexer"
            onClose={() => {
              editor.request(null)
            }}
          />
          <IndexerEditor
            key="new"
            indexer={null}
            offline={offline}
            editor={editor}
            onDelete={setDeleting}
          />
        </>
      )}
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
        !adding && (
          <EmptyState title="Add an indexer to search" actions={add}>
            Search looks for releases on your indexers, so it needs at least one. Without one you
            can still add NZB files by hand.
          </EmptyState>
        )
      ) : (
        <Table>
          <THead>
            <tr>
              <Th className="w-full pl-0">Indexer</Th>
              <Th className="max-[759px]:hidden">Status</Th>
              <Th className="max-[1099px]:hidden">Last search</Th>
              <Th className="pr-0">
                <span className="sr-only">Actions</span>
              </Th>
            </tr>
          </THead>
          <tbody>
            {indexers.map((i) => {
              const [word, state] = indexerStates[i.status]
              return (
                <Fragment key={i.id}>
                  <Tr className="hover:bg-transparent">
                    <Td wrap className="max-w-0 pl-0">
                      <span className={cn('block truncate', i.enabled ? 'text-ink' : 'text-mute')}>
                        {i.name}
                      </span>
                      <span className="block truncate text-small text-mute">{hostOf(i.url)}</span>
                      <State state={state} className="mt-1 min-[760px]:hidden">
                        {word}
                      </State>
                    </Td>
                    <Td className="max-[759px]:hidden">
                      <State state={state}>{word}</State>
                    </Td>
                    <Td className="text-ink-2 max-[1099px]:hidden">
                      {i.lastSearchAt ? `${formatAge(i.lastSearchAt)} ago` : 'Never'}
                    </Td>
                    <Td className="pr-0 text-right">
                      <EditToggle editor={editor} id={i.id} name={i.name} />
                    </Td>
                  </Tr>
                  {editor.open === i.id && (
                    <EditorRow columns={columns}>
                      <IndexerEditor
                        indexer={i}
                        offline={offline}
                        editor={editor}
                        onDelete={setDeleting}
                      />
                    </EditorRow>
                  )}
                </Fragment>
              )
            })}
          </tbody>
        </Table>
      )}
      {editor.dialogs}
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

import { Fragment, useEffect, useState, type KeyboardEvent } from 'react'

import { useServers } from '../../api/queries'
import { useDeleteServer } from '../../api/settingsMutations'
import type { Server } from '../../api/types'
import { useConnection } from '../../api/useConnection'
import { EmptyState } from '../../components/ui/EmptyState'
import { useToast } from '../../components/ui/toastContext'
import { ConfirmDialog } from './ConfirmDialog'
import { AddButton } from './EditorRow'
import { NewItemHead } from './NewItemHead'
import { ServerEditor } from './ServerEditor'
import { ServerRow, type ServerRowHandlers } from './ServerRow'
import { SectionError, SectionHead, SectionSkeleton } from './SettingsStates'
import { useInlineEditor } from './useInlineEditor'
import { useServerActions } from './useServerActions'

const interactive = 'button, input, a, select, textarea, label'

export function ServersSection() {
  const query = useServers()
  const toast = useToast()
  const offline = useConnection() === 'offline'
  const remove = useDeleteServer()
  const editor = useInlineEditor('servers')
  const [deleting, setDeleting] = useState<Server | null>(null)
  const [focusedId, setFocusedId] = useState<string | null>(null)

  const servers = [...(query.data ?? [])].sort((a, b) => a.priority - b.priority)
  const actions = useServerActions(servers)
  const index = Math.max(
    0,
    servers.findIndex((s) => s.id === focusedId),
  )
  const current = servers[index]
  const lastEnabled =
    deleting !== null && deleting.enabled && !servers.some((s) => s.enabled && s.id !== deleting.id)

  useEffect(() => {
    if (focusedId) {
      document.getElementById(`server-${focusedId}`)?.scrollIntoView({ block: 'nearest' })
    }
  }, [focusedId])

  const handlers: ServerRowHandlers = {
    onFocus: setFocusedId,
    onMove: (s, delta) => void actions.move(s, delta),
  }

  // j/k move between rows, Shift with an arrow changes the order, Enter or o
  // opens the editor, Delete asks to delete. Keys typed inside an editor or
  // on a button are left alone.
  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const onControl = e.target instanceof Element && e.target.closest(interactive) !== null
    const inEditor = e.target instanceof Element && e.target.closest('form') !== null
    if (!current || onControl || inEditor || e.ctrlKey || e.metaKey || e.altKey) {
      return
    }
    const step = (delta: number) => {
      const next = servers[Math.min(Math.max(index + delta, 0), servers.length - 1)]
      if (next) {
        setFocusedId(next.id)
      }
    }
    const arrow = e.key.startsWith('Arrow')
    if (e.key === 'j' || e.key === 'ArrowDown' || e.key === 'k' || e.key === 'ArrowUp') {
      e.preventDefault()
      const delta = e.key === 'j' || e.key === 'ArrowDown' ? 1 : -1
      if (e.shiftKey && arrow) {
        if (!offline) {
          void actions.move(current, delta)
        }
      } else {
        step(delta)
      }
    } else if (e.key === 'Enter' || e.key === 'o') {
      e.preventDefault()
      editor.toggle(current.id)
    } else if (e.key === 'Delete' && !offline) {
      e.preventDefault()
      setDeleting(current)
    }
  }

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

  const nextPriority =
    servers.length === 0 ? 0 : Math.max(...servers.map((s) => s.priority)) + 1
  const adding = editor.open === 'new'
  const addButton = (
    <AddButton editor={editor} disabled={offline || query.data === undefined}>
      Add server
    </AddButton>
  )

  return (
    <section aria-labelledby="servers-h" className="max-w-[1088px]">
      <SectionHead
        id="servers-h"
        title="Servers"
        action={servers.length > 0 && addButton}
        lead="Downstream tries servers by priority, lowest number first. An article the first server is missing comes from the next one, so a block account only pays for what the others lack."
      />
      {adding && (
        <>
          <NewItemHead
            label="New server"
            onClose={() => {
              editor.request(null)
            }}
          />
          <ServerEditor
            key="new"
            server={null}
            nextPriority={nextPriority}
            offline={offline}
            editor={editor}
            onDelete={setDeleting}
          />
        </>
      )}
      {query.data === undefined ? (
        query.isError ? (
          <SectionError
            what="servers"
            message={query.error.message}
            onRetry={() => void query.refetch()}
          />
        ) : (
          <SectionSkeleton label="servers" />
        )
      ) : servers.length === 0 ? (
        !adding && (
          <EmptyState title="Add your first server" actions={addButton}>
            Downstream needs a news server to download anything. Your provider shows the host name,
            port and login on its account page.
          </EmptyState>
        )
      ) : (
        <div
          tabIndex={0}
          role="group"
          aria-label="Servers in the order they are tried. j and k move, Shift with an arrow key changes the order, Enter edits, Delete removes."
          onKeyDown={onKeyDown}
          className="group rounded-control focus-visible:outline-offset-4"
        >
          {servers.map((server, i) => (
            <Fragment key={server.id}>
              <ServerRow
                server={server}
                first={i === 0}
                last={i === servers.length - 1}
                current={server.id === current?.id}
                disabled={offline}
                editor={editor}
                handlers={handlers}
              />
              {editor.open === server.id && (
                <ServerEditor
                  server={server}
                  nextPriority={nextPriority}
                  offline={offline}
                  editor={editor}
                  onDelete={setDeleting}
                />
              )}
            </Fragment>
          ))}
        </div>
      )}
      {editor.dialogs}
      <ConfirmDialog
        open={deleting !== null && !offline}
        title={`Delete ${deleting?.name ?? 'this server'}?`}
        confirmLabel="Delete"
        danger
        onConfirm={confirmDelete}
        onCancel={() => {
          setDeleting(null)
        }}
      >
        {lastEnabled
          ? 'This is your last server in use. Downloads stop until you add or turn on another one.'
          : 'Downloads use your other servers from now on. Articles already downloaded are kept.'}
      </ConfirmDialog>
    </section>
  )
}

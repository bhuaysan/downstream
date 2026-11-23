import { useState } from 'react'

import { useServers } from '../../api/queries'
import { useDeleteServer } from '../../api/settingsMutations'
import type { Server } from '../../api/types'
import { useConnection } from '../../api/useConnection'
import { Button } from '../../components/ui/Button'
import { EmptyState } from '../../components/ui/EmptyState'
import { useToast } from '../../components/ui/toastContext'
import { ConfirmDialog } from './ConfirmDialog'
import { ServerDrawer } from './ServerDrawer'
import type { ServerRowHandlers } from './ServerRow'
import { ServerTable } from './ServerTable'
import { SectionError, SectionHeader, SectionSkeleton } from './SettingsStates'
import { useServerActions } from './useServerActions'

/** The server being edited: a saved one, or "new". */
type Editing = Server | 'new' | null

export function ServersSection() {
  const query = useServers()
  const toast = useToast()
  const offline = useConnection() === 'offline'
  const remove = useDeleteServer()
  const [editing, setEditing] = useState<Editing>(null)
  const [deleting, setDeleting] = useState<Server | null>(null)
  const [focusedId, setFocusedId] = useState<string | null>(null)

  const servers = [...(query.data ?? [])].sort((a, b) => a.priority - b.priority)
  const actions = useServerActions(servers)

  const handlers: ServerRowHandlers = {
    onFocus: setFocusedId,
    onEdit: setEditing,
    onTest: (s) => void actions.runTest(s),
    onMove: (s, delta) => void actions.move(s, delta),
    onDelete: setDeleting,
  }
  const lastEnabled =
    deleting !== null && deleting.enabled && !servers.some((s) => s.enabled && s.id !== deleting.id)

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

  return (
    <section className="flex flex-1 flex-col gap-4" aria-label="Servers">
      <SectionHeader
        title="Servers"
        description="Downloads try the server with the lowest number first and fall back to the next one when an article is missing."
        actions={
          servers.length > 0 && (
            <Button
              variant="primary"
              icon="plus"
              disabled={offline}
              onClick={() => {
                setEditing('new')
              }}
            >
              Add server
            </Button>
          )
        }
      />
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
        <EmptyState
          icon="folder"
          title="Add your first server"
          actions={
            <Button
              variant="primary"
              icon="plus"
              disabled={offline}
              onClick={() => {
                setEditing('new')
              }}
            >
              Add server
            </Button>
          }
        >
          Downstream needs a news server to download anything. Your provider shows the host name,
          port and login in its account page.
        </EmptyState>
      ) : (
        <div className={offline ? 'opacity-60' : undefined}>
          <ServerTable
            servers={servers}
            focusedId={focusedId}
            disabled={offline}
            handlers={handlers}
          />
        </div>
      )}
      {editing !== null && (
        <ServerDrawer
          key={editing === 'new' ? 'new' : editing.id}
          server={editing === 'new' ? null : editing}
          nextPriority={servers.length === 0 ? 0 : Math.max(...servers.map((s) => s.priority)) + 1}
          first={servers.length === 0}
          offline={offline}
          onClose={() => {
            setEditing(null)
          }}
        />
      )}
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
          ? 'This is your last enabled server. Downloads stop until you add or enable another one.'
          : 'Downloads use your other servers from now on. Articles already downloaded are kept.'}
      </ConfirmDialog>
    </section>
  )
}

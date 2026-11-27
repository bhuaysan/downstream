import { Link } from '@tanstack/react-router'
import { useState, type ReactNode } from 'react'

import { useCategories, useSabnzbdSettings } from '../../api/queries'
import { useRegenerateSabnzbdKey } from '../../api/settingsMutations'
import { useConnection } from '../../api/useConnection'
import { Button } from '../../components/ui/Button'
import { useToast } from '../../components/ui/toastContext'
import { ConfirmDialog } from './ConfirmDialog'
import { SectionError, SectionHeader, SectionSkeleton } from './SettingsStates'

/** The port the apps need: the one in the address bar, or the scheme's default. */
function pagePort(loc: Location): string {
  return loc.port !== '' ? loc.port : loc.protocol === 'https:' ? '443' : '80'
}

function Row(props: { label: string; children: ReactNode; action?: ReactNode }) {
  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-1.5 px-4 py-3">
      <dt className="w-28 shrink-0 text-small text-mute">{props.label}</dt>
      <dd className="min-w-0 flex-1 text-small">{props.children}</dd>
      {props.action}
    </div>
  )
}

function Mono({ children }: { children: ReactNode }) {
  return <code className="text-small break-all">{children}</code>
}

function useCopy() {
  const toast = useToast()
  return (text: string, what: string) => {
    const failed = () => {
      toast.show({
        tone: 'error',
        title: `Could not copy the ${what}`,
        detail: 'Select it and copy it by hand.',
      })
    }
    // The clipboard API only exists on HTTPS or localhost.
    if (!window.isSecureContext) {
      failed()
      return
    }
    navigator.clipboard.writeText(text).then(() => {
      toast.show({
        tone: 'success',
        title: `${what[0]?.toUpperCase() ?? ''}${what.slice(1)} copied`,
      })
    }, failed)
  }
}

function CategoryNames() {
  const query = useCategories()
  const names = (query.data ?? []).map((c) => (c.isDefault ? '*' : c.name.toLowerCase()))
  return (
    <>
      {query.isError && names.length === 0 ? (
        <SectionError
          what="categories"
          message={query.error.message}
          onRetry={() => void query.refetch()}
        />
      ) : names.length > 0 ? (
        <span className="flex flex-wrap gap-x-3 gap-y-1">
          {names.map((n) => (
            <Mono key={n}>{n}</Mono>
          ))}
        </span>
      ) : (
        <span className="text-mute">Loading</span>
      )}
      <p className="mt-1.5 text-label text-mute">
        Type the category exactly like this in the app. <Mono>*</Mono> is the Default category. A
        category the app uses must exist here, so add one such as <Mono>tv</Mono> or{' '}
        <Mono>movies</Mono> under{' '}
        <Link
          to="/settings/$section"
          params={{ section: 'categories' }}
          className="text-frost hover:underline"
        >
          Categories
        </Link>
        .
      </p>
    </>
  )
}

export function AppsSection() {
  const query = useSabnzbdSettings()
  const regenerate = useRegenerateSabnzbdKey()
  const toast = useToast()
  const copy = useCopy()
  const offline = useConnection() === 'offline'
  const [confirming, setConfirming] = useState(false)
  const secure = window.location.protocol === 'https:'

  const confirm = () => {
    setConfirming(false)
    regenerate.mutate(undefined, {
      onSuccess: () => {
        toast.show({ tone: 'success', title: 'New key created' })
      },
      onError: (e) => {
        toast.show({ tone: 'error', title: 'Could not create a new key', detail: e.message })
      },
    })
  }

  return (
    <section className="flex flex-1 flex-col gap-4" aria-label="Apps">
      <SectionHeader
        title="Sonarr, Radarr and more"
        description="Sonarr, Radarr, Lidarr and Prowlarr can send releases to Downstream. Add Downstream there as a download client of type SABnzbd, with these values."
      />
      {query.data === undefined ? (
        query.isError ? (
          <SectionError
            what="SABnzbd key"
            message={query.error.message}
            onRetry={() => void query.refetch()}
          />
        ) : (
          <SectionSkeleton label="connection details" />
        )
      ) : (
        <>
          <dl className="divide-y divide-hair rounded-surface border border-hair">
            <Row label="Host">
              <Mono>{window.location.hostname}</Mono>
            </Row>
            <Row label="Port">
              <Mono>{pagePort(window.location)}</Mono>
            </Row>
            <Row label="Use SSL">{secure ? 'On' : 'Off'}</Row>
            <Row label="URL Base">Leave empty</Row>
            <Row
              label="API Key"
              action={
                <Button
                  size="sm"
                  icon="copy"
                  onClick={() => {
                    copy(query.data.apiKey, 'key')
                  }}
                >
                  Copy
                </Button>
              }
            >
              <Mono>{query.data.apiKey}</Mono>
            </Row>
            <Row label="Category">
              <CategoryNames />
            </Row>
          </dl>
          <p className="max-w-[60ch] text-small text-mute">
            Downstream&apos;s main API key does not work in these apps. This key only opens the
            SABnzbd API and nothing else.
          </p>
          <div>
            <Button
              variant="danger"
              icon="retry"
              disabled={offline}
              loading={regenerate.isPending}
              onClick={() => {
                setConfirming(true)
              }}
            >
              Generate new key
            </Button>
          </div>
        </>
      )}
      <ConfirmDialog
        open={confirming}
        title="Generate a new key?"
        confirmLabel="Generate new key"
        danger
        onConfirm={confirm}
        onCancel={() => {
          setConfirming(false)
        }}
      >
        The current key stops working at once. Every connected app needs the new key before it can
        send or read downloads again.
      </ConfirmDialog>
    </section>
  )
}

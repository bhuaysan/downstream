import { Link } from '@tanstack/react-router'
import { useState, type ReactNode } from 'react'

import { useCategories, useSabnzbdSettings } from '../../api/queries'
import { useRegenerateSabnzbdKey } from '../../api/settingsMutations'
import { useConnection } from '../../api/useConnection'
import { Button } from '../../components/ui/Button'
import { useToast } from '../../components/ui/toastContext'
import { ConfirmDialog } from './ConfirmDialog'
import { SectionError, SectionHead, SectionSkeleton } from './SettingsStates'

/** The port the apps need: the one in the address bar, or the scheme's default. */
function pagePort(loc: Location): string {
  return loc.port !== '' ? loc.port : loc.protocol === 'https:' ? '443' : '80'
}

// One value per row, as the apps ask for it: label, value, copy.
function Row(props: { label: string; children: ReactNode; action?: ReactNode }) {
  return (
    <div className="grid min-h-14 grid-cols-[120px_minmax(0,1fr)_auto] items-center gap-x-4 border-t border-rise py-2 max-[759px]:grid-cols-[minmax(0,1fr)_auto] max-[759px]:gap-y-0.5">
      <dt className="text-small text-mute max-[759px]:col-span-2">{props.label}</dt>
      <dd className="min-w-0 text-ink-2">{props.children}</dd>
      {props.action ?? <span />}
    </div>
  )
}

/** A value to type into the app exactly as shown. */
function Value({ children }: { children: ReactNode }) {
  return <span className="break-all text-ink">{children}</span>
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
            <Value key={n}>{n}</Value>
          ))}
        </span>
      ) : (
        <span className="text-mute">Loading</span>
      )}
      <p className="mt-1 text-small text-mute">
        Type the category exactly like this in the app. <Value>*</Value> is the Default category. A
        category the app uses must exist here, so add one such as <Value>tv</Value> or{' '}
        <Value>movies</Value> under{' '}
        <Link
          to="/settings/$section"
          params={{ section: 'categories' }}
          className="text-ink underline decoration-mute underline-offset-3 hover:decoration-current"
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
    <section aria-labelledby="apps-h" className="max-w-[1088px]">
      <SectionHead
        id="apps-h"
        title="Apps"
        lead="Sonarr, Radarr, Lidarr and Prowlarr can send releases to Downstream. Add Downstream there as a download client of type SABnzbd, with these values."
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
          <dl className="max-w-[760px]">
            <Row label="Host">
              <Value>{window.location.hostname}</Value>
            </Row>
            <Row label="Port">
              <Value>{pagePort(window.location)}</Value>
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
              <Value>{query.data.apiKey}</Value>
            </Row>
            <Row label="Category">
              <CategoryNames />
            </Row>
          </dl>
          <p className="mt-4 max-w-[72ch] text-small text-mute">
            Downstream&apos;s main API key does not work in these apps. This key only opens the
            SABnzbd API and nothing else.
          </p>
          <div className="mt-4">
            <Button
              variant="danger"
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

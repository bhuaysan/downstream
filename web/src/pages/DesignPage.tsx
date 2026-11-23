import { useState, type ReactNode } from 'react'

import { SpeedSparkline } from '../components/SpeedSparkline'
import { ThemeToggle } from '../components/ThemeToggle'
import { Badge, StatusDot } from '../components/ui/Badge'
import { Button } from '../components/ui/Button'
import { Dialog } from '../components/ui/Dialog'
import { EmptyState } from '../components/ui/EmptyState'
import { Field, Input, Select } from '../components/ui/Field'
import { Kbd } from '../components/ui/Kbd'
import { ProgressBar } from '../components/ui/ProgressBar'
import { Skeleton } from '../components/ui/Skeleton'
import { Switch } from '../components/ui/Switch'
import { Table, Td, Th, THead, Tr } from '../components/ui/Table'
import { useToast } from '../components/ui/toastContext'
import { SpeedPanel } from './queue/SpeedPanel'

// Development-only gallery of the base components, in both themes.
// Not linked from the navigation; open /design in `pnpm dev`.

const MiB = 1024 * 1024
// A minute of fake speed: a ramp up, a steady run, and a dip.
const speedDemo = Array.from({ length: 60 }, (_, i) =>
  Math.round((i < 6 ? i * 6 : i > 40 && i < 46 ? 12 : 34 + ((i * 7) % 5)) * MiB),
)

const results = [
  {
    name: 'The.Expanse.S02E01.Safe.1080p.BluRay.x264-ROVERS',
    tags: ['1080p', 'BluRay'],
    size: '3.21 GB',
    age: '2431d',
    seen: 3,
  },
  {
    name: 'The.Expanse.S02E01.1080p.AMZN.WEB-DL.DDP5.1.H.264-NTb',
    tags: ['1080p', 'WEB-DL'],
    size: '2.74 GB',
    age: '1802d',
    seen: 2,
  },
  {
    name: 'The.Expanse.S02E02.Doors.and.Corners.1080p.BluRay.x264-ROVERS',
    tags: ['1080p', 'BluRay'],
    size: '3.19 GB',
    age: '2431d',
    seen: 3,
  },
  {
    name: 'The.Expanse.S02E04.Godspeed.1080p.BluRay.DTS.x264-DEMAND',
    tags: ['1080p', 'BluRay', 'DTS'],
    size: '4.48 GB',
    age: '2190d',
    seen: 1,
  },
]

export function DesignPage() {
  const toast = useToast()
  const [dialogOpen, setDialogOpen] = useState(false)
  const [drawerOpen, setDrawerOpen] = useState(false)
  const [tls, setTls] = useState(true)
  const [paused, setPaused] = useState(false)
  const [selected, setSelected] = useState(0)

  return (
    <div className="mx-auto flex max-w-5xl flex-col gap-10 pb-16">
      <header className="flex items-center justify-between gap-4">
        <div>
          <h1 className="text-xl font-semibold tracking-tight">Components</h1>
          <p className="mt-1 text-sm text-muted">
            Base components on the Graphite tokens. Switch the theme to check both.
          </p>
        </div>
        <ThemeToggle />
      </header>

      <Section title="Buttons and keycaps">
        <div className="flex flex-wrap items-center gap-2">
          <Button variant="primary" icon="search" shortcut="⏎">
            Grab
          </Button>
          <Button icon="pause" shortcut="p">
            Pause all
          </Button>
          <Button icon="plus" shortcut="a">
            Add NZB
          </Button>
          <Button variant="ghost" icon="retry">
            Retry
          </Button>
          <Button variant="danger" icon="trash">
            Delete
          </Button>
          <Button variant="primary" loading>
            Testing
          </Button>
          <Button disabled>Disabled</Button>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button size="sm" variant="primary">
            Grab
          </Button>
          <Button size="sm">Move to top</Button>
          <Button size="sm" variant="ghost" icon="chevronDown" aria-label="More" />
        </div>
        <p className="flex items-center gap-2 text-sm text-muted">
          Press <Kbd>/</Kbd> to search, <Kbd>g</Kbd> <Kbd>q</Kbd> for the queue, <Kbd>?</Kbd> for
          all shortcuts.
        </p>
      </Section>

      <Section title="Fields">
        <div className="grid gap-5 sm:grid-cols-2">
          <Field label="Host" hint="The news server's address, without a port.">
            {({ id, describedBy }) => (
              <Input id={id} aria-describedby={describedBy} defaultValue="news.eweka.nl" mono />
            )}
          </Field>
          <Field label="Port" error="Port must be between 1 and 65535.">
            {({ id, describedBy, invalid }) => (
              <Input
                id={id}
                aria-describedby={describedBy}
                aria-invalid={invalid}
                defaultValue="70000"
                mono
              />
            )}
          </Field>
          <Field label="Category">
            {({ id }) => (
              <Select id={id} defaultValue="tv">
                <option value="default">Default</option>
                <option value="tv">TV</option>
                <option value="movies">Movies</option>
              </Select>
            )}
          </Field>
          <Field label="API key" hint="Paste a full indexer URL and the key is split out for you.">
            {({ id, describedBy }) => (
              <Input id={id} aria-describedby={describedBy} placeholder="Paste key or URL" mono />
            )}
          </Field>
        </div>
        <div className="flex max-w-md flex-col gap-4">
          <Switch
            label="Use TLS"
            description="Encrypts the connection. Port 563 is the usual TLS port."
            checked={tls}
            onChange={setTls}
          />
          <Switch label="Add paused" checked={paused} onChange={setPaused} />
        </div>
      </Section>

      <Section title="Badges, status and progress">
        <div className="flex flex-wrap items-center gap-2">
          <Badge>1080p</Badge>
          <Badge>BluRay</Badge>
          <Badge tone="accent">Downloaded</Badge>
          <Badge tone="info">Downloading</Badge>
          <Badge tone="warn">Repairing</Badge>
          <Badge tone="ok">Completed</Badge>
          <Badge tone="danger">Failed</Badge>
        </div>
        <div className="flex flex-wrap items-center gap-5 text-sm">
          <span className="flex items-center gap-2">
            <StatusDot state="ok" />
            altitude 38
          </span>
          <span className="flex items-center gap-2">
            <StatusDot state="waiting" />
            nordlicht searching
          </span>
          <span className="flex items-center gap-2 text-danger">
            <StatusDot state="failed" />
            brackwater timed out
          </span>
          <span className="flex items-center gap-2 text-muted">
            <StatusDot state="idle" />
            kestrel disabled
          </span>
        </div>
        <div className="grid max-w-xl gap-3">
          <Progress label="Downloading" value={0.74} tone="info" note="74% · 38.4 MB/s" />
          <Progress label="Repairing" value={0.34} tone="warn" note="34%" />
          <Progress label="Completed" value={1} tone="ok" note="done" />
          <Progress label="Verifying" tone="muted" note="checking files" />
        </div>
      </Section>

      <Section title="Speed chart">
        <SpeedPanel samples={speedDemo} speed={speedDemo[59] ?? 0} limit={null} paused={false} />
        <SpeedPanel
          samples={speedDemo.map((v) => Math.min(v, 20 * MiB))}
          speed={20 * MiB}
          limit={20 * MiB}
          paused={false}
        />
        <SpeedPanel
          samples={[...speedDemo.slice(10), ...Array<number>(10).fill(0)]}
          speed={0}
          limit={null}
          paused
        />
        <SpeedPanel samples={Array<number>(60).fill(0)} speed={0} limit={null} paused={false} />
        <div className="flex items-center gap-2 font-mono text-xs text-muted">
          ↓ 36.2 MB/s
          <SpeedSparkline samples={speedDemo} limit={null} />
        </div>
      </Section>

      <Section title="Table">
        <Table>
          <THead>
            <tr>
              <Th>Release</Th>
              <Th>Tags</Th>
              <Th sort="descending" onSort={() => undefined}>
                Size
              </Th>
              <Th>Age</Th>
              <Th>Seen at</Th>
              <Th>
                <span className="sr-only">Actions</span>
              </Th>
            </tr>
          </THead>
          <tbody>
            {results.map((r, i) => (
              <Tr
                key={r.name}
                selected={i === selected}
                onClick={() => {
                  setSelected(i)
                }}
              >
                <Td mono className="max-w-[28rem] truncate">
                  {r.name}
                </Td>
                <Td>
                  <span className="flex gap-1">
                    {r.tags.map((t) => (
                      <Badge key={t}>{t}</Badge>
                    ))}
                  </span>
                </Td>
                <Td mono muted>
                  {r.size}
                </Td>
                <Td mono muted>
                  {r.age}
                </Td>
                <Td mono muted>
                  {r.seen}/4
                </Td>
                <Td className="text-right">
                  {i === selected ? (
                    <span className="inline-flex items-center gap-1.5 text-xs text-fg">
                      grab <Kbd>⏎</Kbd>
                    </span>
                  ) : i === 1 ? (
                    <span className="text-xs text-accent">Queued</span>
                  ) : null}
                </Td>
              </Tr>
            ))}
          </tbody>
        </Table>
        <div
          className="flex flex-col gap-2 rounded-lg border border-line p-3"
          aria-label="Loading results"
        >
          {[0, 1, 2].map((i) => (
            <div key={i} className="flex items-center gap-4">
              <Skeleton className="h-3.5 flex-1" />
              <Skeleton className="h-3.5 w-24" />
              <Skeleton className="h-3.5 w-16" />
            </div>
          ))}
        </div>
      </Section>

      <Section title="Empty state">
        <EmptyState
          icon="upload"
          title="The queue is empty"
          actions={
            <>
              <Button icon="plus" shortcut="a">
                Add NZB
              </Button>
              <Button variant="ghost" icon="search" shortcut="/">
                Search
              </Button>
            </>
          }
        >
          Drop NZB files here, paste a link, or search for something.
        </EmptyState>
      </Section>

      <Section title="Toasts, dialog and drawer">
        <div className="flex flex-wrap gap-2">
          <Button
            onClick={() => {
              toast.show({
                tone: 'success',
                title: 'Queued The.Expanse.S02E01.Safe.1080p.BluRay.x264-ROVERS',
                action: { label: 'Show in queue', onClick: () => undefined },
              })
            }}
          >
            Success toast
          </Button>
          <Button
            onClick={() => {
              toast.show({
                tone: 'error',
                title: 'Grab failed',
                detail: 'Kestrel returned an error page instead of an NZB.',
                action: { label: 'Try another source', onClick: () => undefined },
              })
            }}
          >
            Error toast
          </Button>
          <Button
            onClick={() => {
              setDialogOpen(true)
            }}
          >
            Open dialog
          </Button>
          <Button
            onClick={() => {
              setDrawerOpen(true)
            }}
          >
            Open drawer
          </Button>
        </div>
      </Section>

      <Dialog
        open={dialogOpen}
        onClose={() => {
          setDialogOpen(false)
        }}
        title="Delete 3 jobs?"
        footer={
          <>
            <Button
              variant="ghost"
              onClick={() => {
                setDialogOpen(false)
              }}
            >
              Cancel
            </Button>
            <Button
              variant="danger"
              icon="trash"
              onClick={() => {
                setDialogOpen(false)
              }}
            >
              Delete jobs
            </Button>
          </>
        }
      >
        <p className="text-sm text-muted">
          The jobs leave the queue. Files already downloaded stay on disk unless you tick the box
          below.
        </p>
      </Dialog>

      <Dialog
        variant="drawer"
        open={drawerOpen}
        onClose={() => {
          setDrawerOpen(false)
        }}
        title="The.Expanse.S02E01.1080p.AMZN.WEB-DL-NTb"
      >
        <dl className="grid grid-cols-[8rem_1fr] gap-y-2 text-sm">
          <dt className="text-muted">State</dt>
          <dd>
            <Badge tone="info">Downloading</Badge>
          </dd>
          <dt className="text-muted">Progress</dt>
          <dd className="font-mono text-xs">2.03 of 2.74 GB · 74%</dd>
          <dt className="text-muted">Servers</dt>
          <dd className="font-mono text-xs">eweka 18,204 · blocknews 312</dd>
          <dt className="text-muted">Missing</dt>
          <dd className="font-mono text-xs">0 articles</dd>
        </dl>
      </Dialog>
    </div>
  )
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-4">
      <h2 className="border-b border-line pb-2 text-md font-medium">{title}</h2>
      {children}
    </section>
  )
}

function Progress({
  label,
  value,
  tone,
  note,
}: {
  label: string
  value?: number
  tone: 'info' | 'warn' | 'ok' | 'muted'
  note: string
}) {
  return (
    <div className="grid grid-cols-[7rem_1fr_9rem] items-center gap-3 text-sm">
      <span className="text-muted">{label}</span>
      <ProgressBar label={label} value={value} tone={tone} />
      <span className="font-mono text-xs text-muted">{note}</span>
    </div>
  )
}

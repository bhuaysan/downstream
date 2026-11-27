import { useState, type ReactNode } from 'react'

import { ThemeToggle } from '../components/ThemeToggle'
import { Badge } from '../components/ui/Badge'
import { Button } from '../components/ui/Button'
import { Chip } from '../components/ui/Chip'
import { Checkbox, Radio } from '../components/ui/Choice'
import { Dialog } from '../components/ui/Dialog'
import { EmptyState } from '../components/ui/EmptyState'
import { Field, Input, Select } from '../components/ui/Field'
import { Kbd } from '../components/ui/Kbd'
import { Notice } from '../components/ui/Notice'
import { ProgressBar } from '../components/ui/ProgressBar'
import { Skeleton } from '../components/ui/Skeleton'
import { State, type StateKind } from '../components/ui/State'
import { Switch } from '../components/ui/Switch'
import { Table, Td, Th, THead, Tr } from '../components/ui/Table'
import { useToast } from '../components/ui/toastContext'
import { breakName } from '../lib/breakName'

// Development-only gallery of the Fjordkarte tokens and base components.
// Not linked from the navigation; open /design in `pnpm dev`.

// Both themes side by side. Keep these in step with the variables in index.css.
const colours: { token: string; role: string; fjord: string; papier: string }[] = [
  { token: 'deep', role: 'Top bar, sunken fields', fjord: '#1c222b', papier: '#ebe6dc' },
  { token: 'page', role: 'Page', fjord: '#252c37', papier: '#f8f6f1' },
  { token: 'rise', role: 'Raised: hover, selection, notices', fjord: '#303a48', papier: '#e9e4d9' },
  { token: 'hair', role: 'Hairline, band track', fjord: '#3b4657', papier: '#d3cbbc' },
  { token: 'edge', role: 'Field and switch edge (3:1)', fjord: '#798496', papier: '#777b80' },
  { token: 'ink', role: 'Names, headings', fjord: '#eef1f5', papier: '#1e2329' },
  { token: 'ink-2', role: 'Body text', fjord: '#d3dae4', papier: '#353c45' },
  { token: 'mute', role: 'Secondary text, labels', fjord: '#a3aec0', papier: '#5f6772' },
  { token: 'frost', role: 'Running now, the primary button', fjord: '#86c3d4', papier: '#2c6c8c' },
  { token: 'on-frost', role: 'Text on the primary button', fjord: '#1c222b', papier: '#f8f6f1' },
  { token: 'mid', role: 'Band, middle step', fjord: '#7499bd', papier: '#5a8fab' },
  { token: 'far', role: 'Band, first step', fjord: '#557aa3', papier: '#8fb4c7' },
  { token: 'done', role: 'State: done', fjord: '#9fc79a', papier: '#376f41' },
  { token: 'wait', role: 'State: waiting, paused', fjord: '#e6c384', papier: '#7f5c12' },
  { token: 'fail', role: 'State: failed, errors', fjord: '#e88f8a', papier: '#b23f3a' },
]

const theme = (name: 'fjord' | 'papier', token: string) =>
  colours.find((c) => c.token === token)?.[name] ?? '#000000'

// WCAG 2.x relative luminance and contrast ratio.
function luminance(hex: string) {
  const channels = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255)
  const [r = 0, g = 0, b = 0] = channels.map((v) =>
    v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4,
  )
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}

function contrast(a: string, b: string) {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x)
  return ((hi ?? 0) + 0.05) / ((lo ?? 0) + 0.05)
}

// Text (4.5:1) and non-text (3:1) pairs the components rely on.
const pairs: { fg: string; bg: string; min: number }[] = [
  ...['ink', 'ink-2', 'mute', 'done', 'wait', 'fail'].flatMap((fg) =>
    ['deep', 'page', 'rise'].map((bg) => ({ fg, bg, min: 4.5 })),
  ),
  { fg: 'on-frost', bg: 'frost', min: 4.5 },
  { fg: 'ink-2', bg: 'hair', min: 4.5 },
  { fg: 'frost', bg: 'hair', min: 3 },
  { fg: 'mid', bg: 'hair', min: 3 },
  { fg: 'edge', bg: 'page', min: 3 },
  { fg: 'edge', bg: 'rise', min: 3 },
]

const sizes = [
  { cls: 'text-query', name: 'query', px: '26', sample: 'expanse s02 res:1080p -hevc' },
  { cls: 'text-title', name: 'title', px: '18', sample: 'Every indexer answered' },
  {
    cls: 'text-body',
    name: 'body',
    px: '15',
    sample: 'The.Expanse.S02E01.Safe.1080p.BluRay.x264-ROVERS',
  },
  { cls: 'text-small', name: 'small', px: '13.5', sample: '3.21 GB · 2431 days · 3 indexers' },
  { cls: 'text-label', name: 'label', px: '12.5', sample: 'Resolution' },
]

const states: { state: StateKind; word: string }[] = [
  { state: 'running', word: 'Downloading' },
  { state: 'ok', word: 'Completed' },
  { state: 'waiting', word: 'Queued' },
  { state: 'paused', word: 'Paused' },
  { state: 'failed', word: 'Failed' },
  { state: 'idle', word: 'Disabled' },
]

const results = [
  {
    name: 'The.Expanse.S02E01.Safe.1080p.BluRay.x264-ROVERS',
    attrs: '1080p · BluRay · x264',
    size: '3.21 GB',
    age: '2431 d',
    sources: 'altitude, kestrel, quill',
  },
  {
    name: 'The.Expanse.S02E01.1080p.AMZN.WEB-DL.DDP5.1.H.264-NTb',
    attrs: '1080p · WEB-DL · H.264',
    size: '2.74 GB',
    age: '1802 d',
    sources: 'altitude, quill',
  },
  {
    name: 'The.Expanse.S02E02.Doors.and.Corners.1080p.BluRay.x264-ROVERS',
    attrs: '1080p · BluRay · x264',
    size: '3.19 GB',
    age: '2431 d',
    sources: 'kestrel',
  },
]

export function DesignPage() {
  const toast = useToast()
  const [open, setOpen] = useState<'dialog' | 'drawer' | 'sheet' | null>(null)
  const [tls, setTls] = useState(true)
  const [paused, setPaused] = useState(false)
  const [selected, setSelected] = useState(0)
  const [status, setStatus] = useState('all')
  const [moved, setMoved] = useState(false)
  const close = () => {
    setOpen(null)
  }

  return (
    <div className="mx-auto flex max-w-[1088px] flex-col gap-12 px-4 pt-6 pb-(--shell-bottom) md:px-8">
      <header className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h1 className="text-query">Fjordkarte</h1>
          <p className="mt-1 max-w-[68ch] text-small text-mute">
            Tokens and base components. Dark Fjord is the default; Papier follows a light system
            setting. Switch the theme to check both.
          </p>
        </div>
        <ThemeToggle />
      </header>

      <Section title="Colour">
        <Table>
          <THead>
            <tr>
              <Th>Token</Th>
              <Th className="hidden sm:table-cell">Role</Th>
              <Th>Fjord</Th>
              <Th>Papier</Th>
            </tr>
          </THead>
          <tbody>
            {colours.map((c) => (
              <Tr key={c.token}>
                <Td className="text-ink">
                  <span className="flex items-center gap-3">
                    <span
                      className="size-5 shrink-0 rounded-part border border-hair"
                      style={{ background: `var(--${c.token})` }}
                    />
                    {c.token}
                  </span>
                </Td>
                <Td muted wrap className="hidden sm:table-cell">
                  {c.role}
                </Td>
                <Td muted>
                  <Swatch hex={c.fjord} />
                </Td>
                <Td muted>
                  <Swatch hex={c.papier} />
                </Td>
              </Tr>
            ))}
          </tbody>
        </Table>
      </Section>

      <Section title="Contrast">
        <p className="max-w-[68ch] text-small text-mute">
          Text needs 4.5:1, band ends and control edges 3:1. Papier done and wait and the edge token
          differ from the prototype to reach these ratios; Papier mid and far were darkened so every
          step shows on the track. Papier mid stays under 3:1 there: darker, it would merge with
          frost, so a band always shows its percentage as text next to it.
        </p>
        <div className="grid gap-x-8 sm:grid-cols-2">
          {(['fjord', 'papier'] as const).map((name) => (
            <Table key={name}>
              <THead>
                <tr>
                  <Th>{name === 'fjord' ? 'Fjord' : 'Papier'}</Th>
                  <Th className="text-right">Ratio</Th>
                </tr>
              </THead>
              <tbody>
                {pairs.map((p) => {
                  const ratio = contrast(theme(name, p.fg), theme(name, p.bg))
                  return (
                    <Tr key={`${p.fg}-${p.bg}`}>
                      <Td>
                        {p.fg} on {p.bg}
                      </Td>
                      <Td className="text-right">
                        <State state={ratio >= p.min ? 'ok' : 'failed'}>
                          {`${ratio.toFixed(2)} (${String(p.min)})`}
                        </State>
                      </Td>
                    </Tr>
                  )
                })}
              </tbody>
            </Table>
          ))}
        </div>
      </Section>

      <Section title="Type">
        <p className="text-small text-mute">
          Albert Sans only, tabular numerals everywhere. Weights 400, 500 for names and headings,
          600 on the primary button.
        </p>
        <div className="flex flex-col">
          {sizes.map((s) => (
            <div
              key={s.name}
              className="grid grid-cols-[6rem_minmax(0,1fr)] items-baseline gap-4 border-t border-rise py-3"
            >
              <span className="text-label text-mute">{`${s.name} ${s.px}`}</span>
              <span className={`${s.cls} text-ink [overflow-wrap:anywhere]`}>{s.sample}</span>
            </div>
          ))}
        </div>
      </Section>

      <Section title="Radius, shadow and motion">
        <div className="flex flex-wrap items-end gap-6 text-small text-mute">
          <Shape className="rounded-surface" label="surface 8" />
          <Shape className="rounded-control" label="control 6" />
          <Shape className="rounded-part" label="part 4" />
          <div className="flex flex-col gap-2">
            <div className="h-16 w-48 rounded-surface border border-hair bg-rise shadow-run" />
            <span>shadow-run, under the run bar only</span>
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-4">
          <Button
            onClick={() => {
              setMoved((m) => !m)
            }}
          >
            {moved ? 'Move back' : 'Move'}
          </Button>
          <div className="relative h-8 w-60 rounded-part bg-deep">
            <span
              className={`absolute top-1 left-1 h-6 w-16 rounded-part bg-mid transition-[translate] duration-(--motion-slow) ease-out ${moved ? 'translate-x-[172px]' : ''}`}
            />
          </div>
          <span className="text-small text-mute">
            Ease-out, 160 ms or 280 ms; click twice quickly and it turns back mid-way.
          </span>
        </div>
      </Section>

      <Section title="Buttons and keycaps">
        <div className="flex flex-wrap items-center gap-2">
          <Button variant="primary" icon="plus" shortcut="a">
            Add NZB
          </Button>
          <Button icon="pause" shortcut="p">
            Pause all
          </Button>
          <Button variant="outline">Indexer settings</Button>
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
          <Button size="sm" variant="outline">
            Copy path
          </Button>
          <Button size="sm" variant="ghost" icon="more" aria-label="More" />
        </div>
        <div className="flex flex-wrap items-center gap-2 surface-rise rounded-surface p-4">
          <span className="mr-2 text-small text-mute">On a raised surface</span>
          <Button size="sm">Resume</Button>
          <Button size="sm" variant="outline">
            Details
          </Button>
          <Button size="sm" variant="ghost" icon="close" aria-label="Close" />
        </div>
        <p className="flex flex-wrap items-center gap-2 text-small text-mute">
          Press <Kbd>/</Kbd> to search, <Kbd>g</Kbd> <Kbd>q</Kbd> for the queue, <Kbd>?</Kbd> for
          all shortcuts.
        </p>
      </Section>

      <Section title="Fields and choices">
        <div className="grid gap-5 sm:grid-cols-2">
          <Field label="Host" hint="The news server's address, without a port.">
            {({ id, describedBy }) => (
              <Input id={id} aria-describedby={describedBy} defaultValue="news.eweka.nl" />
            )}
          </Field>
          <Field label="Port" error="Port must be between 1 and 65535.">
            {({ id, describedBy, invalid }) => (
              <Input
                id={id}
                aria-describedby={describedBy}
                aria-invalid={invalid}
                defaultValue="70000"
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
              <Input id={id} aria-describedby={describedBy} placeholder="Paste key or URL" />
            )}
          </Field>
        </div>
        <div className="grid gap-8 sm:grid-cols-3">
          <fieldset className="min-w-0">
            <legend className="mb-1 text-label font-medium text-mute">Resolution</legend>
            <Checkbox label="2160p" count={14} />
            <Checkbox label="1080p" count={38} defaultChecked />
            <Checkbox label="720p" count={9} />
            <Checkbox label="SD" count={0} disabled />
          </fieldset>
          <fieldset className="min-w-0">
            <legend className="mb-1 text-label font-medium text-mute">Sort</legend>
            <Radio name="sort" label="Best match" defaultChecked />
            <Radio name="sort" label="Newest" />
            <Radio name="sort" label="Largest" />
          </fieldset>
          <div className="flex flex-col gap-4">
            <Switch
              label="Use TLS"
              description="Encrypts the connection. Port 563 is the usual TLS port."
              checked={tls}
              onChange={setTls}
            />
            <Switch label="Add paused" checked={paused} onChange={setPaused} />
          </div>
        </div>
      </Section>

      <Section title="States and the depth band">
        <div className="flex flex-wrap gap-x-6 gap-y-3">
          {states.map((s) => (
            <State key={s.state} state={s.state}>
              {s.word}
            </State>
          ))}
        </div>
        <div className="grid max-w-2xl gap-4">
          <Band label="Running" value={0.74} note="74% · 38.4 MB/s" />
          <Band label="Not running" value={0.42} tone="muted" note="42% · paused" />
          <Band label="Working" note="no percentage yet" />
          <Band label="Done" value={1} tone="ok" note="100%" />
          <Band label="Not started" value={0} tone="muted" note="0%" />
        </div>
      </Section>

      <Section title="Tags, chips and notices">
        <div className="flex flex-wrap items-center gap-2">
          <Badge>1080p</Badge>
          <Badge>BluRay</Badge>
          <Badge tone="ok">Imported</Badge>
          <Badge tone="warn">Duplicate</Badge>
          <Badge tone="danger">Passworded</Badge>
        </div>
        <div className="flex flex-wrap gap-2">
          {[
            ['all', 'All'],
            ['completed', 'Completed'],
            ['failed', 'Failed (3)'],
          ].map(([value = '', word]) => (
            <Chip
              key={value}
              pressed={status === value}
              onClick={() => {
                setStatus(value)
              }}
            >
              {word}
            </Chip>
          ))}
          <Chip trailingIcon="close">Remove res:2160p</Chip>
        </div>
        <div className="flex flex-col gap-3">
          <Notice
            state="failed"
            title="Quill timed out after 15 s"
            actions={<Button size="sm">Retry Quill</Button>}
          >
            Results from the other 3 indexers are shown.
          </Notice>
          <Notice state="running" title="Quill is still searching">
            Its results join below when it answers.
          </Notice>
          <Notice
            state="paused"
            title="All downloads are paused"
            actions={<Button size="sm">Resume</Button>}
          >
            Jobs keep their place. Post-processing goes on.
          </Notice>
        </div>
      </Section>

      <Section title="Table rows">
        <Table>
          <THead>
            <tr>
              <Th>Release</Th>
              <Th sort="descending" onSort={() => undefined} className="text-right">
                Size
              </Th>
              <Th className="hidden text-right sm:table-cell">Age</Th>
              <Th className="hidden md:table-cell">Sources</Th>
              <Th className="text-right">
                <span className="sr-only">State or grab</span>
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
                <Td wrap className="py-2">
                  <span className="block text-ink">{breakName(r.name)}</span>
                  <span className="mt-0.5 block text-label text-mute">{r.attrs}</span>
                </Td>
                <Td muted className="text-right">
                  {r.size}
                </Td>
                <Td muted className="hidden text-right sm:table-cell">
                  {r.age}
                </Td>
                <Td muted className="hidden md:table-cell">
                  {r.sources}
                </Td>
                <Td className="text-right">
                  {i === 1 ? (
                    <State state="running">Downloading</State>
                  ) : (
                    <Button size="sm" variant={i === selected ? 'primary' : 'secondary'}>
                      Grab
                    </Button>
                  )}
                </Td>
              </Tr>
            ))}
          </tbody>
        </Table>
        <div className="flex flex-col gap-3" aria-label="Loading results">
          {[0, 1, 2].map((i) => (
            <div key={i} className="flex items-center gap-4">
              <Skeleton className="h-4 flex-1" />
              <Skeleton className="h-4 w-20" />
              <Skeleton className="h-4 w-14" />
            </div>
          ))}
        </div>
      </Section>

      <Section title="Empty state">
        <EmptyState
          title="Drop NZB files here, paste a link, or search for something"
          actions={
            <>
              <Button icon="plus">Add NZB</Button>
              <Button variant="outline" icon="search">
                Go to Search
              </Button>
            </>
          }
        >
          New jobs start right away.
        </EmptyState>
      </Section>

      <Section title="Toasts, dialog, drawer and sheet">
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
                title: 'Could not grab The.Expanse.S02E01.Safe.1080p.BluRay.x264-ROVERS',
                detail: 'Kestrel did not return a valid NZB.',
              })
            }}
          >
            Error toast
          </Button>
          {(['dialog', 'drawer', 'sheet'] as const).map((v) => (
            <Button
              key={v}
              variant="outline"
              onClick={() => {
                setOpen(v)
              }}
            >
              {`Open ${v}`}
            </Button>
          ))}
        </div>
      </Section>

      <Dialog
        open={open === 'dialog'}
        onClose={close}
        title="Delete 3 jobs?"
        footer={
          <>
            <Button variant="ghost" onClick={close}>
              Cancel
            </Button>
            <Button variant="danger" icon="trash" onClick={close}>
              Delete jobs
            </Button>
          </>
        }
      >
        <p className="text-body text-ink-2">
          The jobs leave the queue. Files already downloaded stay on disk unless you tick the box
          below.
        </p>
        <Checkbox className="mt-3" label="Also delete their files" />
      </Dialog>

      <Dialog
        variant="drawer"
        open={open === 'drawer'}
        onClose={close}
        title="The.Expanse.S02E01.1080p.AMZN.WEB-DL-NTb"
      >
        <dl className="grid grid-cols-[8rem_1fr] gap-y-3 text-small">
          <dt className="text-mute">State</dt>
          <dd>
            <State state="running">Downloading</State>
          </dd>
          <dt className="text-mute">Progress</dt>
          <dd>2.03 of 2.74 GB · 74%</dd>
          <dt className="text-mute">Servers</dt>
          <dd>eweka 18,204 · blocknews 312</dd>
        </dl>
      </Dialog>

      <Dialog variant="sheet" open={open === 'sheet'} onClose={close} title="Filters">
        <fieldset>
          <legend className="mb-1 text-label font-medium text-mute">Category</legend>
          <Checkbox label="TV" count={41} defaultChecked />
          <Checkbox label="Movies" count={7} />
        </fieldset>
      </Dialog>
    </div>
  )
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-5">
      <h2 className="text-title">{title}</h2>
      {children}
    </section>
  )
}

function Swatch({ hex }: { hex: string }) {
  return (
    <span className="flex items-center gap-2">
      <span
        className="size-4 shrink-0 rounded-part border border-hair"
        style={{ background: hex }}
      />
      {hex}
    </span>
  )
}

function Shape({ className, label }: { className: string; label: string }) {
  return (
    <div className="flex flex-col gap-2">
      <div className={`size-16 border border-hair bg-rise ${className}`} />
      <span>{label}</span>
    </div>
  )
}

function Band({
  label,
  value,
  tone,
  note,
}: {
  label: string
  value?: number
  tone?: 'info' | 'ok' | 'muted'
  note: string
}) {
  return (
    <div className="grid grid-cols-[7rem_minmax(0,1fr)] items-center gap-x-4 gap-y-1 text-small sm:grid-cols-[7rem_minmax(0,1fr)_10rem]">
      <span className="text-mute">{label}</span>
      <ProgressBar label={label} value={value} tone={tone} />
      <span className="col-start-2 text-mute sm:col-start-auto">{note}</span>
    </div>
  )
}

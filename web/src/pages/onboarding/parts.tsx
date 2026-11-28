import { StatusDot } from '../../components/ui/State'
import { cn } from '../../lib/cn'

export type StepId = 'welcome' | 'login' | 'server' | 'indexer' | 'done'

const allSteps: { id: StepId; label: string }[] = [
  { id: 'welcome', label: 'Welcome' },
  { id: 'login', label: 'Login' },
  { id: 'server', label: 'News server' },
  { id: 'indexer', label: 'Indexer' },
  { id: 'done', label: 'Done' },
]

// The setup steps in the side column. Finished steps carry the done dot,
// the current one a heavier ring in ink with its label in ink, later ones
// a plain ring. Frost stays out: it means "running now" and nothing else.
// On the phone only the current step shows, as "Indexer · step 3 of 4".
export function Steps({ current, withLogin }: { current: StepId; withLogin: boolean }) {
  // The Login step exists only on a fresh install, before anything is set up.
  const steps = allSteps.filter((s) => withLogin || s.id !== 'login')
  const at = steps.findIndex((s) => s.id === current)
  return (
    <ol className="grid gap-1 max-[759px]:pb-2">
      {steps.map((s, i) => (
        <li
          key={s.id}
          aria-current={i === at ? 'step' : undefined}
          className={cn(
            'flex min-h-10 items-center gap-3 text-body max-[759px]:min-h-8 max-[759px]:text-small',
            i === at ? 'font-medium text-ink' : 'text-mute max-[759px]:hidden',
          )}
        >
          {i === at ? (
            <span
              aria-hidden="true"
              className="inline-block size-[9px] shrink-0 rounded-full border-2 border-ink"
            />
          ) : (
            <StatusDot state={i < at ? 'ok' : 'idle'} />
          )}
          <span>
            {s.label}
            {i < at && <span className="sr-only">, finished</span>}
            <span className="font-normal text-mute min-[760px]:sr-only">
              {' '}
              · step {i + 1} of {steps.length}
            </span>
          </span>
        </li>
      ))}
    </ol>
  )
}

export function OfflineNote() {
  return (
    <p className="mt-5 flex items-center gap-2 text-small text-ink-2">
      <StatusDot state="failed" />
      Can't reach Downstream. Testing and saving wait until it is back.
    </p>
  )
}

/** A step that was already finished: says what is saved instead of showing the form. */
export function SavedNote({ what, detail }: { what: string; detail: string }) {
  return (
    <p className="flex min-w-0 items-baseline gap-2 text-body">
      <StatusDot state="ok" className="self-center" />
      <span className="min-w-0">
        <span className="font-medium text-ink">{what}</span> is saved
        <span className="text-mute"> · {detail}</span>
      </span>
    </p>
  )
}

/** "Not tested yet" until a test has answered, as in the prototype. */
export function NotTested() {
  return <span className="text-small text-mute">Not tested yet</span>
}

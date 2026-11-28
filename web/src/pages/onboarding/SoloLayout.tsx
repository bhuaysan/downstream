import type { ReactNode } from 'react'

import { Logo } from '../../components/Logo'
import { ThemeToggle } from '../../components/ThemeToggle'

/** The logo and wordmark of the top bar, unlinked: these pages have nowhere to link to. */
function Wordmark() {
  return (
    <span className="flex items-center gap-2 text-title font-semibold tracking-[-0.01em] text-ink">
      <Logo className="size-5 shrink-0" />
      Downstream
    </span>
  )
}

interface Props {
  /** What sits under the wordmark in the side column, like the setup steps. */
  side?: ReactNode
  sideLabel?: string
  children: ReactNode
}

// Login and first run, without the shell: a 288 px side column with the
// wordmark, one hairline, and the page from 320 px with 96 px of air above
// it. On the phone the side column folds into a strip above the page.
export function SoloLayout({ side, sideLabel, children }: Props) {
  return (
    <div className="relative grid min-h-dvh content-start bg-page text-ink-2 min-[760px]:grid-cols-[288px_minmax(0,1fr)]">
      <Side
        label={sideLabel}
        className="flex flex-col gap-8 px-8 pb-8 min-[760px]:min-h-dvh min-[760px]:border-r min-[760px]:border-hair max-[759px]:gap-1 max-[759px]:px-4 max-[759px]:pb-0"
      >
        <div className="flex h-12 items-center">
          <Wordmark />
        </div>
        {side}
      </Side>
      <main
        id="main"
        className="max-w-[720px] px-8 pt-24 pb-16 max-[759px]:px-4 max-[759px]:pt-6 max-[759px]:pb-12"
      >
        {children}
      </main>
      <ThemeToggle className="absolute top-2 right-8 max-[759px]:top-1.5 max-[759px]:right-4" />
    </div>
  )
}

/** The page heading at query size, the largest text on these pages. */
// tabIndex -1: the first-run flow moves focus to the heading after a step
// change; a focus that the script sets needs no ring.
export function SoloHeading({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <>
      <h1
        tabIndex={-1}
        className="mb-3 text-query leading-[1.25] font-normal tracking-[-0.01em] text-balance text-ink outline-none"
      >
        {title}
      </h1>
      {children && <p className="mb-6 max-w-[60ch] text-body text-ink-2">{children}</p>}
    </>
  )
}

/** The row of actions under a step: the primary button, then quiet links. */
export function Actions({ children }: { children: ReactNode }) {
  return <div className={'mt-6 flex flex-wrap items-center gap-4'}>{children}</div>
}

/** A quiet underlined action, as in the prototype's "Skip for now" and "Back". */
export const quietLink =
  'rounded-part text-small text-mute underline decoration-hair underline-offset-[3px] hover:text-ink hover:decoration-current pointer-coarse:py-3'

// A labelled landmark when it holds steps; on the login it only holds the
// wordmark, which needs no landmark of its own.
function Side({
  label,
  className,
  children,
}: {
  label: string | undefined
  className: string
  children: ReactNode
}) {
  return label ? (
    <aside aria-label={label} className={className}>
      {children}
    </aside>
  ) : (
    <div className={className}>{children}</div>
  )
}

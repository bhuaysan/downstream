import { useRef, useState } from 'react'

import type { QueryProblem } from '../../api/types'
import { Button } from '../../components/ui/Button'
import { Icon } from '../../components/ui/Icon'
import { cn } from '../../lib/cn'
import { queryInputId } from '../../lib/focusQuery'
import { completionFor, tokenize, type Token } from './queryText'
import { syntaxListId } from './SyntaxList'

interface Props {
  value: string
  onChange: (value: string) => void
  onSubmit: () => void
  /** Moves focus to the results (Arrow Down). */
  onLeave: () => void
  problems: QueryProblem[]
  syntaxOpen: boolean
  onSyntax: () => void
  /** Id of the problems notice, read out with the field. */
  describedBy?: string
}

/**
 * Splits a token at the problem offsets (UTF-16 indices, end exclusive, the
 * same as JS string indices) so only the span a problem names is underlined,
 * for example just `999p` in `res:1080p,999p`.
 */
function pieces(text: string, start: number, problems: QueryProblem[]) {
  const end = start + text.length
  const cuts = new Set([start, end])
  for (const p of problems) {
    for (const at of [p.start, p.end]) {
      if (at > start && at < end) {
        cuts.add(at)
      }
    }
  }
  const sorted = [...cuts].sort((a, b) => a - b)
  return sorted.slice(0, -1).map((from, i) => {
    const to = sorted[i + 1] ?? end
    return {
      start: from,
      text: text.slice(from - start, to - start),
      problem: problems.some((p) => p.start < to && p.end > from),
    }
  })
}

/**
 * The muted part of a token: the operator name with its colon (`res:`) or
 * the minus of an exclusion. The rest is the value, in ink.
 */
function keyLength(t: Token): number {
  if (t.kind === 'operator') {
    return t.text.indexOf(':') + 1
  }
  if (t.kind === 'exclude') {
    return 1
  }
  return 0
}

function Highlight({ token, problems }: { token: Token; problems: QueryProblem[] }) {
  if (token.kind === 'space') {
    return token.text
  }
  const cut = keyLength(token)
  return pieces(token.text, token.start, problems).flatMap((piece) => {
    // A piece can straddle the key/value cut; split it there.
    const local = token.start + cut - piece.start
    const parts =
      local > 0 && local < piece.text.length
        ? [
            { ...piece, text: piece.text.slice(0, local), key: true },
            { ...piece, start: piece.start + local, text: piece.text.slice(local), key: false },
          ]
        : [{ ...piece, key: piece.start < token.start + cut }]
    return parts.map((p) => (
      <span
        key={p.start}
        className={cn(
          p.key ? 'text-mute' : 'text-ink',
          p.problem &&
            'underline decoration-wait decoration-wavy decoration-1 underline-offset-[6px]',
        )}
      >
        {p.text}
      </span>
    ))
  })
}

// The query field: the largest text on the page. A transparent input sits
// over a mirror that draws the same text with operator names muted, problem
// spans underlined and the ghost completion after it.
//
// Caret drift: Albert Sans is proportional and kerned, and the mirror splits
// the text into spans, which breaks kerning pairs and ligatures at every span
// edge while the input shapes the run whole. Both layers therefore turn off
// kerning and ligatures and share every metric (size, tracking, weight,
// numerals), so each glyph advance is context free and the caret stays on
// the drawn text however the text is split.
export function QueryBar(props: Props) {
  const { value, onChange, onSubmit, onLeave, problems, syntaxOpen, onSyntax, describedBy } = props
  const inputRef = useRef<HTMLInputElement>(null)
  const mirrorRef = useRef<HTMLDivElement>(null)
  const [caret, setCaret] = useState(value.length)
  const [focused, setFocused] = useState(false)

  const completion = focused ? completionFor(value, caret) : ''

  const accept = () => {
    const next = value + completion
    onChange(next)
    setCaret(next.length)
  }

  const syncScroll = () => {
    if (mirrorRef.current && inputRef.current) {
      mirrorRef.current.scrollLeft = inputRef.current.scrollLeft
    }
  }

  const layer =
    'absolute inset-0 h-full w-full border-0 bg-transparent p-0 text-query leading-[62px] font-normal tracking-[-0.01em] whitespace-pre [font-kerning:none] [font-variant-ligatures:none] [font-variant-numeric:tabular-nums] max-[759px]:text-title max-[759px]:leading-[54px]'

  return (
    <form
      role="search"
      onSubmit={(e) => {
        e.preventDefault()
        onSubmit()
      }}
      className="flex h-16 items-center gap-4 rounded-surface border border-hair bg-deep [--btn-hover:color-mix(in_srgb,var(--hair)_70%,var(--ink))] [--btn:var(--hair)] pr-3 pl-5 text-mute transition-colors focus-within:border-mute has-[input:focus-visible]:outline-2 has-[input:focus-visible]:outline-offset-2 has-[input:focus-visible]:outline-ink max-[759px]:h-14 max-[759px]:gap-2.5 max-[759px]:pr-1.5 max-[759px]:pl-3.5"
    >
      <Icon name="search" size={24} className="shrink-0 max-[759px]:size-5" />
      <div className="relative h-full min-w-0 flex-1">
        <div
          ref={mirrorRef}
          aria-hidden="true"
          className={cn(layer, 'pointer-events-none overflow-hidden')}
        >
          {tokenize(value).map((t) => (
            <Highlight key={t.start} token={t} problems={problems} />
          ))}
          <span className="text-mute">{completion}</span>
        </div>
        <input
          ref={inputRef}
          id={queryInputId}
          type="text"
          name="q"
          enterKeyHint="search"
          aria-label="Search all indexers"
          aria-describedby={describedBy}
          autoComplete="off"
          autoCapitalize="off"
          spellCheck={false}
          placeholder="Search all indexers"
          value={value}
          onChange={(e) => {
            onChange(e.target.value)
            setCaret(e.target.selectionStart ?? e.target.value.length)
          }}
          onSelect={(e) => {
            setCaret(e.currentTarget.selectionStart ?? value.length)
            syncScroll()
          }}
          onScroll={syncScroll}
          onFocus={() => {
            setFocused(true)
          }}
          onBlur={() => {
            setFocused(false)
          }}
          onKeyDown={(e) => {
            if ((e.key === 'Tab' || e.key === 'ArrowRight') && completion && !e.shiftKey) {
              e.preventDefault()
              accept()
            } else if (e.key === 'ArrowDown') {
              e.preventDefault()
              onLeave()
            } else if (e.key === 'Escape') {
              e.currentTarget.blur()
            }
          }}
          className={cn(
            layer,
            'text-transparent caret-ink outline-none placeholder:text-mute focus-visible:outline-none',
          )}
        />
      </div>
      <Button
        aria-expanded={syntaxOpen}
        aria-controls={syntaxOpen ? syntaxListId : undefined}
        onClick={onSyntax}
        className="max-[759px]:hidden"
      >
        Syntax
      </Button>
    </form>
  )
}

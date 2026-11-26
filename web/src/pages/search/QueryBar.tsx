import { useRef, useState } from 'react'

import type { QueryProblem } from '../../api/types'
import { Kbd } from '../../components/ui/Kbd'
import { cn } from '../../lib/cn'
import { queryInputId } from '../../lib/focusQuery'
import { completionFor, tokenize, type TokenKind } from './queryText'

interface Props {
  value: string
  onChange: (value: string) => void
  onSubmit: () => void
  /** Moves focus to the results (Arrow Down). */
  onLeave: () => void
  problems: QueryProblem[]
  onHelp: () => void
}

const tokenClass: Record<TokenKind, string> = {
  text: 'text-fg',
  space: '',
  operator: 'text-warn',
  'unknown-operator': 'text-fg',
  exclude: 'text-danger',
  phrase: 'text-info',
  episode: 'text-accent',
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

// The prompt. A transparent input sits over a mirror that draws the same
// text in colour, plus the ghost completion; both share font and padding so
// the caret lines up.
export function QueryBar({ value, onChange, onSubmit, onLeave, problems, onHelp }: Props) {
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

  const field = 'h-full w-full px-0 font-mono text-[15px] leading-[46px] whitespace-pre'

  return (
    <div
      className={cn(
        'flex h-12 items-center gap-3 rounded-lg border bg-surface pr-2 pl-4 transition-colors',
        focused ? 'border-accent/70' : 'border-control',
      )}
    >
      <span aria-hidden="true" className="font-mono text-[15px] text-accent">
        ›
      </span>
      <div className="relative h-full min-w-0 flex-1">
        <div
          ref={mirrorRef}
          aria-hidden="true"
          className={cn(field, 'pointer-events-none absolute inset-0 overflow-hidden')}
        >
          {tokenize(value).map((t) => (
            <span key={t.start} className={tokenClass[t.kind]}>
              {t.kind === 'space'
                ? t.text
                : pieces(t.text, t.start, problems).map((piece) => (
                    <span
                      key={piece.start}
                      className={cn(
                        piece.problem &&
                          'underline decoration-danger decoration-wavy decoration-1 underline-offset-4',
                      )}
                    >
                      {piece.text}
                    </span>
                  ))}
            </span>
          ))}
          <span className="text-subtle">{completion}</span>
        </div>
        <input
          ref={inputRef}
          id={queryInputId}
          type="search"
          aria-label="Search all indexers"
          aria-describedby={problems.length > 0 ? 'query-problems' : undefined}
          autoComplete="off"
          spellCheck={false}
          placeholder="the expanse s02 res:1080p -hevc"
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
            } else if (e.key === 'Enter') {
              e.preventDefault()
              onSubmit()
            } else if (e.key === 'ArrowDown') {
              e.preventDefault()
              onLeave()
            } else if (e.key === 'Escape') {
              e.currentTarget.blur()
            }
          }}
          className={cn(
            field,
            'relative bg-transparent text-transparent caret-accent outline-none placeholder:text-subtle [&::-webkit-search-cancel-button]:hidden',
          )}
        />
      </div>
      <button
        type="button"
        onClick={onHelp}
        className="rounded-sm px-1.5 py-1 text-xs text-muted hover:bg-raised hover:text-fg"
      >
        <span aria-hidden="true" className="font-mono sm:hidden">
          ?
        </span>
        <span className="max-sm:sr-only">Syntax</span>
      </button>
      <button
        type="button"
        onClick={onSubmit}
        aria-label="Search"
        className="rounded-md p-1 text-muted hover:bg-raised hover:text-fg"
      >
        <Kbd>⏎</Kbd>
      </button>
    </div>
  )
}

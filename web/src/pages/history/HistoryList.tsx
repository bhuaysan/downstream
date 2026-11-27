import { Fragment, type KeyboardEvent } from 'react'

import type { HistoryItem, RetryStage } from '../../api/types'
import { primaryRetry } from '../../components/jobDetail/retryLabels'
import { cn } from '../../lib/cn'
import { detailIdFor } from './detailId'
import { HistoryDetail } from './HistoryDetail'
import { HistoryRow, rowGrid } from './HistoryRow'

interface Props {
  items: HistoryItem[]
  openId: string | null
  flashing: ReadonlySet<string>
  /** Offline: nothing can be changed. */
  disabled: boolean
  /** The entry whose delete confirmation is open. */
  confirmFor: string | null
  /** The entry a retry (with its stage) or a delete (null stage) is running for. */
  acting: { id: string; stage: RetryStage | null } | null
  onToggle: (item: HistoryItem) => void
  onConfirmChange: (item: HistoryItem, open: boolean) => void
  onRetry: (item: HistoryItem, stage: RetryStage) => Promise<void>
  onDelete: (item: HistoryItem, deleteFiles: boolean) => Promise<void>
}

function rowButton(id: string): HTMLButtonElement | null {
  return document.querySelector<HTMLButtonElement>(`[data-rowbtn="${CSS.escape(id)}"]`)
}

/**
 * The history rows, newest first, with the opened entry's detail under its
 * row. On a row: j/k or the arrows move, Enter opens, r retries a failed job,
 * Delete asks to delete. Esc inside a detail closes it.
 */
export function HistoryList(props: Props) {
  const { items, openId, disabled } = props

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    if (e.ctrlKey || e.metaKey || e.altKey || e.repeat || !(e.target instanceof HTMLElement)) {
      return
    }
    const rowId = e.target.dataset.rowbtn
    if (rowId === undefined) {
      // Esc anywhere in an open detail closes it and goes back to its row.
      const region = e.target.closest<HTMLElement>('[data-detail-for]')
      const owner = region?.dataset.detailFor
      const item = items.find((i) => i.id === owner)
      if (e.key === 'Escape' && item) {
        e.preventDefault()
        props.onToggle(item)
        rowButton(item.id)?.focus()
      }
      return
    }
    const index = items.findIndex((i) => i.id === rowId)
    const item = items[index]
    if (!item) {
      return
    }
    const move = (delta: number) => {
      const next = items[index + delta]
      if (next) {
        e.preventDefault()
        rowButton(next.id)?.focus()
      }
    }
    if (e.key === 'j' || e.key === 'ArrowDown') {
      move(1)
    } else if (e.key === 'k' || e.key === 'ArrowUp') {
      move(-1)
    } else if (e.key === 'Escape' && openId === item.id) {
      e.preventDefault()
      props.onToggle(item)
    } else if (e.key === 'r') {
      const stage = primaryRetry(item.retryStages)
      if (stage && !disabled && props.acting === null) {
        e.preventDefault()
        void props.onRetry(item, stage)
      }
    } else if ((e.key === 'Delete' || e.key === 'Backspace') && !disabled) {
      e.preventDefault()
      if (openId !== item.id) {
        props.onToggle(item)
      }
      props.onConfirmChange(item, true)
    }
  }

  return (
    <div onKeyDown={onKeyDown}>
      <div
        aria-hidden="true"
        className={cn(
          rowGrid,
          '-mx-3 h-7 px-3 text-label font-medium text-mute max-[759px]:hidden',
        )}
      >
        <span>Release</span>
        <span className="max-[1099px]:hidden">Category</span>
        <span className="text-right">Size</span>
        <span>Finished</span>
        <span>State</span>
      </div>
      {items.map((item) => {
        const open = item.id === openId
        const detailId = detailIdFor(item.id)
        return (
          <Fragment key={item.id}>
            <HistoryRow
              item={item}
              open={open}
              flash={props.flashing.has(item.id)}
              detailId={detailId}
              onToggle={() => {
                props.onToggle(item)
              }}
            />
            {open && (
              <div
                id={detailId}
                role="region"
                aria-label={`Details for ${item.name}`}
                data-detail-for={item.id}
                className="enter-reveal"
              >
                <HistoryDetail
                  item={item}
                  disabled={disabled}
                  confirming={props.confirmFor === item.id}
                  busy={props.acting?.id === item.id ? props.acting : null}
                  onConfirmChange={(next) => {
                    props.onConfirmChange(item, next)
                  }}
                  onRetry={(stage) => props.onRetry(item, stage)}
                  onDelete={(files) => props.onDelete(item, files)}
                />
              </div>
            )}
          </Fragment>
        )
      })}
    </div>
  )
}

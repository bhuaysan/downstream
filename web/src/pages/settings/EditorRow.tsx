import type { ReactNode } from 'react'

import { Button } from '../../components/ui/Button'
import { cn } from '../../lib/cn'
import type { InlineEditor } from './useInlineEditor'

/** The table row that holds an open editor, right under the item's row. */
export function EditorRow({ columns, children }: { columns: number; children: ReactNode }) {
  return (
    <tr>
      <td colSpan={columns} className="p-0">
        {children}
      </td>
    </tr>
  )
}

/** Edit / Close at the end of a row; it says which editor it controls. Both words
 * get the same width so the columns before it stay put. */
export function EditToggle({
  editor,
  id,
  name,
  disabled,
  className,
}: {
  editor: InlineEditor
  id: string
  name: string
  disabled?: boolean
  className?: string
}) {
  const open = editor.open === id
  return (
    <Button
      id={editor.toggleId(id)}
      size="sm"
      disabled={disabled}
      aria-expanded={open}
      aria-controls={open ? editor.editorId(id) : undefined}
      aria-label={`${open ? 'Close' : 'Edit'} ${name}`}
      onClick={() => {
        editor.toggle(id)
      }}
      className={cn('min-w-16', className)}
    >
      {open ? 'Close' : 'Edit'}
    </Button>
  )
}

/** The "Add …" button in a section head; it opens the editor for a new item. */
export function AddButton({
  editor,
  disabled,
  children,
}: {
  editor: InlineEditor
  disabled: boolean
  children: ReactNode
}) {
  return (
    <Button
      id={editor.toggleId('new')}
      size="sm"
      variant="outline"
      disabled={disabled}
      aria-expanded={editor.open === 'new'}
      onClick={() => {
        editor.toggle('new')
      }}
    >
      {children}
    </Button>
  )
}

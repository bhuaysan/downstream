import { useEffect, useState } from 'react'

import { Icon } from './ui/Icon'

function carriesFiles(e: DragEvent): boolean {
  return e.dataTransfer?.types.includes('Files') ?? false
}

/** Full-window hint while files are dragged over the app; the drop works anywhere. */
export function DropOverlay({ onDropFiles }: { onDropFiles: (files: File[]) => void }) {
  const [active, setActive] = useState(false)

  useEffect(() => {
    // dragenter and dragleave also fire for every child element, so count them.
    let depth = 0
    const onEnter = (e: DragEvent) => {
      if (carriesFiles(e)) {
        e.preventDefault()
        depth++
        setActive(true)
      }
    }
    const onOver = (e: DragEvent) => {
      if (carriesFiles(e)) {
        e.preventDefault()
        if (e.dataTransfer) {
          e.dataTransfer.dropEffect = 'copy'
        }
      }
    }
    const onLeave = (e: DragEvent) => {
      if (carriesFiles(e)) {
        depth = Math.max(0, depth - 1)
        if (depth === 0) {
          setActive(false)
        }
      }
    }
    const onDrop = (e: DragEvent) => {
      if (!carriesFiles(e)) {
        return
      }
      e.preventDefault()
      depth = 0
      setActive(false)
      const files = Array.from(e.dataTransfer?.files ?? [])
      if (files.length > 0) {
        onDropFiles(files)
      }
    }
    window.addEventListener('dragenter', onEnter)
    window.addEventListener('dragover', onOver)
    window.addEventListener('dragleave', onLeave)
    window.addEventListener('drop', onDrop)
    return () => {
      window.removeEventListener('dragenter', onEnter)
      window.removeEventListener('dragover', onOver)
      window.removeEventListener('dragleave', onLeave)
      window.removeEventListener('drop', onDrop)
    }
  }, [onDropFiles])

  if (!active) {
    return null
  }
  return (
    <div aria-hidden="true" className="pointer-events-none fixed inset-0 z-50 bg-page/85 p-4">
      <div className="flex h-full flex-col items-center justify-center gap-3 rounded-surface border-2 border-dashed border-frost">
        <Icon name="upload" size={24} className="text-frost" />
        <p className="text-title font-medium">Drop to add to queue</p>
        <p className="text-small text-mute">
          NZB files (.nzb or .nzb.gz). You can pick a category next.
        </p>
      </div>
    </div>
  )
}

import { Dialog } from './ui/Dialog'
import { Kbd } from './ui/Kbd'

const groups: { title: string; items: [string[], string][] }[] = [
  {
    title: 'Anywhere',
    items: [
      [['/'], 'Search'],
      [['g', 's'], 'Go to Search'],
      [['g', 'q'], 'Go to Queue'],
      [['g', 'h'], 'Go to History'],
      [['g', ','], 'Go to Settings'],
      [['p'], 'Pause or resume all downloads'],
      [['?'], 'Show shortcuts'],
      [['Esc'], 'Close, or leave the search field'],
    ],
  },
  {
    title: 'Search results',
    items: [
      [['j'], 'Next result'],
      [['k'], 'Previous result'],
      [['⏎'], 'Grab'],
      [['⇧', '⏎'], 'Grab into another category'],
      [['o'], 'Show sources'],
    ],
  },
]

export function ShortcutsDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  return (
    <Dialog open={open} onClose={onClose} title="Keyboard shortcuts">
      <div className="flex flex-col gap-5">
        {groups.map((g) => (
          <section key={g.title}>
            <h3 className="mb-2 text-xs font-medium text-muted">{g.title}</h3>
            <dl className="flex flex-col gap-1.5">
              {g.items.map(([keys, label]) => (
                <div key={label} className="flex items-center justify-between gap-4 text-sm">
                  <dt>{label}</dt>
                  <dd className="flex gap-1">
                    {keys.map((k) => (
                      <Kbd key={k}>{k}</Kbd>
                    ))}
                  </dd>
                </div>
              ))}
            </dl>
          </section>
        ))}
      </div>
    </Dialog>
  )
}

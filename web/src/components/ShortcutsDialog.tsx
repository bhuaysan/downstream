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
      [['a'], 'Add NZB (file or link)'],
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
  {
    title: 'Queue',
    items: [
      [['j'], 'Next job'],
      [['k'], 'Previous job'],
      [['⇧', '↓'], 'Move the job down'],
      [['⇧', '↑'], 'Move the job up'],
      [['Space'], 'Pause or resume the job'],
      [['⏎'], 'Open job details'],
      [['x'], 'Select the job'],
      [['Del'], 'Delete the job, or the selected jobs'],
    ],
  },
  {
    title: 'History',
    items: [
      [['j'], 'Next entry'],
      [['k'], 'Previous entry'],
      [['⏎'], 'Open details'],
      [['r'], 'Retry the failed job'],
      [['Del'], 'Delete the entry'],
    ],
  },
  {
    title: 'Settings: servers',
    items: [
      [['j'], 'Next server'],
      [['k'], 'Previous server'],
      [['⇧', '↓'], 'Move the server down (tried later)'],
      [['⇧', '↑'], 'Move the server up (tried earlier)'],
      [['⏎'], 'Edit the server'],
      [['Del'], 'Delete the server'],
    ],
  },
]

export function ShortcutsDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  return (
    <Dialog open={open} onClose={onClose} title="Keyboard shortcuts">
      <div className="flex flex-col gap-5">
        {groups.map((g) => (
          <section key={g.title}>
            <h3 className="mb-2 text-label font-medium text-mute">{g.title}</h3>
            <dl className="flex flex-col gap-1.5">
              {g.items.map(([keys, label]) => (
                <div key={label} className="flex items-center justify-between gap-4 text-small">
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

import type { StatsRange } from '../../api/types'
import { Chip } from '../../components/ui/Chip'
import { ranges } from './statsView'

export function StatsRangePicker(props: { value: StatsRange; onChange: (r: StatsRange) => void }) {
  return (
    <div role="group" aria-label="Time range" className="flex flex-wrap gap-2">
      {ranges.map((r) => (
        <Chip
          key={r.id}
          pressed={props.value === r.id}
          onClick={() => {
            props.onChange(r.id)
          }}
        >
          {r.label}
        </Chip>
      ))}
    </div>
  )
}

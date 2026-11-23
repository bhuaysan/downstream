import { cn } from '../lib/cn'
import { useThemePreference, type ThemePreference } from '../lib/theme'
import { Icon, type IconName } from './ui/Icon'

const options: { value: ThemePreference; label: string; icon: IconName }[] = [
  { value: 'system', label: 'System', icon: 'monitor' },
  { value: 'light', label: 'Light', icon: 'sun' },
  { value: 'dark', label: 'Dark', icon: 'moon' },
]

export function ThemeToggle() {
  const [pref, setPref] = useThemePreference()
  return (
    <div
      role="radiogroup"
      aria-label="Theme"
      className="inline-flex rounded-md border border-line p-0.5"
    >
      {options.map((o) => (
        <button
          key={o.value}
          type="button"
          role="radio"
          aria-checked={pref === o.value}
          aria-label={o.label}
          title={o.label}
          onClick={() => {
            setPref(o.value)
          }}
          className={cn(
            'rounded-sm p-1.5 transition-colors',
            pref === o.value ? 'bg-raised text-fg' : 'text-subtle hover:text-fg',
          )}
        >
          <Icon name={o.icon} size={14} />
        </button>
      ))}
    </div>
  )
}

import { cn } from '../lib/cn'
import { useThemePreference, type ThemePreference } from '../lib/theme'
import { Icon, type IconName } from './ui/Icon'

const options: { value: ThemePreference; label: string; icon: IconName }[] = [
  { value: 'system', label: 'Follow the system', icon: 'monitor' },
  { value: 'light', label: 'Papier (light)', icon: 'sun' },
  { value: 'dark', label: 'Fjord (dark)', icon: 'moon' },
]

// Three-way theme choice in the segmented style of the top bar. "System"
// follows prefers-color-scheme (Fjord when the system states no preference);
// a pick overrides it and is remembered in this browser (lib/theme.ts).
export function ThemeToggle({ className }: { className?: string }) {
  const [pref, setPref] = useThemePreference()
  return (
    <div
      role="radiogroup"
      aria-label="Theme"
      className={cn('inline-flex gap-0.5 rounded-surface border border-hair p-0.5', className)}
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
            'inline-flex size-7 items-center justify-center rounded-control transition-colors pointer-coarse:size-11',
            pref === o.value ? 'bg-rise text-ink' : 'text-mute hover:text-ink',
          )}
        >
          <Icon name={o.icon} size={14} />
        </button>
      ))}
    </div>
  )
}

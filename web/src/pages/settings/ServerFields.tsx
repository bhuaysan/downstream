import { Field, Input } from '../../components/ui/Field'
import { Switch } from '../../components/ui/Switch'
import { defaultPort, withTls, type ServerDraft, type ServerField } from './serverForm'

interface Props {
  draft: ServerDraft
  hasPassword: boolean
  showPriority: boolean
  /** The enabled switch; onboarding leaves it out (a new server is enabled). */
  showEnabled?: boolean
  error: (key: ServerField) => string | undefined
  touch: (key: ServerField) => void
  onChange: (next: ServerDraft) => void
}

export function ServerFields({
  draft,
  hasPassword,
  showPriority,
  showEnabled = true,
  error,
  touch,
  onChange,
}: Props) {
  const set = (patch: Partial<ServerDraft>) => {
    onChange({ ...draft, ...patch })
  }
  return (
    <>
      <Field label="Name" error={error('name')}>
        {(f) => (
          <Input
            id={f.id}
            aria-invalid={f.invalid}
            aria-describedby={f.describedBy}
            value={draft.name}
            placeholder="Eweka"
            autoComplete="off"
            onChange={(e) => {
              set({ name: e.target.value })
            }}
            onBlur={() => {
              touch('name')
            }}
          />
        )}
      </Field>
      <div className="grid grid-cols-[minmax(0,1fr)_6.5rem] gap-3">
        <Field label="Host" error={error('host')}>
          {(f) => (
            <Input
              id={f.id}
              mono
              aria-invalid={f.invalid}
              aria-describedby={f.describedBy}
              value={draft.host}
              placeholder="news.example.com"
              autoComplete="off"
              autoCapitalize="none"
              spellCheck={false}
              onChange={(e) => {
                set({ host: e.target.value })
              }}
              onBlur={() => {
                touch('host')
              }}
            />
          )}
        </Field>
        <Field label="Port" error={error('port')}>
          {(f) => (
            <Input
              id={f.id}
              mono
              inputMode="numeric"
              aria-invalid={f.invalid}
              aria-describedby={f.describedBy}
              value={draft.port}
              onChange={(e) => {
                set({ port: e.target.value, portTouched: true })
              }}
              onBlur={() => {
                touch('port')
              }}
            />
          )}
        </Field>
      </div>
      <Switch
        checked={draft.tls}
        onChange={(tls) => {
          onChange(withTls(draft, tls))
        }}
        label="Use TLS"
        description={`Encrypts the connection. The port follows: ${String(defaultPort(true))} with TLS, ${String(defaultPort(false))} without.`}
      />
      <Field label="Username">
        {(f) => (
          <Input
            id={f.id}
            autoComplete="off"
            autoCapitalize="none"
            spellCheck={false}
            value={draft.username}
            onChange={(e) => {
              set({ username: e.target.value })
            }}
          />
        )}
      </Field>
      <Field
        label="Password"
        hint={
          hasPassword
            ? 'The stored password is never shown. Leave this empty to keep it, or type a new one to replace it.'
            : 'Stored on the server and never shown again.'
        }
      >
        {(f) => (
          <Input
            id={f.id}
            type="password"
            aria-describedby={f.describedBy}
            autoComplete="new-password"
            value={draft.password}
            placeholder={hasPassword ? 'Leave empty to keep the stored password' : ''}
            onChange={(e) => {
              set({ password: e.target.value })
            }}
          />
        )}
      </Field>
      <div className="grid grid-cols-2 gap-3">
        <Field
          label="Connections"
          error={error('connections')}
          hint="No more than your provider's plan allows."
        >
          {(f) => (
            <Input
              id={f.id}
              mono
              inputMode="numeric"
              aria-invalid={f.invalid}
              aria-describedby={f.describedBy}
              value={draft.connections}
              onChange={(e) => {
                set({ connections: e.target.value })
              }}
              onBlur={() => {
                touch('connections')
              }}
            />
          )}
        </Field>
        {showPriority && (
          <Field label="Priority" error={error('priority')} hint="Lowest number is tried first.">
            {(f) => (
              <Input
                id={f.id}
                mono
                inputMode="numeric"
                aria-invalid={f.invalid}
                aria-describedby={f.describedBy}
                value={draft.priority}
                onChange={(e) => {
                  set({ priority: e.target.value })
                }}
                onBlur={() => {
                  touch('priority')
                }}
              />
            )}
          </Field>
        )}
      </div>
      {showEnabled && (
        <Switch
          checked={draft.enabled}
          onChange={(enabled) => {
            set({ enabled })
          }}
          label="Enabled"
          description="A disabled server is kept but not used for downloads."
        />
      )}
    </>
  )
}

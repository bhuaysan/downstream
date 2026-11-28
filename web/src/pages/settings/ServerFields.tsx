import { SecretInput } from '../../components/SecretInput'
import { Checkbox } from '../../components/ui/Choice'
import { Field, Input } from '../../components/ui/Field'
import { FieldGrid, GroupLabel } from './editorGrid'
import { span } from './editorSpans'
import { defaultPort, withTls, type ServerDraft, type ServerField } from './serverForm'

interface Props {
  draft: ServerDraft
  hasPassword: boolean
  showPriority: boolean
  /** The "use this server" box; onboarding leaves it out (a new server is used). */
  showEnabled?: boolean
  /** The stored connection count, shown under the field while it is changed. */
  savedConnections?: number
  error: (key: ServerField) => string | undefined
  touch: (key: ServerField) => void
  onChange: (next: ServerDraft) => void
}

export function ServerFields({
  draft,
  hasPassword,
  showPriority,
  showEnabled = true,
  savedConnections,
  error,
  touch,
  onChange,
}: Props) {
  const set = (patch: Partial<ServerDraft>) => {
    onChange({ ...draft, ...patch })
  }
  const connectionsChanged =
    savedConnections !== undefined && draft.connections.trim() !== String(savedConnections)
  return (
    <FieldGrid>
      <div className={span.third}>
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
      </div>
      <div className={span.twoThirds}>
        <Field label="Host" error={error('host')}>
          {(f) => (
            <Input
              id={f.id}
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
      </div>
      <div className={span.half}>
        <Field
          label="Port"
          error={error('port')}
          hint={`${String(defaultPort(true))} with TLS, ${String(defaultPort(false))} without`}
        >
          {(f) => (
            <Input
              id={f.id}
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
      <div className={`${span.half} flex flex-col gap-1.5`}>
        <GroupLabel>Encryption</GroupLabel>
        <Checkbox
          className="min-h-10"
          label="Use TLS"
          checked={draft.tls}
          onChange={(e) => {
            onChange(withTls(draft, e.target.checked))
          }}
        />
      </div>
      <div className={span.third}>
        <Field
          label="Connections"
          error={error('connections')}
          hint={
            connectionsChanged
              ? `Saved value: ${String(savedConnections)}`
              : "No more than your provider's plan allows."
          }
        >
          {(f) => (
            <Input
              id={f.id}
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
      </div>
      {showPriority && (
        <div className={span.half}>
          <Field label="Priority" error={error('priority')} hint="Lowest number is tried first.">
            {(f) => (
              <Input
                id={f.id}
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
        </div>
      )}
      <div className={span.wideHalf}>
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
      </div>
      <div className={span.wideHalf}>
        <Field
          label="Password"
          hint={
            hasPassword
              ? 'Leave it empty to keep the stored password. It is never shown.'
              : 'Stored on the server and never shown again.'
          }
        >
          {(f) => (
            <SecretInput
              id={f.id}
              aria-describedby={f.describedBy}
              autoComplete="new-password"
              value={draft.password}
              placeholder={hasPassword ? 'Stored password' : ''}
              onChange={(e) => {
                set({ password: e.target.value })
              }}
            />
          )}
        </Field>
      </div>
      {showEnabled && (
        <div className={`${span.third} flex flex-col gap-1.5`}>
          <GroupLabel>Downloads</GroupLabel>
          <Checkbox
            className="min-h-10"
            label="Use this server"
            checked={draft.enabled}
            onChange={(e) => {
              set({ enabled: e.target.checked })
            }}
          />
        </div>
      )}
    </FieldGrid>
  )
}

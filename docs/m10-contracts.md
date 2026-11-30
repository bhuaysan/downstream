# M10 contracts

Frozen APIs for the M10 Phase B tasks ([roadmap-history.md](roadmap-history.md), M10). The doc comments in the code are the full spec; this page is the overview.

## Config: `trusted_proxies`

`internal/config`:

```go
type Config struct {
	// ...
	TrustedProxies TrustedProxies `yaml:"trusted_proxies"`
}

type TrustedProxies []netip.Prefix

func ParseTrustedProxies(entries []string) (TrustedProxies, error)
func (t *TrustedProxies) UnmarshalYAML(n *yaml.Node) error
func (t TrustedProxies) Contains(addr netip.Addr) bool
```

- `config.yaml` takes a YAML list of IPs or CIDRs. `DOWNSTREAM_TRUSTED_PROXIES` takes a comma-separated list that replaces the file's list. Items are trimmed and empty items are skipped. A value with no items left is ignored, like an empty variable. The default is an empty list.
- `Load` parses the list. A bad entry fails `Load` with an error that quotes the entry and names `trusted_proxies` or `DOWNSTREAM_TRUSTED_PROXIES`. Entries with a zone (`fe80::1%eth0`) are rejected.
- Every entry is a masked prefix. A bare IPv4 address becomes a /32 and a bare IPv6 address a /128. `10.0.0.5/8` becomes `10.0.0.0/8`. An IPv4-mapped entry is stored in its IPv4 form: `::ffff:10.0.0.1` becomes `10.0.0.1/32` and `::ffff:10.0.0.0/104` becomes `10.0.0.0/8`. A mapped prefix shorter than /96 is rejected with an error that names the entry.
- `Contains` matches an IPv4-mapped IPv6 address as its IPv4 address and ignores a zone. The zero `Addr` and an empty list never match.

## Cookie `Secure` rule (API task)

The session cookie is `Secure` in two cases:
- the request came in over the daemon's own TLS (`r.TLS != nil`), or
- the request's TCP peer (`r.RemoteAddr`, parsed with `netip.ParseAddrPort`) is in `TrustedProxies`, and `X-Forwarded-Proto` is `https`. The header must hold one value, compared ASCII case-insensitively with surrounding spaces ignored. A comma list or any other value counts as not https.

From any other peer the header is ignored. No other forwarded header is read: `X-Forwarded-For`, `Forwarded` and `X-Real-IP` never change the client address, the origin check or the login limiter. The rule applies to every cookie the API sets: login, setup login, login settings, and the clearing cookie of `DELETE /api/session`. The rule is written in `docs/api.md`, "Session", and `docs/ui-integration.md`. The daemon passes `cfg.TrustedProxies` to the API in `cmd/downstream`.

## Store: engine pause reason (engine and store task)

Migration `0004_pause_reason.sql` adds `jobs.pause_reason TEXT NOT NULL DEFAULT ''`.

`internal/store`:

```go
type Job struct {
	// ...
	PauseReason string // "" unless the engine paused the job on its own
}

func (s *Store) PauseJobWithReason(ctx context.Context, id, reason string) error
```

- `Queue` and `Job` already return `PauseReason`. That part is implemented and tested by `TestMigration0004UpgradesExistingDatabase`.
- `PauseJobWithReason` sets `state = 'paused'` and `pause_reason = reason` in one statement, so a crash cannot save one without the other. Position, `FailureReason` and `StartedAt` stay as they are. On a job that is already paused it replaces the reason. An empty reason is an error, and an unknown id returns `ErrNotFound`. It is implemented, together with the clearing below.
- **Clearing is done by the store in the same statement, never by a separate call.** Every write that moves a job out of paused sets `pause_reason = ''`: `SetJobState` with any state other than paused, finishing into history (`history.go`), and requeueing from history (`postproc.go`). `SetJobState(paused)` for a user's pause leaves the reason unchanged. The engine and store task added this to those three statements.
- Engine use:
  - When the engine pauses a job on its own (`distrust`), it calls `PauseJobWithReason(ctx, id, j.pausedReason)` instead of `SetJobState(paused)`.
  - A resume needs no extra call, because `SetJobState(queued)` clears the reason.
  - At startup the engine copies `rec.PauseReason` into `j.pausedReason` for a paused job.
  - `folderGone` is not stored. At startup it can be recomputed by checking whether the job folder exists.

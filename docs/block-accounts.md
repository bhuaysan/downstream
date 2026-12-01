# Block accounts (M12)

A block account is a prepaid amount of download volume (for example 500 GB) at a news provider, used as a backup server: the primary server has a lower `priority` number, and on a 430 the engine asks the next tier (`internal/engine/doc.go` "Failover"). M12 adds what was missing: a usage counter per server and a quota, so Downstream stops using a block before the provider refuses it. The decisions are in [roadmap-history.md](roadmap-history.md) M12; the API contract is in [api.md](api.md) (Settings, Status). This note says where each part lives and what the later tasks must do.

## Data

Migration `0005_server_usage.sql`:

- `servers.quota_bytes` (0 = no block) and `servers.quota_used_bytes`, both `INTEGER NOT NULL DEFAULT 0`. In Go: `store.Server.QuotaBytes` / `QuotaUsedBytes` (`int64`), `store.ServerInput.QuotaBytes` / `QuotaUsedBytes` (`*int64`, nil keeps on update and means 0 on create).
- `server_usage (server_id, day, articles, bytes)`, primary key `(server_id, day)`. One row per server and local day. M13 (`0006_stats.sql`) rebuilt it without the foreign key and added `server_name` and `missing`: the rows now outlive a deleted server for the statistics, and only "Reset statistics" clears them (`quota_used_bytes` stays).
- `job_servers` stays as it is: per job, deleted with the job, no foreign key on the server.

Usage from before the upgrade is not backfilled.

## Where usage is booked

The engine already counts, per job and server, the articles and raw body bytes a server delivered (`accountLocked` in `internal/engine/finish.go`, `job.usage`). These deltas go to the store in `store.Progress.Servers` with every resume checkpoint. `store.SaveProgress` books each `ServerUsage` delta, in its one transaction:

1. into `job_servers`, only while the job exists (as before);
2. into `server_usage` at the day of `Progress.At`, only while the server exists. It is booked even when the job was deleted in the meantime: the bytes were downloaded;
3. `UPDATE servers SET quota_used_bytes = quota_used_bytes + ? WHERE id = ? AND quota_bytes > 0`. Without a block nothing is counted against one, so a block set later starts at what the owner enters.

`store.ServerUsageTotals(ctx, now)` sums `server_usage` per server: today (the day key of `now`), this month (days with the same `YYYY-MM` prefix) and the total. The API adds it to every `Server` as `usage`.

## Day key

The day key is `YYYY-MM-DD` of the checkpoint time in the daemon's local time zone (`time.Local`, which Go takes from `TZ`). The whole delta of a checkpoint goes to the day the checkpoint ran, so bytes received in the last two seconds before midnight count for the next day. Changing `TZ` does not move old rows.

## Crash safety

Usage is written in the same transaction as the done bits of the segments it paid for, so a crash never counts a segment twice: after a crash, the segments since the last checkpoint are fetched again, and their first download was never saved. Their bytes are not counted at all; together with 430 replies and unusable bodies (which `accountLocked` never counts) this is why Downstream's number is a little below the provider's. The UI says so.

A failed checkpoint puts the usage deltas back (`restoreUsage`), so the next checkpoint saves them. The unsaved usage of a job that leaves the queue first (deleted, failed, finished) moves to an engine-level pending usage (`unlink`) that the next checkpoint saves; `restoreUsage` puts the deltas of such jobs back there.

## When a block is used up

The engine decides, per server with `QuotaBytes > 0`:

- **used** = the stored `QuotaUsedBytes` read when the runner started (or when ReloadServers last read the server) plus every byte the server delivered since that read, saved or not. The engine keeps this in memory per server; it must not read the store on the download path.
- **used up** when used ≥ `QuotaBytes`. The runner of that server stops its workers, saves status `quota-used-up` with `SetServerStatus` and shows warning `server-quota-used-up`, like a rejected login (`serverDown`, state failed). The doc.go "Failover" rule holds: a server's state changes only in its runner or in ReloadServers. The jobs go on with the other servers; segments left without a candidate become missing, as with a disabled server.
- Workers already fetching may overshoot by what is in flight: connections × pipeline depth articles.
- A server whose stored `QuotaUsedBytes` is already at or above `QuotaBytes` is not started (at Run and in ReloadServers); its status is set to `quota-used-up` and the warning is shown.
- **low** when 0 < `QuotaBytes` − used < `QuotaBytes` / 10: warning `server-quota-low` (fixed threshold, no setting). It is replaced by the used-up warning, and not shown while the server has a login or reachability warning.

### Back in use

ReloadServers starts a used-up server again when its `QuotaBytes` or `QuotaUsedBytes` changed so that something is left. A passing connection test alone does not start it: the `r.failed && s.Status == ServerOK` rule in ReloadServers must not apply to a used-up server, and the API's saved-server test keeps `quota-used-up` instead of saving `ok` while the block is used up. ReloadServers saves `ok` when it starts a used-up server with room again (after it stopped the old runner), so the UI shows it as working at once; it also restarts a runner whose in-memory block was used up before the reload but which had not reported it yet. A runner that Run started from stored status `quota-used-up` saves `ok` with its first delivered segment. The API's saved-server test keeps `quota-used-up` only while `QuotaUsedBytes ≥ QuotaBytes`; the stored status alone does not count.

Changing only the quota of a running server (still something left) must not restart its runner: the quota is not part of `serverKey`. ReloadServers updates the runner's quota and its in-memory used amount (new stored value plus deltas not yet saved).

## Login hint

There is no guessing from provider reply texts. When a server with a block (`QuotaBytes > 0`) rejects the login, the existing text gets " If the block is used up, top it up and update the amount in Settings." appended: in the engine's `server-login-failed` warning (`downWarning` in `internal/engine/runner.go`) and in the API's `login-rejected` test message (`internal/api/servers.go`). Exact texts are in [api.md](api.md).

## Sizes in messages

Warnings use decimal units, as providers do: GB = 10⁹ bytes; 1000 GB and more are shown in TB. One decimal below 10 of the unit, whole numbers from 10 on, and a trailing ".0" is dropped: "0.4 GB", "38 GB", "500 GB", "1.5 TB", "2 TB". The mock's `blockSize` (`web/src/api/mock/status.ts`) follows this rule; the engine needs the same formatter.

## What the later tasks do

- **Engine:** the used amount in memory, the stop at the limit, `quota-used-up`, the two warnings, no start at the limit, the restart after a changed quota, the login hint, `Progress.At` set in `collect`, and an update of `doc.go` ("Failover" gets a fourth server state or a note under failed). E2E test with two `nntptest` servers as in the ROADMAP's "Done when".
- **API:** the DTO fields, validation (≥ 0), `usage` from `ServerUsageTotals` in `GET /api/servers` (and in the `Server` returned by `POST` and `PUT`), the saved-server test that keeps `quota-used-up`, the test hint, and a ReloadServers call after a quota change (already made after every server `PUT`).
- **Web:** the "Block account" part in the server editor, what is left and this month's usage in the server list, the two warnings in the run bar. The contract commit added minimal entries for the new status and warning kinds (`RunBar.tsx`, `QueueStates.tsx`, `pages/settings/states.ts`) so the types stay exhaustive; the web task owns their final wording.

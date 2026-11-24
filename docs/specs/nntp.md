# NNTP

Primary sources:
- RFC 3977, Network News Transfer Protocol: https://www.rfc-editor.org/rfc/rfc3977
- RFC 4643, NNTP Extension for Authentication (AUTHINFO): https://www.rfc-editor.org/rfc/rfc4643
- RFC 8143, Using TLS with NNTP: https://www.rfc-editor.org/rfc/rfc8143

Downstream only **reads** articles. We never post.

## Connection
- Port 119 is plain text. Port 563 is **implicit TLS**: the TLS handshake happens before the greeting (RFC 8143). Usenet providers normally offer 563, and some offer extra ports such as 443.
- After connecting, the server sends a greeting:
  - `200` posting allowed
  - `201` posting not allowed (fine for us)
  - `400` service temporarily unavailable. Providers often send this when the account has **too many connections**.
  - `502` service permanently unavailable / access denied
- Lines end with CRLF. Commands are case-insensitive. A command line is at most 512 octets including CRLF (RFC 3977 §3.1).
- Close with `QUIT` → `205`.

## Authentication (RFC 4643)
```
C: AUTHINFO USER <username>
S: 381 Password required
C: AUTHINFO PASS <password>
S: 281 Authentication accepted
```
- `481` credentials rejected. Do **not** retry in a loop; mark the server as failed and surface the error.
- `482` authentication commands issued out of sequence
- `502` command unavailable (for example, already authenticated)
- `480` authentication required. This can come back for *any* command if we forgot to authenticate. A server MUST NOT send 480 in reply to AUTHINFO itself (RFC 4643 §2.2, §2.3.1).
- Meanings confirmed against RFC 4643 (https://www.rfc-editor.org/rfc/rfc4643): 281 accepted (§2.3.2), 381 password required, legacy code, only after AUTHINFO USER (§2.3.1), 481 rejected (§2.3.2), 482 out of sequence (§2.3.1; also SASL protocol errors, §2.4.2), 502 command unavailable when already authenticated (§2.3.1), 480 (§2.2).
- Send AUTHINFO only over TLS unless the user explicitly allows plain text.

## Commands we use
| Command | Success | Purpose |
|---|---|---|
| `BODY <message-id>` | `222` + multi-line body | Fetch the yEnc-encoded body of a segment |
| `STAT <message-id>` | `223` | Check that an article exists without downloading it (server test, availability check) |
| `GROUP <name>` | `211 count low high group` | Select a group. Not needed for message-id lookups; only used for diagnostics. |
| `DATE` | `111 yyyymmddhhmmss` | Cheap keepalive / connection test |
| `CAPABILITIES` | `101` + multi-line list | Optional feature detection |
| `QUIT` | `205` | Close |

Message-ids are sent **with angle brackets**: `BODY <part1of10.abc@example>`. NZB files store them **without** brackets, so add them.

## Error codes that matter
| Code | Meaning | What we do |
|---|---|---|
| `430` | No article with that message-id | Try the next server by priority. Only fail the segment when every server says 430. |
| `423` | No article with that number | Not used (we fetch by message-id) |
| `411` | No such group | Ignore unless diagnosing |
| `400` | Service unavailable / too many connections | Back off, reduce this server's connection count, reconnect later |
| `480` | Authentication required | Authenticate, then retry the command once |
| `481` | Authentication failed | Stop using this server, report it |
| `500` / `501` | Unknown command / syntax error | Bug on our side; log and fail the request |
| `502` | Permanently unavailable / no permission | Providers also send it at the connection limit, so treat it as transient at first (backoff, retry); after repeated 502s over about 20 minutes, stop using this server and report it |

## Multi-line data blocks (RFC 3977 §3.1.1)
- The block ends with a line containing a single `.` (that is, `CRLF.CRLF`).
- **Dot-stuffing:** a line that begins with `.` has an extra `.` added by the server. The client must remove one leading `.` from every line that starts with `..`.
- Unstuff at the NNTP layer, before the yEnc decoder sees the data.
- Do not assume line length. yEnc lines are usually 128 or 256 characters, but this is not guaranteed.

## Pipelining (RFC 3977 §3.5)
- A client may send several commands without waiting for each response. Responses come back in the same order. (RFC 3977 §3.5: servers MUST allow pipelining and MUST process commands in the order sent; the client must not send before the greeting is complete; avoid send/receive deadlocks by keeping data in flight within about 4k octets or reading concurrently.)
- We pipeline `BODY` commands on one connection, with a configurable depth (start with ~4–8 in flight).
- If the connection drops, every command still in flight must be re-queued, not lost.

## Real-world quirks
- Providers limit connections per account (for example 20–50). Exceeding the limit gives `400` or `502` at greeting time, or a dropped connection.
- Some servers close idle connections after ~60 s without notice. Detect this on the next write/read, reconnect and retry the command.
- Backup "block" accounts usually have smaller connection limits. Keep the limit per server, not global.

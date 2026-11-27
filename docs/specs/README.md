# Protocol references

These notes summarize the external formats and protocols Downstream depends on. They exist so that implementation follows the real specs instead of memory.

| File | Covers | Used by |
|---|---|---|
| [nntp.md](nntp.md) | NNTP (RFC 3977), AUTHINFO (RFC 4643), TLS, pipelining | `internal/nntp` |
| [yenc.md](yenc.md) | yEnc 1.3 encoding, headers, CRC32 | `internal/yenc` |
| [nzb.md](nzb.md) | NZB 1.1 XML format | `internal/nzb` |
| [newznab.md](newznab.md) | Newznab indexer API | `internal/indexer`, `internal/search` |
| [external-tools.md](external-tools.md) | par2, unrar, 7z invocation and exit codes | `internal/postproc` |
| [sabnzbd.md](sabnzbd.md) | The SABnzbd API subset that Sonarr, Radarr, Lidarr and Prowlarr call | `internal/api` (`sabnzbd*.go`) |
| [rar5.md](rar5.md) | RAR5 store-method layout, for test fixtures only | `internal/postproc` tests |

## Rules for using these notes
- The **linked primary source wins** over these summaries. If you find a mismatch, fix this file in the same commit.
- Items marked **(verify)** were written from secondary knowledge. Check them against the primary source or a real response before relying on them, then remove the marker.
- Real servers and indexers deviate from the specs. Record every deviation we hit under "Real-world quirks" in the matching file, with the server or indexer name if known.

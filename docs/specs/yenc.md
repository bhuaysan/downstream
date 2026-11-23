# yEnc

Primary source: yEnc 1.3 draft by Jürgen Helbing, http://www.yenc.org/yenc-draft.1.3.txt (mirror the text into `testdata/` if the site disappears). Mirrors: https://sources.debian.org/data/main/p/python-yenc/0.4.0-8/doc/yenc-draft.1.3.txt and https://yence.sourceforge.net/docs/protocol/version1_3_draft.html. Note: on 2026-11-23 the yenc.org URL could not be fetched from the verification tool (no response), so reachability is unconfirmed; claims below were checked against the Debian mirror.

yEnc encodes binary data into 8-bit text with very little overhead (~1–2 %). One file is posted as many articles ("parts"); each NNTP article body contains one yEnc part.

## Structure of one article body
```
=ybegin part=3 total=40 line=128 size=15000000 name=example.part01.rar
=ypart begin=768001 end=1152000
<encoded data lines>
=yend size=384000 part=3 pcrc32=1A2B3C4D crc32=DEADBEEF
```

### `=ybegin`
- `line` = line length the encoder used (informational)
- `size` = size of the **whole decoded file** in bytes
- `part` = part number, 1-based (only in multi-part posts)
- `total` = total number of parts (yEnc 1.2+, may be missing)
- `name` = file name. It is **always the last key and runs to the end of the line**, so it can contain spaces and `=`. Do not split it on whitespace. (Draft 1.3: "The filename must always be the last item on the header line", so it may contain any characters. "Runs to end of line" is the natural reading.)

### `=ypart` (multi-part only)
- `begin` and `end` are **1-based, inclusive** byte offsets into the decoded file. (Draft 1.3, `=ypart` section: "the starting and ending points, in bytes, of the block in the original file". The draft does not state 1-based/inclusive in words; it follows from its example `begin=1 end=100000` with `size=100000` and `begin=400001 end=500000`.)
- Write offset in Go: `begin - 1`. Decoded length must equal `end - begin + 1`.

### `=yend`
- `size` = decoded size of **this part**
- `part` = part number (should match `=ybegin`)
- `pcrc32` = CRC32 of this part's decoded bytes (hex)
- `crc32` = CRC32 of the whole file. Optional, and often only present on the last part.
- CRC is the standard IEEE CRC32 (`hash/crc32.ChecksumIEEE`). Parse hex case-insensitively, and accept values with leading zeros missing.

Single-part posts have no `=ypart` line and no `part` key. The whole file is in one article and `crc32` covers it.

## Encoding rule
For every input byte `b`:
1. `o = (b + 42) mod 256`
2. If `o` is a critical character — `0x00` NUL, `0x0A` LF, `0x0D` CR or `0x3D` `=` — write `=` followed by `(o + 64) mod 256`.
(Draft 1.3 encoding section: `O = (I+42) % 256`; critical characters NUL 00h, LF 0Ah, CR 0Dh and `=` 3Dh "should always be escaped" with `=` followed by the value +64 modulo 256. TAB was removed from the critical list in 1.2.)
3. Encoders may also escape other bytes: TAB (`0x09`) and SPACE (`0x20`) at the start or end of a line, and `.` (`0x2E`) at the start of a line.

## Decoding rule
- Ignore CR and LF; they are line breaks, not data.
- If the byte is `=`: take the next byte `n` and output `(n - 64 - 42) mod 256`.
- Otherwise output `(b - 42) mod 256`.
- Be lenient: **accept an escape on any byte**, not just the critical ones, because encoders differ.
- An `=` at the very end of a line escapes the first byte of the next line (rare, but happens with broken encoders). Handle it; do not crash.
- Lines that start with `=y` are keyword lines, not data. Only `=ybegin`, `=ypart` and `=yend` are defined; ignore unknown `=y...` lines.

## Validation
A part counts as good when all of these hold:
- Decoded length equals `=yend size`, and equals `end - begin + 1` for multi-part or `=ybegin size` for single-part (a single-part article carries the whole file).
- CRC32 of the decoded bytes equals `pcrc32` (or `crc32` for single-part).

If the CRC is wrong, report the segment as damaged but **still write the bytes**. par2 can often repair a slightly damaged block more cheaply than fetching the article from another server.

If `=yend` is missing, the article was truncated. Treat it as damaged.

## Performance
The decoder sits in the hot path. Targets:
- No allocation per byte or per line; decode into a caller-provided buffer.
- Benchmark (`BenchmarkDecode`) with a realistic 750 KB article. The target is well above 1 GB/s on one core.

## Real-world quirks
- Some posters put the real name in the NZB subject and an obfuscated one in `name=` (or the other way round). Keep both.
- `total=` is sometimes missing or wrong. Trust the NZB segment count instead.

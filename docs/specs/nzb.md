# NZB

Primary source: NZB 1.1 DTD and documentation, originally from newzbin. A copy is maintained by the SABnzbd project: https://sabnzbd.org/wiki/extra/nzb-spec (verified 2026-11-23: page exists and documents NZB 1.1; it shows the DOCTYPE only and does not host a standalone DTD file)

An NZB is an XML file that lists the files of a post and the message-ids of every article (segment) that makes up each file.

## Example
```xml
<?xml version="1.0" encoding="utf-8"?>
<!DOCTYPE nzb PUBLIC "-//newzBin//DTD NZB 1.1//EN" "http://www.newzbin.com/DTD/nzb/nzb-1.1.dtd">
<nzb xmlns="http://www.newzbin.com/DTD/2003/nzb">
  <head>
    <meta type="title">Some.Release.2024.1080p</meta>
    <meta type="password">secret</meta>
    <meta type="category">Movies</meta>
  </head>
  <file poster="poster@example.com" date="1700000000"
        subject="Some.Release [01/40] - &quot;some.release.part01.rar&quot; yEnc (1/52)">
    <groups>
      <group>alt.binaries.example</group>
    </groups>
    <segments>
      <segment bytes="768000" number="1">abc123@news.example.com</segment>
      <segment bytes="768000" number="2">abc124@news.example.com</segment>
    </segments>
  </file>
</nzb>
```

## Elements and attributes
Verified against https://sabnzbd.org/wiki/extra/nzb-spec: namespace URI, `poster`/`date`/`subject`, `segment` `bytes`/`number` and `meta type` all match. Spec detail: `poster` is a copy of the From header; `date` is the time the server saw the article and may be unreliable; `subject` has the segment counter replaced by `(1/yy)`; `number` comes from the subject's `(yy/zz)` counter; the spec defines meta types `title`, `tag`, `category`, `password`, and private types should be prefixed `X-` (`name` below is not in the spec, only seen in the wild).
- `<nzb>` uses the namespace `http://www.newzbin.com/DTD/2003/nzb`. Parse with the namespace, but also accept files without it.
- `<head>` is optional. `<meta type="...">` keys seen in the wild: `title`, `password`, `category`, `tag`, `name`. Keep unknown types in a map.
- `<file>`:
  - `poster` — free text
  - `date` — Unix timestamp (seconds), as a string
  - `subject` — the original article subject. The real file name is usually inside `"quotes"`, but not always.
  - Contains `<groups>` (one or more `<group>`) and `<segments>`.
- `<segment>`:
  - `number` — 1-based part number. Segments may be listed **out of order**, and numbers may have gaps. Sort by `number`.
  - `bytes` — size of the **encoded article** (roughly), not the decoded size. Use it for progress estimates only.
  - Text content — the message-id **without** angle brackets. Trim whitespace.

## Deriving the file name
1. The `name=` from the first decoded yEnc header is the most reliable source (but see obfuscation below).
2. Before downloading, take the text inside the first pair of double quotes in `subject`.
3. Otherwise fall back to a sanitized form of the subject.

Always sanitize the result: split on `/` and `\`, drop empty, `.` and `..` elements, join the rest with `_`, then strip leading dots and control characters and replace the wildcards `*` and `?` with `_` (`../../etc/passwd` becomes `etc_passwd`). Names become job folders and archive arguments: 7-Zip expands `*` in its `-o` path, and both 7z and unrar read `*` and `?` in an archive name as wildcards. `[` and `]` are kept; they are not special to either tool.

## Classifying files
Used for the "smart par2" logic and post-processing order. Match on the derived file name, case-insensitively:
- par2 index: `*.par2` that is **not** `*.volNN+NN.par2` (usually the smallest par2 file)
- par2 recovery volume: `*.vol<digits>+<digits>.par2`
- rar volume: `*.rar`, `*.partNN.rar`, `*.rNN`
- 7z volume: `*.7z`, `*.7z.NNN`
- everything else: other (nfo, sfv, mkv, ...)

## Robustness
- Duplicate segments (same number twice): keep the first and log the rest.
- Duplicate files (same subject): keep both but warn.
- Files with zero segments: skip with a warning.
- Limit the size we accept (for example 50 MB of XML) and use `encoding/xml` with a streaming decoder.
- Never resolve external entities or the DTD URL.

## Real-world quirks
- Obfuscated posts use random file names in both subject and yEnc header. The real names come from par2 (planned for later, see ROADMAP).
- Some indexers serve NZBs gzip-compressed. Detect it by the magic bytes, not by Content-Type.

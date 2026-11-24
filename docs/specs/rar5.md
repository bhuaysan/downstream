# RAR5 "store" archives (test fixtures only)

Downstream never writes rar archives. Tests build small RAR5 archives with the "store" method (no compression) so the extraction stage can be tested with `unrar` while `rar` is not installed. This note holds only what that helper needs.

Source: RARLAB, "RAR 5.0 archive format", https://www.rarlab.com/technote.htm. Checked: archives built exactly as below (single, two volumes, rar in rar, `../` / absolute / symlink entries) were accepted by UnRAR 7.23 (M3 planning, see the local checks in [external-tools.md](external-tools.md)).

## Layout
```
signature  52 61 72 21 1A 07 01 00   ("Rar!\x1a\x07\x01\x00")
main archive header
file header + data      (one per file)
end of archive header
```

**vint:** unsigned integer, 7 bits per byte, least significant group first; the high bit (0x80) means "another byte follows".

## Every header
| Field | Type | Notes |
|---|---|---|
| Header CRC32 | uint32 LE | CRC32 (IEEE) of everything from "Header size" to the end of the extra area |
| Header size | vint | bytes from "Header type" to the end of the extra area |
| Header type | vint | 1 main, 2 file, 5 end of archive |
| Header flags | vint | 0x01 extra area present, 0x02 data area present, 0x08 data continues from the previous volume, 0x10 data continues in the next volume |
| Extra area size | vint | only with flag 0x01 |
| Data size | vint | only with flag 0x02; the data follows the header |

## Main archive header (type 1)
Archive flags (vint): 0x01 volume, 0x02 volume number field present. Volume number (vint): only with 0x02; absent in the first volume, 1 in the second, and so on.

## File header (type 2)
| Field | Type | Notes |
|---|---|---|
| File flags | vint | 0x01 directory, 0x02 mtime present, 0x04 CRC32 present |
| Unpacked size | vint | size of the whole file |
| Attributes | vint | Unix mode with host OS 1, e.g. `0o100644`; a symlink `0o120777` |
| mtime | uint32 LE | only with 0x02 |
| Data CRC32 | uint32 LE | only with 0x04. For a file split over volumes: CRC32 of this volume's part in every part except the last, CRC32 of the whole file in the last part |
| Compression info | vint | 0 = version 0, method 0 (store) |
| Host OS | vint | 1 = Unix |
| Name length, name | vint, UTF-8 | `/` separates directories |
| Extra area | | optional records, see below |

Extra record: size (vint, from the type to the end of the record), type (vint), data. **File system redirection** (type 5) makes a link: redirection type (vint, 1 = Unix symlink), flags (vint, 0x01 = target is a directory), name length (vint), target (UTF-8).

## End of archive header (type 5)
End flags (vint): 0x01 = archive is a volume and not the last one.

## Volumes
Name them `name.part1.rar`, `name.part2.rar`, …. Set archive flag 0x01 in every main header and the volume number from the second volume on. Split a file's data: the part in volume k has header flag 0x10 when it continues and 0x08 when it continued from the previous one.

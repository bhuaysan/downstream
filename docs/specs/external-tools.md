# External tools

Post-processing calls these programs instead of reimplementing them. Every call uses `exec.CommandContext(ctx, bin, args...)` — **never a shell** — runs inside the job directory, and saves stdout/stderr to the job log.

Binary paths are configurable. At startup, look up each tool, run its version command and show the result on a status endpoint. A missing tool disables only the stage that needs it.

## par2 (par2cmdline / par2cmdline-turbo)
Sources: https://github.com/Parchive/par2cmdline, https://github.com/animetosho/par2cmdline-turbo (same CLI, much faster).

Install on Fedora: `sudo dnf install par2cmdline`.

```
par2 v -q <index>.par2                 # verify
par2 r -q <index>.par2                 # repair
par2 r -q <index>.par2 <extra files>   # repair, also scanning misnamed files
```
- Pass the **index** `.par2` file; par2 finds the recovery volumes next to it.
- Useful options: `-q` quieter output (`-q -q` = silent); `-N` enables data skipping, i.e. finds badly mispositioned data blocks (off by default; only valid for verify/repair); `-S<n>` skip leeway, +/- distance from the expected block position (default 64, only used with `-N`); `-m<MB>` memory limit; `-t<n>` threads.
  Source: usage text and option parsing in https://github.com/Parchive/par2cmdline/blob/master/src/commandline.cpp (`-q`: "Be more quiet (-q -q gives silence)"; one `-q` = `nlQuiet`, two = `nlSilent`).

Exit codes (par2cmdline `include/par2/libpar2.h`, `enum Result`, "which is also the tool's exit code"; https://github.com/Parchive/par2cmdline/blob/master/include/par2/libpar2.h). par2cmdline-turbo has the same values 0-8 (https://github.com/animetosho/par2cmdline-turbo/blob/turbo/src/libpar2.h). Verified. par2cmdline additionally defines `eCancelled = 9` (operation cancelled by the caller); treat any other non-zero code as failure.

| Code | Meaning | Our action |
|---|---|---|
| 0 | Success (all files OK / repaired) | continue |
| 1 | Repair possible | run repair; if verify-only, fetch held-back recovery volumes if needed |
| 2 | Repair not possible (not enough recovery blocks) | ask the engine for more recovery volumes, then retry; otherwise fail |
| 3 | Invalid command-line arguments | bug: fail with log |
| 4 | Insufficient critical data to verify | fail: par2 set damaged |
| 5 | Repair failed | fail |
| 6 | File I/O error | fail, check disk |
| 7 | Logic error | fail |
| 8 | Out of memory | fail; suggest a `-m` limit |

To decide how many recovery blocks to fetch, parse the verify output line `You need N more recovery blocks to be able to repair.` Do not rely on exit codes alone for this.

Verified output texts (https://github.com/Parchive/par2cmdline/blob/master/src/cli.cpp, all written to stdout):

| Text | Noise level needed |
|---|---|
| `All files are correct, repair is not required.` | printed at `nlQuiet` (so also with one `-q`) |
| `Repair is required.` | `nlQuiet` |
| `Repair is possible.` | `nlQuiet` |
| `Repair is not possible.` followed by `You need N more recovery blocks to be able to repair.` (N = missing blocks minus available recovery blocks) | `nlQuiet` |
| `You have X out of Y data blocks available.` / `You have X recovery blocks available.` | `nlNormal` only: hidden by `-q` |

- The wording is always plural ("1 more recovery blocks"), there is no singular variant. Match with a regexp like `You need (\d+) more recovery blocks? to be able to repair`.
- A single `-q` keeps all the decisive lines. Only `-q -q` (silent) suppresses them. Keep `-q` for verify, never use `-qq`; rely on the exit code (2) when the line is absent.
- The text comes from the current master source; par2cmdline-turbo output was not checked separately and older par2cmdline releases may differ, so keep the exit code as the fallback.

## unrar
Source: RARLAB UnRAR (`unrar` package on Fedora, installed).

```
unrar x -o+ -p- -y <first-volume> <dest-dir>/
```
- `x` extract with full paths; `-o+` overwrite existing; `-y` yes to all; `-p-` avoids the password prompt (a prompt would hang the process).
  - Source (`cmddata.cpp`, `CommandData::ProcessSwitch`, case `P`; read from the mirror https://github.com/aawc/unrar, not the RARLAB tarball): only a bare `-p` prompts. `-p-` has no special case: it sets the literal password `-`, so unrar never prompts and an encrypted archive fails with exit code 11 (wrong password). Not found in the primary RARLAB docs (`rar.txt`). Not testable locally (no `rar` to make an encrypted archive), so also treat a timeout or exit 255 as "password needed" and run unrar with stdin closed.
- Pass a password with `-p<password>` (as one argument) when we support passwords later.
- Give the **first volume** only (`.part01.rar` or `.rar` when `.r00`, `.r01`, … follow). unrar finds the rest.
- After extraction, still check that every extracted path is inside `<dest-dir>` (defence in depth). unrar already strips `..` components and absolute prefixes (drive letters, UNC, leading `/` and `.`) by default: `ConvertPath` in `pathfn.cpp` ("Remove any amount of <d>:\ and any sequence of . and \ in the beginning of path string"). Absolute paths are only extracted with `-ep3`, which `extract.cpp` limits to systems with drive letters; never pass it. Symlinks are only restored with `-ol`, and `-ola` allows absolute link targets; we use neither. Source: mirror https://github.com/aawc/unrar (`pathfn.cpp`, `extract.cpp`, `cmddata.cpp`).

Exit codes (from UnRAR `errhnd.hpp`, `RARX_*` values; verified against the mirror https://github.com/aawc/unrar/blob/master/errhnd.hpp, all 15 values match):

| Code | Meaning |
|---|---|
| 0 | Success |
| 1 | Non-fatal warning |
| 2 | Fatal error |
| 3 | CRC error (damaged data) |
| 4 | Locked archive |
| 5 | Write error |
| 6 | Open error |
| 7 | Wrong command-line option |
| 8 | Not enough memory |
| 9 | Create file error |
| 10 | No files matching the mask/options |
| 11 | Wrong password |
| 12 | Read error |
| 13 | Bad archive |
| 255 | User break |

## 7z
Source: 7-Zip (`7zip` package on Fedora, installed as `7z` / `7zz`).

```
7z x -y -p -o<dest-dir> <archive>
```
- `-o<dir>` has **no space** between the flag and the directory. 7-Zip replaces every `*` in the `-o` path with the archive name (checked with 7-Zip 26.04: `-o/x/Best*Of/_unpack` extracts to `/x/BestMovieOf/_unpack`). Downstream runs 7z in the job directory and passes `-o` relative to it, and refuses a relative path that contains `*`.
- Wildcards: in archive names, `*` and `?` are wildcards to 7z and unrar, and a leading `@` names a list file; `[` and `]` are not special (checked with 7-Zip 26.04 and UnRAR 7.23: `"Show [1].7z"` does not match `Show 1.7z`). Downstream refuses archive names with `*`, `?` or a leading `@`.
- `-p` with an empty value: 7z sets `PasswordEnabled = parser[kPassword].ThereIs` and copies it to `PasswordIsDefined` on the extract callback, and only prompts when `PasswordIsDefined` is false. So `-p` (empty, as one argument) counts as "defined" and does not prompt; an encrypted archive then fails as a wrong password instead of hanging. A dummy `-pX` behaves the same. If the switch is absent, 7z prompts via stdin (EOF on stdin aborts with `E_ABORT`). Sources (https://github.com/ip7z/7zip): `CPP/7zip/UI/Common/ArchiveCommandLine.cpp`, `CPP/7zip/UI/Console/Main.cpp`, `OpenCallbackConsole.cpp` (`Open_CryptoGetTextPassword`), `UserInputUtils.cpp`. The official docs only say "-p{password}" ("Specifies password", https://7-zip.opensource.jp/chm/cmdline/switches/password.htm). Confirmed locally (see "Local checks"): a bare `-p` never prompts.
- `-bd` disables the progress indicator (`options.DisablePercents`; percent output is also off when stdout is not a terminal). `-bb<0-3>` sets the log level (0 = off, default; 1 = names of processed files). Neither is needed for correctness. Source: https://7-zip.opensource.jp/chm/cmdline/switches/bb.htm and `ArchiveCommandLine.cpp`.
- `-snl` stores symbolic links as links, and the docs list it for WIM and TAR only ("Store symbolic links as links (WIM and TAR formats only)", https://7-zip.opensource.jp/chm/cmdline/switches/index.htm). It is not needed for extraction. In `ArchiveCommandLine.cpp`, extraction defaults `SymLinks` to true when `-snl` is absent. After extraction still reject symlinks that point outside the job directory.
- Path safety: `ExtractingFilePath.cpp` (https://github.com/ip7z/7zip/blob/main/CPP/7zip/UI/Common/ExtractingFilePath.cpp) empties `.` and `..` path parts (`Correct_PathPart`) and removes them, and applies root/drive-letter handling only when `absIsAllowed` is true. The documentation does not state this explicitly. Keep the post-extraction path check regardless.
- Handles `.7z`, `.7z.001` multi-volume and `.zip`. It can also read rar, but we prefer unrar for rar.

Exit codes:

| Code | Meaning |
|---|---|
| 0 | No error |
| 1 | Warning (non-fatal, e.g. some files locked) |
| 2 | Fatal error |
| 7 | Command-line error |
| 8 | Not enough memory |
| 255 | User stopped the process |

## Security checklist for every tool call
- Arguments as a list, never through `sh -c`.
- Run with the job directory as working directory and a context timeout.
- Check output paths after extraction (no escapes from the job directory, no symlinks pointing outside it).
- Never put passwords in log lines. Mask arguments that start with `-p` when logging the command.

## Local checks (2026-11, M3 planning)
Run with par2cmdline 1.1.1, UnRAR 7.23 and 7-Zip 26.04 on throwaway files. The rar archives were hand-built RAR5 "stored" archives (see `docs/postproc.md`, "Test fixtures").

- **par2 verify (`v -q`)**: exit 0 / 1 / 2 and the output lines match the table above, including "You need 1 more recovery blocks". N counts only the recovery blocks **not on disk**: with 10 blocks on disk and 20 damaged, N = 10. An unreadable index prints `Main packet not found.` and exits 4.
- **par2 per-file lines with `-q`** (par2cmdline 1.1.1, run 2026-11 on throwaway files): one line per file of the set, `Target: "a.bin" - found.`, `Target: "a.bin" - damaged. Found 9 of 10 data blocks.` or `Target: "b.bin" - missing.`; one line per extra file given on the command line, `File: "obf123" - is a match for "b.bin".` (an intact misnamed copy), `File: "obf123" - found 24 of 25 data blocks from "b.bin".` (a damaged one) or `File: "c.bin" - no data found.`. A target with no block left on disk is **not** shown as a `Target:` line by `v -q`, only as `File: "b.bin" - no data found.`; `r -q` names it after "Verifying repaired files:" (`Target: "b.bin" - found.`). A file can also show `found 3 data blocks from several target files.`. Downstream takes the `Target:` names, and the `File:` names tied to one target ("is a match for" or "found N of M data blocks from" a target) that are not themselves targets, as the files the sets protect; it checks after the repair when one runs. A `.vol` file works as the main argument of `v` and `r` in place of a missing index (it carries the critical packets).
- **par2 repair (`r -q <index> <extra files>`)**: exits 0 and prints `Repair complete.`. It **renames** a misnamed extra file to its target name and keeps the damaged original as `<name>.1` (a backup). Cleanup must delete these backups. `r` with too few blocks exits 2 like verify.
- **7z `-p`** (empty, one argument): never prompts. Encrypted `.7z`, header-encrypted `.7z` and encrypted `.zip` all exit 2 with "Wrong password?" in the output. Without `-p` and stdin at EOF, 7z exits 255 ("Break signaled").
- **7z path safety (zip with `../x`, `/tmp/x` and symlinks)**: `../x` lands as `<dest>/x`, `/tmp/x` as `<dest>/tmp/x`. A symlink to `/etc` is **still created**, rewritten to `<dest>/etc` (absolute, dangling). A relative link that escapes (`../../..`) is replaced by an empty file with "Dangerous link path was ignored", and the run exits 2. So symlinks must still be removed after extraction.
- **unrar path safety**: `../x` and `/tmp/x` are stripped the same way. Links to `/etc` and `../../..` are skipped ("Skipping the potentially unsafe ... link"), exit 1.
- **unrar exit codes seen**: 0 OK (also multi-volume `.part1.rar` + `.part2.rar`); 1 unsafe link skipped; 3 CRC error; 6 missing next volume ("Cannot find volume").
- **par2 target names (source read, not run)**: no hostile `.par2` was built. In the par2cmdline source (`descriptionpacket.cpp`, `TranslateFilenameFromPar2ToLocal`, master) the Unix branch rewrites a name that starts with `/` and every `../` into `%2F` / `%2E%2E`, and prints "Found attempt to write absolute path" / "Found attempt to write parent directory" (`wcFilenameChanged`). `par2repairer.cpp` also refuses to create a file when a directory on the way is a symlink (`HasLinkedDirectory`). Not checked: whether the installed 1.1.1 build and par2cmdline-turbo have exactly this code (older builds may lack the symlink check), and a name that ends in `..` without a slash. In the master `cli.cpp`, `OnWarning` prints the rewrite notices (`wcFilenameChanged`) as `INFO: Found attempt to write ...` at noise level quiet, so they are still shown with a single `-q` (only `-q -q` hides them). A name containing `../` also prints `WARNING: The filename "..." contains ".."` at that level. Older builds print the text without `INFO: `. Downstream therefore treats a line that starts with (`INFO: `) `Found attempt to write` as a hostile set (`postproc.ErrUnsafePar2`); the match is anchored to the line start so a file name cannot trigger it. This detection is not covered by a test. The job directory holds only NZB file names that went through `nzb.SanitizeFileName`, so no symlink can be there when par2 runs.
- **7z multi-volume** `.7z.001`: exit 0; with a volume missing, exit 2 ("Cannot open the file as [7z] archive").
- **Version commands**: `par2 -V` (first line `par2cmdline version 1.1.1`), `unrar` without arguments (banner on line 2), `7z` without arguments (banner on line 2); all exit 0.

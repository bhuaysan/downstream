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
- Useful options: `-q` quieter output; `-N` no data skipping **(verify)**; `-m<MB>` memory limit; `-t<n>` threads.

Exit codes (from par2cmdline `libpar2.h`, **verify**):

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

To decide how many recovery blocks to fetch, parse the verify output line `You need N more recovery blocks to be able to repair.` **(verify exact text)**. Do not rely on exit codes alone for this.

## unrar
Source: RARLAB UnRAR (`unrar` package on Fedora, installed).

```
unrar x -o+ -p- -y <first-volume> <dest-dir>/
```
- `x` extract with full paths; `-o+` overwrite existing; `-y` yes to all; `-p-` never prompt for a password (a prompt would hang the process).
- Pass a password with `-p<password>` (as one argument) when we support passwords later.
- Give the **first volume** only (`.part01.rar` or `.rar` when `.r00`, `.r01`, … follow). unrar finds the rest.
- After extraction, check that every extracted path is inside `<dest-dir>`, because archive entries can contain `../` or absolute paths.

Exit codes (from UnRAR `errhnd.hpp`):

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
- `-o<dir>` has **no space** between the flag and the directory.
- `-p` with an empty value stops the password prompt **(verify: 7z may still prompt; an alternative is `-p""` passed as one empty argument)**.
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

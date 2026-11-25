package postproc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	par2BlockSize = 4096
	// par2File is 25 blocks of par2BlockSize.
	par2FileSize = 25 * par2BlockSize
)

// realPar2 returns Tools that use the installed par2.
func realPar2(t *testing.T) (*Tools, string) {
	t.Helper()
	bin := requireBinary(t, "par2")
	tools := Discover(context.Background(), ToolPaths{Par2: bin})
	if s := statusByName(t, tools, ToolPar2); !s.Available {
		t.Fatalf("Discover(par2=%s) = %+v, want available", bin, s)
	}
	return tools, bin
}

// makePar2Set writes the given random files into dir and creates
// set.par2 with `par2 c`: 4096-byte blocks, one recovery volume holding
// recovery blocks. It returns the original contents by name.
func makePar2Set(t *testing.T, dir, par2Bin string, recovery int, names ...string) map[string][]byte {
	t.Helper()
	orig := make(map[string][]byte, len(names))
	for i, n := range names {
		data := pseudoRandom(par2FileSize, uint32(i+11))
		writeTestFile(t, filepath.Join(dir, n), data)
		orig[n] = data
	}
	args := append([]string{"c", "-q", "-s" + strconv.Itoa(par2BlockSize), "-c" + strconv.Itoa(recovery), "-n1", "set.par2"}, names...)
	if out, code := runCmd(t, dir, par2Bin, args...); code != 0 {
		t.Fatalf("par2 c exit %d:\n%s", code, out)
	}
	return orig
}

// damageBlocks zeroes count blocks of path, starting at block first.
func damageBlocks(t *testing.T, path string, first, count int) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if _, err := f.WriteAt(make([]byte, count*par2BlockSize), int64(first*par2BlockSize)); err != nil {
		t.Fatal(err)
	}
}

var needBlocksRE = regexp.MustCompile(`You need (\d+) more recovery blocks`)

func TestParseNeedBlocks(t *testing.T) {
	tests := []struct {
		name   string
		out    string
		want   int
		wantOK bool
	}{
		{
			// external-tools.md "Verified output texts"
			name:   "the line as par2 prints it",
			out:    "Repair is not possible.\nYou need 5 more recovery blocks to be able to repair.\n",
			want:   5,
			wantOK: true,
		},
		{
			// external-tools.md: the wording is always plural, "1 more recovery blocks".
			name:   "one block still uses the plural",
			out:    "You need 1 more recovery blocks to be able to repair.\n",
			want:   1,
			wantOK: true,
		},
		{
			// external-tools.md: the suggested regexp has "blocks?", so a
			// singular variant in another par2 build is accepted too.
			name:   "singular variant",
			out:    "You need 1 more recovery block to be able to repair.\n",
			want:   1,
			wantOK: true,
		},
		{
			name:   "large number",
			out:    "You need 123456 more recovery blocks to be able to repair.\n",
			want:   123456,
			wantOK: true,
		},
		{
			name: "surrounded by the other lines of a verify run",
			out: "Loading \"set.par2\".\nLoading \"set.par2\".\nLoading \"set.vol00+10.par2\".\n" +
				"Target: \"data.bin\" - damaged. Found 10 of 25 data blocks.\n\n" +
				"Repair is required.\nRepair is not possible.\n" +
				"You need 15 more recovery blocks to be able to repair.\n",
			want:   15,
			wantOK: true,
		},
		{
			name:   "CRLF line endings",
			out:    "Repair is not possible.\r\nYou need 12 more recovery blocks to be able to repair.\r\n",
			want:   12,
			wantOK: true,
		},
		{
			name:   "no trailing newline",
			out:    "You need 3 more recovery blocks to be able to repair.",
			want:   3,
			wantOK: true,
		},
		{
			name:   "text before the sentence on the same line",
			out:    "note: You need 9 more recovery blocks to be able to repair. (end)\n",
			want:   9,
			wantOK: true,
		},
		{
			name: "line absent",
			out:  "Repair is required.\nRepair is not possible.\n",
		},
		{
			name: "repair is possible output",
			out:  "Repair is required.\nRepair is possible.\n",
		},
		{
			name: "empty output",
			out:  "",
		},
		{
			name: "number missing",
			out:  "You need more recovery blocks to be able to repair.\n",
		},
		{
			name: "negative number",
			out:  "You need -3 more recovery blocks to be able to repair.\n",
		},
		{
			name: "other wording",
			out:  "You need 3 more blocks.\n",
		},
		{
			// A count that does not fit an int must not be reported as a
			// number.
			name: "number too large for an int",
			out:  "You need 99999999999999999999999 more recovery blocks to be able to repair.\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := parseNeedBlocks([]byte(tt.out))
			if ok != tt.wantOK {
				t.Fatalf("parseNeedBlocks ok = %v, want %v", ok, tt.wantOK)
			}
			if ok && got != tt.want {
				t.Errorf("parseNeedBlocks = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestParseNeedBlocks_NilInput(t *testing.T) {
	if _, ok := parseNeedBlocks(nil); ok {
		t.Error("parseNeedBlocks(nil) ok = true")
	}
}

func TestVerify_RealPar2(t *testing.T) {
	tests := []struct {
		name string
		// setup creates the set in dir and returns the extra files.
		setup    func(t *testing.T, dir, par2Bin string) []string
		wantCode Par2Code
		// wantNeed is checked only with Par2RepairNotPossible.
		wantNeed int
	}{
		{
			// external-tools.md "Exit codes": 0 = all files OK.
			name: "intact set exits 0",
			setup: func(t *testing.T, dir, par2Bin string) []string {
				makePar2Set(t, dir, par2Bin, 10, "data.bin")
				return nil
			},
			wantCode: Par2Success,
		},
		{
			// 1 = repair possible: 3 damaged blocks, 10 recovery blocks.
			name: "a few damaged blocks exit 1",
			setup: func(t *testing.T, dir, par2Bin string) []string {
				makePar2Set(t, dir, par2Bin, 10, "data.bin")
				damageBlocks(t, filepath.Join(dir, "data.bin"), 2, 3)
				return nil
			},
			wantCode: Par2RepairPossible,
		},
		{
			// 2 = not enough blocks: 15 damaged, 10 recovery, "You need 5
			// more recovery blocks" (N = missing blocks minus available
			// recovery blocks, external-tools.md "Local checks").
			name: "too many damaged blocks exit 2 and need 5",
			setup: func(t *testing.T, dir, par2Bin string) []string {
				makePar2Set(t, dir, par2Bin, 10, "data.bin")
				damageBlocks(t, filepath.Join(dir, "data.bin"), 2, 15)
				return nil
			},
			wantCode: Par2RepairNotPossible,
			wantNeed: 5,
		},
		{
			name: "missing target file exits 2 and needs all 25 blocks minus 10",
			setup: func(t *testing.T, dir, par2Bin string) []string {
				makePar2Set(t, dir, par2Bin, 10, "data.bin")
				if err := os.Remove(filepath.Join(dir, "data.bin")); err != nil {
					t.Fatal(err)
				}
				return nil
			},
			wantCode: Par2RepairNotPossible,
			wantNeed: 15,
		},
		{
			// extra files are scanned for misnamed data: an intact
			// "obf" counts as data.bin, so a rename is needed (exit 1).
			name: "misnamed intact extra file is found",
			setup: func(t *testing.T, dir, par2Bin string) []string {
				makePar2Set(t, dir, par2Bin, 10, "data.bin")
				if err := os.Rename(filepath.Join(dir, "data.bin"), filepath.Join(dir, "obf")); err != nil {
					t.Fatal(err)
				}
				return []string{"obf"}
			},
			wantCode: Par2RepairPossible,
		},
		{
			name: "without the extra file the same set needs more blocks",
			setup: func(t *testing.T, dir, par2Bin string) []string {
				makePar2Set(t, dir, par2Bin, 10, "data.bin")
				if err := os.Rename(filepath.Join(dir, "data.bin"), filepath.Join(dir, "obf")); err != nil {
					t.Fatal(err)
				}
				return nil
			},
			wantCode: Par2RepairNotPossible,
			wantNeed: 15,
		},
		{
			name: "two files, damage spread over both",
			setup: func(t *testing.T, dir, par2Bin string) []string {
				makePar2Set(t, dir, par2Bin, 10, "a.bin", "b.bin")
				damageBlocks(t, filepath.Join(dir, "a.bin"), 0, 4)
				damageBlocks(t, filepath.Join(dir, "b.bin"), 10, 4)
				return nil
			},
			wantCode: Par2RepairPossible,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tools, bin := realPar2(t)
			dir := t.TempDir()
			extra := tt.setup(t, dir, bin)

			res, err := tools.Verify(context.Background(), dir, "set.par2", extra)
			if err != nil {
				t.Fatalf("Verify error = %v, want nil (a non-zero exit is not an error)", err)
			}
			if res.Code != tt.wantCode {
				t.Fatalf("Code = %d, want %d\noutput:\n%s", res.Code, tt.wantCode, res.Output)
			}
			if len(res.Output) == 0 {
				t.Error("Output is empty, want the par2 output")
			}
			if tt.wantCode == Par2RepairNotPossible {
				if res.NeedBlocks != tt.wantNeed {
					t.Errorf("NeedBlocks = %d, want %d\noutput:\n%s", res.NeedBlocks, tt.wantNeed, res.Output)
				}
				// The number must be the N par2 printed.
				m := needBlocksRE.FindSubmatch(res.Output)
				if m == nil {
					t.Fatalf("output has no \"You need N more recovery blocks\" line:\n%s", res.Output)
				}
				if n, _ := strconv.Atoi(string(m[1])); n != res.NeedBlocks {
					t.Errorf("NeedBlocks = %d, output says %d", res.NeedBlocks, n)
				}
			}
		})
	}
}

func TestVerify_RealPar2DoesNotChangeFiles(t *testing.T) {
	tools, bin := realPar2(t)
	dir := t.TempDir()
	makePar2Set(t, dir, bin, 10, "data.bin")
	damageBlocks(t, filepath.Join(dir, "data.bin"), 2, 3)
	before := readTestFile(t, filepath.Join(dir, "data.bin"))

	if _, err := tools.Verify(context.Background(), dir, "set.par2", nil); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(readTestFile(t, filepath.Join(dir, "data.bin")), before) {
		t.Error("verify changed data.bin")
	}
	if _, err := os.Stat(filepath.Join(dir, "data.bin.1")); err == nil {
		t.Error("verify created a backup")
	}
}

func TestRepair_RealPar2(t *testing.T) {
	tests := []struct {
		name string
		// setup creates the set and returns the extra files and the
		// expected repaired contents by name.
		setup func(t *testing.T, dir, par2Bin string) (extra []string, want map[string][]byte)
		// wantBackups are relative to dir.
		wantBackups []string
		// keepsOlder: data.bin.1 existed before and must be untouched.
		keepsOlder bool
	}{
		{
			// external-tools.md "Local checks": the damaged original is kept
			// as "<name>.1".
			name: "damaged file leaves a .1 backup",
			setup: func(t *testing.T, dir, par2Bin string) ([]string, map[string][]byte) {
				orig := makePar2Set(t, dir, par2Bin, 10, "data.bin")
				damageBlocks(t, filepath.Join(dir, "data.bin"), 2, 3)
				return nil, orig
			},
			wantBackups: []string{"data.bin.1"},
		},
		{
			// A misnamed extra file that is intact is renamed to its target
			// name: no backup.
			name: "misnamed intact extra file is renamed, no backup",
			setup: func(t *testing.T, dir, par2Bin string) ([]string, map[string][]byte) {
				orig := makePar2Set(t, dir, par2Bin, 10, "data.bin")
				if err := os.Rename(filepath.Join(dir, "data.bin"), filepath.Join(dir, "obf")); err != nil {
					t.Fatal(err)
				}
				return []string{"obf"}, orig
			},
			wantBackups: nil,
		},
		{
			// The damaged data.bin is moved aside as data.bin.1 and the
			// intact misnamed copy takes its place.
			name: "damaged target plus misnamed extra file",
			setup: func(t *testing.T, dir, par2Bin string) ([]string, map[string][]byte) {
				orig := makePar2Set(t, dir, par2Bin, 10, "data.bin")
				writeTestFile(t, filepath.Join(dir, "obf"), orig["data.bin"])
				damageBlocks(t, filepath.Join(dir, "data.bin"), 2, 3)
				return []string{"obf"}, orig
			},
			wantBackups: []string{"data.bin.1"},
		},
		{
			name: "two damaged files leave two backups",
			setup: func(t *testing.T, dir, par2Bin string) ([]string, map[string][]byte) {
				orig := makePar2Set(t, dir, par2Bin, 12, "a.bin", "b.bin")
				damageBlocks(t, filepath.Join(dir, "a.bin"), 0, 3)
				damageBlocks(t, filepath.Join(dir, "b.bin"), 10, 3)
				return nil, orig
			},
			wantBackups: []string{"a.bin.1", "b.bin.1"},
		},
		{
			// par2 does not overwrite an older data.bin.1; it uses .2. Only
			// backups this run created are returned, so cleanup never
			// deletes a user's file.
			name: "an existing .1 file is not reported, par2 uses .2",
			setup: func(t *testing.T, dir, par2Bin string) ([]string, map[string][]byte) {
				orig := makePar2Set(t, dir, par2Bin, 10, "data.bin")
				writeTestFile(t, filepath.Join(dir, "data.bin.1"), []byte("older"))
				damageBlocks(t, filepath.Join(dir, "data.bin"), 2, 3)
				return nil, orig
			},
			wantBackups: []string{"data.bin.2"},
			keepsOlder:  true,
		},
		{
			name: "nothing to repair leaves no backup",
			setup: func(t *testing.T, dir, par2Bin string) ([]string, map[string][]byte) {
				orig := makePar2Set(t, dir, par2Bin, 10, "data.bin")
				return nil, orig
			},
			wantBackups: nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tools, bin := realPar2(t)
			dir := t.TempDir()
			extra, want := tt.setup(t, dir, bin)

			res, backups, err := tools.Repair(context.Background(), dir, "set.par2", extra)
			if err != nil {
				t.Fatalf("Repair error = %v", err)
			}
			if res.Code != Par2Success {
				t.Fatalf("Code = %d, want 0\noutput:\n%s", res.Code, res.Output)
			}
			got := slices.Clone(backups)
			slices.Sort(got)
			if !slices.Equal(got, tt.wantBackups) && (len(got) != 0 || len(tt.wantBackups) != 0) {
				t.Errorf("backups = %q, want %q", got, tt.wantBackups)
			}
			for _, b := range backups {
				if filepath.IsAbs(b) {
					t.Errorf("backup %q is absolute, want relative to dir", b)
				}
				if _, err := os.Stat(filepath.Join(dir, b)); err != nil {
					t.Errorf("backup %q does not exist: %v", b, err)
				}
			}
			for name, content := range want {
				if got := readTestFile(t, filepath.Join(dir, name)); !bytes.Equal(got, content) {
					t.Errorf("%s was not repaired (%d bytes)", name, len(got))
				}
			}
			if tt.keepsOlder {
				if got := readTestFile(t, filepath.Join(dir, "data.bin.1")); string(got) != "older" {
					t.Errorf("the older data.bin.1 was changed: %q", got)
				}
			}
		})
	}
}

func TestRepair_RealPar2NotEnoughBlocks(t *testing.T) {
	// external-tools.md "Local checks": r with too few blocks exits 2 like
	// verify, and prints the same "You need N" line.
	tools, bin := realPar2(t)
	dir := t.TempDir()
	makePar2Set(t, dir, bin, 10, "data.bin")
	damageBlocks(t, filepath.Join(dir, "data.bin"), 2, 15)

	res, backups, err := tools.Repair(context.Background(), dir, "set.par2", nil)
	if err != nil {
		t.Fatalf("Repair error = %v, want nil", err)
	}
	if res.Code != Par2RepairNotPossible || res.NeedBlocks != 5 {
		t.Errorf("Code = %d, NeedBlocks = %d, want 2 and 5\noutput:\n%s", res.Code, res.NeedBlocks, res.Output)
	}
	if len(backups) != 0 {
		t.Errorf("backups = %q, want none", backups)
	}
}

// fakePar2 returns Tools whose par2 is a script with the given body. The
// script answers the version command itself.
func fakePar2(t *testing.T, body string) *Tools {
	t.Helper()
	emptyPath(t)
	p := versionScript(t, t.TempDir(), "par2", "fake par2 1.0", body)
	tools := Discover(context.Background(), ToolPaths{Par2: p})
	if s := statusByName(t, tools, ToolPar2); !s.Available {
		t.Fatalf("fake par2 not available: %+v", s)
	}
	return tools
}

// par2Runner lets a test run Verify and Repair through one code path.
type par2Runner struct {
	name string
	run  func(ctx context.Context, tools *Tools, dir, index string, extra []string) (Par2Result, []string, error)
}

var par2Runners = []par2Runner{
	{"Verify", func(ctx context.Context, tools *Tools, dir, index string, extra []string) (Par2Result, []string, error) {
		res, err := tools.Verify(ctx, dir, index, extra)
		return res, nil, err
	}},
	{"Repair", func(ctx context.Context, tools *Tools, dir, index string, extra []string) (Par2Result, []string, error) {
		return tools.Repair(ctx, dir, index, extra)
	}},
}

func TestPar2_ExitCodesAreReturnedNotErrors(t *testing.T) {
	// external-tools.md "Exit codes": 3..8 are failures the caller turns
	// into a job failure; 9 (eCancelled) and anything else are failures
	// too. The runner reports them as Code, not as error.
	for _, r := range par2Runners {
		for _, code := range []int{3, 4, 5, 6, 7, 8, 9, 100} {
			t.Run(fmt.Sprintf("%s exit %d", r.name, code), func(t *testing.T) {
				tools := fakePar2(t, fmt.Sprintf("echo 'boom %d'; exit %d", code, code))
				res, _, err := r.run(context.Background(), tools, t.TempDir(), "set.par2", nil)
				if err != nil {
					t.Fatalf("error = %v, want nil", err)
				}
				if int(res.Code) != code {
					t.Errorf("Code = %d, want %d", res.Code, code)
				}
				if !strings.Contains(string(res.Output), fmt.Sprintf("boom %d", code)) {
					t.Errorf("Output = %q, want the tool output", res.Output)
				}
			})
		}
	}
}

func TestPar2_ExitCodes0To2WithFakeTool(t *testing.T) {
	for _, r := range par2Runners {
		for _, code := range []Par2Code{Par2Success, Par2RepairPossible, Par2RepairNotPossible} {
			t.Run(fmt.Sprintf("%s exit %d", r.name, code), func(t *testing.T) {
				tools := fakePar2(t, fmt.Sprintf("echo output; exit %d", code))
				res, _, err := r.run(context.Background(), tools, t.TempDir(), "set.par2", nil)
				if err != nil {
					t.Fatalf("error = %v, want nil", err)
				}
				if res.Code != code {
					t.Errorf("Code = %d, want %d", res.Code, code)
				}
			})
		}
	}
}

func TestPar2_NeedBlocksFromOutputWithFakeTool(t *testing.T) {
	tests := []struct {
		name string
		body string
		want int
	}{
		{
			name: "line on stdout",
			body: `printf 'Repair is not possible.\nYou need 7 more recovery blocks to be able to repair.\n'; exit 2`,
			want: 7,
		},
		{
			name: "line on stderr",
			body: `printf 'You need 4 more recovery blocks to be able to repair.\n' >&2; exit 2`,
			want: 4,
		},
		{
			// external-tools.md: keep the exit code as the fallback; the
			// result says -1 so the engine asks for all held-back blocks
			// (docs/postproc.md, "Asking the engine for more recovery
			// blocks", step 5).
			name: "line missing gives -1",
			body: `printf 'Repair is not possible.\n'; exit 2`,
			want: -1,
		},
		{
			name: "no output at all gives -1",
			body: `exit 2`,
			want: -1,
		},
	}
	for _, r := range par2Runners {
		for _, tt := range tests {
			t.Run(r.name+" "+tt.name, func(t *testing.T) {
				tools := fakePar2(t, tt.body)
				res, _, err := r.run(context.Background(), tools, t.TempDir(), "set.par2", nil)
				if err != nil {
					t.Fatal(err)
				}
				if res.Code != Par2RepairNotPossible {
					t.Fatalf("Code = %d, want 2", res.Code)
				}
				if res.NeedBlocks != tt.want {
					t.Errorf("NeedBlocks = %d, want %d", res.NeedBlocks, tt.want)
				}
			})
		}
	}
}

func TestPar2_Arguments(t *testing.T) {
	// docs/postproc.md "State machine": `par2 v -q <index> <other
	// files>` and `par2 r -q ...`, run in the job directory.
	tests := []struct {
		name    string
		run     func(ctx context.Context, tools *Tools, dir, index string, extra []string) (Par2Result, []string, error)
		extra   []string
		wantArg []string
	}{
		{"verify without extra files", par2Runners[0].run, nil, []string{"v", "-q", "set.par2"}},
		{"verify with extra files", par2Runners[0].run, []string{"obf1", "sub/obf 2.bin"}, []string{"v", "-q", "set.par2", "obf1", "sub/obf 2.bin"}},
		{"repair without extra files", par2Runners[1].run, nil, []string{"r", "-q", "set.par2"}},
		{"repair with extra files", par2Runners[1].run, []string{"obf1", "a;b $x"}, []string{"r", "-q", "set.par2", "obf1", "a;b $x"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := t.TempDir()
			tools := fakePar2(t, `printf '%s\n' "$@" > '`+filepath.Join(rec, "args")+`'; pwd -P > '`+filepath.Join(rec, "pwd")+`'; exit 0`)
			dir := t.TempDir()

			if _, _, err := tt.run(context.Background(), tools, dir, "set.par2", tt.extra); err != nil {
				t.Fatal(err)
			}
			got := strings.Split(strings.TrimSuffix(string(readTestFile(t, filepath.Join(rec, "args"))), "\n"), "\n")
			if !slices.Equal(got, tt.wantArg) {
				t.Errorf("args = %q, want %q", got, tt.wantArg)
			}
			wantDir, err := filepath.EvalSymlinks(dir)
			if err != nil {
				t.Fatal(err)
			}
			if pwd := strings.TrimSpace(string(readTestFile(t, filepath.Join(rec, "pwd")))); pwd != wantDir {
				t.Errorf("working directory = %q, want the job directory %q", pwd, wantDir)
			}
		})
	}
}

func TestPar2_OutputHasStdoutAndStderr(t *testing.T) {
	for _, r := range par2Runners {
		t.Run(r.name, func(t *testing.T) {
			tools := fakePar2(t, `echo 'to stdout'; echo 'to stderr' >&2; exit 1`)
			res, _, err := r.run(context.Background(), tools, t.TempDir(), "set.par2", nil)
			if err != nil {
				t.Fatal(err)
			}
			out := string(res.Output)
			if !strings.Contains(out, "to stdout") || !strings.Contains(out, "to stderr") {
				t.Errorf("Output = %q, want stdout and stderr", out)
			}
		})
	}
}

func TestPar2_OutputIsCappedToTheTail(t *testing.T) {
	// postproc.go MaxOutput: the tail of the output is kept.
	for _, r := range par2Runners {
		t.Run(r.name, func(t *testing.T) {
			tools := fakePar2(t, `echo FIRSTLINE; head -c 200000 /dev/zero | tr '\0' x; echo; echo LASTLINE; exit 1`)
			res, _, err := r.run(context.Background(), tools, t.TempDir(), "set.par2", nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Output) > MaxOutput {
				t.Errorf("len(Output) = %d, want at most MaxOutput (%d)", len(res.Output), MaxOutput)
			}
			if !bytes.Contains(res.Output, []byte("LASTLINE")) {
				t.Error("Output lost the last line")
			}
			if bytes.Contains(res.Output, []byte("FIRSTLINE")) {
				t.Error("Output kept the first line of 200 KB, want only the tail")
			}
			if len(res.Output) < MaxOutput/2 {
				t.Errorf("len(Output) = %d, want close to MaxOutput (%d)", len(res.Output), MaxOutput)
			}
		})
	}
}

func TestPar2_NeedBlocksIsFoundWhenOutputIsLong(t *testing.T) {
	// The line is parsed from the whole output, not only from the kept
	// tail, so a long list of "Target:" lines after it cannot lose it.
	for _, r := range par2Runners {
		t.Run(r.name, func(t *testing.T) {
			tools := fakePar2(t, `echo 'You need 8 more recovery blocks to be able to repair.'; head -c 200000 /dev/zero | tr '\0' x; echo; exit 2`)
			res, _, err := r.run(context.Background(), tools, t.TempDir(), "set.par2", nil)
			if err != nil {
				t.Fatal(err)
			}
			if res.NeedBlocks != 8 {
				t.Errorf("NeedBlocks = %d, want 8", res.NeedBlocks)
			}
		})
	}
}

func TestPar2_ToolMissing(t *testing.T) {
	for _, r := range par2Runners {
		t.Run(r.name, func(t *testing.T) {
			emptyPath(t)
			tools := Discover(context.Background(), ToolPaths{})
			_, _, err := r.run(context.Background(), tools, t.TempDir(), "set.par2", nil)
			if !errors.Is(err, ErrToolMissing) {
				t.Errorf("error = %v, want ErrToolMissing", err)
			}
		})
	}
}

func TestPar2_ConfiguredToolMissing(t *testing.T) {
	for _, r := range par2Runners {
		t.Run(r.name, func(t *testing.T) {
			emptyPath(t)
			tools := Discover(context.Background(), ToolPaths{Par2: filepath.Join(t.TempDir(), "no-such-par2")})
			_, _, err := r.run(context.Background(), tools, t.TempDir(), "set.par2", nil)
			if !errors.Is(err, ErrToolMissing) {
				t.Errorf("error = %v, want ErrToolMissing", err)
			}
		})
	}
}

func TestPar2_StartFailureIsAnError(t *testing.T) {
	// "err is set only when par2 could not run": a job directory that
	// does not exist is a start failure, not a par2 exit code.
	for _, r := range par2Runners {
		t.Run(r.name, func(t *testing.T) {
			tools := fakePar2(t, "exit 0")
			missing := filepath.Join(t.TempDir(), "no-such-dir")
			_, _, err := r.run(context.Background(), tools, missing, "set.par2", nil)
			if err == nil {
				t.Fatal("error = nil, want a start failure")
			}
			if errors.Is(err, ErrToolMissing) {
				t.Errorf("error = %v, must not be ErrToolMissing: the tool is installed", err)
			}
		})
	}
}

// waitForFile waits until path exists.
func waitForFile(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("%s did not appear", path)
}

func TestPar2_ContextEndsTheTool(t *testing.T) {
	type ctxCase struct {
		name string
		mk   func() (context.Context, context.CancelFunc)
		want error
		// cancelAfterStart cancels once the tool is running.
		cancelAfterStart bool
	}
	cases := []ctxCase{
		{
			name:             "cancel",
			mk:               func() (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) },
			want:             context.Canceled,
			cancelAfterStart: true,
		},
		{
			name: "deadline",
			mk: func() (context.Context, context.CancelFunc) {
				return context.WithTimeout(context.Background(), 400*time.Millisecond)
			},
			want: context.DeadlineExceeded,
		},
	}
	for _, r := range par2Runners {
		for _, c := range cases {
			t.Run(r.name+" "+c.name, func(t *testing.T) {
				rec := t.TempDir()
				started := filepath.Join(rec, "started")
				tools := fakePar2(t, `: > '`+started+`'; exec sleep 60`)
				ctx, cancel := c.mk()
				defer cancel()

				type result struct {
					res Par2Result
					err error
				}
				done := make(chan result, 1)
				go func() {
					res, _, err := r.run(ctx, tools, t.TempDir(), "set.par2", nil)
					done <- result{res, err}
				}()
				if c.cancelAfterStart {
					waitForFile(t, started)
					cancel()
				}
				select {
				case got := <-done:
					if !errors.Is(got.err, c.want) {
						t.Errorf("error = %v, want %v", got.err, c.want)
					}
				case <-time.After(10 * time.Second):
					t.Fatal("par2 was not stopped by the context")
				}
			})
		}
	}
}

func TestPar2_ContextEndsToolThatLeavesAChildBehind(t *testing.T) {
	// docs/postproc.md "Running the tools": WaitDelay is set so a killed
	// tool cannot hang Wait. The shell is killed, its "sleep" child keeps
	// the output pipe open.
	tools := fakePar2(t, `sleep 60 & wait`)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	done := make(chan error, 1)
	go func() {
		_, err := tools.Verify(ctx, t.TempDir(), "set.par2", nil)
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("error = %v, want context.DeadlineExceeded", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("Verify hung on a killed tool whose child keeps the pipe open")
	}
}

func TestParseProtected(t *testing.T) {
	// par2 -q prints one line per target and per extra file that holds
	// data (docs/specs/external-tools.md, "Local checks").
	m := func(file, target string) Par2Match { return Par2Match{File: file, Target: target} }
	tests := []struct {
		name       string
		out        string
		targets    []string
		incomplete []string
		matched    []Par2Match
	}{
		{"targets", "Loading \"set.par2\".\nTarget: \"b.bin\" - found.\nTarget: \"a b.bin\" - damaged. Found 9 of 10 data blocks.\nTarget: \"c.bin\" - missing.\n",
			[]string{"a b.bin", "b.bin", "c.bin"}, []string{"a b.bin", "c.bin"}, nil},
		{"misnamed file", "Target: \"b.bin\" - missing.\nFile: \"obf123\" - is a match for \"b.bin\".\n",
			[]string{"b.bin"}, []string{"b.bin"}, []Par2Match{m("obf123", "b.bin")}},
		{"damaged misnamed file", "File: \"obf123\" - found 24 of 25 data blocks from \"b.bin\".\n", nil, nil, []Par2Match{m("obf123", "b.bin")}},
		{"several targets is no match", "File: \"part\" - found 3 data blocks from several target files.\n", nil, nil, nil},
		{"file without data", "File: \"c.bin\" - no data found.\n", nil, nil, nil},
		{"not at the line start", "x Target: \"evil\" - found.\n", nil, nil, nil},
		{"target with data of another target", "Target: \"a\" - found 3 of 10 data blocks from \"b\".\n", []string{"a"}, []string{"a"}, nil},
		{"INFO prefix", "INFO: Target: \"i.bin\" - found.\n", []string{"i.bin"}, nil, nil},
		{"quote in a name", "Target: \"a\"b.bin\" - found.\n", []string{"a\"b.bin"}, nil, nil},
		{"CRLF", "Target: \"w.bin\" - found.\r\n", []string{"w.bin"}, nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseProtected([]byte(tt.out))
			if !slices.Equal(got.targets, tt.targets) || !slices.Equal(got.incomplete, tt.incomplete) || !slices.Equal(got.matched, tt.matched) {
				t.Errorf("parseProtected = %+v, want targets %q incomplete %q matched %v", got, tt.targets, tt.incomplete, tt.matched)
			}
		})
	}
}

func TestVerifyReportsProtectedFiles(t *testing.T) {
	tools, bin := realPar2(t)
	dir := t.TempDir()
	makePar2Set(t, dir, bin, 4, "a.bin", "b.bin")
	if err := os.Rename(filepath.Join(dir, "b.bin"), filepath.Join(dir, "obf")); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, "c.bin"), []byte("other"))

	res, err := tools.Verify(context.Background(), dir, "set.par2", []string{"a.bin", "obf", "c.bin"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"a.bin", "b.bin"}; !slices.Equal(res.Targets, want) {
		t.Errorf("Targets = %q, want %q\n%s", res.Targets, want, res.Output)
	}
	if want := []Par2Match{{File: "obf", Target: "b.bin"}}; !slices.Equal(res.Matched, want) {
		t.Errorf("Matched = %q, want %q\n%s", res.Matched, want, res.Output)
	}
}

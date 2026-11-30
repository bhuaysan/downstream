package postproc

import (
	"bytes"
	"testing"
)

// corruptRAR5 returns a single-volume archive of one file whose data no
// longer matches its CRC32, so unrar fails on it (exit 3, CRC error).
func corruptRAR5(t *testing.T, name string, data []byte) []byte {
	t.Helper()
	b := buildRAR5([]rarEntry{{Name: name, Data: data}})
	i := bytes.Index(b, data)
	if i < 0 {
		t.Fatal("stored data not found in the archive")
	}
	b[i+len(data)/2] ^= 0xff
	return b
}

func TestProcess_BrokenNestedArchiveIsLeftAsAFile(t *testing.T) {
	// A nested set that fails is left as a file with a warning; the other
	// nested sets and the outer content are still extracted and the job
	// completes. Nothing of the failed set's partial output is kept.
	bad := corruptRAR5(t, "broken.txt", []byte("this data will not pass its CRC check"))
	deep := []byte("deep")
	good := zipBytes(t, map[string][]byte{"deep.txt": deep})
	top := []byte("top")

	e := newProcEnv(t, allTools(t))
	writeRAR5(t, e.job.Dir, "outer.rar", []rarEntry{
		{Name: "sub/bad.rar", Data: bad},
		{Name: "sub/good.zip", Data: good},
		{Name: "top.txt", Data: top},
	})
	e.scan()

	out := e.process()

	e.wantStages(t, stVerify, stExtract, stClean)
	e.wantCompleted(t, out, e.dest())
	assertFiles(t, e.dest(), map[string][]byte{
		"top.txt":      top,
		"sub/bad.rar":  bad,
		"sub/deep.txt": deep,
	})
	e.wantLog(t, stExtract, "warn", "sub/bad.rar")
	e.wantNoLog(t, stExtract, "warn", "deeper than")
}

func TestProcess_BrokenNestedArchiveAtTheSecondLevel(t *testing.T) {
	// The failed set is not tried again on the next level: one warning,
	// and the level count is not spent on it.
	bad := corruptRAR5(t, "broken.txt", []byte("this data will not pass its CRC check"))
	l3 := buildRAR5([]rarEntry{{Name: "three.txt", Data: []byte("3")}})
	l2 := buildRAR5([]rarEntry{{Name: "l3.rar", Data: l3}, {Name: "bad.rar", Data: bad}})

	e := newProcEnv(t, toolsWith(t, ToolUnrar))
	writeRAR5(t, e.job.Dir, "outer.rar", []rarEntry{{Name: "d/l2.rar", Data: l2}})
	e.scan()

	out := e.process()

	e.wantCompleted(t, out, e.dest())
	assertFiles(t, e.dest(), map[string][]byte{
		"d/three.txt": []byte("3"),
		"d/bad.rar":   bad,
	})
	n := 0
	for _, l := range e.st.lines(stExtract, "warn") {
		if bytes.Contains([]byte(l), []byte("bad.rar")) {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d warnings name bad.rar, want 1\nlog:\n%s", n, e.st.dump())
	}
}

func TestProcess_BrokenTopLevelArchiveStillFailsTheJob(t *testing.T) {
	e := newProcEnv(t, toolsWith(t, ToolUnrar))
	writeTestFile(t, e.job.Dir+"/a.rar", corruptRAR5(t, "a.txt", []byte("this data will not pass its CRC check")))
	e.scan()
	before := e.before()

	out := e.process()

	e.wantStages(t, stVerify, stExtract)
	e.wantFailedStage(t, out, stExtract)
	e.wantDirIs(t, before)
}

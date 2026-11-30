package postproc

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestParseToolVersion(t *testing.T) {
	// The first line of the version command (ToolStatus.Version). Anything
	// we do not recognise is not ok: no warning, no failure.
	tests := []struct {
		name         ToolName
		line         string
		major, minor int
		ok           bool
	}{
		{ToolUnrar, "UNRAR 7.23 freeware      Copyright (c) 1993-2026 Alexander Roshal", 7, 23, true},
		{ToolUnrar, "UNRAR 6.11 beta 1 freeware      Copyright (c) 1993-2022 Alexander Roshal", 6, 11, true},
		{ToolUnrar, "UNRAR 6.12 freeware", 6, 12, true},
		{ToolUnrar, "UNRAR 5.61 freeware", 5, 61, true},
		{ToolUnrar, "unrar 6.00", 0, 0, false},
		{ToolUnrar, "UNRAR freeware", 0, 0, false},
		{ToolUnrar, "UNRAR 99999999999999999999.1", 0, 0, false},
		{ToolUnrar, "", 0, 0, false},
		{ToolSevenZip, "7-Zip 26.04 (x64) : Copyright (c) 1999-2026 Igor Pavlov : 2026-10-05", 26, 4, true},
		{ToolSevenZip, "7-Zip [64] 16.02 : Copyright (c) 1999-2016 Igor Pavlov : 2016-05-21", 16, 2, true},
		{ToolSevenZip, "7-Zip (a) 23.01 (x64) : Copyright (c) 1999-2023 Igor Pavlov : 2023-06-20", 23, 1, true},
		{ToolSevenZip, "7-Zip (z) 24.09 (x64) : Copyright (c) 1999-2024 Igor Pavlov : 2024-11-29", 24, 9, true},
		{ToolSevenZip, "7-Zip [64] 17.05 : Copyright (c) 1999-2021 Igor Pavlov : 2017-08-28", 17, 5, true},
		{ToolSevenZip, "p7zip Version 16.02", 0, 0, false},
		{ToolSevenZip, "7-Zip", 0, 0, false},
		{ToolSevenZip, "7-Zip (x64) : Copyright", 0, 0, false},
		{ToolPar2, "par2cmdline version 1.1.1", 0, 0, false},
	}
	for _, tt := range tests {
		t.Run(string(tt.name)+" "+tt.line, func(t *testing.T) {
			major, minor, ok := parseToolVersion(tt.name, tt.line)
			if ok != tt.ok || major != tt.major || minor != tt.minor {
				t.Errorf("parseToolVersion(%s, %q) = %d, %d, %v; want %d, %d, %v",
					tt.name, tt.line, major, minor, ok, tt.major, tt.minor, tt.ok)
			}
		})
	}
}

func TestOutdatedTool(t *testing.T) {
	// Link safety while the tool runs depends on its build: unrar before
	// 6.12 (CVE-2022-30333) and 7-Zip before 25.01 (CVE-2025-55188,
	// which includes every p7zip 16.02) can write through links.
	tests := []struct {
		st      ToolStatus
		minimum string
		want    bool
	}{
		{ToolStatus{Name: ToolUnrar, Available: true, Version: "UNRAR 6.11 freeware"}, "6.12", true},
		{ToolStatus{Name: ToolUnrar, Available: true, Version: "UNRAR 5.61 freeware"}, "6.12", true},
		{ToolStatus{Name: ToolUnrar, Available: true, Version: "UNRAR 6.12 freeware"}, "", false},
		{ToolStatus{Name: ToolUnrar, Available: true, Version: "UNRAR 7.23 freeware"}, "", false},
		{ToolStatus{Name: ToolSevenZip, Available: true, Version: "7-Zip [64] 16.02 : Copyright"}, "25.01", true},
		{ToolStatus{Name: ToolSevenZip, Available: true, Version: "7-Zip (z) 25.00 (x64) : Copyright"}, "25.01", true},
		{ToolStatus{Name: ToolSevenZip, Available: true, Version: "7-Zip 25.01 (x64) : Copyright"}, "", false},
		{ToolStatus{Name: ToolSevenZip, Available: true, Version: "7-Zip 26.04 (x64) : Copyright"}, "", false},
		// Unknown formats, par2 and missing tools never warn.
		{ToolStatus{Name: ToolSevenZip, Available: true, Version: "something else"}, "", false},
		{ToolStatus{Name: ToolUnrar, Available: false, Version: "UNRAR 5.00 freeware"}, "", false},
		{ToolStatus{Name: ToolPar2, Available: true, Version: "par2cmdline version 0.1"}, "", false},
	}
	for _, tt := range tests {
		t.Run(string(tt.st.Name)+" "+tt.st.Version, func(t *testing.T) {
			minimum, got := outdatedTool(tt.st)
			if got != tt.want || minimum != tt.minimum {
				t.Errorf("outdatedTool(%+v) = %q, %v; want %q, %v", tt.st, minimum, got, tt.minimum, tt.want)
			}
		})
	}
}

func TestNew_WarnsAboutOutdatedTools(t *testing.T) {
	tools := &Tools{status: []ToolStatus{
		{Name: ToolPar2, Available: true, Path: "/bin/par2", Version: "par2cmdline version 1.1.1"},
		{Name: ToolUnrar, Available: true, Path: "/bin/unrar", Version: "UNRAR 6.11 freeware"},
		{Name: ToolSevenZip, Available: true, Path: "/bin/7z", Version: "7-Zip [64] 16.02 : Copyright"},
	}}
	var buf bytes.Buffer
	New(Deps{Tools: tools, Logger: slog.New(slog.NewTextHandler(&buf, nil))})

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("log =\n%s\nwant two warnings", buf.String())
	}
	for i, want := range [][]string{
		{"level=WARN", "tool=unrar", `version="UNRAR 6.11 freeware"`, "minimum=6.12"},
		{"level=WARN", "tool=7z", "minimum=25.01"},
	} {
		for _, w := range want {
			if !strings.Contains(lines[i], w) {
				t.Errorf("line %d = %s, want %s in it", i, lines[i], w)
			}
		}
	}
}

func TestNew_NoWarningForCurrentOrUnknownTools(t *testing.T) {
	tools := &Tools{status: []ToolStatus{
		{Name: ToolUnrar, Available: true, Path: "/bin/unrar", Version: "UNRAR 7.23 freeware"},
		{Name: ToolSevenZip, Available: true, Path: "/bin/7z", Version: "a build we do not know"},
	}}
	var buf bytes.Buffer
	New(Deps{Tools: tools, Logger: slog.New(slog.NewTextHandler(&buf, nil))})
	if buf.Len() != 0 {
		t.Errorf("log =\n%s\nwant nothing", buf.String())
	}
	// No Tools at all is fine too.
	New(Deps{Logger: slog.New(slog.NewTextHandler(&buf, nil))})
	if buf.Len() != 0 {
		t.Errorf("log =\n%s\nwant nothing", buf.String())
	}
}

package postproc

import (
	"fmt"
	"regexp"
	"strconv"
)

// Minimum tool versions for safe link handling while the tool runs.
// checkTree removes links only after a run, so a tool that writes
// through a link it just created can write outside the job directory:
//   - unrar before 6.12: CVE-2022-30333 (symlink path traversal on Unix).
//   - 7-Zip before 25.01: CVE-2025-55188 (symlinks during extraction);
//     every p7zip build (16.02 and the 17.x fork) is older.
//
// Below the minimum Downstream still runs the tool and logs a warning.
var minToolVersions = map[ToolName][2]int{
	ToolUnrar:    {6, 12},
	ToolSevenZip: {25, 1},
}

// Version banners (docs/specs/external-tools.md, "Local checks",
// version commands): "UNRAR 7.23 freeware ...", "7-Zip 26.04 (x64) : ...",
// "7-Zip [64] 16.02 : ..." (p7zip), "7-Zip (z) 24.09 (x64) : ..." (7zz).
var (
	reUnrarVersion  = regexp.MustCompile(`^UNRAR ([0-9]+)\.([0-9]+)\b`)
	reSevenZVersion = regexp.MustCompile(`^7-Zip (?:\[[0-9]+\] |\([a-z]\) )?([0-9]+)\.([0-9]+)\b`)
)

// parseToolVersion reads the major and minor version from the first line
// of a tool's version command (ToolStatus.Version). A line it does not
// recognise is not ok.
func parseToolVersion(name ToolName, line string) (major, minor int, ok bool) {
	var re *regexp.Regexp
	switch name {
	case ToolUnrar:
		re = reUnrarVersion
	case ToolSevenZip:
		re = reSevenZVersion
	default:
		return 0, 0, false
	}
	m := re.FindStringSubmatch(line)
	if m == nil {
		return 0, 0, false
	}
	major, err1 := strconv.Atoi(m[1])
	minor, err2 := strconv.Atoi(m[2])
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return major, minor, true
}

// outdatedTool says whether an available tool is older than its minimum
// version (minToolVersions) and returns that minimum. A tool without a
// minimum or with a version we cannot read is not outdated.
func outdatedTool(st ToolStatus) (minimum string, outdated bool) {
	want, ok := minToolVersions[st.Name]
	if !ok || !st.Available {
		return "", false
	}
	major, minor, ok := parseToolVersion(st.Name, st.Version)
	if !ok || major > want[0] || (major == want[0] && minor >= want[1]) {
		return "", false
	}
	return fmt.Sprintf("%d.%02d", want[0], want[1]), true
}

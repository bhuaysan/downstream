//go:build e2e

package e2e

import (
	"context"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestContainerInit checks that tini runs as PID 1 and reaps orphans. The
// daemon starts par2, unrar and 7z; a child they leave behind is reparented
// to PID 1, and a Go program as PID 1 never waits for it, so it would stay a
// zombie for the container's lifetime.
func TestContainerInit(t *testing.T) {
	docker, image := requireImage(t)
	c := startContainer(t, docker, image, t.TempDir())
	waitHealthy(t, c)

	if comm := c.exec(t, "cat", "/proc/1/comm"); comm != "tini" {
		t.Fatalf("PID 1 is %q, want tini", comm)
	}

	// sh exits at once and leaves sleep behind as an orphan. Its output goes
	// to /dev/null, or docker exec would wait for sleep to close the pipe.
	pid := c.exec(t, "sh", "-c", "sleep 3 >/dev/null 2>&1 & echo $!")
	if !regexp.MustCompile(`^[0-9]+$`).MatchString(pid) {
		t.Fatalf("orphan pid = %q", pid)
	}
	// docker exec returns after sh has exited, so sleep has been reparented.
	// Without this check, a reaper other than PID 1 would pass the test.
	status := c.exec(t, "sh", "-c", "cat /proc/"+pid+"/status 2>/dev/null || true")
	if status == "" {
		t.Fatalf("orphan %s exited before its parent could be checked", pid)
	}
	if !regexp.MustCompile(`(?m)^PPid:\s+1$`).MatchString(status) {
		t.Fatalf("orphan %s was not reparented to PID 1:\n%s", pid, status)
	}

	// Once sleep exits, PID 1 must wait for it: /proc/<pid> disappears
	// instead of staying in state Z.
	deadline := time.Now().Add(15 * time.Second)
	for {
		stat := c.exec(t, "sh", "-c", "cat /proc/"+pid+"/stat 2>/dev/null || true")
		if stat == "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("orphan %s was not reaped: %s", pid, stat)
		}
		time.Sleep(200 * time.Millisecond)
	}
	if z := zombies(t, c); len(z) > 0 {
		t.Fatalf("zombies left in the container:\n%s", strings.Join(z, "\n"))
	}
}

// zombies returns the /proc/<pid>/stat lines of all processes in state Z.
func zombies(t *testing.T, c *container) []string {
	t.Helper()
	// Processes may exit while the glob is read; their errors do not matter.
	out := c.exec(t, "sh", "-c", "cat /proc/[0-9]*/stat 2>/dev/null || true")
	var z []string
	for line := range strings.Lines(out) {
		// The state follows the command name, which is in parentheses and
		// may itself contain spaces or parentheses (proc(5)).
		i := strings.LastIndexByte(line, ')')
		if i < 0 {
			continue
		}
		if f := strings.Fields(line[i+1:]); len(f) > 0 && f[0] == "Z" {
			z = append(z, strings.TrimSpace(line))
		}
	}
	return z
}

// TestContainerTimeZone checks that TZ sets the zone of the daemon's log
// times and that the image is UTC without it.
func TestContainerTimeZone(t *testing.T) {
	docker, image := requireImage(t)
	tests := []struct {
		name      string
		env       []string
		zones     []string // allowed `date +%Z` output
		logOffset *regexp.Regexp
	}{
		{"unset", nil, []string{"UTC"}, regexp.MustCompile(`Z$`)},
		{"Europe/Berlin", []string{"TZ=Europe/Berlin"}, []string{"CET", "CEST"}, regexp.MustCompile(`\+0[12]:00$`)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := startContainer(t, docker, image, t.TempDir(), tt.env...)
			waitHealthy(t, c)

			// docker exec inherits the container's environment, TZ included.
			if zone := c.exec(t, "date", "+%Z"); !slices.Contains(tt.zones, zone) {
				t.Errorf("date +%%Z = %q, want one of %v", zone, tt.zones)
			}

			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			logs, err := exec.CommandContext(ctx, docker, "logs", c.name).CombinedOutput()
			if err != nil {
				t.Fatalf("docker logs: %v: %s", err, logs)
			}
			m := regexp.MustCompile(`(?m)^time=(\S+)`).FindSubmatch(logs)
			if m == nil {
				t.Fatalf("no time= field in the daemon log:\n%s", logs)
			}
			if !tt.logOffset.Match(m[1]) {
				t.Errorf("log time %s does not match %s", m[1], tt.logOffset)
			}
		})
	}
}

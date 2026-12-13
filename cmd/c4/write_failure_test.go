//go:build !windows
// +build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A c4m a command writes is either written in full or the command fails:
// when a write fails (a full disk, a file that may not grow), the command
// says so and exits non-zero. Through 1.0.26, and on the 1.0.27 line until
// this change, c4 id, c4 diff, c4 intersect, c4 paths, the changeset c4
// patch prints, and c4 split's second file ignored the encoder's error: a
// write that failed left an empty or truncated c4m (for c4 diff, the old
// state's C4 ID and the patch cut off mid-line), and the command exited 0.
//
// A file-size limit makes each write fail: `ulimit -f` in a shell that then
// runs c4 with stdout (or split's files) on a regular file.

func limited(t *testing.T, blocks int, out string, env map[string]string, bin string, args ...string) (string, int) {
	t.Helper()
	script := fmt.Sprintf(`ulimit -f %d; exec "$@"`, blocks)
	cmd := exec.Command("sh", append([]string{"-c", script, "sh", bin}, args...)...)
	cmd.Env = childEnv(t, env)
	if out != "" {
		f, err := os.Create(out)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		cmd.Stdout = f
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("exec: %v", err)
		}
		code = ee.ExitCode()
	}
	return stderr.String(), code
}

func TestCommandsReportAFailedWrite(t *testing.T) {
	bin := buildC4(t)
	dir := t.TempDir()
	env := map[string]string{"HOME": filepath.Join(dir, "home"), "C4_STORE": filepath.Join(dir, "st")}
	os.MkdirAll(env["HOME"], 0755)
	write := func(rel, body string) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0755)
		if err := os.WriteFile(p, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("t0/a", "one\n")
	for i := 0; i < 40; i++ {
		write(fmt.Sprintf("t1/file-with-a-long-name-%02d", i), fmt.Sprintf("f%d\n", i))
	}
	describe := func(tree string) string {
		out, stderr, code := runC4WithEnv(t, bin, env, "id", "-s", filepath.Join(dir, tree))
		if code != 0 {
			t.Fatalf("c4 id -s %s: rc %d: %s", tree, code, stderr)
		}
		p := filepath.Join(dir, tree+".c4m")
		os.WriteFile(p, []byte(out), 0644)
		return p
	}
	t0, t1 := describe("t0"), describe("t1")
	out := func() string { return filepath.Join(t.TempDir(), "out.c4m") }
	expectFailure := func(t *testing.T, stderr string, code int) {
		t.Helper()
		if code == 0 || !strings.Contains(stderr, "Error writing") {
			t.Errorf("rc %d, want a failure naming the write; stderr:\n%s", code, stderr)
		}
	}

	for _, c := range []struct {
		name string
		args []string
	}{
		{"c4 id DIR", []string{"id", filepath.Join(dir, "t1")}},
		{"c4 id FILE.c4m", []string{"id", t1}},
		{"c4 diff", []string{"diff", t0, t1}},
		{"c4 intersect id", []string{"intersect", "id", t1, t1}},
		{"c4 intersect path", []string{"intersect", "path", t1, t1}},
	} {
		t.Run(c.name, func(t *testing.T) {
			stderr, code := limited(t, 0, out(), env, bin, c.args...)
			expectFailure(t, stderr, code)
		})
	}

	t.Run("c4 paths", func(t *testing.T) {
		in := writeTemp(t, "a/b\nc\n")
		stderr, code := limited(t, 0, out(), env, "/bin/sh", "-c", `exec "$0" paths < "$1"`, bin, in)
		expectFailure(t, stderr, code)
	})

	// A removal only: the patch writes no file's bytes, so only printing
	// its changeset meets the limit. The change itself is made.
	t.Run("the changeset c4 patch prints", func(t *testing.T) {
		write("d/a", "one\n")
		write("d/extra", "extra\n")
		stderr, code := limited(t, 0, out(), env, bin, "patch", "--no-store", t0, filepath.Join(dir, "d")+"/")
		expectFailure(t, stderr, code)
	})

	// The before file is small and fits one block; the after file holds the
	// patch of 40 entries and doesn't.
	t.Run("c4 split's second file", func(t *testing.T) {
		chain := filepath.Join(dir, "chain.c4m")
		patch, stderr, code := runC4WithEnv(t, bin, env, "diff", t0, t1)
		if code != 0 {
			t.Fatalf("c4 diff: rc %d: %s", code, stderr)
		}
		base, _ := os.ReadFile(t0)
		os.WriteFile(chain, append(base, []byte(patch)...), 0644)
		w := t.TempDir()
		stderr, code = limited(t, 1, "", env, bin, "split", chain, "1", filepath.Join(w, "before.c4m"), filepath.Join(w, "after.c4m"))
		if b, _ := os.ReadFile(filepath.Join(w, "before.c4m")); len(b) == 0 {
			t.Fatalf("the before file wasn't written, so the case doesn't reach the after file: rc %d %s", code, stderr)
		}
		expectFailure(t, stderr, code)
	})
}

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Content that couldn't be read is never silent.
//   - stdin and `c4 id FILE`: an error, rc 1, nothing on stdout, as in
//     1.0.26. On the 1.0.27 line before this change, `c4 id < FOLDER` and
//     `c4 -x < FOLDER` printed the nil ID (c4111…1) with rc 0, and
//     `c4 id FILE` whose read failed part way printed its line with a null
//     C4 ID, rc 0, no message (both since ad92d8d, never released).
//   - a file on a directory side of `c4 diff`: recorded with a null C4 ID,
//     named on stderr ("partial: … (unreadable)"), exit 2, as `c4 id DIR`
//     does. Through 1.0.26 the patch carried the null ID with rc 0.

// runC4Stdin runs c4 with stdin read from the file or folder at in.
func runC4Stdin(t *testing.T, bin string, env map[string]string, in string, args ...string) (string, string, int) {
	t.Helper()
	f, err := os.Open(in)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cmd := exec.Command(bin, args...)
	cmd.Env = childEnv(t, env)
	cmd.Stdin = f
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	code := 0
	if err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("exec error: %v", err)
		}
		code = ee.ExitCode()
	}
	return stdout.String(), stderr.String(), code
}

// A folder given as stdin fails to read (on Unix, "is a directory").
func TestStdinThatCannotBeReadIsAnError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a folder can't be given as stdin on Windows")
	}
	bin := buildC4(t)
	env := storePassEnv(t)
	folder := t.TempDir()
	for _, args := range [][]string{{"id"}, {"-x"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			stdout, stderr, code := runC4Stdin(t, bin, env, folder, args...)
			if code != 1 || stdout != "" || !strings.Contains(stderr, "Error reading stdin") {
				t.Fatalf("exit %d, stdout %q, stderr %q; want exit 1, nothing on stdout, \"Error reading stdin\"", code, stdout, stderr)
			}
		})
	}
	// Control: readable stdin still gives its ID.
	f := filepath.Join(t.TempDir(), "in")
	os.WriteFile(f, []byte("hello\n"), 0o644)
	stdout, stderr, code := runC4Stdin(t, bin, env, f, "id")
	if code != 0 || len(strings.TrimSpace(stdout)) != 90 {
		t.Fatalf("readable stdin: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

// wantReadError checks a run that stopped on a file it couldn't read.
func wantReadError(t *testing.T, code int, stdout, stderr, path string) {
	t.Helper()
	if code != 1 || stdout != "" || !strings.Contains(stderr, "Error reading "+path) {
		t.Fatalf("exit %d, stdout %q, stderr %q; want exit 1, nothing on stdout, \"Error reading %s\"", code, stdout, stderr, path)
	}
}

// wantPartial checks a run that recorded name with a null C4 ID.
func wantPartial(t *testing.T, code int, stdout, stderr, name string) {
	t.Helper()
	if code != 2 {
		t.Fatalf("exit %d, want 2:\nstdout %s\nstderr %s", code, stdout, stderr)
	}
	if !strings.Contains(stderr, "partial: "+name+" recorded with nulls (unreadable)") {
		t.Fatalf("stderr does not name %s as unreadable:\n%s", name, stderr)
	}
}

func readTree(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "t")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "b.txt"), []byte(strings.Repeat("b", 100)), 0o644)
	return dir
}

// A file whose read fails part way (a test build's reader returns 10 bytes,
// then an error; see failingRead in testhooks.go for why it wraps the file
// rather than embedding it).
func TestIdFileWhoseReadFailsIsAnError(t *testing.T) {
	bin := buildC4Hooked(t)
	env := storePassEnv(t)
	env["C4_TEST_FAIL_READ"] = "b.txt"
	dir := readTree(t)

	b := filepath.Join(dir, "b.txt")
	stdout, stderr, code := runC4WithEnv(t, bin, env, "id", b)
	wantReadError(t, code, stdout, stderr, b)

	// Control: a file that reads gives its ID, rc 0.
	stdout, stderr, code = runC4WithEnv(t, bin, env, "id", filepath.Join(dir, "a.txt"))
	if code != 0 || strings.HasSuffix(strings.TrimSpace(stdout), " -") || stderr != "" {
		t.Fatalf("a.txt: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func skipUnlessModesRefuseReads(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("a file's mode does not refuse reads on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("root reads whatever the mode")
	}
}

// Pin: a file that can't be opened stops the run the same way (as in
// 1.0.26 and before this change).
func TestIdFileThatCannotBeOpenedIsAnError(t *testing.T) {
	skipUnlessModesRefuseReads(t)
	bin := buildC4(t)
	env := storePassEnv(t)
	b := filepath.Join(readTree(t), "b.txt")
	os.Chmod(b, 0)
	t.Cleanup(func() { os.Chmod(b, 0o644) })
	stdout, stderr, code := runC4WithEnv(t, bin, env, "id", b)
	wantReadError(t, code, stdout, stderr, b)
}

// The directory side of c4 diff, either way round: the unreadable file is
// named and the run exits 2; the patch is still written.
func TestDiffDirectoryWithAnUnreadableFileIsPartial(t *testing.T) {
	skipUnlessModesRefuseReads(t)
	bin := buildC4(t)
	env := storePassEnv(t)
	dir := readTree(t)
	guide, stderr, code := runC4WithEnv(t, bin, env, "id", dir)
	if code != 0 {
		t.Fatalf("id exit %d: %s", code, stderr)
	}
	g := filepath.Join(t.TempDir(), "guide.c4m")
	os.WriteFile(g, []byte(guide), 0o644)
	b := filepath.Join(dir, "b.txt")
	os.Chmod(b, 0)
	t.Cleanup(func() { os.Chmod(b, 0o644) })

	for _, args := range [][]string{{"diff", g, dir}, {"diff", dir, g}} {
		t.Run(filepath.Base(args[1]), func(t *testing.T) {
			stdout, stderr, code := runC4WithEnv(t, bin, env, args...)
			wantPartial(t, code, stdout, stderr, "b.txt")
			if !strings.Contains(stdout, " b.txt") {
				t.Fatalf("the patch is not written:\n%s", stdout)
			}
		})
	}
}

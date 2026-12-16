package main

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The question "Create ~/.c4/store? [Y/n]" is asked only when stdin is a
// terminal. stdin at /dev/null (cron, launchd, an agent) is a character
// device but not a terminal: nothing can answer there, so the question is
// not printed, and the command goes on as it would with no answer. Through
// 1.0.27 it was printed there anyway, followed by an empty line, right
// above the command's own refusal.

func TestStorePromptNotPrintedWithStdinAtDevNull(t *testing.T) {
	skipUnlessTerminalSettingsRead(t)
	if fi, err := os.Stat(os.DevNull); err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		t.Skipf("%s is not a character device here", os.DevNull)
	}
	bin := buildC4(t)
	root := t.TempDir()
	home := filepath.Join(root, "home")
	os.MkdirAll(home, 0o755)
	defaultStore := filepath.Join(home, ".c4", "store")
	noStore := "Error: -s needs a content store and none is configured: set C4_STORE=/path/to/store or s3://bucket/prefix, or run c4 id -s in a terminal to create " + defaultStore + "\n"

	for _, c := range []struct {
		name   string
		args   []string
		code   int
		stderr string
	}{
		{"c4 id -s DIR", []string{"id", "-s", "src"}, 1, noStore},
		{"c4 DIR/", []string{"src/"}, 1, noStore},
		// A typed -s refuses with the same line, in every command.
		{"c4 diff -s DIR DIR", []string{"diff", "-s", "src", "dest"}, 1, noStore},
		{"c4 patch -s DIR OUT.c4m", []string{"patch", "-s", "src", "out.c4m"}, 1, noStore},
		// c4 patch stores by default: with no store it says once that
		// nothing was stored (notStoredNote), as bare `echo data | c4`
		// does.
		{"c4 patch DIR OUT.c4m", []string{"patch", "src", "out.c4m"}, 0, notStoredNote + "\nWrote out.c4m\n"},
		// Refused before anything changes: the not-stored line is not
		// written on a refused run.
		{"c4 patch SRC/ DEST/", []string{"patch", "src/", "dest/"}, 1,
			"Error: dest/: the bytes of 1 file would be lost (x.txt): removed or written over, with no copy left in the result, and no content store is configured to keep them; nothing was changed. Set C4_STORE to keep them, or pass --no-store to go on without keeping them.\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			writeTree(t, filepath.Join(dir, "src"), map[string]string{"a.txt": "a\n", "sub/b.txt": "b\n"})
			writeTree(t, filepath.Join(dir, "dest"), map[string]string{"x.txt": "x\n"})
			devnull, err := os.Open(os.DevNull)
			if err != nil {
				t.Fatal(err)
			}
			defer devnull.Close()
			cmd := exec.Command(bin, c.args...)
			cmd.Dir = dir
			cmd.Env = childEnv(t, map[string]string{"HOME": home, "USERPROFILE": home})
			cmd.Stdin = devnull
			var stdout, stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			code := 0
			if err := cmd.Run(); err != nil {
				ee, ok := err.(*exec.ExitError)
				if !ok {
					t.Fatalf("exec: %v", err)
				}
				code = ee.ExitCode()
			}
			if strings.Contains(stderr.String(), "[Y/n]") {
				t.Errorf("the store question was printed with stdin at %s:\n%s", os.DevNull, stderr.String())
			}
			if code != c.code || stderr.String() != c.stderr {
				t.Errorf("rc %d, stderr:\n%q\nwant rc %d, stderr:\n%q", code, stderr.String(), c.code, c.stderr)
			}
			if entries, _ := os.ReadDir(home); len(entries) != 0 {
				t.Errorf("created %v under HOME with nobody to answer", entries)
			}
		})
	}
}

// TestIsTerminalOnlyForATerminal checks the test the question is asked
// under: /dev/null, a regular file and a pipe are not terminals; the
// controlling terminal, where there is one, is.
func TestIsTerminalOnlyForATerminal(t *testing.T) {
	skipUnlessTerminalSettingsRead(t)
	saved := os.Stdin
	defer func() { os.Stdin = saved }()
	check := func(name string, f *os.File, want bool) {
		t.Helper()
		os.Stdin = f
		if got := isTerminal(); got != want {
			t.Errorf("stdin %s: isTerminal() = %v, want %v", name, got, want)
		}
	}

	devnull, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer devnull.Close()
	check(os.DevNull, devnull, false)

	reg := filepath.Join(t.TempDir(), "file")
	os.WriteFile(reg, []byte("y\n"), 0o644)
	f, err := os.Open(reg)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	check("a regular file", f, false)

	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer pr.Close()
	defer pw.Close()
	check("a pipe", pr, false)

	if tty, err := os.Open("/dev/tty"); err == nil {
		defer tty.Close()
		check("/dev/tty", tty, true)
	} else {
		t.Logf("no controlling terminal here (%v); the terminal case is not checked", err)
	}
}

// TestStorePromptAskedWhenATerminalCanAnswer checks that the question is
// still printed, on stderr, when stdin is a terminal, and that nothing is
// printed when it isn't.
func TestStorePromptAskedWhenATerminalCanAnswer(t *testing.T) {
	home := t.TempDir()
	setenvForTest(t, "HOME", home)
	setenvForTest(t, "USERPROFILE", home)
	want := "No content store configured. Create " + filepath.Join(home, ".c4", "store") + "? [Y/n] Set C4_STORE=/path/to/store or s3://bucket/prefix\n"

	if got := captureStderr(t, func() { openOrSetupStoreFrom(strings.NewReader("n\n"), true) }); got != want {
		t.Errorf("terminal, answer n: stderr %q, want %q", got, want)
	}
	if got := captureStderr(t, func() { openOrSetupStoreFrom(strings.NewReader("n\n"), false) }); got != "" {
		t.Errorf("no terminal: stderr %q, want nothing", got)
	}
	if entries, _ := os.ReadDir(home); len(entries) != 0 {
		t.Errorf("created %v under HOME", entries)
	}
}

func captureStderr(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	saved := os.Stderr
	os.Stderr = w
	done := make(chan []byte)
	go func() {
		b, _ := io.ReadAll(r)
		done <- b
	}()
	f()
	os.Stderr = saved
	w.Close()
	b := <-done
	r.Close()
	return string(b)
}

// skipUnlessTerminalSettingsRead skips where isTerminal falls back to
// taking any character device for a terminal.
func skipUnlessTerminalSettingsRead(t *testing.T) {
	switch runtime.GOOS {
	case "darwin", "freebsd", "linux", "windows":
	default:
		t.Skipf("on %s a terminal's settings are not read", runtime.GOOS)
	}
}

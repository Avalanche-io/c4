package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Avalanche-io/c4"
)

// Storing stdin, with no store configured. Through 1.0.26 `echo data | c4`,
// `c4 -s` and `c4 id -s` with no path all printed the ID, stored nothing
// and exited 0, silently. Now a typed -s refuses before reading stdin, as
// -s on a path does; the bare form, which stores by default, prints the ID
// as before and says on stderr that it wasn't stored. No form makes ~/.c4.
func TestStdinStoreWithoutAStore(t *testing.T) {
	bin := buildC4(t)
	const data = "data\n"
	want := c4.Identify(strings.NewReader(data)).String()
	noStore := func(t *testing.T) (map[string]string, string) {
		home := t.TempDir()
		return map[string]string{"C4_STORE": "", "HOME": home, "USERPROFILE": home}, home
	}
	noC4Dir := func(t *testing.T, home string) {
		t.Helper()
		if _, err := os.Stat(filepath.Join(home, ".c4")); !os.IsNotExist(err) {
			t.Errorf("%s was created (stat: %v)", filepath.Join(home, ".c4"), err)
		}
	}

	t.Run("bare c4: the ID, rc 0, and one note on stderr", func(t *testing.T) {
		env, home := noStore(t)
		stdout, stderr, code := runC4Env(t, bin, env, data)
		if code != 0 || strings.TrimSpace(stdout) != want {
			t.Errorf("exit %d, stdout %q; want 0 and %s", code, stdout, want)
		}
		if stderr != notStoredNote+"\n" {
			t.Errorf("stderr %q, want exactly %q", stderr, notStoredNote+"\n")
		}
		noC4Dir(t, home)
	})

	for _, args := range [][]string{{"-s"}, {"id", "-s"}} {
		name := "c4 " + strings.Join(args, " ")
		t.Run(name+": refused", func(t *testing.T) {
			env, home := noStore(t)
			stdout, stderr, code := runC4Env(t, bin, env, data, args...)
			if code != 1 {
				t.Errorf("exit %d, want 1; stderr %q", code, stderr)
			}
			if stdout != "" {
				t.Errorf("stdout %q, want nothing", stdout)
			}
			if !strings.Contains(stderr, "-s needs a content store and none is configured") {
				t.Errorf("stderr %q lacks the no-store refusal", stderr)
			}
			noC4Dir(t, home)
		})
	}

	for _, args := range [][]string{{"-x"}, {"id"}} {
		t.Run("c4 "+strings.Join(args, " ")+": the ID, silently", func(t *testing.T) {
			env, home := noStore(t)
			stdout, stderr, code := runC4Env(t, bin, env, data, args...)
			if code != 0 || strings.TrimSpace(stdout) != want || stderr != "" {
				t.Errorf("exit %d, stdout %q, stderr %q; want 0, %s, nothing", code, stdout, stderr, want)
			}
			noC4Dir(t, home)
		})
	}

	// With a store, every storing form stores, with no note.
	for _, args := range [][]string{{}, {"-s"}, {"id", "-s"}} {
		name := strings.TrimSpace("c4 " + strings.Join(args, " "))
		t.Run(name+" with a store: stored", func(t *testing.T) {
			home := t.TempDir()
			st := filepath.Join(home, "store")
			if err := os.MkdirAll(st, 0o755); err != nil {
				t.Fatal(err)
			}
			env := map[string]string{"C4_STORE": st, "HOME": home, "USERPROFILE": home}
			stdout, stderr, code := runC4Env(t, bin, env, data, args...)
			if code != 0 || strings.TrimSpace(stdout) != want || strings.Contains(stderr, "not stored") {
				t.Fatalf("exit %d, stdout %q, stderr %q; want 0, %s, no note", code, stdout, stderr, want)
			}
			got, stderr, code := runC4Env(t, bin, env, "", "cat", want)
			if code != 0 || got != data {
				t.Errorf("c4 cat %s: exit %d, %q, stderr %q; want the stored bytes", want, code, got, stderr)
			}
		})
	}

	// A configured store that can't be opened is the opener's error, for
	// the bare form too, never the note.
	t.Run("bare c4 with a store that can't be opened: the opener's error", func(t *testing.T) {
		home := t.TempDir()
		notADir := filepath.Join(home, "file")
		if err := os.WriteFile(notADir, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		env := map[string]string{"C4_STORE": notADir, "HOME": home, "USERPROFILE": home}
		stdout, stderr, code := runC4Env(t, bin, env, data)
		if code != 1 || stdout != "" || !strings.Contains(stderr, "the configured content store couldn't be opened") {
			t.Errorf("exit %d, stdout %q, stderr %q; want 1, nothing, the opener's error", code, stdout, stderr)
		}
		if strings.Contains(stderr, "not stored") {
			t.Errorf("stderr %q carries the no-store note", stderr)
		}
	})
}

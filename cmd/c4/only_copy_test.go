package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// With no store configured, and no terminal to offer one in, c4 patch keeps
// nothing it removes or overwrites, so a run that would remove or overwrite
// a file refuses before anything changes, naming what would be lost and
// --no-store, the way to go on without keeping it. --no-store goes on; a run
// where nothing would vanish is unaffected. Through 1.0.27 the run printed
// "Warning: no content store configured — prior state not stored" and
// removed and overwrote the files, rc 0.
func TestNoStoreRefusesToLoseAFile(t *testing.T) {
	bin := buildC4(t)
	dir := t.TempDir()
	env := map[string]string{"HOME": filepath.Join(dir, "home")} // no C4_STORE: none configured
	stamp := time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)
	write := func(p, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(p, stamp, stamp)
	}
	// T is the target: a (the destination's own bytes) and b (new bytes).
	T := filepath.Join(dir, "T")
	write(filepath.Join(T, "a"), "same\n")
	write(filepath.Join(T, "b"), "new-b\n")
	out, stderr, code := runC4WithEnv(t, bin, env, "id", T+"/")
	if code != 0 {
		t.Fatalf("c4 id T: rc %d: %s", code, stderr)
	}
	target := filepath.Join(dir, "T.c4m")
	write(target, out)

	// D holds a, b with other bytes (overwritten), and extra (removed).
	mkD := func(name string) string {
		d := filepath.Join(dir, name)
		write(filepath.Join(d, "a"), "same\n")
		write(filepath.Join(d, "b"), "old-b\n")
		write(filepath.Join(d, "extra"), "mine-only\n")
		return d
	}
	scan := func(d string) string {
		t.Helper()
		out, stderr, code := runC4WithEnv(t, bin, env, "id", d+"/")
		if code != 0 {
			t.Fatalf("c4 id %s: rc %d: %s", d, code, stderr)
		}
		return out
	}

	for _, c := range []struct {
		name string
		args func(d string) []string
	}{
		{"c4 patch T.c4m D/", func(d string) []string { return []string{"patch", "--source", T + "/", target, d + "/"} }},
		{"c4 patch T/ D/", func(d string) []string { return []string{"patch", T + "/", d + "/"} }},
		{"c4 patch --dry-run T.c4m D/", func(d string) []string { return []string{"patch", "--dry-run", "--source", T + "/", target, d + "/"} }},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := mkD(strings.NewReplacer(" ", "_", "/", "_", ".", "_").Replace(c.name))
			before := scan(d)
			stdout, stderr, code := runC4WithEnv(t, bin, env, c.args(d)...)
			if code != 1 || stdout != "" {
				t.Errorf("rc %d, stdout %q; want rc 1 and nothing on stdout (stderr %q)", code, stdout, stderr)
			}
			for _, want := range []string{"extra", "b", "--no-store"} {
				if !strings.Contains(stderr, want) {
					t.Errorf("stderr doesn't name %q: %q", want, stderr)
				}
			}
			if after := scan(d); after != before {
				t.Errorf("D changed:\nbefore\n%s\nafter\n%s", before, after)
			}
		})
	}

	t.Run("--no-store goes on", func(t *testing.T) {
		d := mkD("nostore")
		_, stderr, code := runC4WithEnv(t, bin, env, "patch", "--no-store", "--source", T+"/", target, d+"/")
		if code != 0 {
			t.Fatalf("rc %d: %s", code, stderr)
		}
		if _, err := os.Stat(filepath.Join(d, "extra")); !os.IsNotExist(err) {
			t.Errorf("extra is still there: %v", err)
		}
		if b, _ := os.ReadFile(filepath.Join(d, "b")); string(b) != "new-b\n" {
			t.Errorf("b holds %q", b)
		}
	})

	t.Run("nothing vanishes", func(t *testing.T) {
		// Into an empty folder, and into one holding only a: nothing is
		// removed or overwritten, so no store is needed.
		for _, d := range []string{filepath.Join(dir, "empty"), filepath.Join(dir, "onlya")} {
			if strings.HasSuffix(d, "onlya") {
				write(filepath.Join(d, "a"), "same\n")
			}
			_, stderr, code := runC4WithEnv(t, bin, env, "patch", "--source", T+"/", target, d+"/")
			if code != 0 {
				t.Errorf("%s: rc %d: %s", d, code, stderr)
			}
		}
	})

	if _, err := os.Stat(filepath.Join(dir, "home", ".c4", "store")); err == nil {
		t.Error("a store was created")
	}
}

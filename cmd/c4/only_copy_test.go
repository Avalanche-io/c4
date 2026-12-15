package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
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
			for _, want := range []string{"(b, extra)", "--no-store"} {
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

// With no store, a run that only moves bytes between names loses nothing,
// and goes on: a rename, a copy, a swap, a renumber and a rotation each
// leave every byte in the result (the bytes being moved are kept meanwhile
// in a hidden .c4-stage-* folder beside the file). A run that would leave
// some file's bytes in the result nowhere is refused, naming only those
// files: a renumber that also drops a frame names that frame; a swap where
// one side can't be read names it, since nothing says where else its bytes
// are.
func TestNoStoreMovesLoseNothing(t *testing.T) {
	bin := buildC4(t)
	dir := t.TempDir()
	env := map[string]string{"HOME": filepath.Join(dir, "home")}
	stamp := time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)
	tree := func(d string, files map[string]string) {
		t.Helper()
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		for name, body := range files {
			p := filepath.Join(d, name)
			if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			os.Chtimes(p, stamp, stamp)
		}
	}
	read := func(d string) map[string]string {
		got := map[string]string{}
		entries, _ := os.ReadDir(d)
		for _, e := range entries {
			b, _ := os.ReadFile(filepath.Join(d, e.Name()))
			got[e.Name()] = string(b)
		}
		return got
	}
	frames := func(first, n int, skip int) map[string]string {
		m := map[string]string{}
		for k := 1; k <= n; k++ {
			if k == skip {
				continue
			}
			m[fmt.Sprintf("f.%04d.exr", first+k-1)] = fmt.Sprintf("frame %d\n", k)
		}
		return m
	}
	for _, c := range []struct {
		name          string
		prior, target map[string]string
		lost          string // "" when the run goes on
		unreadable    string
	}{
		{name: "rename", prior: map[string]string{"x": "X\n"}, target: map[string]string{"y": "X\n"}},
		{name: "copy", prior: map[string]string{"x": "X\n"}, target: map[string]string{"x": "X\n", "y": "X\n"}},
		{name: "swap", prior: map[string]string{"x": "X\n", "y": "Y\n"}, target: map[string]string{"x": "Y\n", "y": "X\n"}},
		{name: "renumber", prior: frames(1, 3, 0), target: frames(2, 3, 0)},
		{name: "rotation", prior: map[string]string{"a": "A\n", "b": "B\n", "c": "C\n"}, target: map[string]string{"a": "C\n", "b": "A\n", "c": "B\n"}},
		{name: "renumber dropping a frame", prior: frames(1, 3, 0), target: frames(2, 3, 2), lost: "f.0002.exr"},
		{name: "swap, one side unreadable", prior: map[string]string{"x": "X\n", "y": "Y\n"}, target: map[string]string{"x": "Y\n", "y": "X\n"}, lost: "y", unreadable: "y"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.unreadable != "" && runtime.GOOS == "windows" {
				t.Skip("no unreadable file on Windows")
			}
			base := filepath.Join(dir, strings.ReplaceAll(c.name, " ", "_"))
			tgt, d := base+"-T", base+"-D"
			tree(tgt, c.target)
			tree(d, c.prior)
			out, stderr, code := runC4WithEnv(t, bin, env, "id", tgt+"/")
			if code != 0 {
				t.Fatalf("c4 id T: rc %d: %s", code, stderr)
			}
			target := base + ".c4m"
			os.WriteFile(target, []byte(out), 0o644)
			if c.unreadable != "" {
				os.Chmod(filepath.Join(d, c.unreadable), 0o000)
				defer os.Chmod(filepath.Join(d, c.unreadable), 0o644)
			}
			before := read(d)
			_, stderr, code = runC4WithEnv(t, bin, env, "patch", target, d+"/")
			if c.lost == "" {
				if code != 0 {
					t.Fatalf("rc %d, want 0: %s", code, stderr)
				}
				if got := read(d); fmt.Sprint(got) != fmt.Sprint(c.target) {
					t.Errorf("D is %v, want %v", got, c.target)
				}
				return
			}
			if code != 1 || !strings.Contains(stderr, "("+c.lost+")") || !strings.Contains(stderr, "--no-store") {
				t.Errorf("rc %d, want 1 naming only %s and --no-store: %s", code, c.lost, stderr)
			}
			if c.unreadable != "" {
				os.Chmod(filepath.Join(d, c.unreadable), 0o644)
				before[c.unreadable] = "Y\n"
			}
			if got := read(d); fmt.Sprint(got) != fmt.Sprint(before) {
				t.Errorf("D changed: %v, was %v", got, before)
			}
		})
	}
}

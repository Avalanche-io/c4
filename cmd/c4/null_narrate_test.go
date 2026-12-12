package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// `c4 patch FILE DIR` leaves an entry with a null C4 ID as it is: it
// creates nothing for it and never overwrites an existing file. It says so
// in one stderr line, with the count and the first paths, in the form of
// the normaliser's `normalized:` lines; rc and stdout are unchanged.
// Through 1.0.26 nothing named those entries.

const unknownPrefix = "skipped: "

// unknownLines are the stderr lines that name entries left for unknown
// content.
func unknownLines(stderr string) []string {
	var out []string
	for _, l := range strings.Split(stderr, "\n") {
		if strings.HasPrefix(l, unknownPrefix) {
			out = append(out, l)
		}
	}
	return out
}

// nullIDScene writes a tree, and its metadata scan (`c4 id -m m`: every
// file's C4 ID null), and returns the c4m's path.
func nullIDScene(t *testing.T, bin string, dir string, env map[string]string) string {
	t.Helper()
	src := filepath.Join(dir, "src")
	at := time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)
	for p, body := range map[string]string{"top.txt": "top\n", "sub/x.txt": "x\n", "sub/y.txt": "y\n"} {
		full := filepath.Join(src, filepath.FromSlash(p))
		os.MkdirAll(filepath.Dir(full), 0o755)
		os.WriteFile(full, []byte(body), 0o644)
		os.Chtimes(full, at, at)
	}
	os.Chtimes(filepath.Join(src, "sub"), at, at)
	os.Chtimes(src, at, at)
	out, stderr, code := runC4Env(t, bin, env, "", "id", "-m", "m", src)
	if code != 0 {
		t.Fatalf("c4 id -m m: exit %d\n%s", code, stderr)
	}
	if !strings.Contains(out, " top.txt -") && !strings.HasSuffix(strings.TrimSpace(lineWith(out, "top.txt")), "top.txt") {
		t.Fatalf("the metadata scan gives top.txt a C4 ID:\n%s", out)
	}
	p := filepath.Join(dir, "nullid.c4m")
	os.WriteFile(p, []byte(out), 0o644)
	return p
}

func lineWith(text, name string) string {
	for _, l := range strings.Split(text, "\n") {
		if strings.Contains(l, " "+name) {
			return l
		}
	}
	return ""
}

func TestPatchNamesEntriesLeftForUnknownContent(t *testing.T) {
	bin := buildC4(t)
	dir := t.TempDir()
	env := map[string]string{"HOME": filepath.Join(dir, "home"), "USERPROFILE": filepath.Join(dir, "home"), "TZ": "UTC", "C4_STORE": filepath.Join(dir, "store")}
	os.MkdirAll(filepath.Join(dir, "home"), 0o755)
	os.MkdirAll(filepath.Join(dir, "store"), 0o755)
	c4mPath := nullIDScene(t, bin, dir, env)

	t.Run("into an empty folder", func(t *testing.T) {
		dest := filepath.Join(dir, "empty")
		os.MkdirAll(dest, 0o755)
		stdout, stderr, code := runC4Env(t, bin, env, "", "patch", "--no-store", c4mPath, dest+"/")
		if code != 0 {
			t.Fatalf("exit %d, want 0 as before\n%s", code, stderr)
		}
		if strings.Contains(stdout, unknownPrefix) {
			t.Errorf("the line reached stdout, which is data:\n%s", stdout)
		}
		lines := unknownLines(stderr)
		if len(lines) != 1 {
			t.Fatalf("%d skipped lines, want one:\n%s", len(lines), stderr)
		}
		if want := "skipped: " + dest + "/: 3 entries with a null C4 ID, left as they are: sub/x.txt, sub/y.txt, top.txt"; lines[0] != want {
			t.Errorf("the line is\n%q, want\n%q", lines[0], want)
		}
		for _, want := range []string{"3 entries with a null C4 ID, left as they are: ", "sub/x.txt, sub/y.txt, top.txt"} {
			if !strings.Contains(lines[0], want) {
				t.Errorf("the line does not say %q: %s", want, lines[0])
			}
		}
		for _, p := range []string{"top.txt", "sub/x.txt", "sub/y.txt"} {
			if _, err := os.Lstat(filepath.Join(dest, filepath.FromSlash(p))); err == nil {
				t.Errorf("%s was created for content the c4m doesn't know", p)
			}
		}
	})

	t.Run("onto an existing file", func(t *testing.T) {
		dest := filepath.Join(dir, "existing")
		os.MkdirAll(filepath.Join(dest, "sub"), 0o755)
		mine := []byte("twenty-six bytes of mine\n\n")
		os.WriteFile(filepath.Join(dest, "top.txt"), mine, 0o644)
		_, stderr, code := runC4Env(t, bin, env, "", "patch", "--no-store", c4mPath, dest+"/")
		if code != 0 {
			t.Fatalf("exit %d, want 0 as before\n%s", code, stderr)
		}
		lines := unknownLines(stderr)
		if len(lines) != 1 || !strings.Contains(lines[0], "top.txt") {
			t.Fatalf("unknown-content lines %q, want one naming top.txt:\n%s", lines, stderr)
		}
		if now, _ := os.ReadFile(filepath.Join(dest, "top.txt")); string(now) != string(mine) {
			t.Errorf("top.txt changed: %q", now)
		}
	})

	t.Run("a dry run says the same", func(t *testing.T) {
		dest := filepath.Join(dir, "dry")
		os.MkdirAll(dest, 0o755)
		_, stderr, code := runC4Env(t, bin, env, "", "patch", "--dry-run", c4mPath, dest+"/")
		if code != 0 {
			t.Fatalf("exit %d\n%s", code, stderr)
		}
		if lines := unknownLines(stderr); len(lines) != 1 {
			t.Errorf("%d unknown-content lines in a dry run, want one:\n%s", len(lines), stderr)
		}
	})

	t.Run("a c4m with every C4 ID says nothing more", func(t *testing.T) {
		out, stderr, code := runC4Env(t, bin, env, "", "id", "-s", filepath.Join(dir, "src"))
		if code != 0 {
			t.Fatalf("c4 id -s: exit %d\n%s", code, stderr)
		}
		full := filepath.Join(dir, "full.c4m")
		os.WriteFile(full, []byte(out), 0o644)
		dest := filepath.Join(dir, "full")
		os.MkdirAll(dest, 0o755)
		_, stderr, code = runC4Env(t, bin, env, "", "patch", "--no-store", full, dest+"/")
		if code != 0 {
			t.Fatalf("exit %d\n%s", code, stderr)
		}
		if lines := unknownLines(stderr); len(lines) != 0 {
			t.Errorf("unknown-content lines for a c4m with every C4 ID: %q", lines)
		}
	})
}

// The whole line, exactly, for one entry, for five (no tail), and for more
// than five (the first five in path order, then ", and N more").
func TestPatchSkippedLineExactly(t *testing.T) {
	bin := buildC4(t)
	for _, tc := range []struct {
		n    int
		tail string
	}{
		{1, "1 entry with a null C4 ID, left as it is: f1.txt"},
		{5, "5 entries with a null C4 ID, left as they are: f1.txt, f2.txt, f3.txt, f4.txt, f5.txt"},
		{7, "7 entries with a null C4 ID, left as they are: f1.txt, f2.txt, f3.txt, f4.txt, f5.txt, and 2 more"},
	} {
		t.Run(strconv.Itoa(tc.n), func(t *testing.T) {
			dir := t.TempDir()
			env := map[string]string{"HOME": filepath.Join(dir, "home"), "USERPROFILE": filepath.Join(dir, "home"), "TZ": "UTC", "C4_STORE": filepath.Join(dir, "store")}
			os.MkdirAll(filepath.Join(dir, "home"), 0o755)
			os.MkdirAll(filepath.Join(dir, "store"), 0o755)
			src := filepath.Join(dir, "src")
			os.MkdirAll(src, 0o755)
			at := time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)
			for i := 1; i <= tc.n; i++ {
				p := filepath.Join(src, "f"+strconv.Itoa(i)+".txt")
				os.WriteFile(p, []byte("bytes\n"), 0o644)
				os.Chtimes(p, at, at)
			}
			os.Chtimes(src, at, at)
			out, stderr, code := runC4Env(t, bin, env, "", "id", "-m", "m", src)
			if code != 0 {
				t.Fatalf("c4 id -m m: exit %d\n%s", code, stderr)
			}
			c4mPath := filepath.Join(dir, "nullid.c4m")
			os.WriteFile(c4mPath, []byte(out), 0o644)
			dest := filepath.Join(dir, "dest")
			os.MkdirAll(dest, 0o755)
			_, stderr, code = runC4Env(t, bin, env, "", "patch", "--no-store", c4mPath, dest+"/")
			if code != 0 {
				t.Fatalf("exit %d\n%s", code, stderr)
			}
			lines := unknownLines(stderr)
			want := "skipped: " + dest + "/: " + tc.tail
			if len(lines) != 1 || lines[0] != want {
				t.Errorf("skipped lines %q, want exactly\n%q", lines, want)
			}
		})
	}
}

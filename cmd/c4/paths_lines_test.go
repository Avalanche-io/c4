package main

import (
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/Avalanche-io/c4/c4m"
)

// A path list is one name per line, and a line is a name exactly: reading
// a list removes only the line ending ("\n", and one "\r" immediately
// before it). Through 1.0.27 the reader trimmed every line, so " front.txt"
// read as "front.txt" and "trail.txt " as "trail.txt", and the writer wrote
// a name holding a newline as two lines: c4m to list to c4m, and every
// `c4 intersect path` fed such a list, dropped those files, rc 0. Writing a
// list now refuses, before writing anything, a name no line can carry.

// makeNamedTree creates each slash-separated path under root as a small
// file, with its folders, using os calls.
func makeNamedTree(t *testing.T, root string, paths []string) {
	t.Helper()
	for _, p := range paths {
		full := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(p), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// scanToFile runs `c4 id root/` and writes its output to a file of its own.
func scanToFile(t *testing.T, bin, root string) string {
	t.Helper()
	out, stderr, code := runC4(t, bin, "id", root+string(filepath.Separator))
	if code != 0 {
		t.Fatalf("c4 id %s: rc %d: %s", root, code, stderr)
	}
	p := filepath.Join(t.TempDir(), "full.c4m")
	if err := os.WriteFile(p, []byte(out), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// listNames decodes c4m text and returns every entry's full path, sorted.
func listNames(t *testing.T, text string) []string {
	t.Helper()
	m, err := c4m.NewDecoder(strings.NewReader(text)).Decode()
	if err != nil {
		t.Fatalf("decode: %v\n%s", err, text)
	}
	var got []string
	for p := range c4m.EntryPaths(m.Entries) {
		got = append(got, p)
	}
	sort.Strings(got)
	return got
}

func skipNamesWindowsCannotHold(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("Windows can't hold a file name with a control character, or ending in a space")
	}
}

// The round trip `c4 paths X.c4m | c4 paths -` keeps every name exactly.
func TestPathsListRoundTripKeepsNames(t *testing.T) {
	skipNamesWindowsCannotHold(t)
	bin := buildC4(t)
	names := []string{
		"plain.txt",
		" front.txt",
		"trail.txt ",
		"   ",
		"mid\ttab.txt",
		"mid\rcr.txt",
		"sub/\ttab.txt",
		"sub/ both ",
	}
	root := filepath.Join(t.TempDir(), "tree")
	makeNamedTree(t, root, names)
	full := scanToFile(t, bin, root)

	list, stderr, code := runC4(t, bin, "paths", full)
	if code != 0 {
		t.Fatalf("paths X.c4m: rc %d: %s", code, stderr)
	}
	want := append([]string{"sub/"}, names...)
	sort.Strings(want)
	if got := strings.Split(strings.TrimSuffix(list, "\n"), "\n"); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("paths X.c4m wrote\n%q\nwant one line per path\n%q", got, want)
	}

	back, stderr, code := runC4WithStdin(t, bin, list, "paths", "-")
	if code != 0 {
		t.Fatalf("paths -: rc %d: %s", code, stderr)
	}
	if got := listNames(t, back); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("list read back as\n%q\nwant\n%q", got, want)
	}

	// And the list is what selects: intersecting the scan with it keeps
	// every file.
	listC4m := filepath.Join(t.TempDir(), "list.c4m")
	if err := os.WriteFile(listC4m, []byte(back), 0o644); err != nil {
		t.Fatal(err)
	}
	inter, stderr, code := runC4(t, bin, "intersect", "path", listC4m, full)
	if code != 0 {
		t.Fatalf("intersect path: rc %d: %s", code, stderr)
	}
	if got := listNames(t, inter); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("intersect path kept\n%q\nwant\n%q", got, want)
	}
}

// pathsListNames runs `c4 paths -` on a list and returns the decoded names.
func pathsListNames(t *testing.T, bin, list string) []string {
	t.Helper()
	out, stderr, code := runC4WithStdin(t, bin, list, "paths", "-")
	if code != 0 {
		t.Fatalf("paths - of %q: rc %d: %s", list, code, stderr)
	}
	return listNames(t, out)
}

// Reading a list removes "\n" and one "\r" right before it, nothing else;
// a line empty after that is skipped.
func TestPathsListLineEndings(t *testing.T) {
	bin := buildC4(t)
	cases := []struct {
		name string
		list string
		want []string
	}{
		{"a CRLF list reads as the LF list", "a.txt\r\nsub/b c.txt\r\n", []string{"a.txt", "sub/", "sub/b c.txt"}},
		{"only one carriage return goes with the ending", "x\r\r\n", []string{"x\r"}},
		{"a carriage return inside a name stays", "a\rb.txt\n", []string{"a\rb.txt"}},
		{"blank lines are skipped", "a.txt\n\n\r\nb.txt\n\n", []string{"a.txt", "b.txt"}},
		{"a line of spaces is a name", "  \na.txt\n", []string{"  ", "a.txt"}},
		{"spaces around a name are the name's", " a.txt\nb.txt \n\tc.txt\n", []string{"\tc.txt", " a.txt", "b.txt "}},
		{"a last line with no ending", "a.txt\nb.txt", []string{"a.txt", "b.txt"}},
		{"a CRLF list whose last line lost its newline", "a.txt\r\nb.txt\r", []string{"a.txt", "b.txt"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := pathsListNames(t, bin, c.list)
			if strings.Join(got, "|") != strings.Join(c.want, "|") {
				t.Errorf("read %q as\n%q\nwant\n%q", c.list, got, c.want)
			}
		})
	}

	// The LF and CRLF forms of one list give byte-identical c4m.
	lf, _, _ := runC4WithStdin(t, bin, "a.txt\nsub/b c.txt\n", "paths")
	crlf, _, _ := runC4WithStdin(t, bin, "a.txt\r\nsub/b c.txt\r\n", "paths")
	if lf == "" || lf != crlf {
		t.Errorf("LF list gave\n%s\nCRLF list gave\n%s", lf, crlf)
	}
}

// Writing a list refuses a name a line can't carry (one holding a newline,
// or ending in a carriage return), before writing anything: rc 1, nothing
// on stdout, each such name quoted on stderr.
func TestPathsRefusesANameALineCannotCarry(t *testing.T) {
	skipNamesWindowsCannotHold(t)
	bin := buildC4(t)
	root := filepath.Join(t.TempDir(), "tree")
	makeNamedTree(t, root, []string{"plain.txt", "new\nline.txt", "sub/ends\r", "mid\rcr.txt"})
	full := scanToFile(t, bin, root)

	check := func(t *testing.T, out, stderr string, code int) {
		t.Helper()
		if code != 1 || out != "" {
			t.Fatalf("rc %d, want 1 with nothing on stdout; stdout:\n%q\nstderr:\n%s", code, out, stderr)
		}
		for _, q := range []string{`"new\nline.txt"`, `"sub/ends\r"`} {
			if !strings.Contains(stderr, "\n  "+q+"\n") {
				t.Errorf("stderr does not name %s:\n%s", q, stderr)
			}
		}
		if strings.Contains(stderr, "plain.txt") || strings.Contains(stderr, "mid") {
			t.Errorf("stderr names a name a line can carry:\n%s", stderr)
		}
	}
	t.Run("file argument", func(t *testing.T) {
		out, stderr, code := runC4(t, bin, "paths", full)
		check(t, out, stderr, code)
	})
	t.Run("stdin", func(t *testing.T) {
		text, err := os.ReadFile(full)
		if err != nil {
			t.Fatal(err)
		}
		out, stderr, code := runC4WithStdin(t, bin, string(text), "paths")
		check(t, out, stderr, code)
	})

	t.Run("many: the first five, then how many more", func(t *testing.T) {
		many := filepath.Join(t.TempDir(), "many")
		var names []string
		for _, c := range "abcdefg" {
			names = append(names, string(c)+"\nx")
		}
		makeNamedTree(t, many, names)
		out, stderr, code := runC4(t, bin, "paths", scanToFile(t, bin, many))
		if code != 1 || out != "" {
			t.Fatalf("rc %d, stdout %q", code, out)
		}
		if !strings.Contains(stderr, "\n  \"e\\nx\"\n") || strings.Contains(stderr, `"f\nx"`) || !strings.Contains(stderr, "and 2 more") {
			t.Errorf("want the first five and \"and 2 more\":\n%s", stderr)
		}
	})

	// The same names in a patch stream are refused too. A patch stream is
	// a fragment: its base is stored, so c4 paths constructs the whole
	// tree, whose names include them.
	t.Run("patch stream", func(t *testing.T) {
		before := filepath.Join(t.TempDir(), "before")
		makeNamedTree(t, before, []string{"plain.txt"})
		env := storePassEnv(t)
		if _, stderr, code := runC4Env(t, bin, env, "", "id", "-s", before); code != 0 {
			t.Fatalf("c4 id -s: rc %d: %s", code, stderr)
		}
		base := scanToFile(t, bin, before)
		diff, stderr, code := runC4(t, bin, "diff", base, full)
		if code != 0 {
			t.Fatalf("c4 diff: rc %d: %s", code, stderr)
		}
		out, stderr, code := runC4Env(t, bin, env, diff, "paths")
		check(t, out, stderr, code)
	})
}

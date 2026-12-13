package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// `c4 paths` builds a c4m from a list of paths relative to the tree. A path
// a c4m can't hold (absolute, or with an empty, "." or ".." component) is
// refused before anything is written: rc 1, nothing on stdout, each such
// line named on stderr. Through 1.0.26 such a line was written as a name
// the format forbids ("", ".", ".."), rc 0. On the 1.0.27 line until this
// change, the encoder refused the whole c4m, the error was ignored, and
// the run wrote nothing at all, the good lines included, rc 0.

// writeTemp writes text to a file of its own and returns its path.
func writeTemp(t *testing.T, text string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "in.txt")
	if err := os.WriteFile(p, []byte(text), 0644); err != nil {
		t.Fatal(err)
	}
	return p
}

func pathsRun(t *testing.T, bin, input string) (string, string, int) {
	t.Helper()
	return runC4Stdin(t, bin, map[string]string{"HOME": t.TempDir()}, writeTemp(t, input), "paths")
}

func TestPathsRefusesPathsAC4mCannotHold(t *testing.T) {
	bin := buildC4(t)
	cases := []struct {
		name  string
		input string
		bad   []string
	}{
		{"absolute", "/etc/passwd\n", []string{"/etc/passwd"}},
		{"absolute beside good lines", "a/b\n/etc/passwd\nc\n", []string{"/etc/passwd"}},
		{"../ beside good lines", "a/b\n../up\nc\n", []string{"../up"}},
		{"inner ..", "a/../b\n", []string{"a/../b"}},
		{"./ prefix", "./a/b\nc\n", []string{"./a/b"}},
		{"an empty component", "a//b\n", []string{"a//b"}},
		{". and ..", ".\n..\n", []string{".", ".."}},
		{"a folder path ending in /..", "a/../\n", []string{"a/../"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, stderr, code := pathsRun(t, bin, c.input)
			if code != 1 || out != "" {
				t.Fatalf("rc %d, want 1 with nothing on stdout; stdout:\n%s\nstderr:\n%s", code, out, stderr)
			}
			for _, b := range c.bad {
				if !strings.Contains(stderr, "\n  "+b+"\n") {
					t.Errorf("stderr does not name %q:\n%s", b, stderr)
				}
			}
			if !strings.Contains(stderr, "relative to the tree") {
				t.Errorf("stderr has no hint:\n%s", stderr)
			}
		})
	}

	t.Run("many: the first five, then how many more", func(t *testing.T) {
		var b strings.Builder
		for i := 0; i < 8; i++ {
			fmt.Fprintf(&b, "/abs/%d\n", i)
		}
		out, stderr, code := pathsRun(t, bin, b.String())
		if code != 1 || out != "" {
			t.Fatalf("rc %d, stdout %q", code, out)
		}
		for i := 0; i < 5; i++ {
			if !strings.Contains(stderr, fmt.Sprintf("\n  /abs/%d\n", i)) {
				t.Errorf("stderr does not name /abs/%d:\n%s", i, stderr)
			}
		}
		if strings.Contains(stderr, "/abs/5") || !strings.Contains(stderr, "and 3 more") {
			t.Errorf("want the first five and \"and 3 more\":\n%s", stderr)
		}
	})

	// Good input is written as before.
	t.Run("good input", func(t *testing.T) {
		out, stderr, code := pathsRun(t, bin, "a/b\nc\nd/\n")
		want := "- - - c -\n- - - a/ -\n  - - - b -\n- - - d/ -\n"
		if code != 0 || out != want {
			t.Errorf("rc %d, stdout:\n%s\nwant:\n%s\nstderr:\n%s", code, out, want, stderr)
		}
	})
}

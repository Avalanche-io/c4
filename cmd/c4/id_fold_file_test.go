package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var looseTime = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

// c4 id -S of a c4m is c4 id -S of the folder it describes, whether the c4m
// lists every folder or gives them as one line, stored or not. Through
// 1.0.28 -S was ignored for a c4m.
func TestIDFoldsAC4mFile(t *testing.T) {
	bin := buildC4(t)
	root := t.TempDir()
	env := map[string]string{"HOME": filepath.Join(root, "home"), "C4_STORE": filepath.Join(root, "store")}
	empty := map[string]string{"HOME": filepath.Join(root, "home"), "C4_STORE": filepath.Join(root, "empty")}
	for _, d := range []string{"home", "store", "empty"} {
		os.MkdirAll(filepath.Join(root, d), 0o755)
	}
	tree := framesTree(t, filepath.Join(root, "tree"))
	run := func(env map[string]string, args ...string) (string, string) {
		t.Helper()
		out, stderr, code := runC4WithEnv(t, bin, env, args...)
		if code != 0 {
			t.Fatalf("c4 %s: exit %d\n%s", strings.Join(args, " "), code, stderr)
		}
		return out, stderr
	}
	write := func(name, text string) string {
		t.Helper()
		p := filepath.Join(root, name)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}

	full, _ := run(env, "id", "-s", tree)
	want, _ := run(env, "id", "-S", tree)
	if want == full || !strings.Contains(want, "[") {
		t.Fatalf("the tree has nothing to fold:\n%s", want)
	}
	whole := write("whole.c4m", full)
	var top []string
	for _, l := range strings.SplitAfter(full, "\n") {
		if l != "" && !strings.HasPrefix(l, " ") {
			top = append(top, l)
		}
	}
	oneLine := write("one-line.c4m", strings.Join(top, ""))

	if got, _ := run(empty, "id", "-S", whole); got != want {
		t.Errorf("-S of the c4m:\n%s\nwant, -S of the folder:\n%s", got, want)
	}
	if got, stderr := run(env, "id", "-S", oneLine); got != want || stderr != "" {
		t.Errorf("-S of the one-line c4m, its listings stored (stderr %q):\n%s\nwant:\n%s", stderr, got, want)
	}
	folded := write("folded.c4m", want)
	if got, _ := run(empty, "id", "-S", folded); got != want {
		t.Errorf("-S of a folded c4m changed it:\n%s\nwant:\n%s", got, want)
	}
	if got, _ := run(empty, "id", whole); got != full {
		t.Errorf("without -S the c4m should be as it was:\n%s", got)
	}

	out, stderr, code := runC4WithEnv(t, bin, empty, "id", "-S", oneLine)
	if code != 1 || out != "" || !strings.Contains(stderr, "plates/: listing not local: c4") ||
		!strings.Contains(stderr, "is not complete here") {
		t.Errorf("-S with the listing not local: exit %d, stdout %q, stderr %q; want a refusal naming plates/", code, out, stderr)
	}

	// -s stores the lists: the folder comes back from the store alone.
	_, stderr = run(env, "id", "-S", "-s", whole)
	dest := filepath.Join(root, "built")
	stored, _ := run(env, "cat", "-r", storedID(t, stderr))
	run(env, "patch", write("stored.c4m", stored), dest+"/")
	if again, _ := run(env, "id", dest); again != full {
		t.Errorf("built from the stored fold:\n%s\nwant:\n%s", again, full)
	}
}

func TestIDSaysLooseFilesAreNotFolded(t *testing.T) {
	bin := buildC4(t)
	root := t.TempDir()
	env := map[string]string{"HOME": root, "C4_STORE": filepath.Join(root, "store")}
	args := []string{"id"}
	for _, n := range []string{"f.1.exr", "f.2.exr", "f.3.exr"} {
		p := filepath.Join(root, n)
		if err := os.WriteFile(p, []byte(n), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, looseTime, looseTime); err != nil {
			t.Fatal(err)
		}
		args = append(args, p)
	}
	want, stderr, code := runC4WithEnv(t, bin, env, args...)
	if code != 0 || stderr != "" {
		t.Fatalf("c4 id: exit %d, stderr %q", code, stderr)
	}
	got, stderr, code := runC4WithEnv(t, bin, env, append([]string{"id", "-S"}, args[1:]...)...)
	if code != 0 || got != want || stderr != "c4 id: -S folds the frames of a folder or a c4m file; loose files are listed as given\n" {
		t.Errorf("c4 id -S FILES: exit %d, stderr %q, stdout:\n%s", code, stderr, got)
	}
}

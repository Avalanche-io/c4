package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/Avalanche-io/c4/c4m"
)

// On 1.0.x `-q` suppresses output. A script expecting it to print the
// ID got silence with exit 0 here (absfs,
// 2026-11-09). The silence now narrates itself once on stderr, and only
// when -s is absent, since -s already narrates the stored: line.
func TestQuietWithoutStoreNarratesOnStderr(t *testing.T) {
	bin := buildC4(t)
	dir := t.TempDir()
	env := map[string]string{"C4_STORE": filepath.Join(dir, "store"), "HOME": filepath.Join(dir, "home")}
	tree := filepath.Join(dir, "tree")
	writeTree(t, tree, map[string]string{"a.txt": "alpha"})

	out, stderr, code := runC4WithEnv(t, bin, env, "id", "-q", tree)
	if code != 0 || out != "" {
		t.Fatalf("-q must still print nothing and exit 0: exit %d, out %q", code, out)
	}
	if !strings.Contains(stderr, "prints nothing by design") || !strings.Contains(stderr, "stored: line") {
		t.Fatalf("-q without -s must say on stderr that it printed nothing, got %q", stderr)
	}

	out, stderr, code = runC4WithEnv(t, bin, env, "id", "-s", "-q", tree)
	if code != 0 || out != "" {
		t.Fatalf("-s -q: exit %d, out %q", code, out)
	}
	if strings.Contains(stderr, "prints nothing by design") || !strings.Contains(stderr, "stored: ") {
		t.Fatalf("-s -q narrates the stored: line and nothing about silence, got %q", stderr)
	}
}

// quietNote is the notice c4 id -q prints. Through 1.0.27 it said the ID
// was "the stored: line of c4 id -s", which is the byte ID of the nested
// c4m: for any tree with a subfolder, not the description ID that c4 diff
// and c4 log name.
const quietNote = "c4 id -q: output suppressed; on 1.0.x -q prints nothing by design. " +
	"The description ID of a folder or c4m file (the C4 ID of its root's one-level listing, the ID c4 diff and c4 log show) " +
	"is what c4 id PATH | grep -v '^ ' | c4 -x prints; the stored: line of c4 id -s is another ID, the byte ID of the nested c4m.\n"

// TestQuietNoteNamesTheDescriptionID pins the notice, and checks on a tree
// with a subfolder that what it says holds: the recipe it gives prints the
// description ID, and the stored: line is a different ID.
func TestQuietNoteNamesTheDescriptionID(t *testing.T) {
	bin := buildC4(t)
	dir := t.TempDir()
	env := map[string]string{"C4_STORE": filepath.Join(dir, "store"), "HOME": filepath.Join(dir, "home")}
	tree := filepath.Join(dir, "tree")
	writeTree(t, tree, map[string]string{"a.txt": "alpha", "sub/b.txt": "beta"})

	_, stderr, code := runC4WithEnv(t, bin, env, "id", "-q", tree)
	if code != 0 || stderr != quietNote {
		t.Fatalf("c4 id -q: rc %d, stderr\n%q\nwant\n%q", code, stderr, quietNote)
	}

	full, stderr, code := runC4WithEnv(t, bin, env, "id", tree)
	if code != 0 {
		t.Fatalf("c4 id: rc %d: %s", code, stderr)
	}
	m, err := c4m.Unmarshal([]byte(full))
	if err != nil {
		t.Fatal(err)
	}
	desc := m.ComputeC4ID().String()

	var top strings.Builder
	for _, line := range strings.SplitAfter(full, "\n") {
		if line != "" && !strings.HasPrefix(line, " ") {
			top.WriteString(line)
		}
	}
	recipe, stderr, code := runC4Env(t, bin, env, top.String(), "-x")
	if code != 0 || strings.TrimSpace(recipe) != desc {
		t.Fatalf("the notice's recipe printed %q (rc %d, %s), want the description ID %s", recipe, code, stderr, desc)
	}

	_, stderr, code = runC4WithEnv(t, bin, env, "id", "-s", "-q", tree)
	if code != 0 {
		t.Fatalf("c4 id -s -q: rc %d: %s", code, stderr)
	}
	i := strings.Index(stderr, "stored: ")
	if i < 0 {
		t.Fatalf("no stored: line in %q", stderr)
	}
	stored := strings.TrimSpace(strings.SplitN(stderr[i+len("stored: "):], "\n", 2)[0])
	if stored == desc {
		t.Fatalf("the stored: line is the description ID %s on a tree with a subfolder; the notice says they differ", desc)
	}
}

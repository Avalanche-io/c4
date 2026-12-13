package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// c4 merge of a tree holding the file name and one holding the folder name/
// is a conflict, as two different files of one name are: "conflict: name"
// on stderr, exit 1, nothing on stdout. Through 1.0.26 it exited 0 and
// wrote a c4m naming both, which c4 patch refuses.
func TestMergeFileAndFolderOfOneNameIsAConflict(t *testing.T) {
	bin := buildC4(t)
	dir := t.TempDir()
	a := filepath.Join(dir, "a")
	b := filepath.Join(dir, "b")
	if err := os.MkdirAll(filepath.Join(b, "name"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(a, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a, "name"), []byte("f\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(b, "name", "x"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	aC4m := filepath.Join(dir, "a.c4m")
	bC4m := filepath.Join(dir, "b.c4m")
	for src, dst := range map[string]string{a: aC4m, b: bC4m} {
		out, stderr, code := runC4(t, bin, "id", src)
		if code != 0 {
			t.Fatalf("c4 id %s: exit %d: %s", src, code, stderr)
		}
		if err := os.WriteFile(dst, []byte(out), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	for name, args := range map[string][]string{
		"c4m files":      {"merge", aC4m, bC4m},
		"c4m files, b a": {"merge", bC4m, aC4m},
		"folders":        {"merge", a, b},
	} {
		t.Run(name, func(t *testing.T) {
			stdout, stderr, code := runC4(t, bin, args...)
			if code != 1 {
				t.Errorf("exit %d, want 1; stderr %q", code, stderr)
			}
			if stdout != "" {
				t.Errorf("stdout %q, want nothing", stdout)
			}
			for _, want := range []string{"conflict: name\n", "1 conflicts"} {
				if !strings.Contains(stderr, want) {
					t.Errorf("stderr %q lacks %q", stderr, want)
				}
			}
		})
	}
}

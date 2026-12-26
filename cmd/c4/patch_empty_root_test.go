package main

import (
	"os"
	"path/filepath"
	"testing"
)

// `c4 patch` of an empty folder, or of its c4m, makes the destination
// folder. Through 1.0.28 both said "Reconciled new/:", exit 0, and made
// nothing.
func TestPatchOfAnEmptyFolderMakesTheDestination(t *testing.T) {
	bin := buildC4(t)
	root := t.TempDir()
	env := map[string]string{
		"HOME": filepath.Join(root, "home"), "USERPROFILE": filepath.Join(root, "home"),
		"XDG_CONFIG_HOME": filepath.Join(root, "home", ".config"), "C4_STORE": filepath.Join(root, "store"),
	}
	empty := filepath.Join(root, "empty")
	if err := os.Mkdir(empty, 0755); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) string {
		t.Helper()
		stdout, stderr, code := runC4WithEnv(t, bin, env, args...)
		if code != 0 {
			t.Fatalf("c4 %v: exit %d\n%s", args, code, stderr)
		}
		return stdout
	}
	desc := filepath.Join(root, "empty.c4m")
	if err := os.WriteFile(desc, []byte(run("id", empty)), 0644); err != nil {
		t.Fatal(err)
	}
	for name, target := range map[string]string{"a folder": empty + "/", "a c4m": desc} {
		t.Run(name, func(t *testing.T) {
			dst := filepath.Join(t.TempDir(), "missing", "new") + "/"
			run("patch", "--dry-run", target, dst)
			if _, err := os.Lstat(dst); !os.IsNotExist(err) {
				t.Fatalf("a dry run made the destination: %v", err)
			}
			run("patch", target, dst)
			if fi, err := os.Stat(dst); err != nil || !fi.IsDir() {
				t.Fatalf("no destination folder: %v", err)
			}
			if got, want := run("id", dst), run("id", empty); got != want {
				t.Errorf("the destination scans as %q; want %q", got, want)
			}
		})
	}
}

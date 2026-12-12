package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// `c4 patch` removing a read-only folder the target doesn't name does what
// it planned and exits 0. On the 1.0.27 line before this change, never
// released, it exited 1 with "folder … left owner-writable: its mode … was
// not set back: … no such file or directory" for the folder it had just
// removed.
func TestPatchRemovingAReadOnlyFolderExitsZero(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a folder's mode bits don't limit writing into it on Windows")
	}
	bin := buildC4(t)
	dir := t.TempDir()
	env := map[string]string{"HOME": filepath.Join(dir, "home"), "USERPROFILE": filepath.Join(dir, "home"), "TZ": "UTC", "C4_STORE": filepath.Join(dir, "store")}
	os.MkdirAll(filepath.Join(dir, "home"), 0o755)
	os.MkdirAll(filepath.Join(dir, "store"), 0o755)
	at := time.Date(2021, 3, 4, 5, 6, 0, 0, time.UTC)
	tgt := filepath.Join(dir, "t")
	dest := filepath.Join(dir, "d")
	os.MkdirAll(tgt, 0o755)
	os.MkdirAll(filepath.Join(dest, "sub"), 0o755)
	for _, p := range []string{filepath.Join(tgt, "keep.txt"), filepath.Join(dest, "keep.txt")} {
		os.WriteFile(p, []byte("k\n"), 0o644)
		os.Chtimes(p, at, at)
	}
	os.WriteFile(filepath.Join(dest, "sub", "x.txt"), []byte("x\n"), 0o644)
	os.Chtimes(tgt, at, at)
	out, stderr, code := runC4Env(t, bin, env, "", "id", tgt)
	if code != 0 {
		t.Fatalf("c4 id: exit %d\n%s", code, stderr)
	}
	c4mPath := filepath.Join(dir, "t.c4m")
	os.WriteFile(c4mPath, []byte(out), 0o644)
	os.Chmod(filepath.Join(dest, "sub"), 0o555)
	defer os.Chmod(filepath.Join(dest, "sub"), 0o755)

	_, stderr, code = runC4Env(t, bin, env, "", "patch", "--no-store", c4mPath, dest+"/")
	if code != 0 {
		t.Errorf("exit %d, want 0:\n%s", code, stderr)
	}
	if strings.Contains(stderr, "not set back") {
		t.Errorf("stderr reports a folder it removed as not set back:\n%s", stderr)
	}
	if _, err := os.Lstat(filepath.Join(dest, "sub")); err == nil {
		t.Errorf("sub/ is still there")
	}
}

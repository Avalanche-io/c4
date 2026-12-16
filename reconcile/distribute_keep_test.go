package reconcile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Distribute writes over no file whose bytes the copy would lose: a folder
// target holding, where the source has a file, a regular file of other
// bytes that no file in the source holds. Every folder target is read
// before any is written, so a refusal leaves every target as it was.

func dkWrite(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, body := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func dkFiles(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil || !info.Mode().IsRegular() {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		b, _ := os.ReadFile(p)
		out[filepath.ToSlash(rel)] = string(b)
		return nil
	})
	return out
}

func dkSame(t *testing.T, what string, got, want map[string]string) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("%s holds %v, want %v", what, got, want)
		return
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s holds %v, want %v", what, got, want)
			return
		}
	}
}

// Only the last folder target holds a file the copy would lose: the copy
// is refused naming it, and the first target is untouched too.
func TestDistributeRefusesToLoseBytesInAnyTarget(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	dkWrite(t, src, map[string]string{"a": "new-a", "sub/b": "b"})
	first, last := filepath.Join(dir, "first"), filepath.Join(dir, "last")
	dkWrite(t, first, map[string]string{"keep": "first-only"})
	dkWrite(t, last, map[string]string{"a": "old-a", "keep": "last-only"})

	res, err := Distribute(src, ToDir(first), ToDir(last))
	if err == nil {
		t.Fatalf("not refused: %+v", res)
	}
	if lostPath := filepath.Join(last, "a"); !strings.Contains(err.Error(), lostPath) {
		t.Errorf("the error doesn't name %s: %v", lostPath, err)
	}
	dkSame(t, "first", dkFiles(t, first), map[string]string{"keep": "first-only"})
	dkSame(t, "last", dkFiles(t, last), map[string]string{"a": "old-a", "keep": "last-only"})
}

// A file a target holds whose bytes the source also holds, at that path or
// another, loses nothing and is written over as before; so is a target
// file with the source's own bytes.
func TestDistributeWritesOverBytesTheSourceHolds(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	dkWrite(t, src, map[string]string{"a": "new-a", "b": "bee"})
	dst := filepath.Join(dir, "dst")
	dkWrite(t, dst, map[string]string{"a": "bee", "b": "bee"})

	res, err := Distribute(src, ToDir(dst))
	if err != nil {
		t.Fatal(err)
	}
	for _, tr := range res.Targets {
		if len(tr.Errors) > 0 {
			t.Fatalf("%s: %v", tr.Target, tr.Errors)
		}
	}
	dkSame(t, "dst", dkFiles(t, dst), map[string]string{"a": "new-a", "b": "bee"})
}

// A target file that can't be read has no C4 ID, so its bytes count as
// lost and nothing is written.
func TestDistributeRefusesToWriteOverAFileItCannotRead(t *testing.T) {
	if os.Geteuid() == 0 || filepath.Separator == '\\' {
		t.Skip("needs a file its owner can't read")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	dkWrite(t, src, map[string]string{"a": "new-a"})
	dst := filepath.Join(dir, "dst")
	dkWrite(t, dst, map[string]string{"a": "new-a"})
	p := filepath.Join(dst, "a")
	os.Chmod(p, 0)
	t.Cleanup(func() { os.Chmod(p, 0o644) })

	if _, err := Distribute(src, ToDir(dst)); err == nil || !strings.Contains(err.Error(), p) {
		t.Fatalf("not refused naming %s: %v", p, err)
	}
	os.Chmod(p, 0o644)
	dkSame(t, "dst", dkFiles(t, dst), map[string]string{"a": "new-a"})
}

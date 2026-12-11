package reconcile

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Distribute copies a folder with the time it has, never one derived from
// its contents (ruled by the maintainer, 2026-11-24). A source folder whose
// own mtime is the epoch reads null; its copy is created at the epoch too,
// as any folder created from a null time is, and the result lists it null.
// Through 1.0.26 Distribute filled the null with the newest file's time and
// wrote that time onto every copy, a time the source never had.
func TestDistributeKeepsNullFolderTime(t *testing.T) {
	src := filepath.Join(t.TempDir(), "src")
	ep := filepath.Join(src, "ep")
	if err := os.MkdirAll(ep, 0o755); err != nil {
		t.Fatal(err)
	}
	older := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	newer := time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC)
	for name, at := range map[string]time.Time{"a.txt": older, "b.txt": newer} {
		p := filepath.Join(ep, name)
		if err := os.WriteFile(p, []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	epoch := time.Unix(0, 0)
	if err := os.Chtimes(ep, epoch, epoch); err != nil {
		t.Fatal(err)
	}

	dst := filepath.Join(t.TempDir(), "dst")
	res, err := Distribute(src, ToDir(dst))
	if err != nil {
		t.Fatal(err)
	}
	e := res.Manifest.GetEntry("ep/")
	if e == nil {
		t.Fatal("no ep/ in the result")
	}
	if !e.TimestampIsNull() {
		t.Errorf("the result lists ep/ at %v; its source's time is null", e.Timestamp.UTC())
	}
	fi, err := os.Stat(filepath.Join(dst, "ep"))
	if err != nil {
		t.Fatal(err)
	}
	if got := fi.ModTime().UTC(); got.Unix() != 0 {
		t.Errorf("the copy of ep/ is dated %v; its source is dated the epoch", got)
	}
}

package scan

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A directory's timestamp is its own mtime, never derived from its
// contents; one that reads null stays null (ruled by the maintainer,
// 2026-11-24). A directory whose own mtime is the epoch reads null.
// Through 1.0.26 the scan wrote it with its newest child's time, in the
// full and the metadata modes alike.
func TestScanKeepsNullDirectoryTime(t *testing.T) {
	root := t.TempDir()
	ep := filepath.Join(root, "ep")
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

	for _, mode := range []ScanMode{ModeFull, ModeMetadata} {
		m, err := NewGeneratorWithOptions(WithMode(mode)).GenerateFromPath(root)
		if err != nil {
			t.Fatal(err)
		}
		dir := m.GetEntry("ep/")
		if dir == nil {
			t.Fatalf("mode %v: no ep/ in the scan", mode)
		}
		if !dir.TimestampIsNull() {
			t.Errorf("mode %v: ep/ is written %v; its own mtime is the epoch, so it is null", mode, dir.Timestamp.UTC())
		}
		if dir.Size < 0 {
			t.Errorf("mode %v: ep/'s size is null; its children's sizes are known", mode)
		}
	}
}

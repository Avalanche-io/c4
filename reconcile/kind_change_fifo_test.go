//go:build !windows
// +build !windows

package reconcile

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Only a regular file is cleared for a folder of its name. A named pipe at
// x, where the target wants folder x/, is refused, naming the path and its
// kind, with nothing changed and nothing opened: opening a pipe with no
// writer blocks for ever (the store's own hang when a non-file sat at an
// object's path was that).
func TestKindChangeRefusesANamedPipe(t *testing.T) {
	root := t.TempDir()
	want := kindTree(t, root, "want", map[string]string{"keep": "keep\n", "x/y": "y\n"})
	dst := kindTree(t, root, "D", map[string]string{"keep": "keep\n"})
	if err := syscall.Mkfifo(filepath.Join(dst, "x"), 0644); err != nil {
		t.Skipf("no named pipes here: %v", err)
	}
	before := scanned(t, dst)
	target := fileFolderScan(t, want)
	type outcome struct {
		p   *Plan
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		p, err := New(WithSource(NewDirSource(target, want))).Plan(target, dst)
		done <- outcome{p, err}
	}()
	var o outcome
	select {
	case o = <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("Plan did not return within 30 s with a named pipe at x: it opened the pipe")
	}
	if o.err == nil {
		t.Fatalf("Plan: no error, %d operations, for folder x/ over a named pipe at x", len(o.p.Operations))
	}
	for _, want := range []string{filepath.Join(dst, "x"), "named pipe"} {
		if !strings.Contains(o.err.Error(), want) {
			t.Errorf("Plan error %q does not name %q", o.err, want)
		}
	}
	if after := scanned(t, dst); after != before {
		t.Errorf("the destination changed in a refused plan:\n%s\nwas:\n%s", after, before)
	}
	if info, err := os.Lstat(filepath.Join(dst, "x")); err != nil || info.Mode()&os.ModeNamedPipe == 0 {
		t.Errorf("x is no longer the named pipe: %v %v", info, err)
	}
}

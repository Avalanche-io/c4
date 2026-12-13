//go:build !windows
// +build !windows

package store

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Avalanche-io/c4"
)

// A rename refused for a reason that is not another writer (here the
// store's c4/ folder is read-only, the fault a failed barrier meets) is
// looked at again within the bound like any refusal, and then fails with
// its own error: permission denied, nothing published, nothing claimed.
// The re-checks add at most 127 ms to that failure.
func TestTreeStorePublishKeepsItsOwnErrorAfterTheBound(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores the folder's mode")
	}
	data := []byte("refused by the folder, not by a writer")
	want := c4.Identify(bytes.NewReader(data))
	for _, how := range []string{"Put", "Sync"} {
		t.Run(how, func(t *testing.T) {
			dir := t.TempDir()
			shard := filepath.Join(dir, "c4")
			if err := os.Mkdir(shard, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(shard, 0o555); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.Chmod(shard, 0o755) })
			b := publishTestStore(t, dir, 1<<20)
			calls := 0
			b.rename = func(oldpath, newpath string) error {
				calls++
				return os.Rename(oldpath, newpath)
			}
			start := time.Now()
			err := publishWith(t, b, how, data, want)
			took := time.Since(start)
			if err == nil {
				t.Fatalf("%s into a read-only c4/ reported success", how)
			}
			if !errors.Is(err, fs.ErrPermission) {
				t.Fatalf("%s: %v, want the rename's own permission error", how, err)
			}
			if calls != 8 {
				t.Fatalf("%d renames, want 8 (the first and seven retries)", calls)
			}
			if took < 100*time.Millisecond {
				t.Fatalf("gave up after %v, want the 127 ms of waits", took)
			}
			os.Chmod(shard, 0o755)
			if _, copies := storeFiles(t, dir); copies[want] != 0 {
				t.Fatalf("%s: the object was published", how)
			}
			if how == "Put" && b.Has(want) {
				t.Fatal("Put: Has reports an object that was never published")
			}
		})
	}
}

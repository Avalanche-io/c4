package store

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/Avalanche-io/c4"
)

// An object is a regular file whose bytes hash to its name. Anything else at
// an object's path (a directory, a link to a directory, a pipe) holds none
// of its bytes, so the store doesn't hold the object: Has and locate say
// false, Open says not-found, and Put tries to store it and reports that it
// can't. Through 1.0.26 a directory there read as held: Has said true, Put
// wrote nothing and succeeded, and c4 patch removed the only copy of a file
// whose bytes it took to be stored.

// notFiles makes, at path p, each kind of non-file the host can make.
func notFiles(t *testing.T) map[string]func(p string) error {
	t.Helper()
	kinds := map[string]func(p string) error{
		"directory": func(p string) error { return os.Mkdir(p, 0o555) },
		"link to a directory": func(p string) error {
			target := filepath.Join(t.TempDir(), "elsewhere")
			if err := os.Mkdir(target, 0o755); err != nil {
				return err
			}
			return os.Symlink(target, p)
		},
	}
	for name, make := range extraNotFiles() {
		kinds[name] = make
	}
	return kinds
}

func checkNotHeld(t *testing.T, s *TreeStore, id c4.ID, data []byte) {
	t.Helper()
	if s.Has(id) {
		t.Error("Has: true for a non-file at the object's path")
	}
	if p, ok := s.locate(id); ok {
		t.Errorf("locate: found %s, a non-file", p)
	}
	if rc, err := s.Open(id); err == nil {
		rc.Close()
		t.Error("Open: opened a non-file as the object")
	} else if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Open: %v, want not-found", err)
	}
	// Put either can't publish over the non-file and says so (a directory),
	// or replaces it (a link or a pipe: the rename replaces the entry
	// itself). Either way it never claims the object stored without the
	// bytes being readable under its name.
	if _, err := s.Put(bytes.NewReader(data)); err == nil {
		rc, oerr := s.Open(id)
		if oerr != nil {
			t.Fatalf("Put: succeeded, and Open then says %v", oerr)
		}
		got, rerr := io.ReadAll(rc)
		rc.Close()
		if rerr != nil || !bytes.Equal(got, data) {
			t.Fatalf("Put: succeeded, and the object reads back as %q, %v", got, rerr)
		}
	}
}

func TestTreeStoreNonFileAtTheObjectPathIsNotHeld(t *testing.T) {
	data := []byte("only copy\n")
	id := c4.Identify(bytes.NewReader(data))
	for kind, make := range notFiles(t) {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			s, err := NewTreeStore(root)
			if err != nil {
				t.Fatal(err)
			}
			if err := make(filepath.Join(root, id.String())); err != nil {
				t.Skipf("can't make a %s here: %v", kind, err)
			}
			checkNotHeld(t, s, id, data)
		})
	}
}

// The same under a case-variant shard directory, read on a case-sensitive
// filesystem (see TestTreeStoreCaseCollidedShardFallback): the search
// reaches the non-file there and must not take it for the object.
func TestTreeStoreNonFileUnderAFoldVariantIsNotHeld(t *testing.T) {
	_, id := contentWithLetters(t, 1)
	str := id.String()
	for kind, make := range notFiles(t) {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			s, err := NewTreeStore(root)
			if err != nil {
				t.Fatal(err)
			}
			s.stat = caseSensitiveStat(root)
			dir := filepath.Join(root, "c4", toggleCase(str[2:4]))
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := make(filepath.Join(dir, str)); err != nil {
				t.Skipf("can't make a %s here: %v", kind, err)
			}
			if s.Has(id) {
				t.Error("Has: true for a non-file under a fold variant")
			}
			if rc, err := s.Open(id); err == nil {
				rc.Close()
				t.Error("Open: opened a non-file under a fold variant")
			} else if !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("Open: %v, want not-found", err)
			}
		})
	}
}

// A guard: a directory at the flat path doesn't hide a real copy elsewhere.
// The object under a case-variant shard is still found and read.
func TestTreeStoreRealCopyFoundBesideANonFile(t *testing.T) {
	root := t.TempDir()
	s, err := NewTreeStore(root)
	if err != nil {
		t.Fatal(err)
	}
	s.stat = caseSensitiveStat(root)
	data, id := contentWithLetters(t, 1)
	plantCollided(t, root, data, id, 1)
	if err := os.Mkdir(filepath.Join(root, id.String()), 0o555); err != nil {
		t.Fatal(err)
	}
	if !s.Has(id) {
		t.Fatal("Has: the real copy under the case-variant shard is missed")
	}
	rc, err := s.Open(id)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	got, err := io.ReadAll(rc)
	rc.Close()
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("Open: read %q, %v", got, err)
	}
}

// The same in batch mode, which c4 patch's prior-state capture uses: Put
// queues the object and the barrier (Sync) publishes it. A directory at the
// object's path makes the publishing rename fail, and Put or Sync must say
// so. Through 1.0.26 Put found the directory, took the object as held,
// queued nothing, and Sync had nothing to fail on: the object was never
// stored and nothing said so.
func TestTreeStoreBatchPutOverADirectoryIsReported(t *testing.T) {
	data := []byte("only copy\n")
	id := c4.Identify(bytes.NewReader(data))
	root := t.TempDir()
	s, err := NewTreeStore(root)
	if err != nil {
		t.Fatal(err)
	}
	s.SetSyncMode(SyncBatch)
	if err := os.Mkdir(filepath.Join(root, id.String()), 0o555); err != nil {
		t.Fatal(err)
	}
	_, perr := s.Put(bytes.NewReader(data))
	serr := s.Sync()
	if perr != nil || serr != nil {
		return // reported
	}
	rc, err := s.Open(id)
	if err != nil {
		t.Fatalf("Put and Sync both succeeded, and Open says %v", err)
	}
	got, err := io.ReadAll(rc)
	rc.Close()
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("Put and Sync both succeeded, and the object reads back as %q, %v", got, err)
	}
}

// Open checks what it opened, not only what a stat saw a moment before: if
// the entry at the object's path is replaced by a non-file between the stat
// and the open, the handle is not the object. The open seam stands in for
// that swap: the stat sees the object file, the open yields a directory.
func TestTreeStoreOpenChecksWhatItOpened(t *testing.T) {
	root := t.TempDir()
	s, err := NewTreeStore(root)
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.Put(bytes.NewReader([]byte("only copy\n")))
	if err != nil {
		t.Fatal(err)
	}
	elsewhere := t.TempDir()
	s.open = func(p string) (*os.File, error) {
		if filepath.Base(p) == id.String() {
			return os.Open(elsewhere)
		}
		return os.Open(p)
	}
	if rc, err := s.Open(id); err == nil {
		rc.Close()
		t.Fatal("Open: returned a directory handle as the object")
	} else if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("Open: %v, want not-found", err)
	}
}

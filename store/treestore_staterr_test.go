package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/Avalanche-io/c4"
)

// A stat that fails other than not-exist (an I/O or permission error) on a
// shard directory or an object file means the store can't tell whether the
// object is there. Open reports that error; it never reads it as "not
// here". Through 1.0.26 the descent stopped at such a directory and the
// search skipped it, so Open said "no such file or directory" for an
// object the store held, and Has said false.

// faultUnder returns a stat that fails with errno for the entry at rel
// (path components under root) and everything below it, and is next
// elsewhere. Each component is matched under case folding, so every case
// variant of the entry fails too. That is needed on a case-insensitive
// filesystem (default macOS APFS): the search also tries the case variants
// of a shard name ("C4/" for "c4/"), and they reach the same directory, so
// a fault on the exact name alone would let the read succeed through a
// variant and the test would measure nothing.
func faultUnder(root string, rel []string, errno error, next func(string) (os.FileInfo, error)) func(string) (os.FileInfo, error) {
	return func(p string) (os.FileInfo, error) {
		r, err := filepath.Rel(root, p)
		if err == nil && r != "." && !strings.HasPrefix(r, "..") {
			parts := strings.Split(r, string(filepath.Separator))
			if len(parts) >= len(rel) {
				hit := true
				for i := range rel {
					if !strings.EqualFold(parts[i], rel[i]) {
						hit = false
						break
					}
				}
				if hit {
					return nil, &os.PathError{Op: "stat", Path: p, Err: errno}
				}
			}
		}
		return next(p)
	}
}

// shardedStore puts 40 objects in a store at split threshold 2, so the
// objects sit two or more shard directories down, and returns the store, a
// target ID and the target file's path components under the root.
func shardedStore(t *testing.T) (*TreeStore, string, c4.ID, []string) {
	t.Helper()
	root := t.TempDir()
	s, err := NewTreeStore(root)
	if err != nil {
		t.Fatal(err)
	}
	s.SetSplitThreshold(2)
	var ids []c4.ID
	for i := 0; i < 40; i++ {
		id, err := s.Put(strings.NewReader(fmt.Sprintf("object %d", i)))
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	for _, id := range ids {
		p, ok := s.locate(id)
		if !ok {
			t.Fatalf("%s: not found after Put", id)
		}
		r, err := filepath.Rel(root, p)
		if err != nil {
			t.Fatal(err)
		}
		if rel := strings.Split(r, string(filepath.Separator)); len(rel) >= 3 {
			return s, root, id, rel
		}
	}
	t.Fatal("no object two shard directories down")
	return nil, "", c4.ID{}, nil
}

func TestTreeStoreOpenReportsAShardStatError(t *testing.T) {
	for _, tc := range []struct {
		name  string
		depth int // how many of the target's path components the fault covers
		errno error
		is    error
	}{
		{"EIO on the top shard", 1, syscall.EIO, syscall.EIO},
		{"EIO on a deeper shard", 2, syscall.EIO, syscall.EIO},
		// fs.ErrPermission itself, not syscall.EACCES: on Windows under Go
		// 1.16 an EACCES errno does not satisfy errors.Is(err, fs.ErrPermission).
		{"permission on the top shard", 1, fs.ErrPermission, fs.ErrPermission},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, root, id, rel := shardedStore(t)
			s.stat = faultUnder(root, rel[:tc.depth], tc.errno, os.Stat)

			rc, err := s.Open(id)
			if err == nil {
				rc.Close()
				t.Fatalf("Open read %s through a shard whose stat fails", id)
			}
			if !errors.Is(err, tc.is) || errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("Open: %v (is %v: %v, not-exist: %v); want the stat's error, not not-found",
					err, tc.is, errors.Is(err, tc.is), errors.Is(err, fs.ErrNotExist))
			}
			// Has can't say "unknown"; it answers false (see its doc).
			if s.Has(id) {
				t.Fatal("Has: true through a shard whose stat fails")
			}
		})
	}
}

// The object file's own stat fails: the exact-case probe misses (a store
// made on a case-insensitive filesystem, read on a case-sensitive one, as
// TestTreeStoreCaseCollidedShardFallback builds it), the search finds the
// case-variant shard, and the stat of the file there fails with EIO.
func TestTreeStoreOpenReportsAnObjectStatError(t *testing.T) {
	root := t.TempDir()
	s, err := NewTreeStore(root)
	if err != nil {
		t.Fatal(err)
	}
	data, id := contentWithLetters(t, 1)
	want := plantCollided(t, root, data, id, 1)
	r, err := filepath.Rel(root, want)
	if err != nil {
		t.Fatal(err)
	}
	s.stat = faultUnder(root, strings.Split(r, string(filepath.Separator)), syscall.EIO, caseSensitiveStat(root))

	rc, err := s.Open(id)
	if err == nil {
		rc.Close()
		t.Fatal("Open read an object whose stat fails")
	}
	if !errors.Is(err, syscall.EIO) || errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("Open: %v; want EIO, not not-found", err)
	}
}

// Guards: an ID the store doesn't hold is still not-found, with or without
// a fault elsewhere in the store; and an object is still read where the
// fault is on another shard.
func TestTreeStoreOpenAbsentStillNotFound(t *testing.T) {
	s, root, id, rel := shardedStore(t)
	absent := c4.Identify(strings.NewReader("never stored"))

	if _, err := s.Open(absent); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("Open of an absent ID: %v, want not-found", err)
	}
	if s.Has(absent) {
		t.Fatal("Has: true for an absent ID")
	}

	// A fault on a shard the absent ID's path doesn't use.
	if strings.EqualFold(rel[1], absent.String()[2:4]) {
		t.Skip("the absent ID shares the faulted shard")
	}
	s.stat = faultUnder(root, rel[:2], syscall.EIO, os.Stat)
	if _, err := s.Open(absent); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("Open of an absent ID beside a faulted shard: %v, want not-found", err)
	}
	rc, err := s.Open(id)
	if err == nil {
		rc.Close()
		t.Fatal("Open read the target under the faulted shard")
	}
}

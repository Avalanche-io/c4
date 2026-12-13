package store

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Avalanche-io/c4"
)

// A rename refused while another writer's rename of the same name is still
// landing can come before that object is visible, so the first look after
// the refusal finds nothing. Measured on Windows before this change: 1 of
// 1,920,000 concurrent same-ID Puts failed that way. publish now looks
// again a bounded number of times before the refusal is an error, and Put
// and Sync retry the rename after each wait.

// refused is a rename refusal with nothing published.
func refused(oldpath, newpath string) error {
	return &os.LinkError{Op: "rename", Old: oldpath, New: newpath, Err: errors.New("access is denied (simulated)")}
}

// publishWith runs one publish of data through b by Put, a batch Sync or
// Create's writer.
func publishWith(t *testing.T, b *TreeStore, how string, data []byte, want c4.ID) error {
	t.Helper()
	switch how {
	case "Put":
		_, err := b.Put(bytes.NewReader(data))
		return err
	case "Sync":
		b.SetSyncMode(SyncBatch)
		if _, err := b.Put(bytes.NewReader(data)); err != nil {
			t.Fatal(err)
		}
		return b.Sync()
	default:
		w, err := b.Create(want)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
		return w.Close()
	}
}

// storedOnce checks the store holds want once, reading back data, with no
// temp file left.
func storedOnce(t *testing.T, dir string, b *TreeStore, want c4.ID, data []byte) {
	t.Helper()
	temps, copies := storeFiles(t, dir)
	if len(temps) > 0 {
		t.Fatalf("temp files left: %v", temps)
	}
	if copies[want] != 1 {
		t.Fatalf("%d copies of the object, want 1", copies[want])
	}
	f, err := b.Open(want)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(f)
	f.Close()
	if !bytes.Equal(got, data) {
		t.Fatal("object reads back wrong bytes")
	}
}

// The other writer's object lands after the first look: every rename is
// refused, the first look after the refusal finds nothing, and the object
// appears before the second (here, published by another writer inside the
// second look's stat of the object's name). The publish is a success,
// found at the other writer's name. Put and Sync also retry the rename
// once in between, and that retry is refused; Create's writer only looks.
func TestTreeStorePublishFindsAnObjectThatLandsDuringTheRechecks(t *testing.T) {
	data := []byte("lands while this writer looks again")
	want := c4.Identify(bytes.NewReader(data))
	for _, how := range []string{"Put", "Sync", "Create"} {
		t.Run(how, func(t *testing.T) {
			dir := t.TempDir()
			a := publishTestStore(t, dir, 1<<20)
			b := publishTestStore(t, dir, 1<<20)
			renames, perLook, stats := 0, 0, 0
			calibrating := true
			b.rename = func(oldpath, newpath string) error {
				renames++
				return refused(oldpath, newpath)
			}
			b.stat = func(p string) (os.FileInfo, error) {
				if filepath.Base(p) == want.String() {
					if calibrating {
						perLook++
					} else if renames > 0 {
						stats++
						if stats == perLook+1 { // the second look's first stat
							if _, err := a.Put(bytes.NewReader(data)); err != nil {
								t.Fatal(err)
							}
						}
					}
				}
				return os.Stat(p)
			}
			// One look, with the object absent, counts the stats of its
			// name a look makes (locate's, then the fold search's).
			if b.Has(want) {
				t.Fatal("the object is there before anything was published")
			}
			calibrating = false
			if perLook == 0 {
				t.Fatal("a look never stats the object's name")
			}
			if err := publishWith(t, b, how, data, want); err != nil {
				t.Fatalf("%s with the object landing during the re-checks: %v", how, err)
			}
			wantRenames := 2 // the refused rename and one refused retry
			if how == "Create" {
				wantRenames = 1 // nothing to retry: the temp file is gone
			}
			if renames != wantRenames {
				t.Fatalf("%d renames, want %d", renames, wantRenames)
			}
			b.stat = nil
			storedOnce(t, dir, b, want, data)
		})
	}
}

// The retry's rename succeeds: the other writer never published (its
// rename failed, or it went away), so this writer publishes. Put and Sync
// only: Create's writer has no temp file left to rename once its rename
// is refused (the DurableWriter removes it), so it can only look.
func TestTreeStorePublishRetriesARefusedRename(t *testing.T) {
	data := []byte("published by the retry")
	want := c4.Identify(bytes.NewReader(data))
	for _, how := range []string{"Put", "Sync"} {
		t.Run(how, func(t *testing.T) {
			dir := t.TempDir()
			b := publishTestStore(t, dir, 1<<20)
			calls := 0
			b.rename = func(oldpath, newpath string) error {
				calls++
				if calls == 1 {
					return refused(oldpath, newpath)
				}
				return os.Rename(oldpath, newpath)
			}
			if err := publishWith(t, b, how, data, want); err != nil {
				t.Fatalf("%s with the retry's rename succeeding: %v", how, err)
			}
			if calls != 2 {
				t.Fatalf("%d renames, want 2", calls)
			}
			storedOnce(t, dir, b, want, data)
		})
	}
}

// Nothing ever lands and every rename is refused: after the bound the
// refusal is an error, as before (fail-closed). The bound is eight looks
// at waits of 1, 2, 4 ... 64 ms, with Put and Sync retrying the rename
// after each wait.
func TestTreeStorePublishFailsAfterTheBound(t *testing.T) {
	data := []byte("never lands")
	want := c4.Identify(bytes.NewReader(data))
	for _, how := range []string{"Put", "Sync", "Create"} {
		t.Run(how, func(t *testing.T) {
			dir := t.TempDir()
			b := publishTestStore(t, dir, 1<<20)
			calls := 0
			b.rename = func(oldpath, newpath string) error {
				calls++
				return refused(oldpath, newpath)
			}
			start := time.Now()
			err := publishWith(t, b, how, data, want)
			took := time.Since(start)
			if err == nil {
				t.Fatalf("%s reported success for an object that is not stored", how)
			}
			wantCalls := 8 // the first and seven retries
			if how == "Create" {
				wantCalls = 1 // it only looks again
			}
			if calls != wantCalls {
				t.Fatalf("%d renames, want %d", calls, wantCalls)
			}
			// The waits sum to 127 ms; allow a coarse clock one tick less.
			if took < 100*time.Millisecond {
				t.Fatalf("gave up after %v, want the 127 ms of waits", took)
			}
			if how == "Sync" {
				// A failed Sync leaves the object pending for the caller to
				// retry, and Has counts a pending object.
				os.Remove(b.pending[want])
				return
			}
			if b.Has(want) {
				t.Fatalf("%s: Has reports an object that was never published", how)
			}
		})
	}
}

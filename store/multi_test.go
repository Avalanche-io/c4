package store

import (
	"errors"
	"io"
	"io/fs"
	"strings"
	"syscall"
	"testing"

	"github.com/Avalanche-io/c4"
)

// An object no store holds is not found in the sense every caller tests
// for: errors.Is(err, fs.ErrNotExist). Through this change MultiStore said
// "not found in any store" with a plain error, so a caller that says "not
// found" only for fs.ErrNotExist printed it as some other failure.
func TestMultiStoreOpenAbsentIsNotExist(t *testing.T) {
	m := NewMultiStore(NewRAM(), Folder(t.TempDir()))
	id := c4.Identify(strings.NewReader("never stored"))
	_, err := m.Open(id)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("Open of an absent object: %v; want an error that is fs.ErrNotExist", err)
	}
	if err == nil || !strings.Contains(err.Error(), id.String()) {
		t.Fatalf("the error does not name the C4 ID: %v", err)
	}
}

// refusing holds nothing it can serve: for one ID its Has says not held
// (as a tree store's does when it can't stat the object) and its Open
// returns err, which is not not-exist.
type refusing struct {
	*RAM
	id  c4.ID
	err error
}

func (r refusing) Has(id c4.ID) bool { return id != r.id && r.RAM.Has(id) }

func (r refusing) Open(id c4.ID) (io.ReadCloser, error) {
	if id == r.id {
		return nil, &fs.PathError{Op: "open", Path: id.String(), Err: r.err}
	}
	return r.RAM.Open(id)
}

// A store that holds the object but can't serve it is an error, never
// "absent": Open tries every store, and when none opens it returns the
// first error other than not-exist. Through this change Open asked each
// store's Has first, skipped a store that couldn't say, and reported the
// object as found in no store.
func TestMultiStoreOpenCarriesAStoreThatCannotServe(t *testing.T) {
	id := c4.Identify(strings.NewReader("held only in B"))
	b := refusing{NewRAM(), id, syscall.EACCES}
	_, err := NewMultiStore(NewRAM(), b).Open(id)
	if err == nil || errors.Is(err, fs.ErrNotExist) || !errors.Is(err, syscall.EACCES) {
		t.Fatalf("Open: %v; want B's permission error, not not-exist", err)
	}

	// The first such error wins.
	a := refusing{NewRAM(), id, syscall.EIO}
	_, err = NewMultiStore(a, b).Open(id)
	if !errors.Is(err, syscall.EIO) {
		t.Fatalf("Open: %v; want the first store's error (EIO)", err)
	}

	// A store that can serve it still wins over an earlier one that can't.
	held := NewRAM()
	if _, err := held.Put(strings.NewReader("held only in B")); err != nil {
		t.Fatal(err)
	}
	rc, err := NewMultiStore(a, held).Open(id)
	if err != nil {
		t.Fatalf("Open with a store that holds it: %v", err)
	}
	data, _ := io.ReadAll(rc)
	rc.Close()
	if string(data) != "held only in B" {
		t.Fatalf("read %q", data)
	}
}

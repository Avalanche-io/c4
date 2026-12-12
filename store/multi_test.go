package store

import (
	"errors"
	"io/fs"
	"strings"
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

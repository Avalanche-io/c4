package c4m

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"
)

// The shared conformance fixture for a chain over an external base
// (testdata/chain-base-vector/README.md): one section over the base and
// two. A plain decoder gives the one section with its base named and
// refuses two, naming the base; a reader without a store refuses both; a
// resolver holding the base resolves both to the recorded root IDs.
func TestChainBaseVector(t *testing.T) {
	dir := "testdata/chain-base-vector/"
	read := func(name string) []byte {
		t.Helper()
		b, err := os.ReadFile(dir + name)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	base := strings.TrimSpace(string(read("base-id.txt")))

	// A plain decoder: one section with its base named; two refused.
	m, err := NewDecoder(bytes.NewReader(read("d1.c4m"))).Decode()
	if err != nil {
		t.Fatalf("Decode d1.c4m: %v", err)
	}
	if m.Base.String() != base || len(m.Entries) != 1 || m.Entries[0].Name != "a.txt" {
		t.Errorf("Decode d1.c4m: base %s, entries %v; want base %s and a.txt", m.Base, entryNames(m), base)
	}
	if m, err := NewDecoder(bytes.NewReader(read("chain2.c4m"))).Decode(); err == nil {
		t.Errorf("Decode chain2.c4m: %v, no error", entryNames(m))
	} else if !errors.Is(err, ErrUnresolvedBase) || !strings.Contains(err.Error(), base) {
		t.Errorf("Decode chain2.c4m: %v; want the base %s named", err, base)
	}

	src := newBlockSource()
	if id := src.put(string(read("base.c4m"))); id.String() != base {
		t.Fatalf("base.c4m's bytes have the C4 ID %s, base-id.txt says %s", id, base)
	}
	for _, c := range []struct{ file, root string }{
		{"d1.c4m", "d1-root-id.txt"},
		{"chain2.c4m", "chain2-root-id.txt"},
	} {
		// A reader without a store refuses, naming the base.
		if m, err := DecodeResolved(bytes.NewReader(read(c.file)), nil); err == nil {
			t.Errorf("%s with no source: %v, no error", c.file, entryNames(m))
		} else if !errors.Is(err, ErrUnresolvedBase) || !strings.Contains(err.Error(), base) {
			t.Errorf("%s with no source: %v; want the base %s named", c.file, err, base)
		}
		// A resolver holding the base resolves to the recorded root ID.
		got, err := DecodeResolved(bytes.NewReader(read(c.file)), src)
		if err != nil {
			t.Fatalf("%s with the base: %v", c.file, err)
		}
		if want := strings.TrimSpace(string(read(c.root))); got.ComputeC4ID().String() != want {
			t.Errorf("%s with the base resolves to %s (%v), want %s", c.file, got.ComputeC4ID(), entryNames(got), want)
		}
	}
}

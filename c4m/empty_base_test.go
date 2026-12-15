package c4m

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/store"
)

// A description whose first line names the empty content's C4 ID is a
// patch over the empty tree: the empty content is the canonical text of a
// tree with nothing in it, so that base is known without reading it from
// anywhere. `c4 diff E/ T/`, E an empty folder, writes such a file. Through
// 1.0.27 every reader refused it as an unresolved base unless the store
// held the empty object, and the readers that pass no store refused it
// even then. Every other base is still resolved in full, or refused.

var emptyContentID = c4.Identify(bytes.NewReader(nil))

// sourceOf gives a nil store.Source for a nil *blockSource (a nil pointer in
// an interface is not a nil interface).
func sourceOf(src *blockSource) store.Source {
	if src == nil {
		return nil
	}
	return src
}

// The empty tree's description ID is the empty content's C4 ID: nothing in
// the base needs to be invented to resolve it.
func TestEmptyTreeIsTheEmptyContent(t *testing.T) {
	if got := NewManifest().ComputeC4ID(); got != emptyContentID {
		t.Fatalf("the empty tree's C4 ID is %s, want the empty content's %s", got, emptyContentID)
	}
}

func TestEmptyBaseResolvesWithoutTheStore(t *testing.T) {
	states := []*Manifest{
		NewManifest(),
		chainState(t, "f000.txt"),
		chainState(t, "f000.txt", "f001.txt"),
	}
	one := diffText(t, states[0], states[1])
	if first := strings.SplitN(string(one), "\n", 2)[0]; first != emptyContentID.String() {
		t.Fatalf("the diff from the empty tree opens with %q, want the empty content's C4 ID", first)
	}
	two := append(append([]byte{}, one...), diffText(t, states[1], states[2])...)

	sources := map[string]func() *blockSource{
		"no source":    func() *blockSource { return nil },
		"empty source": newBlockSource,
	}
	for name, mk := range sources {
		t.Run(name, func(t *testing.T) {
			src := mk()
			source := sourceOf(src)

			m, err := ResolveBaseID(emptyContentID, source)
			if err != nil {
				t.Fatalf("ResolveBaseID(empty content): %v", err)
			}
			if len(m.Entries) != 0 {
				t.Errorf("ResolveBaseID(empty content) gives %v, want the empty tree", entryNames(m))
			}

			for _, c := range []struct {
				name  string
				chain []byte
				want  *Manifest
			}{{"one section", one, states[1]}, {"two sections", two, states[2]}} {
				got, err := DecodeResolved(bytes.NewReader(c.chain), source)
				if err != nil {
					t.Fatalf("DecodeResolved, %s: %v", c.name, err)
				}
				if got.ComputeC4ID() != c.want.ComputeC4ID() {
					t.Errorf("DecodeResolved, %s, gives %v, want %v", c.name, entryNames(got), entryNames(c.want))
				}
			}

			dm, err := NewDecoder(bytes.NewReader(one)).Decode()
			if err != nil {
				t.Fatal(err)
			}
			got, err := ResolveBase(dm, source)
			if err != nil {
				t.Fatalf("ResolveBase: %v", err)
			}
			if got.ComputeC4ID() != states[1].ComputeC4ID() {
				t.Errorf("ResolveBase gives %v, want %v", entryNames(got), entryNames(states[1]))
			}
			if src != nil && src.opens != 0 {
				t.Errorf("the source was opened %d times for the empty base", src.opens)
			}
		})
	}
}

// A stored block that is itself a patch over the empty base resolves when
// a later description names it.
func TestStoredBlockOverTheEmptyBaseResolves(t *testing.T) {
	states := []*Manifest{NewManifest(), chainState(t, "f000.txt"), chainState(t, "f000.txt", "f001.txt")}
	src := newBlockSource()
	block := src.put(string(diffText(t, states[0], states[1])))
	got, err := ResolveBaseID(block, src)
	if err != nil {
		t.Fatalf("ResolveBaseID(stored block over the empty base): %v", err)
	}
	if got.ComputeC4ID() != states[1].ComputeC4ID() {
		t.Errorf("gives %v, want %v", entryNames(got), entryNames(states[1]))
	}
}

// Every other base is still refused when it can't be read, naming it.
func TestAbsentNonEmptyBaseIsStillRefused(t *testing.T) {
	base := chainState(t)
	later := chainState(t, "f000.txt")
	text := diffText(t, base, later)
	baseID := base.ComputeC4ID()
	if baseID == emptyContentID {
		t.Fatal("the test's base is the empty tree")
	}
	for name, src := range map[string]*blockSource{"no source": nil, "empty source": newBlockSource()} {
		t.Run(name, func(t *testing.T) {
			source := sourceOf(src)
			if _, err := ResolveBaseID(baseID, source); !errors.Is(err, ErrUnresolvedBase) || !strings.Contains(err.Error(), baseID.String()) {
				t.Errorf("ResolveBaseID of an absent base: %v, want ErrUnresolvedBase naming %s", err, baseID)
			}
			if _, err := DecodeResolved(bytes.NewReader(text), source); !errors.Is(err, ErrUnresolvedBase) || !strings.Contains(err.Error(), baseID.String()) {
				t.Errorf("DecodeResolved over an absent base: %v, want ErrUnresolvedBase naming %s", err, baseID)
			}
		})
	}
}

package c4m

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Avalanche-io/c4"
)

// A chain of two or more sections over an external base resolves to the
// base plus every section in turn, as c4 patch resolves it; or, with the
// base unreadable, it is refused, naming the base. Through 1.0.26 Decode
// dropped the base once a second section was applied, so ResolveBaseID and
// DecodeResolved returned the sections alone, with no error.

// chainState builds a tree with the c4m API: in.txt, then d/e/ holding the
// files named, each file's content its name.
func chainState(t *testing.T, files ...string) *Manifest {
	t.Helper()
	at := time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)
	file := func(name, content string, depth int) *Entry {
		return &Entry{Name: name, Mode: 0o644, Timestamp: at, Size: int64(len(content)),
			C4ID: c4.Identify(strings.NewReader(content)), Depth: depth}
	}
	m := NewManifest()
	m.AddEntry(file("in.txt", "in", 0))
	if len(files) > 0 {
		m.AddEntry(&Entry{Name: "d/", Mode: os.ModeDir | 0o755, Timestamp: at, Size: -1, Depth: 0})
		m.AddEntry(&Entry{Name: "e/", Mode: os.ModeDir | 0o755, Timestamp: at, Size: -1, Depth: 1})
		for _, f := range files {
			m.AddEntry(file(f, f, 2))
		}
	}
	return withDirIDs(t, m)
}

// withDirIDs gives every directory its size and its listing's C4 ID, as a
// scan does, by round-tripping each listing through the library.
func withDirIDs(t *testing.T, m *Manifest) *Manifest {
	t.Helper()
	PropagateMetadata(m.Entries)
	for i := len(m.Entries) - 1; i >= 0; i-- {
		d := m.Entries[i]
		if !d.IsDir() {
			continue
		}
		listing := NewManifest()
		for _, c := range m.Children(d) {
			cp := *c
			cp.Depth = 0
			listing.AddEntry(&cp)
		}
		var buf bytes.Buffer
		if err := listing.WriteCanonical(&buf); err != nil {
			t.Fatal(err)
		}
		d.C4ID = c4.Identify(&buf)
		m.InvalidateIndex()
	}
	return m
}

// marshal writes m with the library's encoder.
func marshal(t *testing.T, m *Manifest) []byte {
	t.Helper()
	b, err := Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// diffText is what `c4 diff OLD NEW` writes: the old state's C4 ID on its
// own line, then the patch.
func diffText(t *testing.T, old, new *Manifest) []byte {
	t.Helper()
	d := PatchDiff(old, new)
	var buf bytes.Buffer
	fmt.Fprintln(&buf, d.OldID)
	if err := NewEncoder(&buf).Encode(d.Patch); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// basedChain stores states[0] in src and returns the chain of diffs over
// it, one section per later state, as `cat d01 d12 …` makes it.
func basedChain(t *testing.T, src *blockSource, states []*Manifest) []byte {
	t.Helper()
	src.put(string(marshal(t, states[0])))
	var chain []byte
	for i := 1; i < len(states); i++ {
		chain = append(chain, diffText(t, states[i-1], states[i])...)
	}
	return chain
}

func TestChainOfSectionsOverAStoredBaseResolves(t *testing.T) {
	states := []*Manifest{
		chainState(t),
		chainState(t, "f000.txt"),
		chainState(t, "f000.txt", "f001.txt"),
		chainState(t, "f000.txt", "f001.txt", "f002.txt"),
	}
	for n := 1; n <= 3; n++ {
		t.Run(fmt.Sprintf("%d sections", n), func(t *testing.T) {
			src := newBlockSource()
			chain := basedChain(t, src, states[:n+1])
			want := states[n].ComputeC4ID()

			// Decode alone gives one section and its base, or refuses more,
			// naming the base; it never returns sections without the base.
			base := states[0].ComputeC4ID()
			m, err := NewDecoder(bytes.NewReader(chain)).Decode()
			switch {
			case n == 1 && err != nil:
				t.Fatal(err)
			case n == 1 && m.Base != base:
				t.Errorf("Decode names the base %s, want %s", m.Base, base)
			case n > 1 && err == nil:
				t.Errorf("Decode gives %v with the base %s, no error", entryNames(m), m.Base)
			case n > 1 && (!errors.Is(err, ErrUnresolvedBase) || !strings.Contains(err.Error(), base.String())):
				t.Errorf("Decode's error does not name the base %s: %v", base, err)
			}

			got, err := DecodeResolved(bytes.NewReader(chain), src)
			if err != nil {
				t.Fatalf("DecodeResolved: %v", err)
			}
			if id := got.ComputeC4ID(); id != want {
				t.Errorf("DecodeResolved gives %s (%v), want %s", id, entryNames(got), want)
			}

			chainID := src.put(string(chain))
			byID, err := ResolveBaseID(chainID, src)
			if err != nil {
				t.Fatalf("ResolveBaseID: %v", err)
			}
			if id := byID.ComputeC4ID(); id != want {
				t.Errorf("ResolveBaseID gives %s (%v), want %s", id, entryNames(byID), want)
			}
		})
	}
}

func TestChainOfSectionsOverAMissingBaseIsRefused(t *testing.T) {
	states := []*Manifest{
		chainState(t),
		chainState(t, "f000.txt"),
		chainState(t, "f000.txt", "f001.txt"),
		chainState(t, "f000.txt", "f001.txt", "f002.txt"),
	}
	base := states[0].ComputeC4ID()
	for n := 1; n <= 3; n++ {
		t.Run(fmt.Sprintf("%d sections", n), func(t *testing.T) {
			var chain []byte
			for i := 1; i <= n; i++ {
				chain = append(chain, diffText(t, states[i-1], states[i])...)
			}
			empty := newBlockSource()
			for name, src := range map[string]*blockSource{"no source": nil, "base not held": empty} {
				var m *Manifest
				var err error
				if src == nil {
					m, err = DecodeResolved(bytes.NewReader(chain), nil)
				} else {
					m, err = DecodeResolved(bytes.NewReader(chain), src)
				}
				if err == nil {
					t.Errorf("%s: DecodeResolved gives %v, no error", name, entryNames(m))
					continue
				}
				if !errors.Is(err, ErrUnresolvedBase) || !strings.Contains(err.Error(), base.String()) {
					t.Errorf("%s: the error does not name the base %s: %v", name, base, err)
				}
			}

			src := newBlockSource()
			chainID := src.put(string(chain))
			if m, err := ResolveBaseID(chainID, src); err == nil {
				t.Errorf("ResolveBaseID gives %v, no error", entryNames(m))
			} else if !errors.Is(err, ErrUnresolvedBase) || !strings.Contains(err.Error(), base.String()) {
				t.Errorf("ResolveBaseID's error does not name the base %s: %v", base, err)
			}
		})
	}
}

// Each section applies to the state the ones before it made. A second
// section that puts back a file the first changed restores it. Folding
// the sections into one patch first would make that restatement a removal.
func TestChainSectionThatRevertsResolvesInOrder(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)
	state := func(content string) *Manifest {
		m := NewManifest()
		m.AddEntry(&Entry{Name: "keep.txt", Mode: 0o644, Timestamp: at, Size: 4, C4ID: c4.Identify(strings.NewReader("keep")), Depth: 0})
		m.AddEntry(&Entry{Name: "x.txt", Mode: 0o644, Timestamp: at, Size: int64(len(content)), C4ID: c4.Identify(strings.NewReader(content)), Depth: 0})
		return m
	}
	states := []*Manifest{state("old"), state("new!"), state("old")}
	src := newBlockSource()
	chain := basedChain(t, src, states)

	got, err := DecodeResolved(bytes.NewReader(chain), src)
	if err != nil {
		t.Fatal(err)
	}
	if id, want := got.ComputeC4ID(), states[2].ComputeC4ID(); id != want {
		t.Fatalf("the chain resolves to %s (%v), want %s", id, entryNames(got), want)
	}
}

// A manifest decoded from one section over a base and then edited resolves
// with the edit: ResolveBase works from what the manifest holds, nothing
// recorded beside it.
func TestResolveBaseSeesAnEditAfterDecode(t *testing.T) {
	states := []*Manifest{chainState(t), chainState(t, "f000.txt")}
	src := newBlockSource()
	chain := basedChain(t, src, states)
	m, err := NewDecoder(bytes.NewReader(chain)).Decode()
	if err != nil {
		t.Fatal(err)
	}
	m.AddEntry(&Entry{Name: "extra.txt", Mode: 0o644, Size: 5,
		Timestamp: time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC),
		C4ID:      c4.Identify(strings.NewReader("extra"))})
	got, err := ResolveBase(m, src)
	if err != nil {
		t.Fatal(err)
	}
	if !entryNames(got)["extra.txt"] {
		t.Fatalf("the edit is lost: %v", entryNames(got))
	}
}

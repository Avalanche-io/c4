package c4m

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Avalanche-io/c4"
)

// A patch section's opening bare C4 ID names the state it was made for: the
// state the sections before it resolve to. A section whose opening ID names
// any other state is refused with ErrPatchIDMismatch wherever a chain is
// resolved, naming the ID it carries and the state the sections before it
// make. There is no override. Through 1.0.27 the ID was recorded and never
// compared, so a patch made for one state and put after another was applied
// to it, silently.

// Three states built with the library: a and b differ by one file; y holds
// a's file and one more, so a patch made for a means nothing after y.
func checkStates(t *testing.T) (a, b, y *Manifest) {
	t.Helper()
	return chainState(t), chainState(t, "f000.txt"), chainState(t, "g000.txt")
}

// wrongBase is `cat y.c4m d.c4m` with d = `c4 diff a.c4m b.c4m`: a patch for a
// put after y.
func wrongBase(t *testing.T) (chain []byte, named, made c4.ID) {
	t.Helper()
	a, b, y := checkStates(t)
	chain = append(marshal(t, y), diffText(t, a, b)...)
	return chain, a.ComputeC4ID(), y.ComputeC4ID()
}

func wantMismatch(t *testing.T, what string, err error, named, made c4.ID) {
	t.Helper()
	if !errors.Is(err, ErrPatchIDMismatch) {
		t.Fatalf("%s: %v, want ErrPatchIDMismatch", what, err)
	}
	for _, id := range []c4.ID{named, made} {
		if !strings.Contains(err.Error(), id.String()) {
			t.Errorf("%s: the error doesn't name %s: %v", what, id, err)
		}
	}
}

func TestSectionMadeForAnotherStateIsRefused(t *testing.T) {
	chain, named, made := wrongBase(t)

	_, err := NewDecoder(bytes.NewReader(chain)).Decode()
	wantMismatch(t, "Decode", err, named, made)

	_, err = DecodeResolved(bytes.NewReader(chain), nil)
	wantMismatch(t, "DecodeResolved", err, named, made)

	sections, err := DecodePatchChain(bytes.NewReader(chain))
	if err != nil {
		t.Fatalf("DecodePatchChain reads the sections without resolving them: %v", err)
	}
	if _, err := resolvePatchChainChecked(sections, 0); err == nil {
		t.Fatal("resolvePatchChainChecked resolved it")
	} else {
		wantMismatch(t, "resolvePatchChainChecked", err, named, made)
	}
	func() {
		defer func() {
			r := recover()
			err, _ := r.(error)
			wantMismatch(t, "ResolvePatchChain", err, named, made)
		}()
		ResolvePatchChain(sections, 0)
	}()

	// The good prefix still resolves: the sections before the bad one.
	if m, err := resolvePatchChainChecked(sections, 1); err != nil || m.ComputeC4ID() != made {
		t.Errorf("the first section alone: %v, %v; want y", err, m)
	}
}

// A chain made correctly resolves exactly as before, each checkpoint the
// state the sections before it make.
func TestChainMadeCorrectlyStillResolves(t *testing.T) {
	a, b, _ := checkStates(t)
	c := chainState(t, "f000.txt", "f001.txt")
	chain := append(append(marshal(t, a), diffText(t, a, b)...), diffText(t, b, c)...)
	m, err := Unmarshal(chain)
	if err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if m.ComputeC4ID() != c.ComputeC4ID() {
		t.Errorf("resolves to %v, want %v", entryNames(m), entryNames(c))
	}
	sections, err := DecodePatchChain(bytes.NewReader(chain))
	if err != nil {
		t.Fatal(err)
	}
	r, err := resolvePatchChainChecked(sections, 0)
	if err != nil || r.ComputeC4ID() != c.ComputeC4ID() {
		t.Errorf("resolvePatchChainChecked: %v", err)
	}
}

// Over an external base the first line is a reference, checked by fetching
// the base by that C4 ID (it may be the byte ID of a stored description, not
// its description ID). Every checkpoint after it is compared.
func TestBasedChainChecksEveryCheckpointAfterTheReference(t *testing.T) {
	a, b, y := checkStates(t)
	c := chainState(t, "f000.txt", "f001.txt")

	// The base referenced by the byte ID of its pretty text, which is not
	// its description ID.
	src := newBlockSource()
	var pretty bytes.Buffer
	if err := NewEncoder(&pretty).SetPretty(true).Encode(a); err != nil {
		t.Fatal(err)
	}
	ref := src.put(pretty.String())
	if ref == a.ComputeC4ID() {
		t.Fatal("the pretty text's byte ID is the description ID; the test needs them apart")
	}
	var first bytes.Buffer
	fmt.Fprintln(&first, ref)
	if err := NewEncoder(&first).Encode(PatchDiff(a, b).Patch); err != nil {
		t.Fatal(err)
	}

	good := append(append([]byte{}, first.Bytes()...), diffText(t, b, c)...)
	m, err := DecodeResolved(bytes.NewReader(good), src)
	if err != nil {
		t.Fatalf("a based chain made correctly: %v", err)
	}
	if m.ComputeC4ID() != c.ComputeC4ID() {
		t.Errorf("resolves to %v, want %v", entryNames(m), entryNames(c))
	}

	bad := append(append([]byte{}, first.Bytes()...), diffText(t, y, c)...)
	_, err = DecodeResolved(bytes.NewReader(bad), src)
	wantMismatch(t, "DecodeResolved, a based chain whose second section names y", err, y.ComputeC4ID(), b.ComputeC4ID())
}

// Two bare C4 IDs in a row (a closing line, as 1.0.26's c4 diff wrote, then
// the next diff's opening line) name one state. If they differ, one names a
// state the chain never has.
func TestConsecutiveIDsNamingTwoStatesAreRefused(t *testing.T) {
	a, b, y := checkStates(t)
	c := chainState(t, "f000.txt", "f001.txt")
	closing := func(m *Manifest) string { return m.ComputeC4ID().String() + "\n" }

	honest := append(append(append(marshal(t, a), diffText(t, a, b)...), closing(b)...), diffText(t, b, c)...)
	sections, err := DecodePatchChain(bytes.NewReader(honest))
	if err != nil {
		t.Fatalf("a closing line naming the state the next diff opens with: %v", err)
	}
	if r, err := resolvePatchChainChecked(sections, 0); err != nil || r.ComputeC4ID() != c.ComputeC4ID() {
		t.Errorf("resolves with %v", err)
	}

	two := append(append(append(marshal(t, a), diffText(t, a, b)...), closing(y)...), diffText(t, b, c)...)
	_, err = DecodePatchChain(bytes.NewReader(two))
	wantMismatch(t, "DecodePatchChain, consecutive IDs naming y and b", err, y.ComputeC4ID(), b.ComputeC4ID())
}

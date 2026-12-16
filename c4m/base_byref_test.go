package c4m

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Avalanche-io/c4"
)

// A chain over an external base reads the base as `c4 id -s` stores it:
// the root's one-level listing, each folder in it carried by reference (its
// line and C4 ID, its own listing a separate object). A section that changes
// something under such a folder needs the folder's whole listing first:
// through 1.0.27 the section's children were taken for the folder's whole
// content, so `c4 patch` of `c4 diff A.c4m B/`'s output removed every file
// the patch never named inside a folder it changed, exit 0. Each test here
// compares the whole resolved c4m with the target's, never a description ID
// alone, which hashes only the root's one-level listing.

// byrefTree builds a tree with the c4m API from slash paths to contents,
// every folder with its size and C4 ID as a scan gives them.
func byrefTree(t *testing.T, files map[string]string) *Manifest {
	t.Helper()
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	m := NewManifest()
	dirs := map[string]bool{}
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		parts := strings.Split(p, "/")
		for i := 0; i < len(parts)-1; i++ {
			dir := strings.Join(parts[:i+1], "/") + "/"
			if dirs[dir] {
				continue
			}
			dirs[dir] = true
			m.AddEntry(&Entry{Name: parts[i] + "/", Mode: os.ModeDir | 0o755, Timestamp: at, Size: -1, Depth: i})
		}
		content := files[p]
		m.AddEntry(&Entry{Name: parts[len(parts)-1], Mode: 0o644, Timestamp: at, Size: int64(len(content)),
			C4ID: c4.Identify(strings.NewReader(content)), Depth: len(parts) - 1})
	}
	m.SortEntries()
	return withDirIDs(t, m)
}

// listingSource is a store holding one-level listings by C4 ID. An absent
// object is fs.ErrNotExist, as core's stores report it; failing names IDs
// whose read fails with another error.
type listingSource struct {
	objects map[c4.ID][]byte
	failing map[c4.ID]error
}

func newListingSource() *listingSource {
	return &listingSource{objects: map[c4.ID][]byte{}, failing: map[c4.ID]error{}}
}

func (s *listingSource) Open(id c4.ID) (io.ReadCloser, error) {
	if err := s.failing[id]; err != nil {
		return nil, err
	}
	b, ok := s.objects[id]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}

func (s *listingSource) put(b []byte) c4.ID {
	id := c4.Identify(bytes.NewReader(b))
	s.objects[id] = b
	return id
}

// storeListings stores m as `c4 id -s` does: the root's one-level listing
// and every folder's, each under its own C4 ID. It returns the root's.
func storeListings(t *testing.T, src *listingSource, m *Manifest) c4.ID {
	t.Helper()
	listing := func(children []*Entry) []byte {
		l := NewManifest()
		for _, c := range children {
			cp := *c
			cp.Depth = 0
			l.AddEntry(&cp)
		}
		var buf bytes.Buffer
		if err := l.WriteCanonical(&buf); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	var top []*Entry
	for _, e := range m.Entries {
		if e.Depth == 0 {
			top = append(top, e)
		}
		if e.IsDir() {
			if id := src.put(listing(m.Children(e))); id != e.C4ID {
				t.Fatalf("%s: stored listing %s, line says %s", e.Name, id, e.C4ID)
			}
		}
	}
	root := src.put(listing(top))
	if root != m.ComputeC4ID() {
		t.Fatalf("root listing %s, description ID %s", root, m.ComputeC4ID())
	}
	return root
}

// byRefOnly returns m with the children of the folder at path dropped, so
// it is carried by reference.
func byRefOnly(t *testing.T, m *Manifest, path string) *Manifest {
	t.Helper()
	out := NewManifest()
	skip := -1
	for _, e := range m.Entries {
		if skip >= 0 && e.Depth > skip {
			continue
		}
		skip = -1
		cp := *e
		out.AddEntry(&cp)
		if m.EntryPath(e) == path {
			skip = e.Depth
		}
	}
	return out
}

// sameC4m fails unless got and want are the same c4m, line for line.
func sameC4m(t *testing.T, what string, got, want *Manifest) {
	t.Helper()
	g, w := string(marshal(t, got)), string(marshal(t, want))
	if g != w {
		t.Errorf("%s:\ngot:\n%swant:\n%s", what, g, w)
	}
}

type byrefShape struct {
	name   string
	states []map[string]string
	// byRef names folders the final state carries by reference in the
	// resolved result: folders no section reached, kept as their line.
	byRef []string
}

var byrefShapes = []byrefShape{
	{name: "added beside an unchanged file", states: []map[string]string{
		{"one.txt": "a", "two.txt": "t", "sub/s.txt": "s"},
		{"one.txt": "changed", "two.txt": "t", "sub/s.txt": "s", "sub/new.txt": "n"},
	}},
	{name: "added two levels down", states: []map[string]string{
		{"one.txt": "a", "sub/k.txt": "k", "sub/deep/s.txt": "s"},
		{"one.txt": "a", "sub/k.txt": "k", "sub/deep/s.txt": "s", "sub/deep/new.txt": "n"},
	}},
	{name: "file removed inside", states: []map[string]string{
		{"one.txt": "a", "sub/s.txt": "s", "sub/r.txt": "r"},
		{"one.txt": "a", "sub/s.txt": "s"},
	}},
	{name: "folder removed inside", states: []map[string]string{
		{"one.txt": "a", "sub/s.txt": "s", "sub/gone/g.txt": "g"},
		{"one.txt": "a", "sub/s.txt": "s"},
	}},
	{name: "folder removed at the root", states: []map[string]string{
		{"one.txt": "a", "sub/s.txt": "s", "gone/g.txt": "g"},
		{"one.txt": "a", "sub/s.txt": "s"},
	}, byRef: []string{"sub/"}},
	{name: "untouched sibling stays by reference", states: []map[string]string{
		{"sub/s.txt": "s", "other/x.txt": "x"},
		{"sub/s.txt": "s", "sub/new.txt": "n", "other/x.txt": "x"},
	}, byRef: []string{"other/"}},
	{name: "two sections, the second reaching a folder the first did not", states: []map[string]string{
		{"sub/s.txt": "s", "other/x.txt": "x"},
		{"sub/s.txt": "s", "sub/new.txt": "n", "other/x.txt": "x"},
		{"sub/s.txt": "s", "sub/new.txt": "n", "other/x.txt": "x", "other/y.txt": "y"},
	}},
	{name: "two sections in one folder", states: []map[string]string{
		{"one.txt": "a", "sub/s.txt": "s", "sub/deep/d.txt": "d"},
		{"one.txt": "a", "sub/s.txt": "s", "sub/new.txt": "n", "sub/deep/d.txt": "d"},
		{"one.txt": "a", "sub/s.txt": "s2", "sub/new.txt": "n", "sub/deep/d.txt": "d", "sub/deep/e.txt": "e"},
	}},
}

func TestChainOverAOneLevelBaseListsEveryChildOfAChangedFolder(t *testing.T) {
	for _, sh := range byrefShapes {
		t.Run(sh.name, func(t *testing.T) {
			var states []*Manifest
			for _, files := range sh.states {
				states = append(states, byrefTree(t, files))
			}
			src := newListingSource()
			baseID := storeListings(t, src, states[0])
			var chain []byte
			for i := 1; i < len(states); i++ {
				chain = append(chain, diffText(t, states[i-1], states[i])...)
			}
			want := states[len(states)-1]
			for _, p := range sh.byRef {
				want = byRefOnly(t, want, p)
			}

			got, err := DecodeResolved(bytes.NewReader(chain), src)
			if err != nil {
				t.Fatalf("DecodeResolved: %v", err)
			}
			sameC4m(t, "DecodeResolved", got, want)

			byID, err := ResolveBaseID(src.put(chain), src)
			if err != nil {
				t.Fatalf("ResolveBaseID: %v", err)
			}
			sameC4m(t, "ResolveBaseID of the stored chain", byID, want)

			// As c4 patch, log and split resolve it: the base read by its
			// C4 ID, prepended to the file's own sections.
			base, err := ResolveBaseID(baseID, src)
			if err != nil {
				t.Fatalf("ResolveBaseID of the base: %v", err)
			}
			sections, err := DecodePatchChain(bytes.NewReader(chain))
			if err != nil {
				t.Fatal(err)
			}
			first := *sections[0]
			first.BaseID = c4.ID{}
			all := append([]*PatchSection{{Entries: base.Entries}, &first}, sections[1:]...)
			sameC4m(t, "ResolvePatchChain over the read base", ResolvePatchChain(all, 0), want)

			if len(states) == 2 {
				patch := &Manifest{Version: "1.0", Entries: sections[0].Entries}
				sameC4m(t, "ApplyPatch onto the read base", ApplyPatch(base, patch), want)
			}
		})
	}
}

// fixtureD1 is the first shape: its states, the store holding A's listings,
// and `c4 diff A B`'s text.
func fixtureD1(t *testing.T) (a, b *Manifest, src *listingSource, d1 []byte) {
	t.Helper()
	a = byrefTree(t, byrefShapes[0].states[0])
	b = byrefTree(t, byrefShapes[0].states[1])
	src = newListingSource()
	storeListings(t, src, a)
	return a, b, src, diffText(t, a, b)
}

func subOf(t *testing.T, m *Manifest) *Entry {
	t.Helper()
	for _, e := range m.Entries {
		if e.Name == "sub/" && e.Depth == 0 {
			return e
		}
	}
	t.Fatal("no sub/")
	return nil
}

// wantRefusal checks a refusal names the folder and its C4 ID, and says
// whether the listing was absent.
func wantRefusal(t *testing.T, err error, dir string, id c4.ID, absent bool) {
	t.Helper()
	if err == nil {
		t.Fatalf("resolved, want a refusal naming %s %s", dir, id)
	}
	if !errors.Is(err, ErrUnresolvedBase) {
		t.Errorf("error does not wrap ErrUnresolvedBase: %v", err)
	}
	if !strings.Contains(err.Error(), dir) || !strings.Contains(err.Error(), id.String()) {
		t.Errorf("error does not name %s and %s: %v", dir, id, err)
	}
	if got := errors.Is(err, fs.ErrNotExist); got != absent {
		t.Errorf("errors.Is(err, fs.ErrNotExist) = %v, want %v: %v", got, absent, err)
	}
}

func TestChainOverABaseWhoseFolderListingIsAbsentIsRefused(t *testing.T) {
	a, _, src, d1 := fixtureD1(t)
	sub := subOf(t, a).C4ID
	delete(src.objects, sub)
	m, err := DecodeResolved(bytes.NewReader(d1), src)
	if err == nil {
		t.Fatalf("resolved to\n%s", marshal(t, m))
	}
	wantRefusal(t, err, "sub/", sub, true)
}

func TestChainOverABaseWhoseFolderListingCantBeReadIsRefused(t *testing.T) {
	a, _, src, d1 := fixtureD1(t)
	sub := subOf(t, a).C4ID
	src.failing[sub] = errors.New("the disk is on fire")
	_, err := DecodeResolved(bytes.NewReader(d1), src)
	wantRefusal(t, err, "sub/", sub, false)
	if err != nil && !strings.Contains(err.Error(), "the disk is on fire") {
		t.Errorf("error does not carry the store's: %v", err)
	}
}

func TestChainOverABaseWhoseFolderListingIsDamagedIsRefused(t *testing.T) {
	a, _, src, d1 := fixtureD1(t)
	sub := subOf(t, a).C4ID
	// Another folder's listing, stored under sub/'s C4 ID.
	src.objects[sub] = append([]byte(nil), src.objects[a.ComputeC4ID()]...)
	_, err := DecodeResolved(bytes.NewReader(d1), src)
	wantRefusal(t, err, "sub/", sub, false)
}

// A base given inline as a one-level listing has no source to read a
// folder's listing from: a section that changes something under such a
// folder is refused, never applied as if its children were the folder's
// whole content.
func TestInlineOneLevelBaseWithNoSourceIsRefused(t *testing.T) {
	a, _, src, d1 := fixtureD1(t)
	root := src.objects[a.ComputeC4ID()]
	text := append(append([]byte(nil), root...), d1...)
	m, err := NewDecoder(bytes.NewReader(text)).Decode()
	if err == nil {
		t.Fatalf("Decode resolved to\n%s", marshal(t, m))
	}
	wantRefusal(t, err, "sub/", subOf(t, a).C4ID, false)

	base, err := Unmarshal(root)
	if err != nil {
		t.Fatal(err)
	}
	sections, err := DecodePatchChain(bytes.NewReader(d1))
	if err != nil {
		t.Fatal(err)
	}
	func() {
		defer func() {
			r := recover()
			err, _ := r.(error)
			wantRefusal(t, err, "sub/", subOf(t, a).C4ID, false)
		}()
		first := *sections[0]
		first.BaseID = c4.ID{}
		m := ResolvePatchChain([]*PatchSection{{Entries: base.Entries}, &first}, 0)
		t.Errorf("ResolvePatchChain resolved to\n%s", marshal(t, m))
	}()
}

// A folder line a section changes, with children under it, states a size
// and C4 ID; both are checked against what the folder holds once the
// section is applied, never trusted. A line its contents don't give is
// refused, naming the stated values and those it holds; a correct line resolves,
// its time as stated.
func TestSectionFolderLineItsContentsDontGiveIsRefused(t *testing.T) {
	other := c4.Identify(strings.NewReader("a folder that is not this one"))
	cases := []struct {
		name    string
		edit    func(e *Entry)
		refused bool
	}{
		{"a size its contents don't give", func(e *Entry) { e.Size += 1000 }, true},
		{"a C4 ID its contents don't give", func(e *Entry) { e.C4ID = other }, true},
		{"both", func(e *Entry) { e.Size += 1000; e.C4ID = other }, true},
		{"a correct line, another time", func(e *Entry) { e.Timestamp = e.Timestamp.Add(time.Hour) }, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, src, d1 := fixtureD1(t)
			sections, err := DecodePatchChain(bytes.NewReader(d1))
			if err != nil {
				t.Fatal(err)
			}
			var line *Entry
			for _, e := range sections[0].Entries {
				if e.Name == "sub/" {
					line = e
				}
			}
			if line == nil {
				t.Fatal("the section does not restate sub/")
			}
			given := *line
			tc.edit(line)
			patch := &Manifest{Version: "1.0", Entries: sections[0].Entries}
			var buf bytes.Buffer
			if err := NewEncoder(&buf).EncodePatch(&PatchResult{OldID: sections[0].BaseID, Patch: patch}); err != nil {
				t.Fatal(err)
			}
			got, err := DecodeResolved(&buf, src)
			if !tc.refused {
				if err != nil {
					t.Fatalf("DecodeResolved: %v", err)
				}
				want := byrefTree(t, byrefShapes[0].states[1])
				subOf(t, want).Timestamp = line.Timestamp
				sameC4m(t, "the restated folder", got, want)
				return
			}
			if err == nil {
				t.Fatalf("resolved to\n%s", marshal(t, got))
			}
			if !errors.Is(err, ErrInvalidEntry) {
				t.Errorf("error does not wrap ErrInvalidEntry: %v", err)
			}
			for _, want := range []string{"sub/", sizeText(line.Size), line.C4ID.String(), sizeText(given.Size), given.C4ID.String()} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error does not name %s: %v", want, err)
				}
			}
		})
	}
}

// A folder restated by a different C4 ID alone, with no children under it,
// where the state lists a different folder's children: keeping them under
// a line naming others would make the description claim them.
func TestFolderRestatedByAnotherIDOverListedChildrenIsRefused(t *testing.T) {
	a, b, _, _ := fixtureD1(t)
	patch := NewManifest()
	cp := *subOf(t, b)
	patch.AddEntry(&cp)
	m, err := applyPatchChecked(a, patch)
	if err == nil {
		t.Fatalf("applied to\n%s", marshal(t, m))
	}
	if !strings.Contains(err.Error(), "sub/") {
		t.Errorf("error does not name sub/: %v", err)
	}
}

// Over a folder the state carries by reference, the same line replaces the
// reference: nothing is listed under it to be claimed, and the folder is
// carried by reference under its new C4 ID.
func TestFolderRestatedByAnotherIDOverAReferenceReplacesIt(t *testing.T) {
	a, b, _, _ := fixtureD1(t)
	patch := NewManifest()
	cp := *subOf(t, b)
	patch.AddEntry(&cp)
	got, err := applyPatchChecked(byRefOnly(t, a, "sub/"), patch)
	if err != nil {
		t.Fatal(err)
	}
	want := byRefOnly(t, a, "sub/")
	*subOf(t, want) = *subOf(t, b)
	sameC4m(t, "the folder by reference", got, want)
}

// A folder of a stored base whose C4 ID names a stored fragment (a patch
// over another base) has no listing; a section that changes something
// under it is refused, naming the folder, as core's listing expander
// refuses it: both ask listingform.Check what a listing is.
func TestChainOverABaseWhoseFolderNamesAFragmentIsRefused(t *testing.T) {
	_, _, src, d1 := fixtureD1(t)
	fragID := src.put(d1)
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	base := NewManifest()
	base.AddEntry(&Entry{Name: "odd/", Mode: os.ModeDir | 0o755, Timestamp: at, Size: -1, C4ID: fragID})
	baseID := src.put(marshal(t, base))

	patch := NewManifest()
	patch.AddEntry(&Entry{Name: "odd/", Mode: os.ModeDir | 0o755, Timestamp: at, Size: -1, C4ID: fragID})
	patch.AddEntry(&Entry{Name: "added.txt", Mode: 0o644, Timestamp: at, Size: 1, C4ID: c4.Identify(strings.NewReader("x")), Depth: 1})
	var buf bytes.Buffer
	if err := NewEncoder(&buf).EncodePatch(&PatchResult{OldID: baseID, Patch: patch}); err != nil {
		t.Fatal(err)
	}
	m, err := DecodeResolved(&buf, src)
	if err == nil {
		t.Fatalf("resolved to\n%s", marshal(t, m))
	}
	if !errors.Is(err, ErrUnresolvedBase) {
		t.Errorf("error does not wrap ErrUnresolvedBase: %v", err)
	}
	for _, want := range []string{"odd/", fragID.String(), "is a patch over a base, not a listing"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error does not say %q: %v", want, err)
		}
	}
}

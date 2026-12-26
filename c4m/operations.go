package c4m

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/internal/listingform"
	"github.com/Avalanche-io/c4/store"
)

// Source represents anything that can be converted to a manifest
type Source interface {
	ToManifest() (*Manifest, error)
}

// ManifestSource wraps an existing manifest to implement the Source interface.
type ManifestSource struct {
	Manifest *Manifest
}

// ToManifest returns the wrapped manifest.
func (ms ManifestSource) ToManifest() (*Manifest, error) {
	return ms.Manifest, nil
}

// PatchResult contains the output of a patch-format diff.
type PatchResult struct {
	Patch *Manifest // Entries constituting the patch delta
	OldID c4.ID     // C4 ID of the old state (prior page boundary)
	NewID c4.ID     // C4 ID of the new state (closing page boundary)
}

// IsEmpty returns true if there are no differences.
func (pr *PatchResult) IsEmpty() bool {
	return len(pr.Patch.Entries) == 0
}

// PatchDiff compares old and new manifests and produces a patch-format diff.
//
// A folder carried by reference (its line and C4 ID, nothing listed under
// it) on either side is compared by its C4 ID: one C4 ID on both sides is
// the same folder; with two, PatchDiff panics with an error wrapping
// ErrUnresolvedBase that names the folder, as its signature has no error to
// return. Read the folder's listing first (c4 diff reads it from the store).
// The result contains only changed entries with proper nesting. Subtrees with
// matching C4 IDs are skipped entirely — for a million-file tree where one
// file changed, this touches only entries along the path to that file.
//
// Patch entry semantics (applied against the old state):
//   - Addition: entry exists only in new → emitted as-is
//   - Removal: entry exists only in old → re-emitted (exact duplicate = removal)
//   - Modification: same name, different C4 ID → new entry emitted (clobber)
//   - Directory with changes: new dir entry emitted (updated C4 ID), children recursed
//
// PatchDiff panics with an error wrapping ErrUnresolvedBase, naming the
// base, if either side is a fragment (Base set): a patch is between two
// trees.
func PatchDiff(old, new *Manifest) *PatchResult {
	mustBeWhole(old, new)
	oldIdx := old.ensureIndex()
	newIdx := new.ensureIndex()

	var entries []*Entry
	removed := make(map[*Entry]bool)
	diffTree(old, new, oldIdx.root, newIdx.root, 0, &entries, removed)

	patch := NewManifest()
	patch.Entries = entries
	// The section carries the lists of the ranges it adds or changes,
	// from the new side; a removal line names a range the new state does
	// not hold, so it takes none. Through 2026-11-13 a patch carried no
	// lists at all.
	patch.RangeData = rangeDataFor(entries, func(e *Entry) bool { return removed[e] }, new.RangeData)

	return &PatchResult{
		Patch: patch,
		OldID: old.ComputeC4ID(),
		NewID: new.ComputeC4ID(),
	}
}

// diffTree recursively compares children at a given depth, emitting patch entries.
// removed collects the removal lines it emits.
func diffTree(old, new *Manifest, oldChildren, newChildren []*Entry, depth int, result *[]*Entry, removed map[*Entry]bool) {
	oldByName := make(map[string]*Entry, len(oldChildren))
	for _, e := range oldChildren {
		oldByName[e.Name] = e
	}
	newByName := make(map[string]*Entry, len(newChildren))
	for _, e := range newChildren {
		newByName[e.Name] = e
	}

	names := diffUnionNames(oldByName, newByName)

	for _, name := range names {
		oldEntry := oldByName[name]
		newEntry := newByName[name]

		if newEntry != nil && oldEntry == nil {
			// Addition — emit new entry and full subtree
			*result = append(*result, entryAtDepth(newEntry, depth))
			if newEntry.IsDir() {
				emitSubtree(new, newEntry, depth+1, result)
			}
			continue
		}

		if oldEntry != nil && newEntry == nil {
			// Removal — re-emit old entry (exact duplicate signals removal)
			r := entryAtDepth(oldEntry, depth)
			removed[r] = true
			*result = append(*result, r)
			continue
		}

		// A folder carried by reference on either side (its line, no
		// children listed): with one C4 ID on both sides it is the same
		// folder, and only its line can differ; with two, what it holds
		// is not here to compare, and the diff is refused (byRefDiff).
		// Through 1.0.27 such a folder was taken for empty.
		if oldEntry.IsDir() && newEntry.IsDir() && (carriedByRef(old, oldEntry) || carriedByRef(new, newEntry)) {
			if !oldEntry.C4ID.IsNil() && oldEntry.C4ID == newEntry.C4ID {
				if !entriesIdentical(oldEntry, newEntry) {
					*result = append(*result, entryAtDepth(newEntry, depth))
				}
				continue
			}
			panic(byRefDiff(old, oldEntry, new, newEntry))
		}

		// Both exist — check if completely identical (content + metadata)
		if entriesIdentical(oldEntry, newEntry) {
			if !oldEntry.IsDir() {
				// Identical file — skip
				continue
			}
			// Identical directory entry — but children may differ, so recurse
			oldChildren := old.Children(oldEntry)
			newChildren := new.Children(newEntry)
			var childEntries []*Entry
			diffTree(old, new, oldChildren, newChildren, depth+1, &childEntries, removed)
			if len(childEntries) == 0 {
				// No child differences — skip entirely
				continue
			}
			// Children differ — emit dir entry and child diffs
			*result = append(*result, entryAtDepth(newEntry, depth))
			*result = append(*result, childEntries...)
			continue
		}

		if oldEntry.IsDir() && newEntry.IsDir() {
			// Both directories, different content — emit new dir entry and recurse
			*result = append(*result, entryAtDepth(newEntry, depth))
			diffTree(old, new, old.Children(oldEntry), new.Children(newEntry), depth+1, result, removed)
		} else {
			// File modified or type changed — emit new entry (clobber)
			*result = append(*result, entryAtDepth(newEntry, depth))
		}
	}
}

// carriedByRef reports whether e, a folder of m, is carried by reference:
// a C4 ID other than the empty listing's, and nothing listed under it.
func carriedByRef(m *Manifest, e *Entry) bool {
	return e.IsDir() && !e.C4ID.IsNil() && e.C4ID != emptyListingID && len(m.Children(e)) == 0
}

// byRefDiff is the refusal of a diff that meets a folder carried by
// reference on one side or both, whose C4 IDs differ: what it holds is not
// in the manifests, and a diff that took it for empty would name every file
// the other side holds there as added or removed. It wraps
// ErrUnresolvedBase and names the folder and both C4 IDs.
func byRefDiff(old *Manifest, oldEntry *Entry, new *Manifest, newEntry *Entry) error {
	side := "old"
	if !carriedByRef(old, oldEntry) {
		side = "new"
	} else if carriedByRef(new, newEntry) {
		side = "both"
	}
	return fmt.Errorf("%w: the folder %s is carried by reference (C4 IDs %s, old, and %s, new; by reference on the %s side): what it holds is needed to compare it; describe it in full (c4 cat -r), or let c4 diff read it from the store",
		ErrUnresolvedBase, old.EntryPath(oldEntry), oldEntry.C4ID, newEntry.C4ID, side)
}

// entryAtDepth returns a copy of src with the given depth.
func entryAtDepth(src *Entry, depth int) *Entry {
	e := *src
	e.Depth = depth
	return &e
}

// emitSubtree recursively emits all children of a directory.
func emitSubtree(m *Manifest, dir *Entry, depth int, result *[]*Entry) {
	for _, child := range m.Children(dir) {
		*result = append(*result, entryAtDepth(child, depth))
		if child.IsDir() {
			emitSubtree(m, child, depth+1, result)
		}
	}
}

// diffUnionNames returns the sorted union of entry names from both maps.
// Sort order: files before directories, then lexicographic within each group.
func diffUnionNames(a, b map[string]*Entry) []string {
	seen := make(map[string]bool, len(a)+len(b))
	for name := range a {
		seen[name] = true
	}
	for name := range b {
		seen[name] = true
	}

	var files, dirs []string
	for name := range seen {
		// Check if it's a directory in either manifest
		isDir := false
		if e, ok := a[name]; ok && e.IsDir() {
			isDir = true
		}
		if e, ok := b[name]; ok && e.IsDir() {
			isDir = true
		}
		if isDir {
			dirs = append(dirs, name)
		} else {
			files = append(files, name)
		}
	}

	sort.Strings(files)
	sort.Strings(dirs)
	return append(files, dirs...)
}

// ApplyPatch applies patch entries to a base manifest, producing the result.
// Patch entry semantics (matching by path):
//   - Exact duplicate of a base entry → removal (entry and children deleted)
//   - Same path, different content → clobber (replace entry, recurse for dirs)
//   - New path → addition
//
// A directory the patch lists children under is applied to the base
// directory's whole listing. Where the base carries that directory by
// reference (its line with a C4 ID and no children listed), its listing is
// read by that C4 ID from the source the line was read from (an external
// base read by ResolveBaseID or DecodeResolved), checked against the ID,
// and its children attached, as deep as the patch reaches. A directory line
// the patch changes, with children under it, must state the size and C4 ID
// of what the directory holds once the patch is applied: they are checked,
// never trusted, and never filled in.
//
// ApplyPatch panics with an error wrapping ErrInvalidEntry, naming the
// entry, if either manifest holds an entry whose depth skips past its
// parent directory (a corrupt, truncated, or hand-edited c4m), if the
// patch restates a directory the base lists children under by another C4
// ID with nothing under it, or if a directory line it changes, with
// children under it, states a size or C4 ID that what the directory holds
// does not give. It panics with one wrapping ErrUnresolvedBase,
// naming the directory and its C4 ID, if a listing it needs can't be read:
// no source, absent from it (then the error also wraps fs.ErrNotExist), or
// unreadable. Decoder reports the same conditions as errors.
func ApplyPatch(base, patch *Manifest) *Manifest {
	result, err := applyPatchChecked(base, patch)
	if err != nil {
		panic(err)
	}
	return result
}

// applyPatchChecked is ApplyPatch, returning an error instead of
// panicking. On valid input the result is identical to ApplyPatch.
func applyPatchChecked(base, patch *Manifest) (*Manifest, error) {
	// The base is a tree; a fragment is not one. A patch that names its
	// base (a fragment, as decoded) applies only to that state: through
	// 1.0.27 it was applied to whatever it was given.
	if err := fragmentOf(base); err != nil {
		return nil, err
	}
	if !patch.Base.IsNil() {
		if made := base.ComputeC4ID(); made != patch.Base {
			return nil, fmt.Errorf("%w: the patch names %s; the state it is applied to is %s", ErrPatchIDMismatch, patch.Base, made)
		}
	}
	baseTree, err := buildPatchTree(base)
	if err != nil {
		return nil, err
	}
	patchTree, err := buildPatchTree(patch)
	if err != nil {
		return nil, err
	}
	if err := applyPatchTree(baseTree, patchTree, ""); err != nil {
		return nil, err
	}

	var entries, restated []*Entry
	flattenPatchTree(baseTree, 0, &entries, &restated)

	result := NewManifest()
	result.Entries = entries
	result.SortEntries()

	// A directory line the patch changed, with children under it, states a
	// size and C4 ID; both are checked against what the directory holds once
	// the patch is applied, never trusted, and a line its contents don't
	// give is refused.
	if err := result.checkRestated(restated); err != nil {
		return nil, err
	}

	// The lists of the ranges the result holds, from base or patch; a
	// range the patch removed takes its list with it.
	keepRangeData(result, base.RangeData, patch.RangeData)

	return result, nil
}

// checkRestated refuses a directory in dirs, an entry of m, whose stated
// C4 ID is not that of its one-level listing in m, or whose stated size
// (when not null) is not the one its contents in m give: the sum of its
// children's sizes and its listing's byte length, as PropagateMetadata
// computes it; a child with a null size gives no size. Nothing in m is
// changed. A patch writer that read a folder carried by reference as
// empty writes such a line (c4 diff with a one-level description on
// either side): its patch, applied to the folder's real listing, leaves
// contents the line does not name, and is refused rather than resolved to
// a tree nobody described.
func (m *Manifest) checkRestated(dirs []*Entry) error {
	if len(dirs) == 0 {
		return nil
	}
	check := make(map[*Entry]bool, len(dirs))
	for _, d := range dirs {
		check[d] = true
	}
	// In the tree's order, so the folder named is the same on every run.
	for i, dir := range m.Entries {
		if !check[dir] {
			continue
		}
		listing := NewManifest()
		for _, child := range m.Children(dir) {
			c := *child
			c.Depth = 0
			listing.AddEntry(&c)
		}
		id := listing.ComputeC4ID()
		size := dir.Size
		if size >= 0 {
			sub := m.subtreeAt(i)
			cp := make([]*Entry, len(sub))
			for i, e := range sub {
				c := *e
				cp[i] = &c
			}
			cp[0].Size = -1
			PropagateMetadata(cp)
			size = cp[0].Size
		}
		if id != dir.C4ID || size != dir.Size {
			return fmt.Errorf("%w: the folder %s states size %s and C4 ID %s; what it holds after the patch gives size %s and C4 ID %s: "+
				"its line is not the folder it lists, so the patch is refused",
				ErrInvalidEntry, m.EntryPath(dir), sizeText(dir.Size), dir.C4ID, sizeText(size), id)
		}
	}
	return nil
}

// sizeText writes a size as a c4m line does, "-" for null.
func sizeText(n int64) string {
	if n < 0 {
		return "-"
	}
	return fmt.Sprint(n)
}

// patchNode is a tree node for patch application. restated marks a
// directory a patch listed children under, with a C4 ID on its line: its
// size and C4 ID are checked once the patch is applied.
type patchNode struct {
	entry    *Entry
	children map[string]*patchNode
	restated bool
}

// buildPatchTree builds a tree from a manifest's flat entry list. It
// returns an error if an entry's depth skips past its parent directory.
func buildPatchTree(m *Manifest) (*patchNode, error) {
	root := &patchNode{children: make(map[string]*patchNode)}
	stack := make([]*patchNode, 1)
	stack[0] = root

	for _, e := range m.Entries {
		if e.Depth < 0 {
			return nil, fmt.Errorf("%w: entry %q has negative depth %d", ErrInvalidEntry, e.Name, e.Depth)
		}
		if e.Depth >= len(stack) {
			return nil, fmt.Errorf("%w: entry %q at depth %d has no parent directory at depth %d",
				ErrInvalidEntry, e.Name, e.Depth, e.Depth-1)
		}
		if e.Depth+1 < len(stack) {
			stack = stack[:e.Depth+1]
		}
		parent := stack[e.Depth]

		node := &patchNode{entry: e, children: make(map[string]*patchNode)}
		parent.children[e.Name] = node

		if e.IsDir() {
			for len(stack) <= e.Depth+1 {
				stack = append(stack, nil)
			}
			stack[e.Depth+1] = node
		}
	}
	return root, nil
}

// applyPatchTree recursively applies patch changes to a base tree. dir is
// the base node's path, "" at the root. Names are taken in order, so the
// first refusal is the same on every run.
func applyPatchTree(base, patch *patchNode, dir string) error {
	names := make([]string, 0, len(patch.children))
	for name := range patch.children {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		pNode := patch.children[name]
		bNode, exists := base.children[name]

		if !exists {
			// Addition — graft entire subtree
			base.children[name] = pNode
			markRestated(pNode)
			continue
		}

		// Check if exact match (removal). A restatement that declares
		// children under it is deepening that directory, not removing it:
		// breadth-first discovery learns a directory's children before it
		// learns anything about the directory itself, so its parent line is
		// necessarily unchanged. Falling through clobbers with an identical
		// entry (a no-op) and recurses to merge the new children.
		if len(pNode.children) == 0 && entriesIdentical(bNode.entry, pNode.entry) {
			delete(base.children, name)
			continue
		}

		path := dir + name
		old := bNode.entry
		wasDir := old.IsDir()
		if wasDir && pNode.entry.IsDir() && len(pNode.children) == 0 && len(bNode.children) > 0 &&
			!bNode.entry.C4ID.IsNil() && !pNode.entry.C4ID.IsNil() && pNode.entry.C4ID != bNode.entry.C4ID {
			return fmt.Errorf("%w: %s is restated by the C4 ID %s with nothing listed under it, where the state lists the children of %s: "+
				"kept, they would sit under a line naming others; whether the line replaces the folder or only itself is not settled, "+
				"so the patch is refused; list the children that change",
				ErrInvalidEntry, path, pNode.entry.C4ID, bNode.entry.C4ID)
		}

		// A directory the patch changes something under, which the base
		// carries by reference: its whole listing first, so the patch's
		// children are applied to it and are never taken for all of it.
		if wasDir && pNode.entry.IsDir() && len(pNode.children) > 0 && byReference(bNode) {
			if err := readListing(bNode, path); err != nil {
				return err
			}
		}

		// Clobber — replace entry
		bNode.entry = pNode.entry

		// For directories, recurse to apply child-level changes
		if pNode.entry.IsDir() {
			// A line restated byte for byte is context: breadth-first
			// discovery learns a directory's children before anything
			// about the directory, and its line stands as stated (the
			// shared deepen vector). A changed line states new values,
			// which are checked against what the directory holds.
			if len(pNode.children) > 0 && !pNode.entry.C4ID.IsNil() && !entriesIdentical(old, pNode.entry) {
				bNode.restated = true
			}
			if err := applyPatchTree(bNode, pNode, path); err != nil {
				return err
			}
		}
	}
	return nil
}

// markRestated marks every directory in a grafted subtree that lists
// children under a C4 ID.
func markRestated(n *patchNode) {
	if !n.entry.IsDir() || len(n.children) == 0 {
		return
	}
	n.restated = !n.entry.C4ID.IsNil()
	for _, c := range n.children {
		markRestated(c)
	}
}

// byReference reports whether a base node is a directory carried by
// reference: a C4 ID other than the empty listing's, and nothing under it.
func byReference(n *patchNode) bool {
	e := n.entry
	return e.IsDir() && len(n.children) == 0 && !e.C4ID.IsNil() && e.C4ID != emptyContent
}

// unreadListing is the refusal of a patch that changes something under a
// directory carried by reference whose listing couldn't be read. It is an
// ErrUnresolvedBase, and wraps the source's error: errors.Is(err,
// fs.ErrNotExist) holds only when the listing is absent.
type unreadListing struct {
	path string
	id   c4.ID
	why  string
	err  error
	form error // the object read is not a listing (listingform.Check)
}

func (u *unreadListing) Error() string {
	if u.form != nil {
		return fmt.Sprintf("%v: the folder %s (C4 ID %s) %v", ErrUnresolvedBase, u.path, u.id, u.form)
	}
	msg := fmt.Sprintf("%v: the folder %s (C4 ID %s) is carried by reference and a patch section changes something under it, but %s",
		ErrUnresolvedBase, u.path, u.id, u.why)
	if u.err != nil {
		msg += ": " + u.err.Error()
	}
	return msg
}

func (u *unreadListing) Unwrap() error { return u.err }

func (u *unreadListing) Is(target error) bool { return target == ErrUnresolvedBase }

// readListing attaches to n, a directory carried by reference, the
// children its listing names: read by its C4 ID from the source its line
// was read from, checked against that ID, one level deep. Its folders keep
// that source, so a patch reaching deeper reads theirs in turn.
func readListing(n *patchNode, path string) error {
	e := n.entry
	fail := func(why string, err error) error {
		return &unreadListing{path: path, id: e.C4ID, why: why, err: err}
	}
	if e.listings == nil {
		return fail("there is no source to read its listing from", nil)
	}
	rc, err := e.listings.Open(e.C4ID)
	if errors.Is(err, fs.ErrNotExist) {
		return fail("its listing is not in the source", err)
	}
	if err != nil {
		return fail("its listing couldn't be read", err)
	}
	data, err := io.ReadAll(rc)
	rc.Close()
	if err != nil {
		return fail("its listing couldn't be read", err)
	}
	// What a listing is, said once for this resolver and core's listing
	// expander alike (listingform.Check): a fragment, a nested c4m or an
	// object that doesn't hash to the C4 ID is refused.
	if err := listingform.Check(data, e.C4ID); err != nil {
		return &unreadListing{path: path, id: e.C4ID, form: err}
	}
	listing, err := NewDecoder(bytes.NewReader(data)).Decode()
	if err != nil {
		return &unreadListing{path: path, id: e.C4ID, form: listingform.NotParsed(err)}
	}
	readFrom(listing.Entries, e.listings)
	tree, err := buildPatchTree(listing)
	if err != nil {
		return &unreadListing{path: path, id: e.C4ID, form: listingform.NotParsed(err)}
	}
	n.children = tree.children
	return nil
}

// entriesIdentical checks if two entries are exactly the same across all
// metadata fields, at the format's resolution: timestamps compare to the
// second, since that is all a c4m line carries. Used by patch semantics:
// an exact duplicate signals removal. Comparing nanoseconds here would
// let PatchDiff emit a "change" for two scans of the same file that a
// text round trip then turns into a removal.
func entriesIdentical(a, b *Entry) bool {
	return a.Name == b.Name &&
		a.Mode == b.Mode &&
		a.Timestamp.Truncate(time.Second).Equal(b.Timestamp.Truncate(time.Second)) &&
		a.Size == b.Size &&
		a.C4ID == b.C4ID &&
		a.Target == b.Target &&
		a.HardLink == b.HardLink &&
		a.FlowDirection == b.FlowDirection &&
		a.FlowTarget == b.FlowTarget
}

// flattenPatchTree converts a tree back to a flat entry list, collecting
// the entries of restated directories.
func flattenPatchTree(node *patchNode, depth int, result, restated *[]*Entry) {
	for _, child := range node.children {
		e := *child.entry
		e.Depth = depth
		*result = append(*result, &e)
		if child.restated {
			*restated = append(*restated, &e)
		}
		if child.entry.IsDir() {
			flattenPatchTree(child, depth+1, result, restated)
		}
	}
}

// Diff compares two sources and returns a categorized diff result.
// Entries are matched by their full path within each manifest, so
// same-named files in different directories never collide.
// For patch-format output, prefer PatchDiff which produces properly
// nested entries suitable for direct serialization.
func Diff(a, b Source) (*DiffResult, error) {
	manifestA, err := a.ToManifest()
	if err != nil {
		return nil, fmt.Errorf("failed to get manifest A: %w", err)
	}

	manifestB, err := b.ToManifest()
	if err != nil {
		return nil, fmt.Errorf("failed to get manifest B: %w", err)
	}
	for _, m := range []*Manifest{manifestA, manifestB} {
		if err := fragmentOf(m); err != nil {
			return nil, err
		}
	}

	result := &DiffResult{
		Added:    NewManifest(),
		Removed:  NewManifest(),
		Modified: NewManifest(),
		Same:     NewManifest(),
	}

	// Build maps for efficient lookup, keyed by full path (never by bare
	// name — same-named entries in different directories must not collide).
	aMap := make(map[string]*Entry)
	for _, entry := range manifestA.Entries {
		aMap[manifestA.EntryPath(entry)] = entry
	}

	bMap := make(map[string]*Entry)
	for _, entry := range manifestB.Entries {
		bMap[manifestB.EntryPath(entry)] = entry
	}

	// A folder carried by reference on either side: with one C4 ID on both
	// sides it is the same folder, and nothing under it is compared; with
	// two, what it holds is not here, and the diff is refused.
	var same []string
	for path, entryA := range aMap {
		entryB, ok := bMap[path]
		if !ok || !entryA.IsDir() || !entryB.IsDir() || !(carriedByRef(manifestA, entryA) || carriedByRef(manifestB, entryB)) {
			continue
		}
		if entryA.C4ID.IsNil() || entryA.C4ID != entryB.C4ID {
			return nil, byRefDiff(manifestA, entryA, manifestB, entryB)
		}
		same = append(same, path)
	}
	for _, dir := range same {
		for _, m := range []map[string]*Entry{aMap, bMap} {
			for p := range m {
				if len(p) > len(dir) && strings.HasPrefix(p, dir) {
					delete(m, p)
				}
			}
		}
	}

	// Check entries in A
	for path, entryA := range aMap {
		if entryB, exists := bMap[path]; exists {
			if entriesEqual(entryA, entryB) {
				result.Same.AddEntry(entryA)
			} else {
				result.Modified.AddEntry(entryB)
			}
		} else {
			result.Removed.AddEntry(entryA)
		}
	}

	// Check entries only in B (added)
	for path, entryB := range bMap {
		if _, exists := aMap[path]; !exists {
			result.Added.AddEntry(entryB)
		}
	}

	result.Added.SortEntries()
	result.Removed.SortEntries()
	result.Modified.SortEntries()
	result.Same.SortEntries()

	return result, nil
}

// DiffResult contains the results of a diff operation. Each part is the
// set of entries in that category, each at its depth in its own manifest,
// with none of the directories above it: a set of differences, not a c4m
// to write. For a c4m of a change, use PatchDiff.
type DiffResult struct {
	Added    *Manifest
	Removed  *Manifest
	Modified *Manifest
	Same     *Manifest
}

// IsEmpty returns true if there are no differences
func (dr *DiffResult) IsEmpty() bool {
	return len(dr.Added.Entries) == 0 &&
		len(dr.Removed.Entries) == 0 &&
		len(dr.Modified.Entries) == 0
}

// entriesEqual compares two entries for equality
func entriesEqual(a, b *Entry) bool {
	if a.Name != b.Name {
		return false
	}

	// Compare C4 IDs if both present
	if !a.C4ID.IsNil() && !b.C4ID.IsNil() {
		return a.C4ID == b.C4ID && a.Mode == b.Mode
	}

	// Otherwise compare all attributes, at the format's resolution (a
	// c4m line carries whole seconds).
	return a.Mode == b.Mode &&
		a.Size == b.Size &&
		a.Timestamp.Truncate(time.Second).Equal(b.Timestamp.Truncate(time.Second)) &&
		a.Target == b.Target
}

// PathList returns the entries' names, sorted: each entry's bare name, not
// its full path, so a name used in two folders appears twice.
func (m *Manifest) PathList() []string {
	mustBeWhole(m)
	paths := make([]string, 0, len(m.Entries))
	for _, entry := range m.Entries {
		paths = append(paths, entry.Name)
	}
	sort.Strings(paths)
	return paths
}

// FilterByPath returns the c4m of the filesystem holding exactly the
// entries whose name (the bare name, a directory's ending in "/") matches
// pattern, as path.Match reads it, and every directory above one. See
// keepWithAncestors for what it states. A directory matched itself is kept
// as a directory, not with its contents; name them to keep them.
//
// Through 1.0.26 it kept only the matching entries, at their depths, with
// none of the directories above them, so the written c4m read back at
// other paths: under a file, under no directory, or under another one.
//
// A name can be in any directory, so it panics, with an error wrapping
// ErrUnresolvedBase that names one, when m carries a directory by reference
// (its line, no children listed): describe it in full first (c4 cat -r).
// Through 1.0.28 what such a directory holds was left out, silently.
func (m *Manifest) FilterByPath(pattern string) *Manifest {
	mustBeWhole(m)
	return m.keepWithAncestors(func(_ string, e *Entry) bool {
		matched, _ := path.Match(pattern, e.Name)
		return matched
	}, func(string) bool { return false })
}

// FilterByPrefix returns the c4m of the filesystem holding exactly the
// entries whose full path starts with prefix ("shots/" keeps the folder
// shots/ and everything under it), and every directory above one. See
// keepWithAncestors for what it states.
//
// Through 1.0.26 it matched the bare name, not the path ("shots/" gave the
// folder line alone), and kept no directory above a match.
//
// A directory m carries by reference (its line, no children listed) is kept
// as that line when prefix selects all of it. When prefix names something in
// it, FilterByPrefix panics as FilterByPath does, naming it. Through 1.0.28
// the first came out as an empty directory, and the second gave nothing.
func (m *Manifest) FilterByPrefix(prefix string) *Manifest {
	mustBeWhole(m)
	return m.keepWithAncestors(func(p string, _ *Entry) bool {
		return strings.HasPrefix(p, prefix)
	}, func(p string) bool { return strings.HasPrefix(p, prefix) || !strings.HasPrefix(prefix, p) })
}

// filterNow is the clock a filter reads, once per call, for the time of the
// directories it changes. Tests set it.
var filterNow = time.Now

// keepWithAncestors returns the c4m of the filesystem holding exactly the
// entries of m that keep selects (given each entry's full path) and every
// directory above one, each m's own line for it:
//
//   - a file, link or range keeps its line as stated, nulls included, and a
//     kept folded range its ID list;
//   - a directory's mode is m's; its size and C4 ID are derived from what
//     the result holds, never copied from m. Its C4 ID is that of its
//     listing, so a directory left with nothing is size 0 with the empty
//     listing's C4 ID. One m carries by reference is kept as m's line, whole;
//   - a directory whose derived C4 ID equals m's for it is unchanged and
//     keeps m's stated time, a null one included; any other takes the time
//     of the call, read once, UTC, whole seconds. No time is derived from
//     contents.
//
// It is the rule c4 intersect follows (cmd/c4/intersect.go, intersection),
// written here a second time because c4m can't call it: tests hold the two
// to the same output, and to core's one folder derivation. An exported
// c4m function that both call would remove this copy.
//
// settled reports, for a directory carried by reference, that keep selects
// all of what it holds or none of it, so its line answers for it. One that
// isn't settled is refused, by a panic that names it.
func (m *Manifest) keepWithAncestors(keep func(path string, e *Entry) bool, settled func(path string) bool) *Manifest {
	paths := make([]string, len(m.Entries))
	present := make(map[string]bool)
	var stack []string
	for i, e := range m.Entries {
		if len(stack) > e.Depth {
			stack = stack[:e.Depth]
		}
		p := strings.Join(stack, "") + e.Name
		paths[i] = p
		if e.IsDir() {
			stack = append(stack, e.Name)
			if carriedByRef(m, e) && !settled(p) {
				panic(fmt.Errorf("%w: the folder %s is carried by reference (C4 ID %s): what it holds is needed to filter it; describe it in full (c4 cat -r)",
					ErrUnresolvedBase, p, e.C4ID))
			}
		}
		if !keep(p, e) {
			continue
		}
		for q := p; q != "" && !present[q]; q = parentDirPath(q) {
			present[q] = true
		}
	}
	result := NewManifest()
	if len(present) == 0 {
		return result
	}
	now := filterNow().UTC().Truncate(time.Second)
	var dirs []*Entry
	stated := make(map[*Entry]*Entry) // each result directory's line in m
	for i, e := range m.Entries {
		if !present[paths[i]] {
			continue
		}
		clone := *e
		result.AddEntry(&clone)
		if clone.IsDir() && !carriedByRef(m, e) {
			dirs = append(dirs, &clone)
			stated[&clone] = e
		}
	}
	keepRangeData(result, m.RangeData)
	result.deriveDirs(dirs, func(dir *Entry) c4.ID { return stated[dir].C4ID }, func(*Entry) time.Time { return now })
	return result
}

// deriveDirs gives each directory in dirs, an entry of m, the size and C4
// ID derived from what m holds under it: its C4 ID is that of its one-level
// listing, its size PropagateMetadata's. A directory whose derived C4 ID
// equals statedID(dir), its C4 ID before this, is unchanged and keeps its
// stated time, a null one included; any other takes changedTime(dir), which
// is asked once dir has its derived C4 ID. With changedTime nil every
// directory keeps its stated time: a fold lists a directory's own
// contents differently, and its time is its own, as a scan with sequence
// detection reads it. No time is derived from contents. It is the one
// derivation the filters (keepWithAncestors), Merge and DetectSequences
// share.
func (m *Manifest) deriveDirs(dirs []*Entry, statedID func(*Entry) c4.ID, changedTime func(*Entry) time.Time) {
	m.deriveDirsKeeping(dirs, statedID, changedTime, nil)
}

// keptFields names the fields of a folder's line its maker stated, which
// deriveDirsKeeping leaves as they are.
type keptFields struct{ size, id bool }

// deriveDirsKeeping is deriveDirs for a maker whose folder lines state some
// fields (the builder): a field keep names for a folder is left as it is,
// and with keep given every folder line beneath one being derived is left
// as it was, a stated null size included, so a null size under a folder
// makes that folder's size null rather than being filled. With keep nil it
// is deriveDirs.
func (m *Manifest) deriveDirsKeeping(dirs []*Entry, statedID func(*Entry) c4.ID, changedTime func(*Entry) time.Time, keep map[*Entry]keptFields) {
	stated := make(map[*Entry]c4.ID, len(dirs))
	for _, dir := range dirs {
		stated[dir] = statedID(dir)
	}
	// Where each directory lies in m.Entries, found in one pass: nothing
	// here moves an entry. Looking each one up from the start of m.Entries
	// made the derivation quadratic in the number of folders.
	at := make(map[*Entry]int, len(dirs))
	for i, e := range m.Entries {
		if _, ok := stated[e]; ok {
			at[e] = i
		}
	}
	// Deepest first, so each listing is read with its children's final
	// lines; a directory's time doesn't enter its own C4 ID, only its
	// parent's, so it is set once its C4 ID is known.
	sort.SliceStable(dirs, func(a, b int) bool { return dirs[a].Depth > dirs[b].Depth })
	for _, dir := range dirs {
		k := keep[dir]
		children := m.Children(dir)
		listing := NewManifest()
		for _, child := range children {
			c := *child
			c.Depth = 0
			listing.AddEntry(&c)
		}
		if !k.id {
			dir.C4ID = listing.ComputeC4ID()
		}
		if !k.size {
			dir.Size = -1
			if i, ok := at[dir]; ok {
				sub := m.subtreeAt(i)
				var below map[*Entry]int64
				if keep != nil {
					below = make(map[*Entry]int64)
					for _, e := range sub[1:] {
						if e.IsDir() {
							below[e] = e.Size
						}
					}
				}
				PropagateMetadata(sub)
				for e, size := range below {
					e.Size = size
				}
				if keep != nil {
					for _, child := range children {
						if child.Size < 0 {
							dir.Size = -1
						}
					}
				}
			}
		}
		if changedTime != nil && stated[dir] != dir.C4ID {
			dir.Timestamp = changedTime(dir)
		}
	}
}

// subtreeAt returns the directory at m.Entries[i] and every entry below
// it, as they lie in m.Entries.
func (m *Manifest) subtreeAt(i int) []*Entry {
	end := i + 1
	for end < len(m.Entries) && m.Entries[end].Depth > m.Entries[i].Depth {
		end++
	}
	return m.Entries[i:end]
}

// parentDirPath is the full path of p's parent directory ("a/b/" for "a/b/c"
// and for "a/b/c/"), or "" at the root.
func parentDirPath(p string) string {
	i := strings.LastIndex(strings.TrimSuffix(p, "/"), "/")
	if i < 0 {
		return ""
	}
	return p[:i+1]
}

// ----------------------------------------------------------------------------
// Caching
// ----------------------------------------------------------------------------

// ManifestCache provides cached access to manifests
type ManifestCache struct {
	src   store.Source
	cache map[string]*Manifest
	mu    sync.RWMutex
}

// NewManifestCache creates a new manifest cache
func NewManifestCache(src store.Source) *ManifestCache {
	return &ManifestCache{
		src:   src,
		cache: make(map[string]*Manifest),
	}
}

// Get retrieves a manifest from cache or storage
func (mc *ManifestCache) Get(id c4.ID) (*Manifest, error) {
	idStr := id.String()

	// Check cache first
	mc.mu.RLock()
	if manifest, ok := mc.cache[idStr]; ok {
		mc.mu.RUnlock()
		return manifest, nil
	}
	mc.mu.RUnlock()

	// Load from store
	reader, err := mc.src.Open(id)
	if err != nil {
		return nil, fmt.Errorf("loading manifest: %w", err)
	}
	defer reader.Close()

	// Read all content
	var buf bytes.Buffer
	if _, err := io.Copy(&buf, reader); err != nil {
		return nil, fmt.Errorf("reading manifest: %w", err)
	}

	// Parse manifest. A fragment is not a manifest of a tree.
	manifest, err := Unmarshal(buf.Bytes())
	if err != nil {
		return nil, fmt.Errorf("parsing manifest: %w", err)
	}
	if err := fragmentOf(manifest); err != nil {
		return nil, err
	}

	// Cache it
	mc.mu.Lock()
	mc.cache[idStr] = manifest
	mc.mu.Unlock()

	return manifest, nil
}

// Clear clears the cache (useful for testing)
func (mc *ManifestCache) Clear() {
	mc.mu.Lock()
	defer mc.mu.Unlock()
	mc.cache = make(map[string]*Manifest)
}

// ----------------------------------------------------------------------------
// Path Resolution
// ----------------------------------------------------------------------------

// Resolver resolves paths through manifest hierarchy
type Resolver struct {
	cache *ManifestCache
}

// NewResolver creates a new path resolver
func NewResolver(src store.Source) *Resolver {
	return &Resolver{
		cache: NewManifestCache(src),
	}
}

// Cache returns the manifest cache for direct access
func (r *Resolver) Cache() *ManifestCache {
	return r.cache
}

// ResolveResult contains the result of path resolution
type ResolveResult struct {
	ID       c4.ID     // C4 ID of the resolved item
	IsDir    bool      // True if this is a directory
	Manifest *Manifest // If IsDir, the manifest for this directory
}

// Resolve resolves a path through a manifest hierarchy
func (r *Resolver) Resolve(rootManifestID c4.ID, path string) (*ResolveResult, error) {
	// Check for valid root manifest ID
	if rootManifestID.IsNil() {
		return nil, fmt.Errorf("nil root manifest ID")
	}

	// Start at root manifest
	manifest, err := r.cache.Get(rootManifestID)
	if err != nil {
		return nil, fmt.Errorf("loading root manifest: %w", err)
	}

	// Clean and split path
	path = strings.Trim(path, "/")
	if path == "" {
		// Root path - return root manifest
		return &ResolveResult{
			ID:       rootManifestID,
			IsDir:    true,
			Manifest: manifest,
		}, nil
	}

	parts := strings.Split(path, "/")

	// Traverse path components
	// For flat manifests, we need to track the current depth
	currentDepth := 0

	for i, part := range parts {
		// Find entry in current manifest at the expected depth.
		// Use GetEntryByName because the Resolver traverses one component
		// at a time; for hierarchical manifests each sub-manifest starts at
		// depth 0, so bare names are sufficient.
		entry := manifest.GetEntryByName(part)
		if entry == nil {
			// Try with trailing slash (for directories)
			entry = manifest.GetEntryByName(part + "/")
		}

		if entry == nil {
			// Debug: list available entries at current depth
			var available []string
			for _, e := range manifest.Entries {
				if e.Depth == currentDepth {
					available = append(available, fmt.Sprintf("'%s'", e.Name))
				}
			}
			if len(available) == 0 {
				// If no entries at this depth, show all entries
				for _, e := range manifest.Entries {
					available = append(available, fmt.Sprintf("'%s' (depth %d)", e.Name, e.Depth))
				}
			}
			return nil, fmt.Errorf("path not found: %s (at component: %s, depth: %d) - available entries: [%s]",
				path, part, currentDepth, strings.Join(available, ", "))
		}

		isLastPart := i == len(parts)-1

		// Check if this is a directory
		if strings.HasSuffix(entry.Name, "/") {
			// Directory entry
			if !isLastPart {
				// Check if this is a hierarchical manifest (has C4 ID) or flat (null C4 ID)
				if !entry.C4ID.IsNil() {
					// Hierarchical: load sub-manifest and reset depth
					manifest, err = r.cache.Get(entry.C4ID)
					if err != nil {
						return nil, fmt.Errorf("loading manifest for %s: %w", entry.Name, err)
					}
					currentDepth = 0 // Reset depth for new manifest
				} else {
					// Flat manifest: continue searching in current manifest at next depth
					currentDepth = entry.Depth + 1
				}
			} else {
				// Last component and it's a directory
				if !entry.C4ID.IsNil() {
					// Hierarchical: load sub-manifest
					manifest, err = r.cache.Get(entry.C4ID)
					if err != nil {
						return nil, fmt.Errorf("loading manifest for %s: %w", entry.Name, err)
					}
					return &ResolveResult{
						ID:       entry.C4ID,
						IsDir:    true,
						Manifest: manifest,
					}, nil
				} else {
					// Flat manifest: return current manifest filtered to this depth+1
					// The manifest contains the children at depth+1
					return &ResolveResult{
						ID:       c4.ID{}, // No C4 ID for directory in flat manifest
						IsDir:    true,
						Manifest: manifest, // Current manifest contains children
					}, nil
				}
			}
		} else {
			// File entry
			if !isLastPart {
				return nil, fmt.Errorf("cannot traverse through file: %s", entry.Name)
			}
			return &ResolveResult{
				ID:    entry.C4ID,
				IsDir: false,
			}, nil
		}
	}

	// Should not reach here
	return nil, fmt.Errorf("path resolution failed: %s", path)
}
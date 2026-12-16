package c4m

import (
	"bytes"
	"errors"
	"fmt"
	"io"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/store"
)

// ResolveBase resolves a description's external base reference — the
// first-line bare C4 ID that names the block this one refines — by fetching
// it from src and folding this description on top of it. Bases are followed
// transitively: a fetched base may name its own base, so an accreting chain
// of blocks reconstructs by backfilling all priors from the newest block's
// ID alone. A manifest from Decode holds at most one section over its base
// (Decode refuses more); a description of several sections over a base is
// resolved from its text, by DecodeResolved or ResolveBaseID.
//
// A manifest with no base is returned unchanged, and src is never consulted.
// A manifest WITH a base and no way to read it is an error: partial knowledge
// is first-class within a description (null fields), but "I could not read
// the base" is ignorance ABOUT the description, and must never be presented
// as a complete manifest. Decode deliberately leaves the reference unresolved
// and defers checkpoint verification here rather than guessing.
func ResolveBase(m *Manifest, src store.Source) (*Manifest, error) {
	if m == nil {
		return NewManifest(), nil
	}
	if m.Base.IsNil() {
		return m, nil
	}
	return foldOntoBase(m, src, map[c4.ID]bool{})
}

// ResolveBaseID resolves one block by ID, following its own base chain — the
// entry point for a consumer holding only the newest block's ID, and for
// resolving a chain whose base reference sits outside the sections it parsed.
func ResolveBaseID(id c4.ID, src store.Source) (*Manifest, error) {
	return resolveBlock(id, src, map[c4.ID]bool{})
}

// emptyContent is the C4 ID of no bytes, which is also the C4 ID of the
// empty tree: its canonical listing is no text at all.
var emptyContent = c4.Identify(bytes.NewReader(nil))

// resolveBlock fetches one block and resolves it against its own base. Every
// base reference is resolved here: ResolveBaseID, and DecodeResolved and
// ResolveBase through resolveText and foldOntoBase.
//
// A base named by the empty content's C4 ID is the empty tree, known without
// reading it from anywhere, so it resolves with any source or none (`c4 diff
// E/ T/`, E an empty folder, writes a patch over it). Through 1.0.27 it was
// refused as unresolved unless the source held the empty object. Any other
// base is read from src and resolved in full, or refused.
func resolveBlock(id c4.ID, src store.Source, seen map[c4.ID]bool) (*Manifest, error) {
	if id == emptyContent {
		return NewManifest(), nil
	}
	if src == nil {
		return nil, fmt.Errorf("%w %s: no content source to read it from",
			ErrUnresolvedBase, id)
	}
	if seen[id] {
		return nil, fmt.Errorf("%w: %s revisited", ErrBaseCycle, id)
	}
	seen[id] = true

	rc, err := src.Open(id)
	if err != nil {
		return nil, fmt.Errorf("%w %s: %v", ErrUnresolvedBase, id, err)
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		return nil, fmt.Errorf("%w %s: %v", ErrUnresolvedBase, id, err)
	}

	m, err := resolveText(data, src, seen)
	var bad undecodable
	if errors.As(err, &bad) {
		return nil, fmt.Errorf("%w %s: %v", ErrUnresolvedBase, id, bad.err)
	}
	if err != nil {
		return nil, err
	}
	readFrom(m.Entries, src)
	return m, nil
}

// readFrom records src on every folder in entries as the source its
// listing is read from. A stored description is the root's one-level
// listing, every folder in it carried by reference; a section applied over
// it reads the listing of each such folder it changes something under from
// there (applyPatchTree). Through 1.0.27 nothing read it, and the section's
// children were taken for the folder's whole content.
func readFrom(entries []*Entry, src store.Source) {
	for _, e := range entries {
		if e.IsDir() {
			e.listings = src
		}
	}
}

// undecodable marks an error from decoding a description's own text, as
// distinct from an error resolving its base.
type undecodable struct{ err error }

func (u undecodable) Error() string { return u.err.Error() }
func (u undecodable) Unwrap() error { return u.err }

// resolveText resolves description text against src. Two or more sections
// over an external base resolve as c4 patch resolves them: the base, read
// from src and resolved in turn, then each section applied onto the state
// the ones before it made (ResolvePatchChain over the parsed sections).
// Anything else decodes as before and folds onto its base, if it has one.
func resolveText(data []byte, src store.Source, seen map[c4.ID]bool) (*Manifest, error) {
	if sections, err := DecodePatchChain(bytes.NewReader(data)); err == nil && len(sections) > 1 && !sections[0].BaseID.IsNil() {
		prior, err := resolveBlock(sections[0].BaseID, src, seen)
		if err != nil {
			return nil, err
		}
		chain := append([]*PatchSection{{Entries: prior.Entries, RangeData: prior.RangeData}}, withoutReference(sections)...)
		return resolvePatchChainChecked(chain, 0)
	}
	m, err := NewDecoder(bytes.NewReader(data)).Decode()
	if err != nil {
		return nil, undecodable{err}
	}
	if m.Base.IsNil() {
		return m, nil
	}
	return foldOntoBase(m, src, seen)
}

// foldOntoBase resolves m.Base and folds m on top of it.
func foldOntoBase(m *Manifest, src store.Source, seen map[c4.ID]bool) (*Manifest, error) {
	prior, err := resolveBlock(m.Base, src, seen)
	if err != nil {
		return nil, err
	}

	resolved, err := resolvePatchChainChecked([]*PatchSection{
		{Entries: prior.Entries},
		{Entries: m.Entries},
	}, 0)
	if err != nil {
		return nil, err
	}

	// The lists of the ranges the resolved state holds, from the prior
	// block or this one; a range this block removed takes its list with it.
	keepRangeData(resolved, prior.RangeData, m.RangeData)
	return resolved, nil
}

// DecodeResolved reads a description from r and resolves any external base
// reference against src in one step — the form consumers that already read
// the store should use. With a nil src it is Decode plus a loud failure on
// an unresolved base, never a silently truncated manifest; a base named by
// the empty content's C4 ID is the empty tree and needs no src.
func DecodeResolved(r io.Reader, src store.Source) (*Manifest, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	m, err := resolveText(data, src, map[c4.ID]bool{})
	var bad undecodable
	if errors.As(err, &bad) {
		return nil, bad.err
	}
	return m, err
}

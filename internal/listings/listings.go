// Package listings builds the folders a c4m carries by reference: a folder
// line with its C4 ID and no children listed under it. Its listing is
// content, found where its C4 ID is. Expand tries, in this order:
//
//  1. the destination: the folder already there, when the C4 ID derived
//     (Rederive) from what is observed under it is the line's. It is
//     already in the described state and needs no change;
//  2. the source (a store): the object under that C4 ID, used only when
//     its bytes hash to it;
//  3. otherwise the listing is missing content, named with its path.
//
// This is the one place core expands a listing, and the one place it
// derives a folder's C4 ID from its children. reconcile.Plan calls Expand,
// so every materialiser does, and so do c4 cat -r and c4 patch; whichever
// calls it, the same input gives the same answer.
package listings

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/internal/fragment"
	"github.com/Avalanche-io/c4/internal/listingform"
	"github.com/Avalanche-io/c4/store"
)

// emptyID is the C4 ID of an empty folder's listing (zero bytes): such a
// folder has no children to find and is complete as a line.
var emptyID = c4.Identify(bytes.NewReader(nil))

// Missing names a folder whose listing was found nowhere: its path as
// recorded (slash-separated, ending in "/"), its listing's C4 ID, and why.
// Err is the store's error when the store couldn't read the listing; it is
// nil when the listing is absent, there is no store, or the object does
// not parse as a listing. A caller that must not take an unreadable store
// for missing content tells the two apart by it.
type Missing struct {
	Path string
	ID   c4.ID
	Why  string
	Err  error
}

// NoStore is a Missing's Why when there was no store to read it from.
const NoStore = "no store configured"

// mismatchError is a source's answer to a C4 ID whose bytes do not hash to
// it: the object is damaged or altered, and it is never used.
type mismatchError struct{ ID c4.ID }

func (e mismatchError) Error() string {
	return fmt.Sprintf("store content for %s does not match its ID", e.ID)
}

// Dest returns what is observed in the destination under the folder at path
// (as recorded, ending in "/"): everything under it, its children at depth
// 0, or nil when there is no folder there. Expand derives the folder's C4
// ID from it; Dest only observes. A nil Dest observes nothing.
type Dest func(path string) *c4m.Manifest

// carriedByReference reports whether entry i of m is a folder carried by
// reference: a folder with a C4 ID other than the empty listing's, and no
// children listed under it.
func carriedByReference(m *c4m.Manifest, i int) bool {
	e := m.Entries[i]
	if !e.IsDir() || e.C4ID.IsNil() || e.C4ID == emptyID {
		return false
	}
	return i+1 >= len(m.Entries) || m.Entries[i+1].Depth <= e.Depth
}

// Expand returns m with every folder it carries by reference built from
// its listing, at any depth: from the destination (dest) when the folder
// there derives to the line's C4 ID, else from src, else it is returned as
// Missing and stays one line. A listing whose bytes do not hash to its C4
// ID is an error, before anything is parsed.
//
// A folded range's ID list is content too, kept as a listing is ("it is
// an error to drop the frame IDs in any context", the maintainer,
// 2026-11-13): every list m holds inline stays with its range, and a
// range whose list is held by reference has it read from src. With
// neither, the range stays one folded line; that is not an error here.
//
// A fragment (Base set) is refused (fragment.Whole): it describes no tree to expand.
func Expand(m *c4m.Manifest, src store.Source, dest Dest) (*c4m.Manifest, []Missing, error) {
	if err := fragment.Whole(m); err != nil {
		return nil, nil, err
	}
	out, missing, err := expand(m, "", src, dest)
	if err != nil {
		return nil, nil, err
	}
	if err := keepLists(out, m.RangeData, src); err != nil {
		return nil, nil, err
	}
	return out, missing, nil
}

func expand(m *c4m.Manifest, prefix string, src store.Source, dest Dest) (*c4m.Manifest, []Missing, error) {
	out := c4m.NewManifest()
	var missing []Missing
	var dirs []string // folder names by depth, for paths
	for i, e := range m.Entries {
		out.AddEntry(e)
		if e.Depth < len(dirs) {
			dirs = dirs[:e.Depth]
		}
		if !e.IsDir() {
			continue
		}
		path := prefix + strings.Join(dirs, "") + e.Name
		dirs = append(dirs, e.Name)
		if !carriedByReference(m, i) {
			continue
		}
		var sub *c4m.Manifest
		if dest != nil {
			sub = held(dest(path), e.C4ID)
		}
		if sub == nil {
			var miss Missing
			var err error
			sub, miss, err = fetch(src, e.C4ID, path)
			if err != nil {
				return nil, nil, err
			}
			if sub == nil {
				miss.Path, miss.ID = path, e.C4ID
				missing = append(missing, miss)
				continue
			}
			var more []Missing
			sub, more, err = expand(sub, path, src, dest)
			if err != nil {
				return nil, nil, err
			}
			missing = append(missing, more...)
		}
		for _, c := range sub.Entries {
			cp := *c
			cp.Depth += e.Depth + 1
			out.AddEntry(&cp)
		}
	}
	return out, missing, nil
}

// held returns observed, everything under a destination folder (its
// children at depth 0), with every folder in it re-derived, when the
// folder's own C4 ID derived from it is id; otherwise nil. A folder line the
// observation copied from elsewhere (a guide) is never trusted: each is
// derived from its children, deepest first.
func held(observed *c4m.Manifest, id c4.ID) *c4m.Manifest {
	if observed == nil || len(observed.Entries) == 0 {
		return nil
	}
	m := c4m.NewManifest()
	root := &c4m.Entry{Name: "./", Mode: os.ModeDir | 0o755}
	m.AddEntry(root)
	for _, e := range observed.Entries {
		cp := *e
		cp.Depth++
		m.AddEntry(&cp)
	}
	for _, sp := range Spans(m, func(int, Span) bool { return true }) {
		Rederive(m, sp)
	}
	if root.C4ID != id {
		return nil
	}
	sub := c4m.NewManifest()
	for _, e := range m.Entries[1:] {
		e.Depth--
		sub.AddEntry(e)
	}
	return sub
}

// Read returns the one-level listing of the folder at path whose C4 ID is
// id, read from src and checked as Expand checks it (listingform.Check).
// One that is absent, or couldn't be read, is nil with why (Missing, its
// Err set when it couldn't be read); an object that is not a listing is an
// error. It is fetch, for a caller that needs one folder's listing and not
// a whole tree's: c4 diff, comparing a folder one side carries by
// reference.
func Read(src store.Source, id c4.ID, path string) (*c4m.Manifest, Missing, error) {
	sub, miss, err := fetch(src, id, path)
	if sub == nil && err == nil {
		miss.Path, miss.ID = path, id
	}
	return sub, miss, err
}

// fetch reads a listing from src, checks it against id, and parses it.
// One that is absent or couldn't be read returns nil and why, with the
// store's error when it couldn't be read. An object that is not a listing
// (listingform.Check: a fragment, a nested c4m, one that does not parse)
// is an error naming the folder at path and its C4 ID, as the c4m
// package's chain resolver refuses it: through 1.0.27 any object that
// parsed was taken for the listing, so a folder whose C4 ID named a stored
// fragment was built from the fragment's own entries.
func fetch(src store.Source, id c4.ID, path string) (*c4m.Manifest, Missing, error) {
	if src == nil {
		return nil, Missing{Why: NoStore}, nil
	}
	data, err := read(src, id)
	if err != nil {
		if _, bad := err.(mismatchError); bad {
			return nil, Missing{}, err
		}
		// "Not in store" only when the store reports it absent. Through
		// 1.0.26 every failure read so, and since the store carries its
		// read errors (#235) an unreadable store was reported as missing
		// content.
		if errors.Is(err, fs.ErrNotExist) {
			return nil, Missing{Why: "not in store"}, nil
		}
		return nil, Missing{Why: "can't read it from the store: " + err.Error(), Err: err}, nil
	}
	if err := listingform.Check(data, id); err != nil {
		return nil, Missing{}, fmt.Errorf("the folder %s (C4 ID %s) %w", path, id, err)
	}
	sub, err := c4m.Unmarshal(data)
	if err != nil {
		return nil, Missing{}, fmt.Errorf("the folder %s (C4 ID %s) %w", path, id, listingform.NotParsed(err))
	}
	return sub, Missing{}, nil
}

// read returns the object src holds for id, refused unless its bytes hash
// to id.
func read(src store.Source, id c4.ID) ([]byte, error) {
	rc, err := src.Open(id)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		return nil, err
	}
	if c4.Identify(bytes.NewReader(data)) != id {
		return nil, mismatchError{id}
	}
	return data, nil
}

// keepLists sets m.RangeData to the ID list of each folded range m holds:
// the input's inline list, else the one src holds under the range's C4 ID.
// (A listing read by its C4 ID holds no list: the ID is its canonical
// one-level text's, which has no list lines.)
func keepLists(m *c4m.Manifest, inline map[c4.ID]string, src store.Source) error {
	m.RangeData = nil
	for _, e := range m.Entries {
		if !e.IsSequence || e.C4ID.IsNil() {
			continue
		}
		list, ok := inline[e.C4ID]
		if !ok && src != nil {
			data, err := read(src, e.C4ID)
			if _, bad := err.(mismatchError); bad {
				return err
			}
			if err == nil && len(data) > 0 && len(data)%90 == 0 {
				list, ok = string(data), true
			}
		}
		if !ok {
			continue
		}
		if m.RangeData == nil {
			m.RangeData = make(map[c4.ID]string)
		}
		m.RangeData[e.C4ID] = list
	}
	return nil
}

// Package listings builds the folders a c4m carries by reference: a folder
// line with its C4 ID and no children listed under it. Its listing is
// content, found where its C4 ID is: in the destination, when the folder
// there already derives to that C4 ID, or in a source, read and checked
// against the C4 ID. A listing found in neither is missing content.
//
// This is the one place core expands a listing. reconcile.Plan calls it,
// so every materialiser does, and so do c4 cat -r and c4 patch.
package listings

import (
	"bytes"
	"fmt"
	"io"
	"strings"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/store"
)

// EmptyID is the C4 ID of an empty folder's listing (zero bytes): such a
// folder has no children to find and is complete as a line.
var EmptyID = c4.Identify(bytes.NewReader(nil))

// Missing names a folder whose listing was found nowhere: its path as
// recorded (slash-separated, ending in "/"), its listing's C4 ID, and why.
type Missing struct {
	Path string
	ID   c4.ID
	Why  string
}

// MismatchError is a source's answer to a C4 ID whose bytes do not hash to
// it: the object is damaged or altered, and it is never used.
type MismatchError struct{ ID c4.ID }

func (e MismatchError) Error() string {
	return fmt.Sprintf("store content for %s does not match its ID", e.ID)
}

// Held looks in the destination for the folder at path (as recorded,
// ending in "/") with the given C4 ID. When the folder there derives to
// that C4 ID from what is under it, Held returns everything under it, its
// children at depth 0; otherwise nil. A nil Held finds nothing.
type Held func(path string, id c4.ID) *c4m.Manifest

// ByReference reports whether entry i of m is a folder carried by
// reference: a folder with a C4 ID other than the empty listing's, and no
// children listed under it.
func ByReference(m *c4m.Manifest, i int) bool {
	e := m.Entries[i]
	if !e.IsDir() || e.C4ID.IsNil() || e.C4ID == EmptyID {
		return false
	}
	return i+1 >= len(m.Entries) || m.Entries[i+1].Depth <= e.Depth
}

// Expand returns m with every folder it carries by reference built from
// its listing, at any depth: first from the destination (held), then from
// src. Each folder found nowhere is returned as Missing and stays one line.
// A listing whose bytes do not hash to its C4 ID is an error.
//
// A folded range's ID list is content too, kept as a listing is ("it is
// an error to drop the frame IDs in any context", the maintainer,
// 2026-11-13): every list m holds inline stays with its range, and a
// range whose list is held by reference has it read from src. With
// neither, the range stays one folded line; that is not an error here.
func Expand(m *c4m.Manifest, src store.Source, held Held) (*c4m.Manifest, []Missing, error) {
	out, missing, err := expand(m, "", src, held)
	if err != nil {
		return nil, nil, err
	}
	if err := keepLists(out, m.RangeData, src); err != nil {
		return nil, nil, err
	}
	return out, missing, nil
}

func expand(m *c4m.Manifest, prefix string, src store.Source, held Held) (*c4m.Manifest, []Missing, error) {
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
		if !ByReference(m, i) {
			continue
		}
		var sub *c4m.Manifest
		if held != nil {
			sub = held(path, e.C4ID)
		}
		if sub == nil {
			var why string
			var err error
			sub, why, err = fetch(src, e.C4ID)
			if err != nil {
				return nil, nil, err
			}
			if sub == nil {
				missing = append(missing, Missing{path, e.C4ID, why})
				continue
			}
			var more []Missing
			sub, more, err = expand(sub, path, src, held)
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

// fetch reads a listing from src, checks it against id, and parses it.
// One that is absent or does not parse returns nil and why.
func fetch(src store.Source, id c4.ID) (*c4m.Manifest, string, error) {
	if src == nil {
		return nil, "no store configured", nil
	}
	data, err := read(src, id)
	if err != nil {
		if _, bad := err.(MismatchError); bad {
			return nil, "", err
		}
		return nil, "not in store", nil
	}
	sub, err := c4m.Unmarshal(data)
	if err != nil || len(sub.Entries) == 0 {
		return nil, "does not parse as a listing", nil
	}
	return sub, "", nil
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
		return nil, MismatchError{id}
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
			if _, bad := err.(MismatchError); bad {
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

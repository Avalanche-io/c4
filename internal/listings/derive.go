package listings

import (
	"bytes"
	"sort"
	"strings"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/internal/fragment"
)

// Span is a folder's subtree in a manifest's entries: the folder at Start,
// its descendants up to End.
type Span struct{ Start, End int }

// Spans returns the span of every folder in m that want selects, deepest
// first, so each is derived from children already final.
// It panics with fragment.Whole's error on a fragment.
func Spans(m *c4m.Manifest, want func(i int, sp Span) bool) []Span {
	fragment.MustBeWhole(m)
	var spans []Span
	for i, e := range m.Entries {
		if !e.IsDir() {
			continue
		}
		end := i + 1
		for end < len(m.Entries) && m.Entries[end].Depth > e.Depth {
			end++
		}
		if sp := (Span{i, end}); want(i, sp) {
			spans = append(spans, sp)
		}
	}
	sort.SliceStable(spans, func(a, b int) bool {
		return m.Entries[spans[a].Start].Depth > m.Entries[spans[b].Start].Depth
	})
	return spans
}

// Rederive is core's one derivation of a folder's size and C4 ID from its
// listed children, which must already be final, as the scanner derives
// them (SPECIFICATION.md "Directory Sizes", "Computing Directory C4 IDs"):
// its size by PropagateMetadata over its subtree (the sum of its children's
// sizes plus its listing's byte length, null when a child's size is null),
// and its C4 ID that of its one-level listing (Record). Its timestamp is
// its own and is never touched ("Directory Timestamps"). c4's store pass,
// its normaliser and the destination match in Expand all call it.
func Rederive(m *c4m.Manifest, sp Span) {
	dir := m.Entries[sp.Start]
	dir.Size = -1
	c4m.PropagateMetadata(m.Entries[sp.Start:sp.End])
	_, dir.C4ID = Record(m, dir)
}

// Record returns a folder's one-level canonical listing from its direct
// children in manifest, and the listing's C4 ID, the folder's own. No
// children gives the empty listing and the empty-content ID.
// It panics with fragment.Whole's error on a fragment.
func Record(manifest *c4m.Manifest, dirEntry *c4m.Entry) (string, c4.ID) {
	fragment.MustBeWhole(manifest)
	children := manifest.Children(dirEntry)
	if len(children) == 0 {
		return "", c4.Identify(bytes.NewReader(nil))
	}

	sub := c4m.NewManifest()
	for _, child := range children {
		entryCopy := *child
		entryCopy.Depth = 0 // Direct children at root level
		sub.AddEntry(&entryCopy)
	}

	// Match how ComputeC4ID() works: canonicalize (derive sizes)
	// then produce canonical text.
	sub.Canonicalize()
	sub.SortEntries()
	canonical := sub.Canonical()
	if canonical == "" {
		return "", c4.ID{}
	}
	return canonical, c4.Identify(strings.NewReader(canonical))
}

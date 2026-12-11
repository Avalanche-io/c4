package main

import (
	"sort"

	"github.com/Avalanche-io/c4/c4m"
)

// dirSpan is a directory's subtree in a manifest's entries: the directory
// at start, its descendants up to end.
type dirSpan struct{ start, end int }

// directorySpans returns the span of every directory in m that want
// selects, deepest first, so each is derived from children already final.
func directorySpans(m *c4m.Manifest, want func(i int, sp dirSpan) bool) []dirSpan {
	var spans []dirSpan
	for i, e := range m.Entries {
		if !e.IsDir() {
			continue
		}
		end := i + 1
		for end < len(m.Entries) && m.Entries[end].Depth > e.Depth {
			end++
		}
		if sp := (dirSpan{i, end}); want(i, sp) {
			spans = append(spans, sp)
		}
	}
	sort.SliceStable(spans, func(a, b int) bool {
		return m.Entries[spans[a].start].Depth > m.Entries[spans[b].start].Depth
	})
	return spans
}

// rederiveDirectory is this line's one derivation of a directory's size
// and C4 ID from its listed children, which must already be final, as the
// scanner derives them (SPECIFICATION.md "Directory Sizes", "Computing
// Directory C4 IDs"): its size by PropagateMetadata over its subtree (the
// sum of its children's sizes plus its listing's byte length, null when a
// child's size is null), and its C4 ID that of its one-level listing
// (directoryRecord). Its timestamp is its own and is never touched
// ("Directory Timestamps"). The store pass and the normaliser both call it.
func rederiveDirectory(m *c4m.Manifest, sp dirSpan) {
	dir := m.Entries[sp.start]
	dir.Size = -1
	c4m.PropagateMetadata(m.Entries[sp.start:sp.end])
	_, dir.C4ID = directoryRecord(m, dir)
}

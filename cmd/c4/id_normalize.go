package main

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/internal/listings"
)

// A dirChange is a stated, non-null directory value the normaliser
// replaced with the one its listed children determine.
type dirChange struct {
	path, field, old, new string
}

// normaliseManifest is the tree walk `c4 id FILE.c4m` does: every
// directory whose children are listed is re-derived by listings.Rederive,
// deepest first, so a null size or C4 ID its children determine is
// filled and a stale size or ID is corrected. A directory's timestamp is
// never derived from its contents (the maintainer, 2026-11-24: "the mod
// time should NEVER be based on contents, that has bad side effects."): a
// stated one is kept (SPECIFICATION.md "Directory Timestamps"), and a null
// one stays null.
// A directory listed without children keeps its stated values. A stated
// size whose children cannot support one (a child with a null size) is
// re-derived to null, as the maintainer ruled on 2026-11-03, and reported
// like any other replaced value. A directory with a null-ID child keeps
// its stated C4 ID, as `c4 id FILE.c4m` always has: that case is not
// ruled. It returns each stated value it replaced, in entry order; filled
// nulls are not changes.
func normaliseManifest(m *c4m.Manifest) []dirChange {
	spans := listings.Spans(m, func(_ int, sp listings.Span) bool { return sp.End > sp.Start+1 })
	if len(spans) == 0 {
		return nil
	}
	paths := make(map[*c4m.Entry]string, len(m.Entries))
	for p, e := range c4m.EntryPaths(m.Entries) {
		paths[e] = p
	}
	type found struct {
		at int
		c  dirChange
	}
	var all []found
	for _, sp := range spans {
		dir := m.Entries[sp.Start]
		stated := *dir
		listings.Rederive(m, sp)
		if hasNullIDChild(m, dir) {
			dir.C4ID = stated.C4ID
		}
		p := paths[dir]
		if stated.Size >= 0 && dir.Size != stated.Size {
			all = append(all, found{sp.Start, dirChange{p, "size", sizeText(stated.Size), sizeText(dir.Size)}})
		}
		if !stated.C4ID.IsNil() && dir.C4ID != stated.C4ID {
			all = append(all, found{sp.Start, dirChange{p, "id", stated.C4ID.String(), idText(dir)}})
		}
	}
	sort.SliceStable(all, func(a, b int) bool { return all[a].at < all[b].at })
	changes := make([]dirChange, len(all))
	for i, f := range all {
		changes[i] = f.c
	}
	return changes
}

func hasNullIDChild(m *c4m.Manifest, dir *c4m.Entry) bool {
	for _, c := range m.Children(dir) {
		if c.C4ID.IsNil() {
			return true
		}
	}
	return false
}

func sizeText(n int64) string {
	if n < 0 {
		return "-"
	}
	return fmt.Sprint(n)
}

func idText(e *c4m.Entry) string {
	if e.C4ID.IsNil() {
		return "-"
	}
	return e.C4ID.String()
}

// reportNormalized narrates, on stderr, every stated non-null directory
// value the normaliser replaced: one line per directory. Stdout stays
// data. A stale value is never kept, and never replaced silently.
func reportNormalized(source string, changes []dirChange) {
	byPath := make(map[string][]string)
	var order []string
	for _, c := range changes {
		if _, seen := byPath[c.path]; !seen {
			order = append(order, c.path)
		}
		byPath[c.path] = append(byPath[c.path], fmt.Sprintf("%s %s -> %s", c.field, c.old, c.new))
	}
	for _, p := range order {
		fmt.Fprintf(os.Stderr, "normalized: %s: %s: %s\n", source, p, strings.Join(byPath[p], ", "))
	}
}

package main

import (
	"bytes"
	"fmt"
	"os"
	"strings"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/internal/listings"
	"github.com/Avalanche-io/c4/store"
)

// logResolve and logApply are the chain operations log applies to build
// each layer, variables so log_perf_test.go can count the sections each
// layer applies: one patch over the previous layer, never the chain from
// scratch.
var (
	logResolve = c4m.ResolvePatchChain
	logApply   = c4m.ApplyPatch
)

func runLog(args []string) {
	if len(args) < 1 {
		fmt.Fprintf(os.Stderr, "Usage: c4 log <file.c4m>...\n")
		fmt.Fprintf(os.Stderr, "\nList patches in a c4m chain.\n")
		os.Exit(1)
	}

	// Collect all sections across all files.
	var allSections []*c4m.PatchSection

	for _, path := range args {
		data, err := os.ReadFile(path)
		if err != nil {
			fatalf("Error reading %s: %v", path, err)
		}
		sections, err := c4m.DecodePatchChain(bytes.NewReader(data))
		if err != nil {
			fatalf("Error decoding %s: %v", path, err)
		}
		allSections = append(allSections, sections...)
	}

	if len(allSections) == 0 {
		fmt.Fprintf(os.Stderr, "No patches found.\n")
		return
	}

	// A first line naming a base: every layer is a state over that base,
	// read from the store as c4 patch reads it (backfillBase), or the log
	// refuses, naming it. It is listed as layer 0, so the file's sections
	// keep the numbers patch -n and split use. Through 1.0.26 log showed
	// the file's first section as the base and every layer without it.
	first := 1
	var src store.Source
	if backfilled := backfillBase(allSections); len(backfilled) > len(allSections) {
		allSections = backfilled
		first = 0
		src = storeOrUnopened()
	}

	// Display each section with summary stats. The chain resolves
	// incrementally — each section's state is the previous state plus
	// one patch — so a long history costs one apply per section, not a
	// from-scratch resolution per section.
	var prev *c4m.Manifest
	var prevID c4.ID
	for i, sec := range allSections {
		var current *c4m.Manifest
		if i == 0 {
			current = logResolve(allSections[:1], 1)
		} else {
			// A section made for another state: the rows above are the
			// chain's good part (c4 split at the last of them keeps it).
			if !sec.BaseID.IsNil() && sec.BaseID != prevID {
				fatalf("Error: section %d: %v: it names %s; the sections before it make %s",
					i+first, c4m.ErrPatchIDMismatch, sec.BaseID, prevID)
			}
			patch := &c4m.Manifest{Version: "1.0", Entries: sec.Entries}
			fatalOnInvalidEntry(fmt.Sprintf("Error resolving patch %d", i+1), func() { current = logApply(prev, patch) })
		}
		id := current.ComputeC4ID()

		if i == 0 {
			// Base manifest.
			label := "(base)"
			if first == 0 {
				label = "(external base)"
			}
			files, dirs := countEntriesBy(sec.Entries)
			// A folder given as one line is counted by what it holds: its
			// listing is read from the store, and only one that can't be is
			// noted. Through 1.0.28 none was counted, and nothing said so.
			note := ""
			if byReferenceCount(current) > 0 {
				whole, missing := expandListings(current, storeOrUnopened(), nil)
				files, dirs = countEntriesBy(whole.Entries)
				if n := len(missing); n > 0 {
					note = fmt.Sprintf(" (not counting what %s, not local, would add)", pluralize(n, "folder listing"))
				}
			}
			fmt.Printf("%d  %s  %s  %d files, %d dirs%s\n", i+first, id, label, files, dirs, note)
		} else {
			// Patch: show add/remove/modify counts.
			added, removed, modified := layerStats(prev, current, src)
			fmt.Printf("%d  %s  +%d -%d ~%d\n", i+first, id, added, removed, modified)
		}

		prev = current
		prevID = id
	}
}

func countEntriesBy(entries []*c4m.Entry) (files, dirs int) {
	for _, e := range entries {
		if e.IsDir() {
			dirs++
		} else {
			files++
		}
	}
	return
}

// layerStats counts what one layer changed. A folder the layer before
// carries by reference (a stored base's folder: its line, no children
// listed) that this layer lists children under is a folder the section
// changed something in; both sides of it are built out from its listing
// in the store (listings.Expand), so its unchanged children are neither
// counted as added nor missed as removed. Through 1.0.27 the section's
// children were the folder's whole content, and the count compared the
// folder's line with them.
func layerStats(old, new *c4m.Manifest, src store.Source) (added, removed, modified int) {
	oldMap := make(map[string]*c4m.Entry)
	buildEntryMap(old, oldMap)

	newMap := make(map[string]*c4m.Entry)
	buildEntryMap(new, newMap)

	if src != nil {
		listed := make(map[string]bool)
		for p := range newMap {
			listed[parentPath(p)] = true
		}
		for _, dir := range byRefPaths(old) {
			if !listed[dir] {
				continue
			}
			buildOut(oldMap, dir, subtreeAt(old, dir), src)
			buildOut(newMap, dir, subtreeAt(new, dir), src)
		}
	}
	return diffStats(oldMap, newMap)
}

// byRefPaths returns the path of every folder m carries by reference.
func byRefPaths(m *c4m.Manifest) []string {
	var dirs []string
	var stack []string
	for i, e := range m.Entries {
		if e.Depth < len(stack) {
			stack = stack[:e.Depth]
		}
		if !e.IsDir() {
			continue
		}
		p := joinStack(stack, e.Depth) + e.Name
		stack = append(stack, e.Name)
		listed := i+1 < len(m.Entries) && m.Entries[i+1].Depth > e.Depth
		if !listed && !e.C4ID.IsNil() && e.C4ID != emptyListing {
			dirs = append(dirs, p)
		}
	}
	return dirs
}

// emptyListing is the C4 ID of an empty folder's listing (no bytes).
var emptyListing = c4.Identify(bytes.NewReader(nil))

// subtreeAt returns the folder at path dir in m and everything listed
// under it, as a manifest with the folder at depth 0.
func subtreeAt(m *c4m.Manifest, dir string) *c4m.Manifest {
	out := c4m.NewManifest()
	at := -1
	for _, e := range m.Entries {
		if at >= 0 {
			if e.Depth <= at {
				break
			}
			cp := *e
			cp.Depth -= at
			out.AddEntry(&cp)
			continue
		}
		if e.IsDir() && m.EntryPath(e) == dir {
			at = e.Depth
			cp := *e
			cp.Depth = 0
			out.AddEntry(&cp)
		}
	}
	return out
}

// buildOut replaces everything a path map holds under dir with sub built
// out from the store: every folder in it carried by reference expanded
// from its listing, at any depth. A listing the store lacks leaves that
// folder one line.
func buildOut(m map[string]*c4m.Entry, dir string, sub *c4m.Manifest, src store.Source) {
	full, _, err := listings.Expand(sub, src, nil)
	if err != nil {
		return
	}
	for p := range m {
		if strings.HasPrefix(p, dir) {
			delete(m, p)
		}
	}
	parent := parentPath(dir)
	built := make(map[string]*c4m.Entry)
	buildEntryMap(full, built)
	for p, e := range built {
		m[parent+p] = e
	}
}

func diffStats(oldMap, newMap map[string]*c4m.Entry) (added, removed, modified int) {
	for path, ne := range newMap {
		oe, exists := oldMap[path]
		if !exists {
			added++
		} else if ne.C4ID != oe.C4ID {
			modified++
		}
	}

	for path := range oldMap {
		if _, exists := newMap[path]; !exists {
			removed++
		}
	}

	return
}

func buildEntryMap(m *c4m.Manifest, out map[string]*c4m.Entry) {
	var dirStack []string
	for _, entry := range m.Entries {
		if entry.Depth < len(dirStack) {
			dirStack = dirStack[:entry.Depth]
		}
		if entry.IsDir() {
			for len(dirStack) <= entry.Depth {
				dirStack = append(dirStack, "")
			}
			dirStack[entry.Depth] = entry.Name
		}
		path := ""
		if len(dirStack) > 0 && entry.Depth <= len(dirStack) {
			path = fmt.Sprintf("%s%s", joinStack(dirStack, entry.Depth), entry.Name)
		} else {
			path = entry.Name
		}
		out[path] = entry
	}
}

func joinStack(stack []string, depth int) string {
	if depth > len(stack) {
		depth = len(stack)
	}
	result := ""
	for i := 0; i < depth; i++ {
		result += stack[i]
	}
	return result
}

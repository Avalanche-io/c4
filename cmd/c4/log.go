package main

import (
	"bytes"
	"fmt"
	"os"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/c4m"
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
	if backfilled := backfillBase(allSections); len(backfilled) > len(allSections) {
		allSections = backfilled
		first = 0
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
			fmt.Printf("%d  %s  %s  %d files, %d dirs\n", i+first, id, label, files, dirs)
		} else {
			// Patch: show add/remove/modify counts.
			added, removed, modified := diffStats(prev, current)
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

func diffStats(old, new *c4m.Manifest) (added, removed, modified int) {
	oldMap := make(map[string]*c4m.Entry)
	buildEntryMap(old, oldMap)

	newMap := make(map[string]*c4m.Entry)
	buildEntryMap(new, newMap)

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

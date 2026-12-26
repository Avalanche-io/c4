package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/internal/listings"
	"github.com/Avalanche-io/c4/scan"
)

func runIntersect(args []string) {
	if len(args) == 0 {
		intersectUsage()
		os.Exit(1)
	}

	switch args[0] {
	case "id":
		runIntersectID(args[1:])
	case "path":
		runIntersectPath(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "c4 intersect: unknown subcommand %q\n", args[0])
		intersectUsage()
		os.Exit(1)
	}
}

func intersectUsage() {
	fmt.Fprintf(os.Stderr, `c4 intersect — find common entries between c4m files

Usage:
  c4 intersect id <a> <b>      Match by C4 ID (content identity)
  c4 intersect path <a> <b>    Match by full path

Both arguments can be c4m files or directories.
Output is the c4m of the filesystem holding exactly the matched entries,
as the second argument has them: every folder above a match is present,
with that argument's mode, and its size and C4 ID derived from what the
output holds. A folder unchanged from an input keeps that time; every
folder the operation makes or changes has the time of the run. No time is
derived from contents. For path, the first argument names a file, link
or range, or a folder with nothing under it, which is kept as an empty
folder (size 0); name a folder's paths to take its contents.
`)
}

func runIntersectID(args []string) {
	fs := newFlags("intersect id")
	modeFlag := fs.stringFlag("mode", 'm', "f", "Scan mode for directories: s/m/f")
	fs.parse(args)

	if len(fs.args) != 2 {
		fmt.Fprintf(os.Stderr, "Usage: c4 intersect id <a> <b>\n")
		os.Exit(1)
	}

	mode, err := scan.ParseScanMode(*modeFlag)
	if err != nil {
		fatalf("Error: %v", err)
	}

	aManifest := resolveManifestOrDir(fs.args[0], mode)
	bManifest := resolveManifestOrDir(fs.args[1], mode)

	// A file anywhere in one side can match a file anywhere in the other,
	// so both are needed whole. Through 1.0.28 the files of a folder
	// carried by reference matched nothing, exit 0, with nothing said.
	src := &lazyStore{}
	aManifest = wholeForIntersect(fs.args[0], aManifest, src)
	bManifest = wholeForIntersect(fs.args[1], bManifest, src)

	// Build set of C4 IDs from manifest A.
	idSet := make(map[c4.ID]bool)
	for _, e := range aManifest.Entries {
		if e.C4ID.IsNil() || e.IsDir() {
			continue
		}
		idSet[e.C4ID] = true
	}

	// Keep every file of B whose C4 ID is in the set.
	keep := make(map[string]bool)
	for path, e := range c4m.EntryPaths(bManifest.Entries) {
		if !e.IsDir() && idSet[e.C4ID] {
			keep[path] = true
		}
	}

	if err := c4m.NewEncoder(os.Stdout).Encode(intersection(aManifest, bManifest, keep)); err != nil {
		fatalf("Error writing output: %v", err)
	}
}

func runIntersectPath(args []string) {
	fs := newFlags("intersect path")
	modeFlag := fs.stringFlag("mode", 'm', "f", "Scan mode for directories: s/m/f")
	fs.parse(args)

	if len(fs.args) != 2 {
		fmt.Fprintf(os.Stderr, "Usage: c4 intersect path <a> <b>\n")
		os.Exit(1)
	}

	mode, err := scan.ParseScanMode(*modeFlag)
	if err != nil {
		fatalf("Error: %v", err)
	}

	aManifest := resolveManifestOrDir(fs.args[0], mode)
	bManifest := resolveManifestOrDir(fs.args[1], mode)

	// What a folder the first argument carries by reference holds is what
	// it names there, so its listing is needed; the second's is needed
	// where the first names something in it. Through 1.0.28 the first's
	// came out as an empty folder, and what was named in the second's was
	// not found, both exit 0, with nothing said.
	aManifest, bManifest = readListings(aManifest, bManifest, func(sd side) bool {
		return !sd.second || carriedByReference(sd.otherM, sd.other) || len(sd.otherM.Children(sd.other)) > 0
	})

	if err := c4m.NewEncoder(os.Stdout).Encode(intersection(aManifest, bManifest, namedIn(aManifest, bManifest))); err != nil {
		fatalf("Error writing output: %v", err)
	}
}

// wholeForIntersect returns m, read from arg, with every folder it carries
// by reference built from its listing in the store, or refuses, naming each
// one that couldn't be read, with nothing on stdout.
func wholeForIntersect(arg string, m *c4m.Manifest, src *lazyStore) *c4m.Manifest {
	if byReferenceCount(m) == 0 {
		return m
	}
	whole, missing, err := listings.Expand(m, src, nil)
	if err != nil {
		fatalf("Error: %s: %v", arg, err)
	}
	if len(missing) > 0 {
		what := arg
		if arg == "-" {
			what = "the c4m on stdin"
		}
		refuseIncomplete(what, missing)
	}
	return whole
}

// namedIn is the set of b's paths a names (namedPaths), and every path of
// b at or under a folder the two have by one C4 ID, the empty folder's
// aside: an intersection by path keeps such a folder as b states it,
// whichever side carries it by reference, and reads nothing for it.
func namedIn(a, b *c4m.Manifest) map[string]bool {
	named := namedPaths(a)
	aPaths, bPaths := c4m.EntryPaths(a.Entries), c4m.EntryPaths(b.Entries)
	same := make(map[string]bool)
	for p, e := range bPaths {
		o := aPaths[p]
		if o != nil && e.IsDir() && o.IsDir() && !e.C4ID.IsNil() && e.C4ID != emptyListing && e.C4ID == o.C4ID {
			same[p] = true
		}
	}
	if len(same) == 0 {
		return named
	}
	for p := range bPaths {
		for q := p; q != ""; q = parentPath(q) {
			if same[q] {
				named[p] = true
				break
			}
		}
	}
	return named
}

// namedPaths is the set of paths a names: each file, link or range it
// lists, and each folder it lists with nothing under it.
func namedPaths(a *c4m.Manifest) map[string]bool {
	paths := c4m.EntryPaths(a.Entries)
	hasChild := make(map[string]bool, len(paths))
	for p := range paths {
		if parent := parentPath(p); parent != "" {
			hasChild[parent] = true
		}
	}
	named := make(map[string]bool, len(paths))
	for p, e := range paths {
		if !e.IsDir() || !hasChild[p] {
			named[p] = true
		}
	}
	return named
}

// intersection is the c4m of the filesystem holding exactly the entries
// of b at the paths keep names, which both intersect verbs build: every
// kept entry and every folder above one, each b's line for it. A file or
// other entry keeps its line as b states it, nulls included. A folder's
// mode is b's; its size and C4 ID are derived from what the result holds,
// by listings.Rederive, never copied from b, and its time is
// folderTime's: an unchanged folder's own, or the operation's. No time is
// derived from contents (the maintainer, 2026-11-24: "the mod time should
// NEVER be based on contents, that has bad side effects."). A kept folder
// is kept as a folder, not with b's contents: one with nothing kept in it
// is an empty folder, size 0 with the empty listing's C4 ID. A path b
// lacks is not in the result, a folded range is kept only when named
// whole, with its ID list, and keeping nothing gives the empty c4m.
//
// A kept folder that b carries by reference, and that is one folder with
// a's by C4 ID, is b's line, whole.
func intersection(a, b *c4m.Manifest, keep map[string]bool) *c4m.Manifest {
	present := make(map[string]bool)
	for p := range c4m.EntryPaths(b.Entries) {
		if !keep[p] {
			continue
		}
		for q := p; q != "" && !present[q]; q = parentPath(q) {
			present[q] = true
		}
	}
	result := c4m.NewManifest()
	if len(present) == 0 {
		return result
	}
	now := intersectNow().UTC().Truncate(time.Second) // once per run
	aPaths := c4m.EntryPaths(a.Entries)
	from := make(map[*c4m.Entry][2]*c4m.Entry) // each result folder's line in b, then in a
	stack := make([]string, 0, 8)
	for _, e := range b.Entries {
		for len(stack) > e.Depth {
			stack = stack[:len(stack)-1]
		}
		p := strings.Join(stack, "") + e.Name
		if e.IsDir() {
			stack = append(stack, e.Name)
		}
		if !present[p] {
			continue
		}
		clone := *e
		if clone.IsDir() {
			from[&clone] = [2]*c4m.Entry{e, aPaths[p]}
		}
		result.AddEntry(&clone)
		if list, ok := b.RangeData[e.C4ID]; ok && e.IsSequence {
			if result.RangeData == nil {
				result.RangeData = make(map[c4.ID]string)
			}
			result.RangeData[e.C4ID] = list
		}
	}
	// Every folder, empty ones included, is derived from what the result
	// holds, deepest first, so each listing is read with its children's
	// final lines. In an intersection every folder lists all it holds (but
	// one kept as b's line, by reference), so its C4 ID is that of its listing,
	// stated before Rederive derives the size: a folder left with nothing
	// is size 0 with the empty listing's C4 ID. Rederive alone keeps a
	// childless folder's stated size, as it must for a folder carried by
	// reference elsewhere. A folder's own time is set once its C4 ID is
	// known; it does not enter its own ID or size, only its parent's.
	for _, sp := range listings.Spans(result, func(int, listings.Span) bool { return true }) {
		dir := result.Entries[sp.Start]
		if in := from[dir]; carriedByReference(b, in[0]) && in[1] != nil && in[1].C4ID == in[0].C4ID {
			continue // one folder with a's, kept as b's line
		}
		_, dir.C4ID = listings.Record(result, dir)
		listings.Rederive(result, sp)
		in := from[dir]
		dir.Timestamp = folderTime(dir.C4ID, now, in[0], in[1])
	}
	return result
}

// intersectNow is the clock an intersection reads, once per run, for the
// time of the folders it makes or changes. Tests set it (testhooks.go).
var intersectNow = time.Now

// folderTime is the time of a folder in an operation's output. A folder
// whose C4 ID equals the same folder's in an input is that folder,
// unchanged, and keeps that input's stated time, the inputs taken in the
// order given. Any other folder was made or changed by the operation and
// takes madeFolderTime. (The maintainer, 2026-11-24: "now is the mod time
// of a c4m being created now unless the specific item in question has a
// known other value". An unchanged folder is an item with a known other
// value: its stated time, a null one included.)
func folderTime(id c4.ID, now time.Time, inputs ...*c4m.Entry) time.Time {
	for _, in := range inputs {
		if in != nil && in.IsDir() && in.C4ID == id {
			return in.Timestamp
		}
	}
	return madeFolderTime(now)
}

// madeFolderTime is the one place that decides the time of a folder an
// operation makes or changes: the operation's time (the maintainer,
// 2026-11-24: "now is the mod time of a c4m being created now unless the
// specific item in question has a known other value"). The same operation
// run at two times gives two C4 IDs, which that ruling accepts.
func madeFolderTime(now time.Time) time.Time { return now }

// parentPath is the full path of p's parent folder ("a/b/" for "a/b/c"
// and for "a/b/c/"), or "" at the root.
func parentPath(p string) string {
	i := strings.LastIndex(strings.TrimSuffix(p, "/"), "/")
	if i < 0 {
		return ""
	}
	return p[:i+1]
}

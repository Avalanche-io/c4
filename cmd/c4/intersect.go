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

	enc := c4m.NewEncoder(os.Stdout)
	enc.Encode(intersection(aManifest, bManifest, keep))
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

	enc := c4m.NewEncoder(os.Stdout)
	enc.Encode(intersection(aManifest, bManifest, namedPaths(aManifest)))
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
	// final lines. A folder's own time is set once its C4 ID is known; it
	// does not enter its own ID or size, only its parent's.
	for _, sp := range listings.Spans(result, func(int, listings.Span) bool { return true }) {
		dir := result.Entries[sp.Start]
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
// known other value". Keeping an unchanged folder's time is the reading
// put to him with the change.)
func folderTime(id c4.ID, now time.Time, inputs ...*c4m.Entry) time.Time {
	for _, in := range inputs {
		if in != nil && in.IsDir() && in.C4ID == id {
			return in.Timestamp
		}
	}
	return madeFolderTime(now)
}

// madeFolderTime is the one place that decides the time of a folder an
// operation makes or changes: the operation's time. The maintainer is
// weighing it against idempotence ("Another argument is to prefer
// idempotency, and we break that whenever we introduce `now`."), so a
// null alternative, folderTimeNull, is built beside it for measurement;
// test builds select it with C4_TEST_FOLDER_TIME=null (testhooks.go).
var madeFolderTime = folderTimeOfOperation

// folderTimeOfOperation, the default: the operation's time.
func folderTimeOfOperation(now time.Time) time.Time { return now }

// folderTimeNull, measured only: null.
func folderTimeNull(time.Time) time.Time { return c4m.NullTimestamp() }

// parentPath is the full path of p's parent folder ("a/b/" for "a/b/c"
// and for "a/b/c/"), or "" at the root.
func parentPath(p string) string {
	i := strings.LastIndex(strings.TrimSuffix(p, "/"), "/")
	if i < 0 {
		return ""
	}
	return p[:i+1]
}

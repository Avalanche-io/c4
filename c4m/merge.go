package c4m

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/internal/opclock"
)

// Conflict describes a single entry where both local and remote made
// incompatible changes relative to the base.
type Conflict struct {
	Path        string // Full path (e.g., "footage/shot01.mov")
	LocalEntry  *Entry
	RemoteEntry *Entry
}

// Merge performs a three-way merge of c4m manifests.
//
// base is the common ancestor (the state at last successful sync).
// local and remote are the current states of each side.
//
// Returns a merged manifest containing all auto-merged changes. When
// both sides modify the same entry differently, the newer version (by
// timestamp) keeps the original name and the other is preserved as
// "{name}.conflict". Both versions are in the merged manifest so
// neither side loses data. The returned conflicts list identifies
// which paths had genuine conflicts.
//
// A file p on one side and a folder p/ on the other (a kind clash) is a
// conflict on p too, but it is reported with both entries kept as they
// are, not renamed: the merged manifest then names both p and p/, which no
// folder can hold, so a caller must resolve every conflict before using
// it. c4 merge prints the conflicts and writes nothing.
//
// A folder carried by reference (its line and C4 ID, nothing listed under
// it) is merged as it stands where the answer doesn't depend on what it
// holds. Where it does, Merge refuses with an error wrapping
// ErrUnresolvedBase that names the folder: Merge reads no store. Give it
// descriptions that list the folder (c4 cat -r). Through 1.0.28 such a
// folder was taken for an empty one and its files were left out.
//
// If base is nil, local is used as the base (first sync).
func Merge(base, local, remote *Manifest) (*Manifest, []Conflict, error) {
	for _, m := range []*Manifest{base, local, remote} {
		if err := fragmentOf(m); err != nil {
			return nil, nil, err
		}
	}
	if base == nil {
		base = NewManifest()
	}

	baseMap := EntryPaths(base.Entries)
	localMap := EntryPaths(local.Entries)
	remoteMap := EntryPaths(remote.Entries)

	if err := unseenInMerge(base, local, remote, baseMap, localMap, remoteMap); err != nil {
		return nil, nil, err
	}

	// Collect all unique paths.
	allSet := make(map[string]struct{})
	for p := range baseMap {
		allSet[p] = struct{}{}
	}
	for p := range localMap {
		allSet[p] = struct{}{}
	}
	for p := range remoteMap {
		allSet[p] = struct{}{}
	}
	paths := make([]string, 0, len(allSet))
	for p := range allSet {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	// merged holds full-path → entry for the result.
	merged := make(map[string]*Entry, len(paths))
	var conflicts []Conflict

	for _, p := range paths {
		b := baseMap[p]
		l := localMap[p]
		r := remoteMap[p]

		switch {
		// --- Only one side has it ---
		case b == nil && l != nil && r == nil:
			merged[p] = cloneEntry(l)
		case b == nil && l == nil && r != nil:
			merged[p] = cloneEntry(r)

		// --- Both added ---
		case b == nil && l != nil && r != nil:
			if mergeEqual(l, r) {
				merged[p] = cloneEntry(l)
			} else {
				addConflict(merged, &conflicts, p, l, r)
			}

		// --- All three exist ---
		case b != nil && l != nil && r != nil:
			lChanged := !mergeEqual(b, l)
			rChanged := !mergeEqual(b, r)
			switch {
			case !lChanged && !rChanged:
				merged[p] = cloneEntry(b)
			case lChanged && !rChanged:
				merged[p] = cloneEntry(l)
			case !lChanged && rChanged:
				merged[p] = cloneEntry(r)
			default:
				if mergeEqual(l, r) {
					merged[p] = cloneEntry(l) // converged
				} else {
					addConflict(merged, &conflicts, p, l, r)
				}
			}

		// --- Remote deleted ---
		case b != nil && l != nil && r == nil:
			if mergeEqual(b, l) {
				// Unchanged locally, remote deleted → delete
			} else {
				// Local modified after remote deleted → conflict
				addConflict(merged, &conflicts, p, l, nil)
			}

		// --- Local deleted ---
		case b != nil && l == nil && r != nil:
			if mergeEqual(b, r) {
				// Unchanged remotely, local deleted → delete
			} else {
				// Remote modified after local deleted → conflict
				addConflict(merged, &conflicts, p, nil, r)
			}

		// --- Both deleted ---
		case b != nil && l == nil && r == nil:
			// Agreement: both deleted.
		}
	}

	// A file and a folder of one name, one from each side, are a conflict
	// too. Their paths differ by the folder's trailing slash, so the
	// per-path switch above never compares them; through 1.0.26 nothing was
	// reported and the result named both, which no folder can hold.
	reportKindClashes(merged, &conflicts, localMap, remoteMap)

	// Ensure parent directories exist for all entries in the merged set.
	ensureDirs(merged)

	result := rebuildManifest(merged)
	deriveMergedDirs(result, merged, localMap, remoteMap, baseMap)
	// The ID lists of the ranges the result holds, from whichever input
	// carried them. rebuildManifest works from entries only; through
	// 2026-11-13 the lists were dropped here.
	keepRangeData(result, base.RangeData, local.RangeData, remote.RangeData)
	return result, conflicts, nil
}

// unseenInMerge returns the refusal of a merge whose answer depends on what
// a folder carried by reference holds, naming the first such folder, or nil.
func unseenInMerge(base, local, remote *Manifest, baseMap, localMap, remoteMap map[string]*Entry) error {
	var unseen []string
	for _, m := range []map[string]*Entry{baseMap, localMap, remoteMap} {
		for p, e := range m {
			if e.IsDir() && needsListing(base, local, remote, baseMap[p], localMap[p], remoteMap[p]) {
				unseen = append(unseen, p)
			}
		}
	}
	if len(unseen) == 0 {
		return nil
	}
	sort.Strings(unseen)
	return fmt.Errorf("%w: the folder %s is carried by reference: what it holds is needed to merge it; describe it in full (c4 cat -r), or let c4 merge read it from the store",
		ErrUnresolvedBase, unseen[0])
}

// needsListing reports whether merging one folder, given its line in each
// input (nil where an input lacks it), needs the listing of one that is
// carried by reference. It does not where:
//   - only one side has the folder and the base doesn't: its line is kept;
//   - every input that has it has the same folder, by C4 ID, and either both
//     sides have it, or each that has it carries it by reference;
//   - the base and one side carry the same folder by reference and the
//     other side lists it: that side's folder is the result, whole.
func needsListing(base, local, remote *Manifest, b, l, r *Entry) bool {
	refs, listed, same := 0, 0, true
	var id c4.ID
	for _, in := range []struct {
		m *Manifest
		e *Entry
	}{{base, b}, {local, l}, {remote, r}} {
		if in.e == nil {
			continue
		}
		if refs+listed > 0 && in.e.C4ID != id {
			same = false
		}
		id = in.e.C4ID
		if carriedByRef(in.m, in.e) {
			refs++
		} else {
			listed++
		}
	}
	switch {
	case refs == 0, refs+listed == 1 && b == nil:
		return false
	case same:
		return (l == nil || r == nil) && listed > 0
	case b != nil && l != nil && r != nil && carriedByRef(base, b):
		return !(b.C4ID == l.C4ID && carriedByRef(local, l) && !carriedByRef(remote, r) ||
			b.C4ID == r.C4ID && carriedByRef(remote, r) && !carriedByRef(local, l))
	}
	return true
}

// addConflict adds both versions to the merged map and records the conflict.
// The version with the newer timestamp keeps the original name; the other
// gets a ".conflict" suffix. If one side is nil (delete-vs-modify), only
// the surviving version is included.
func addConflict(merged map[string]*Entry, conflicts *[]Conflict, path string, local, remote *Entry) {
	*conflicts = append(*conflicts, Conflict{
		Path:        path,
		LocalEntry:  local,
		RemoteEntry: remote,
	})

	if local == nil {
		merged[path] = cloneEntry(remote)
		return
	}
	if remote == nil {
		merged[path] = cloneEntry(local)
		return
	}

	// LWW: newer timestamp keeps the original name.
	winner, loser := local, remote
	if remote.Timestamp.After(local.Timestamp) {
		winner, loser = remote, local
	}

	merged[path] = cloneEntry(winner)

	// Preserve the losing version with a .conflict suffix.
	conflictPath := conflictName(path)
	merged[conflictPath] = cloneEntry(loser)
}

// reportKindClashes finds each name the merged set holds both as a file
// (p) and as a folder (p/), where one side holds the file and the other the
// folder, and reports it as a conflict on p. Both entries are kept as they
// are; neither is renamed. Where p already has a conflict (the side holding
// the file changed it while the other replaced it with the folder), that
// conflict is completed with the other side's entry rather than a second
// one recorded. A name one input already holds both ways is not a clash
// between the sides and is left as it is. Spellings are compared exactly:
// whether a disk takes Name and name/ for one is the materialiser's
// question.
func reportKindClashes(merged map[string]*Entry, conflicts *[]Conflict, localMap, remoteMap map[string]*Entry) {
	var names []string
	for p := range merged {
		if strings.HasSuffix(p, "/") {
			continue
		}
		if _, ok := merged[p+"/"]; ok {
			names = append(names, p)
		}
	}
	sort.Strings(names)

	for _, p := range names {
		dir := p + "/"
		localFile, localDir := localMap[p] != nil, localMap[dir] != nil
		remoteFile, remoteDir := remoteMap[p] != nil, remoteMap[dir] != nil
		// The conflict names the inputs' entries, as addConflict does.
		var local, remote *Entry
		switch {
		case localFile && !localDir && remoteDir && !remoteFile:
			local, remote = localMap[p], remoteMap[dir]
		case localDir && !localFile && remoteFile && !remoteDir:
			local, remote = localMap[dir], remoteMap[p]
		default:
			continue
		}

		recorded := false
		for i := range *conflicts {
			c := &(*conflicts)[i]
			if c.Path != p && c.Path != dir {
				continue
			}
			c.Path = p
			if c.LocalEntry == nil {
				c.LocalEntry = local
			}
			if c.RemoteEntry == nil {
				c.RemoteEntry = remote
			}
			recorded = true
			break
		}
		if !recorded {
			*conflicts = append(*conflicts, Conflict{Path: p, LocalEntry: local, RemoteEntry: remote})
		}
	}
}

// deriveMergedDirs gives every folder in the merged result that holds
// listed children the size and C4 ID of what the result holds under it,
// through the filters' derivation (deriveDirs). A folder whose derived C4
// ID equals the same folder's in an input is that folder, unchanged, and
// keeps that input's stated time, a null one included: the line it was
// merged from first, then the inputs in the order given. Any other takes
// the time of the merge. This is c4 intersect's rule. Through 1.0.28 only
// the first was asked, so a folder unchanged from the remote side, with
// anything local lacked under it, took the time of the merge. A folder with no children listed (carried
// by reference) keeps its line as stated: there is nothing under it to
// derive from. Through 1.0.26 a merged folder kept one input's line, so
// with sub/a.txt on one side and sub/b.txt on the other the result's sub/
// stated the size and C4 ID of a folder holding a.txt alone.
func deriveMergedDirs(m *Manifest, merged map[string]*Entry, inputs ...map[string]*Entry) {
	var dirs []*Entry
	for _, e := range m.Entries {
		if e.IsDir() && len(m.Children(e)) > 0 {
			dirs = append(dirs, e)
		}
	}
	if len(dirs) == 0 {
		return
	}
	now := opclock.Now().UTC().Truncate(time.Second)
	pathOf := make(map[*Entry]string, len(dirs))
	for p, e := range merged {
		if e.IsDir() {
			pathOf[e] = p
		}
	}
	m.deriveDirs(dirs, func(dir *Entry) c4.ID { return dir.C4ID }, func(dir *Entry) time.Time {
		for _, in := range inputs {
			if e := in[pathOf[dir]]; e != nil && e.C4ID == dir.C4ID {
				return e.Timestamp
			}
		}
		return now
	})
}

// conflictName appends ".conflict" to a path, preserving directory trailing slash.
func conflictName(path string) string {
	if strings.HasSuffix(path, "/") {
		return strings.TrimSuffix(path, "/") + ".conflict/"
	}
	return path + ".conflict"
}

// mergeEqual returns true if two entries represent the same content.
// For files, this means the same C4 ID. For directories, existence is
// sufficient. For symlinks, same target. For flow links, same direction
// and target.
//
// A file with a null C4 ID (a scan that couldn't read it, say) carries no
// content to compare, so two of them are the same only when their
// canonical lines are the same: every stated field, the hard-link and flow
// markers included. Through 1.0.26 any two null C4 IDs compared equal, so a
// change one side made to such a file was dropped without a conflict, and
// which side's line survived depended on the order of the arguments. Two byte-identical lines have nothing to tell them
// apart, and the merged result holds that same line whichever is kept, so
// they are equal. A null C4 ID against a known one is a difference, as it
// always was.
func mergeEqual(a, b *Entry) bool {
	if a.IsDir() != b.IsDir() {
		return false
	}
	if a.IsDir() {
		// Directories: equal if both exist with same flow state.
		return a.FlowDirection == b.FlowDirection && a.FlowTarget == b.FlowTarget
	}
	if a.IsSymlink() || b.IsSymlink() {
		return a.IsSymlink() == b.IsSymlink() && a.Target == b.Target
	}
	if a.C4ID.IsNil() && b.C4ID.IsNil() {
		return a.Canonical() == b.Canonical()
	}
	return a.C4ID == b.C4ID
}

// cloneEntry creates a shallow copy of an entry.
func cloneEntry(e *Entry) *Entry {
	clone := *e
	return &clone
}

// EntryPaths builds a map from full path to entry by walking the manifest
// tree. Paths use forward slashes; directories end with "/".
func EntryPaths(entries []*Entry) map[string]*Entry {
	result := make(map[string]*Entry, len(entries))
	stack := make([]string, 0, 8)

	for _, e := range entries {
		for len(stack) > e.Depth {
			stack = stack[:len(stack)-1]
		}

		var sb strings.Builder
		for _, s := range stack {
			sb.WriteString(s)
		}
		sb.WriteString(e.Name)
		fullPath := sb.String()

		result[fullPath] = e

		if e.IsDir() {
			stack = append(stack, e.Name)
		}
	}

	return result
}

// ensureDirs creates directory entries for any parent paths that are
// implied by entries in the map but not explicitly present.
func ensureDirs(m map[string]*Entry) {
	var dirs []string
	for p := range m {
		parts := strings.Split(strings.TrimSuffix(p, "/"), "/")
		for i := 1; i < len(parts); i++ {
			dirPath := strings.Join(parts[:i], "/") + "/"
			if _, exists := m[dirPath]; !exists {
				dirs = append(dirs, dirPath)
			}
		}
	}
	for _, d := range dirs {
		if _, exists := m[d]; exists {
			continue
		}
		name := pathEntryName(d)
		m[d] = &Entry{
			Mode:  0755 | os.ModeDir,
			Size:  -1,
			Name:  name,
			Depth: pathToDepth(d),
		}
	}
}

// rebuildManifest constructs a Manifest from a full-path → entry map.
// Entries are sorted by path to produce correct tree ordering.
func rebuildManifest(m map[string]*Entry) *Manifest {
	paths := make([]string, 0, len(m))
	for p := range m {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	manifest := NewManifest()
	for _, p := range paths {
		e := m[p]
		e.Name = pathEntryName(p)
		e.Depth = pathToDepth(p)
		manifest.AddEntry(e)
	}
	return manifest
}

// pathToDepth returns the depth of an entry given its full path.
func pathToDepth(fullPath string) int {
	clean := fullPath
	if strings.HasSuffix(clean, "/") {
		clean = clean[:len(clean)-1]
	}
	return strings.Count(clean, "/")
}

// pathEntryName returns the Name field (last component) for a full path.
func pathEntryName(fullPath string) string {
	isDir := strings.HasSuffix(fullPath, "/")
	clean := strings.TrimSuffix(fullPath, "/")
	idx := strings.LastIndex(clean, "/")
	name := clean
	if idx >= 0 {
		name = clean[idx+1:]
	}
	if isDir {
		name += "/"
	}
	return name
}

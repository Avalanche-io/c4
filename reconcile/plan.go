package reconcile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/internal/keep"
	"github.com/Avalanche-io/c4/internal/listings"
	"github.com/Avalanche-io/c4/scan"
)

// Plan compares a target manifest against the directory at dirPath and returns
// an ordered operation list. If required content is missing from all sources,
// Plan.Missing is populated and Operations is empty.
//
// A target that still names an external base (Manifest.Base, as c4m.Decode
// leaves a patch over one) holds only the section after that base, not the
// tree, and is refused with an error wrapping c4m.ErrUnresolvedBase, naming
// the base, before anything is planned or touched; resolve it first
// (c4m.DecodeResolved, c4m.ResolveBase). Through 1.0.27 the section was
// planned as the whole tree, and every file only the base named was
// removed.
func (r *Reconciler) Plan(target *c4m.Manifest, dirPath string) (*Plan, error) {
	if target != nil && !target.Base.IsNil() {
		return nil, fmt.Errorf("%w %s: the target holds only the section after it; resolve the base before planning (c4m.DecodeResolved or c4m.ResolveBase)",
			c4m.ErrUnresolvedBase, target.Base)
	}
	dirPath, err := filepath.Abs(dirPath)
	if err != nil {
		return nil, err
	}

	// A folder carried by reference (its line and C4 ID, no children
	// listed) is built from its listing (internal/listings), trying in
	// order: the destination's own folder, when the C4 ID derived from what
	// is under it is the line's (it needs no change); a source, checked
	// against the C4 ID; otherwise the listing is missing content, and
	// nothing is planned. The destination folder is scanned with every
	// file under it hashed. Through 1.0.26 such a folder
	// was left opaque, so a new destination got it empty and an existing
	// one kept whatever it held, and the apply reported success.
	// A listing a source holds but couldn't read is not missing: the plan
	// is refused naming its C4 ID and the error, before anything else, as
	// unreadable content is (see contentReadErrors). It used to be reported
	// as Missing, so a direct caller took an unreadable store for an absent
	// listing.
	target, unlisted, err := listings.Expand(target, sourcesOpener{r}, destIn(dirPath))
	if err != nil {
		return nil, err
	}
	var unreadListings []contentReadError
	var missingListings []c4.ID
	for _, u := range unlisted {
		if u.Err != nil {
			unreadListings = append(unreadListings, contentReadError{u.ID, u.Err})
			continue
		}
		missingListings = append(missingListings, u.ID)
	}
	if len(unreadListings) > 0 {
		sort.Slice(unreadListings, func(i, j int) bool { return unreadListings[i].id.String() < unreadListings[j].id.String() })
		return nil, contentReadErrors(unreadListings)
	}
	if len(missingListings) > 0 {
		return &Plan{Missing: missingListings}, nil
	}

	// A folded range is written as its frames: its ID list, inline or
	// from a source, names each frame's content (see ExpandRanges). A
	// range that cannot be written refuses the plan before anything else
	// is decided, so nothing partial is ever written.
	target, ranges := ExpandRanges(target, sourcesOpener{r})
	if len(ranges) > 0 {
		var missing []c4.ID
		for _, p := range ranges {
			if p.Reason == RangeNoList {
				missing = append(missing, p.ID)
			}
		}
		return &Plan{Missing: missing, Ranges: ranges}, nil
	}

	// 1. Build target path map from manifest entries.
	targetPaths := c4m.EntryPaths(target.Entries)

	// A folder can't hold a file and a folder of one name, so a target
	// that names both (x and x/) in one folder is refused, whole, before
	// anything changes: nothing correct can be written there. Such a
	// target comes from a patch made for another state. Through 1.0.26
	// the folder was planned over the file, the run failed with "not a
	// directory", and the folder's mode and time were set on the file.
	if both := fileAndFolderNames(targetPaths); len(both) > 0 {
		return nil, fileAndFolderErrors{dirPath, both}
	}

	// A target directory with no children listed under it says nothing
	// about its contents unless its C4 ID is the empty listing's: with any
	// other ID it is collapsed (its listing lives under that ID, as in a
	// one-level record), and with none it is unread. Such a directory is
	// left as it is: nothing under it is walked, so nothing under it is
	// planned for removal. Through 1.0.25 every file under it was removed,
	// so `c4 patch` of a one-level record emptied each subdirectory it
	// showed as one line, with exit 0.
	opaque := opaqueDirs(targetPaths)

	// Names the destination folds onto a sibling's (measured there) are
	// refused before planning: the last in byte order is written whole.
	refused, refusedSkip, mayCollide, unmeasured, respell := foldCollisions(dirPath, targetPaths, !r.dryRun)

	// 2. Scan current directory state.
	currentFiles := make(map[string]os.FileInfo) // relative path -> info
	currentIDs := make(map[string]c4.ID)         // relative path -> C4 ID
	idToCurrentPaths := make(map[c4.ID][]string) // C4 ID -> relative paths

	// A folder the walk can't list leaves everything under it unknown: no
	// file there could be compared, and none the target doesn't name could
	// be planned for removal. The plan is refused, naming each such folder
	// (see unlistedFolder). Through 1.0.26 the walk skipped it, so a caller
	// that plans and applies directly was told the folder was reconciled
	// while it held files the target doesn't name. A folder it can list
	// but not write is planned as before (see openFolders).
	unlistable := make(map[string]error)
	if info, err := os.Stat(dirPath); err == nil && info.IsDir() {
		filepath.Walk(dirPath, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				if folder, refuse := unlistedFolder(dirPath, path, info, err); refuse {
					if _, seen := unlistable[folder]; !seen {
						unlistable[folder] = err
					}
				}
				return nil
			}
			rel, err := filepath.Rel(dirPath, path)
			if err != nil || rel == "." {
				return nil
			}
			// Normalize to forward slashes with trailing slash for dirs.
			rel = filepath.ToSlash(rel)
			if info.IsDir() {
				rel += "/"
			}
			currentFiles[rel] = info
			if info.IsDir() && opaque[rel] {
				return filepath.SkipDir
			}

			// Compute C4 ID for regular files.
			if info.Mode().IsRegular() && info.Size() >= 0 {
				if id, ok := r.trustedID(targetPaths[rel], info); ok {
					currentIDs[rel] = id
					idToCurrentPaths[id] = append(idToCurrentPaths[id], rel)
					return nil
				}
				f, ferr := os.Open(path)
				if ferr == nil {
					id := c4.Identify(f)
					f.Close()
					currentIDs[rel] = id
					idToCurrentPaths[id] = append(idToCurrentPaths[id], rel)
				}
			}
			return nil
		})
	}
	if len(unlistable) > 0 {
		return nil, newFolderReadErrors(unlistable)
	}

	// A target path missing under its exact spelling may still be on disk:
	// a folder that folds names resolves it to an entry listed under
	// another spelling (Readme.md for readme.md). That entry is the
	// target's, by identity, measured with a read-only lookup (so a dry run
	// sees it too): it is never removed, and after Apply it is respelled to
	// the target's exact name. Through 1.0.25 it counted as unlisted and
	// was removed after the target's bytes were written into it, so a
	// description that only changed a file's case left the folder empty.
	aliasOf := make(map[string]string) // current path -> the target path it is
	// A current entry the lookup finds at a target path of the other kind
	// (a file where the target has a folder of that name, or the reverse,
	// under the exact spelling or one the folder folds onto it) is not the
	// target's entry: it is a name changing kind, cleared below.
	kindOf := make(map[string]string) // current path -> the target path of the other kind
	for relPath := range targetPaths {
		if refusedSkip[relPath] {
			continue
		}
		if _, exact := currentFiles[relPath]; exact {
			continue
		}
		info, err := os.Lstat(filepath.Join(dirPath, filepath.FromSlash(strings.TrimSuffix(relPath, "/"))))
		if err != nil {
			continue
		}
		for cur, ci := range currentFiles {
			// The one guard against clearing an entry the target names: an
			// entry the target lists under its own spelling is never an
			// alias and never a kind change (kindOf), whatever another
			// target path folds onto. The kind-change override below
			// relies on this; nothing else stops it, and no second guard
			// should be added there: two guards for this rule mask each
			// other, so no test could falsify either. This one is pinned
			// by TestKindChangeNeverClearsAnEntryTheTargetNamesFolded,
			// which fails when it is dropped.
			if _, taken := aliasOf[cur]; taken || targetPaths[cur] != nil {
				continue
			}
			if os.SameFile(ci, info) {
				if ci.IsDir() != strings.HasSuffix(relPath, "/") {
					kindOf[cur] = relPath
					break
				}
				aliasOf[cur] = relPath
				respell = append(respell, relPath)
				break
			}
		}
	}
	// A respell renames what the folder holds under a folded spelling to
	// the target's exact one. It never renames an entry of the other kind
	// (a file where the target's folder of that name folds, or the
	// reverse): that entry is not the target's, and renaming it would
	// change what the plan otherwise leaves alone. Through 1.0.26 a
	// target naming file X and folder x/ respelled the file X to x.
	keptRespell := respell[:0]
	for _, p := range respell {
		info, err := os.Lstat(filepath.Join(dirPath, filepath.FromSlash(strings.TrimSuffix(p, "/"))))
		if err == nil && info.IsDir() != strings.HasSuffix(p, "/") {
			continue
		}
		keptRespell = append(keptRespell, p)
	}
	respell = keptRespell
	// Respell top-down, so a directory has its exact name before its
	// children are respelled inside it.
	sort.Slice(respell, func(i, j int) bool {
		di, dj := depthOf(respell[i]), depthOf(respell[j])
		if di != dj {
			return di < dj
		}
		return respell[i] < respell[j]
	})

	// 3. Classify each path.
	var (
		mkdirs   []Operation
		creates  []Operation
		moves    []Operation
		symlinks []Operation
		chmods   []Operation
		chtimes  []Operation
		removes  []Operation
		rmdirs   []Operation
	)

	// Track which target C4 IDs need content for creates.
	needsContent := make(map[c4.ID]bool)
	// Folded sequence entries name an ID-list object, not file bytes, and
	// this reconciler cannot expand them into member files. Writing the
	// ID list under the range pattern's name (and removing the real
	// members it does not account for) would be silent corruption, so a
	// folded entry is reported as missing and the plan does nothing.
	var unexpandable []c4.ID
	// Track which current paths are accounted for by the target.
	targetAccountedFor := make(map[string]bool)

	// Process target entries.
	for relPath, entry := range targetPaths {
		if refusedSkip[relPath] {
			targetAccountedFor[relPath] = true
			continue
		}
		absPath := filepath.Join(dirPath, filepath.FromSlash(relPath))
		targetAccountedFor[relPath] = true

		if entry.IsDir() {
			curInfo, exists := currentFiles[relPath]
			if !exists {
				mkdirs = append(mkdirs, Operation{
					Type:  OpMkdir,
					Path:  absPath,
					Entry: entry,
				})
			} else {
				// Directory exists — check if metadata needs updating.
				if !entry.TimestampIsNull() &&
					!curInfo.ModTime().UTC().Truncate(time.Second).Equal(entry.Timestamp.UTC().Truncate(time.Second)) {
					chtimes = append(chtimes, Operation{
						Type:  OpChtimes,
						Path:  absPath,
						Entry: entry,
					})
				}
				if runtime.GOOS != "windows" &&
					entry.Mode != 0 && curInfo.Mode().Perm() != entry.Mode.Perm() {
					chmods = append(chmods, Operation{
						Type:  OpChmod,
						Path:  absPath,
						Entry: entry,
					})
				}
			}
			continue
		}

		if entry.IsSymlink() {
			curInfo, exists := currentFiles[relPath]
			if exists && curInfo.Mode()&os.ModeSymlink != 0 {
				// Check if symlink target matches.
				curTarget, lerr := os.Readlink(filepath.Join(dirPath, filepath.FromSlash(relPath)))
				// Right target: only the link's own time (curInfo is the
				// link's, from the walk's lstat) can differ, and a null
				// never overwrites it.
				if lerr == nil && curTarget == entry.Target &&
					(entry.TimestampIsNull() || curInfo.ModTime().UTC().Truncate(time.Second).Equal(entry.Timestamp.UTC().Truncate(time.Second))) {
					continue // already correct
				}
			}
			symlinks = append(symlinks, Operation{
				Type:  OpSymlink,
				Path:  absPath,
				Entry: entry,
			})
			continue
		}

		if entry.IsSequence {
			unexpandable = append(unexpandable, entry.C4ID)
			continue
		}

		// Regular file.
		curInfo, exists := currentFiles[relPath]
		if exists {
			curID := currentIDs[relPath]
			sameContent := !entry.C4ID.IsNil() && curID == entry.C4ID

			if sameContent {
				// Content matches; check metadata.
				// Windows doesn't support Unix permissions; skip chmod there.
				needChmod := runtime.GOOS != "windows" &&
					entry.Mode != 0 && curInfo.Mode().Perm() != entry.Mode.Perm()
				needChtimes := !entry.TimestampIsNull() &&
					!curInfo.ModTime().UTC().Truncate(time.Second).Equal(entry.Timestamp.UTC().Truncate(time.Second))

				if needChmod {
					chmods = append(chmods, Operation{
						Type:  OpChmod,
						Path:  absPath,
						Entry: entry,
					})
				}
				if needChtimes {
					chtimes = append(chtimes, Operation{
						Type:  OpChtimes,
						Path:  absPath,
						Entry: entry,
					})
				}
				continue // skip, content is already right
			}
		}

		// Need to create or overwrite.
		if entry.C4ID.IsNil() {
			continue // cannot create without a C4 ID
		}
		needsContent[entry.C4ID] = true
		creates = append(creates, Operation{
			Type:      OpCreate,
			Path:      absPath,
			Entry:     entry,
			ContentID: entry.C4ID,
		})
	}

	// 4. Identify removals: paths in current but not in target.
	//
	// A name the target records must never be removed, even when its TYPE
	// differs from what is on disk. Directory paths carry a trailing slash
	// and non-directories do not, so a name that is a directory in the
	// target and a symlink in the destination lands under two different
	// keys — and was planned as both a create and a remove. Restore then
	// could not converge: the remove failed against the directory it had
	// just correctly built, and reported the whole restore incomplete.
	//
	// A name that changes kind between a regular file and a folder is the
	// exception: the old entry is cleared, before anything is made at its
	// path (see clearing, below), so the new one can be. Only a regular
	// file is cleared for a folder; a named pipe, socket or device at the
	// folder's path is refused with nothing changed, since clearing it
	// would mean examining it (opening a pipe blocks), and a symbolic link
	// keeps the rule above (applyMkdir replaces it). Through 1.0.26 a kind
	// change was never cleared, so the folder's mkdir met the file, or the
	// file's create met the folder, and the run failed part way.
	clearing := make(map[string]bool) // abs paths cleared for another kind
	var unclearable []string          // "PATH (kind)"
	for relPath, info := range currentFiles {
		if aliasOf[relPath] != "" {
			continue
		}
		base := strings.TrimSuffix(relPath, "/")
		asFile, asFolder := targetAccountedFor[base], targetAccountedFor[base+"/"]
		if other, ok := kindOf[relPath]; ok {
			// the target names it, as the other kind, under a spelling this
			// folder folds onto it (and never under its own: see aliasOf)
			asFile, asFolder = !strings.HasSuffix(other, "/"), strings.HasSuffix(other, "/")
		}
		absPath := filepath.Join(dirPath, filepath.FromSlash(relPath))
		kindChange := false
		switch {
		case info.IsDir() && asFile && !asFolder:
			kindChange = true // a folder becomes a file
		case !info.IsDir() && asFolder && !asFile:
			switch {
			case info.Mode().IsRegular():
				kindChange = true // a file becomes a folder
			case info.Mode()&os.ModeSymlink != 0:
				// the rule above: applyMkdir replaces the link
			default:
				unclearable = append(unclearable, absPath+" ("+kindName(info.Mode())+")")
			}
		}
		if !kindChange && (asFile || asFolder) {
			continue
		}
		if kindChange {
			clearing[absPath] = true
		}
		if info.IsDir() {
			rmdirs = append(rmdirs, Operation{
				Type: OpRmdir,
				Path: absPath,
			})
		} else {
			removes = append(removes, Operation{
				Type:      OpRemove,
				Path:      absPath,
				ContentID: currentIDs[relPath],
			})
		}
	}

	if len(unclearable) > 0 {
		sort.Strings(unclearable)
		return nil, unclearableErrors(unclearable)
	}

	// 5. Move optimization: if a file is being removed and the same C4 ID
	//    is needed by a create, replace with a move.
	removeByID := make(map[c4.ID]int) // C4 ID -> index in removes
	for i, op := range removes {
		rel, _ := filepath.Rel(dirPath, op.Path)
		rel = filepath.ToSlash(rel)
		if id, ok := currentIDs[rel]; ok {
			removeByID[id] = i
		}
	}

	var filteredCreates []Operation
	for _, op := range creates {
		// A create at or under a path cleared for another kind stays a
		// create: its bytes come from what staging kept, since a move into
		// it would have to wait for the clearing it is part of.
		if rmIdx, ok := removeByID[op.ContentID]; ok && !underAny(op.Path, clearing) {
			moves = append(moves, Operation{
				Type:      OpMove,
				Path:      op.Path,
				SrcPath:   removes[rmIdx].Path,
				Entry:     op.Entry,
				ContentID: op.ContentID,
			})
			delete(needsContent, op.ContentID)
			// Mark the remove as consumed: its file goes to one name. A
			// second name needing the same bytes is a copy, from them as
			// staged before the move (see stage). Through 1.0.26 it became
			// a second move of the same file, which failed.
			removes[rmIdx].Type = -1 // sentinel
			delete(removeByID, op.ContentID)
		} else {
			filteredCreates = append(filteredCreates, op)
		}
	}
	creates = filteredCreates

	// Also check content sources for remaining creates.
	// If content can also be found in idToCurrentPaths (file exists elsewhere
	// in the current tree but is NOT being removed), we can still source it.

	// Filter removes to exclude those consumed by moves.
	var filteredRemoves []Operation
	for _, op := range removes {
		if op.Type == -1 {
			continue
		}
		filteredRemoves = append(filteredRemoves, op)
	}
	removes = filteredRemoves

	// 5b. A directory whose contents this plan changes gets its recorded
	//     mtime set back afterwards, whether or not its own mtime differs
	//     now: creating (temp file plus rename), moving, linking or
	//     removing an entry bumps the parent's mtime on every platform, so
	//     a directory that matched the target at plan time no longer
	//     matches after Apply, and a re-run then plans the chtimes it
	//     should have planned the first time. Apply runs directory
	//     chtimes in a post-pass, deepest first, after the children.
	//     (2026-11-03: a changed file inside a subdirectory failed
	//     restore's verification on every run.)
	hasChtimes := make(map[string]bool, len(chtimes))
	for _, op := range chtimes {
		hasChtimes[op.Path] = true
	}
	touched := make(map[string]bool)
	noteParents := func(p string) {
		for d := filepath.Dir(p); len(d) > len(dirPath); d = filepath.Dir(d) {
			touched[d] = true
		}
	}
	for _, op := range creates {
		noteParents(op.Path)
	}
	for _, op := range moves {
		noteParents(op.Path)
		noteParents(op.SrcPath)
	}
	for _, op := range symlinks {
		noteParents(op.Path)
	}
	for _, op := range removes {
		noteParents(op.Path)
	}
	for _, op := range mkdirs {
		noteParents(op.Path)
	}
	for _, op := range rmdirs {
		noteParents(op.Path)
	}
	touchedDirs := make([]string, 0, len(touched))
	for d := range touched {
		touchedDirs = append(touchedDirs, d)
	}
	sort.Strings(touchedDirs) // byte-identical plans at any concurrency
	for _, abs := range touchedDirs {
		if hasChtimes[abs] {
			continue
		}
		rel, err := filepath.Rel(dirPath, abs)
		if err != nil {
			continue
		}
		entry := targetPaths[filepath.ToSlash(rel)+"/"]
		if entry == nil || entry.TimestampIsNull() {
			continue // not described, or no time recorded: the platform's time stands
		}
		chtimes = append(chtimes, Operation{
			Type:  OpChtimes,
			Path:  abs,
			Entry: entry,
		})
	}

	// 6. Content availability check. Has answers false for a source that
	// couldn't say as well as for one that lacks the content, so where no
	// source has it and the current tree doesn't hold it, one open settles
	// it: the content is present, absent (Missing, as before), or couldn't
	// be read, and then the plan is refused naming each such C4 ID and the
	// error, before anything changes. Through 1.0.26 a source that couldn't
	// be read was taken as lacking the content.
	missingIDs := unexpandable
	var unreadable []contentReadError
	for id := range needsContent {
		found := false
		// Check registered sources.
		for _, src := range r.sources {
			if src.Has(id) {
				found = true
				break
			}
		}
		if !found {
			// Check if content exists elsewhere in the current tree.
			if paths, ok := idToCurrentPaths[id]; ok && len(paths) > 0 {
				found = true
			}
		}
		if !found {
			rc, _, err := r.openContent(id)
			switch {
			case err == nil:
				rc.Close()
				found = true
			case !errors.Is(err, os.ErrNotExist):
				unreadable = append(unreadable, contentReadError{id, err})
				continue
			}
		}
		if !found {
			missingIDs = append(missingIDs, id)
		}
	}
	if len(unreadable) > 0 {
		sort.Slice(unreadable, func(i, j int) bool { return unreadable[i].id.String() < unreadable[j].id.String() })
		return nil, contentReadErrors(unreadable)
	}

	if len(missingIDs) > 0 {
		// One order for one input, as the operations below.
		sort.Slice(missingIDs, func(i, j int) bool { return missingIDs[i].String() < missingIDs[j].String() })
		return &Plan{Missing: missingIDs, Refused: refused, MayCollide: mayCollide, Unmeasured: unmeasured, Respell: respell}, nil
	}

	// 7. Restore parent directory times. Every create, move, symlink,
	//    remove and mkdir rewrites its parent directory, bumping its mtime
	//    — including directories whose time already matched the target
	//    and so drew no OpChtimes above. Schedule one for each such
	//    parent so Apply's directory post-pass resets it after all writes.
	scheduled := make(map[string]bool, len(chtimes)+len(mkdirs))
	for _, op := range chtimes {
		scheduled[op.Path] = true
	}
	for _, op := range mkdirs {
		scheduled[op.Path] = true
	}
	touch := func(path string) {
		parent := filepath.Dir(path)
		if scheduled[parent] {
			return
		}
		scheduled[parent] = true
		rel, err := filepath.Rel(dirPath, parent)
		if err != nil || rel == "." {
			return
		}
		entry := targetPaths[filepath.ToSlash(rel)+"/"]
		if entry == nil || !entry.IsDir() || entry.TimestampIsNull() {
			return
		}
		chtimes = append(chtimes, Operation{Type: OpChtimes, Path: parent, Entry: entry})
	}
	for _, ops := range [][]Operation{mkdirs, creates, symlinks, removes, rmdirs} {
		for _, op := range ops {
			touch(op.Path)
		}
	}
	for _, op := range moves {
		touch(op.Path)
		touch(op.SrcPath)
	}

	// 8. Order operations. Each kind is listed in one order for one input
	// (byte-identical plans, and `c4 patch --dry-run` listings, at any
	// run): by depth where the order matters, then by path. Through 1.0.26
	// most kinds came out in Go map order. The order between kinds, and
	// what Apply does with each kind, are unchanged: creates run on a
	// worker pool, and folder modes and times wait for Apply's post-pass,
	// which orders them itself.
	byPath := func(ops []Operation) {
		sort.SliceStable(ops, func(i, j int) bool {
			if ops[i].Path != ops[j].Path {
				return ops[i].Path < ops[j].Path
			}
			return ops[i].SrcPath < ops[j].SrcPath
		})
	}
	byDepth := func(ops []Operation, shallowFirst bool) {
		sort.SliceStable(ops, func(i, j int) bool {
			di, dj := depthOf(ops[i].Path), depthOf(ops[j].Path)
			if di != dj {
				return (di < dj) == shallowFirst
			}
			return ops[i].Path < ops[j].Path
		})
	}
	byDepth(mkdirs, true) // a folder before what goes in it
	byPath(moves)         // each reads a path the target doesn't keep
	byPath(creates)       // run on a worker pool
	byPath(symlinks)
	byPath(chmods)          // a folder's in Apply's post-pass
	byPath(chtimes)         // a folder's in Apply's post-pass
	byDepth(removes, false) // deep first
	byDepth(rmdirs, false)  // a folder after what was in it

	// A name that changes kind is cleared before anything is made: the
	// moves out of it, then the removes at and under it (deep first), then
	// its rmdir, ahead of the mkdirs. With no kind change this is empty,
	// and the order is the one above.
	clearMoves, moves := splitOps(moves, func(op Operation) bool { return underAny(op.SrcPath, clearing) })
	clearRemoves, removes := splitOps(removes, func(op Operation) bool { return underAny(op.Path, clearing) })
	clearRmdirs, rmdirs := splitOps(rmdirs, func(op Operation) bool { return underAny(op.Path, clearing) })

	var ops []Operation
	ops = append(ops, clearMoves...)
	ops = append(ops, clearRemoves...)
	ops = append(ops, clearRmdirs...)
	ops = append(ops, mkdirs...)
	ops = append(ops, moves...)
	ops = append(ops, creates...)
	ops = append(ops, symlinks...)
	ops = append(ops, chmods...)
	ops = append(ops, chtimes...)
	ops = append(ops, removes...)
	ops = append(ops, rmdirs...)

	held := make(map[string]c4.ID, len(currentIDs))
	for rel, id := range currentIDs {
		held[filepath.Join(dirPath, filepath.FromSlash(rel))] = id
	}
	targetIDs := keep.TargetIDs(target.Entries)
	return &Plan{Operations: ops, Refused: refused, MayCollide: mayCollide, Unmeasured: unmeasured, Respell: respell, held: held, clearing: clearing, targetIDs: targetIDs}, nil
}

// trustedID returns the target entry's C4 ID without hashing when
// trusted-metadata planning is enabled and the file's size and mtime
// (second precision) match the entry — the guided-scan contract.
func (r *Reconciler) trustedID(e *c4m.Entry, info os.FileInfo) (c4.ID, bool) {
	if !r.trustMetadata || e == nil || e.C4ID.IsNil() || e.IsDir() || e.IsSymlink() {
		return c4.ID{}, false
	}
	if e.Size != info.Size() || e.TimestampIsNull() {
		return c4.ID{}, false
	}
	if !info.ModTime().UTC().Truncate(time.Second).Equal(e.Timestamp.UTC().Truncate(time.Second)) {
		return c4.ID{}, false
	}
	return e.C4ID, true
}

// emptyListingID is the C4 ID of an empty listing: the ID of zero bytes.
var emptyListingID = c4.Identify(strings.NewReader(""))

// opaqueDirs returns the target directories whose contents the target does
// not state: no path is listed under them and their C4 ID is not the empty
// listing's (collapsed, with another ID, or unread, with none).
func opaqueDirs(targetPaths map[string]*c4m.Entry) map[string]bool {
	hasChild := make(map[string]bool)
	for p := range targetPaths {
		parent := strings.TrimSuffix(p, "/")
		if i := strings.LastIndex(parent, "/"); i >= 0 {
			hasChild[parent[:i+1]] = true
		}
	}
	out := make(map[string]bool)
	for p, e := range targetPaths {
		if strings.HasSuffix(p, "/") && !hasChild[p] && e.C4ID != emptyListingID {
			out[p] = true
		}
	}
	return out
}

// depthOf counts path separators to determine nesting depth.
func depthOf(path string) int {
	return strings.Count(path, string(filepath.Separator))
}

// destIn observes the destination at dirPath for listings.Expand: the
// folder at path, scanned with every file hashed (the trust rule of a
// patch without -c). Expand derives the folder's C4 ID from what is under
// it and compares it with the line's.
func destIn(dirPath string) listings.Dest {
	return func(path string) *c4m.Manifest {
		p := filepath.Join(dirPath, filepath.FromSlash(strings.TrimSuffix(path, "/")))
		if info, err := os.Lstat(p); err != nil || !info.IsDir() {
			return nil
		}
		m, err := scan.NewGenerator().GenerateFromPath(p)
		if err != nil {
			return nil
		}
		return m
	}
}

// contentReadError is content no source could be read for: id, and the
// error the first source that failed gave.
type contentReadError struct {
	id  c4.ID
	err error
}

// contentReadErrors refuses a plan naming each C4 ID whose content
// couldn't be read and the error. It unwraps to the first error.
type contentReadErrors []contentReadError

func (e contentReadErrors) Error() string {
	var b strings.Builder
	if len(e) == 1 {
		b.WriteString("can't read the content of 1 entry:")
	} else {
		fmt.Fprintf(&b, "can't read the content of %d entries:", len(e))
	}
	for _, c := range e {
		fmt.Fprintf(&b, "\n  %s: %v", c.id, c.err)
	}
	return b.String()
}

func (e contentReadErrors) Unwrap() error { return e[0].err }

// unlistedFolder decides what a walk error under dirPath leaves unknown.
// An entry that is gone (it vanished between its folder's listing and its
// own lstat, or a folder removed before it was read) is absent, not
// unreadable: nothing is refused, and the plan treats it as absent, as
// the walk always did. Any other error refuses: a folder that couldn't be
// read names itself, and an entry that couldn't be examined names the
// folder holding it.
func unlistedFolder(dirPath, path string, info os.FileInfo, err error) (string, bool) {
	if os.IsNotExist(err) {
		return "", false
	}
	if path != dirPath && (info == nil || !info.IsDir()) {
		return filepath.Dir(path), true
	}
	return path, true
}

// folderReadErrors refuses a plan naming each destination folder the walk
// couldn't list, in path order, with its error. It unwraps to the first.
type folderReadErrors []folderReadError

type folderReadError struct {
	folder string
	err    error
}

func newFolderReadErrors(unlistable map[string]error) folderReadErrors {
	e := make(folderReadErrors, 0, len(unlistable))
	for folder, err := range unlistable {
		e = append(e, folderReadError{folder, err})
	}
	sort.Slice(e, func(i, j int) bool { return e[i].folder < e[j].folder })
	return e
}

func (e folderReadErrors) Error() string {
	lines := make([]string, len(e))
	for i, f := range e {
		lines[i] = "can't read the folder " + f.folder + ": " + f.err.Error()
	}
	return strings.Join(lines, "\n")
}

func (e folderReadErrors) Unwrap() error { return e[0].err }

// fileAndFolderNames lists, in path order, every target path named both as
// a file (x) and as a folder (x/) in one folder.
func fileAndFolderNames(targetPaths map[string]*c4m.Entry) []string {
	var both []string
	for p := range targetPaths {
		if !strings.HasSuffix(p, "/") {
			continue
		}
		if _, ok := targetPaths[strings.TrimSuffix(p, "/")]; ok {
			both = append(both, strings.TrimSuffix(p, "/"))
		}
	}
	sort.Strings(both)
	return both
}

// fileAndFolderErrors refuses a plan naming, for each such path, the
// folder it is in and both entries.
type fileAndFolderErrors struct {
	dirPath string
	paths   []string
}

func (e fileAndFolderErrors) Error() string {
	lines := make([]string, len(e.paths))
	for i, p := range e.paths {
		parent, name := "", p
		if k := strings.LastIndex(p, "/"); k >= 0 {
			parent, name = p[:k], p[k+1:]
		}
		folder := filepath.Join(e.dirPath, filepath.FromSlash(parent))
		lines[i] = "can't write " + folder + ": the description names both the file " + name + " and the folder " + name + "/ there, and a folder can't hold both"
	}
	return strings.Join(lines, "\n")
}

// underAny reports whether path is one of paths or lies under one.
func underAny(path string, paths map[string]bool) bool {
	for p := strings.TrimSuffix(path, string(filepath.Separator)); ; {
		if paths[p] || paths[p+string(filepath.Separator)] {
			return true
		}
		parent := filepath.Dir(p)
		if parent == p {
			return false
		}
		p = parent
	}
}

// splitOps splits ops into those in for which keep is true and the rest,
// each in its order.
func splitOps(ops []Operation, keep func(Operation) bool) (in, rest []Operation) {
	for _, op := range ops {
		if keep(op) {
			in = append(in, op)
		} else {
			rest = append(rest, op)
		}
	}
	return in, rest
}

// kindName names a file mode's kind for a person.
func kindName(m os.FileMode) string {
	switch {
	case m&os.ModeNamedPipe != 0:
		return "a named pipe"
	case m&os.ModeSocket != 0:
		return "a socket"
	case m&os.ModeCharDevice != 0:
		return "a character device"
	case m&os.ModeDevice != 0:
		return "a device"
	}
	return "not a regular file"
}

// unclearableErrors refuses a plan naming each path where the target wants
// a folder and the destination holds something other than a regular file,
// a folder or a link, with its kind.
type unclearableErrors []string

func (e unclearableErrors) Error() string {
	lines := make([]string, len(e))
	for i, p := range e {
		lines[i] = "can't make a folder at " + p + ": only a regular file is replaced by a folder, and nothing was changed"
	}
	return strings.Join(lines, "\n")
}

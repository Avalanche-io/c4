package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/internal/keep"
	"github.com/Avalanche-io/c4/internal/listings"
	"github.com/Avalanche-io/c4/reconcile"
	"github.com/Avalanche-io/c4/scan"
	"github.com/Avalanche-io/c4/store"
)

func runPatch(args []string) {
	fs := newFlags("patch")
	n := fs.intFlag("number", 'n', 0, "Resolve to specific patch number (1-based)")
	ergonomic := fs.boolFlag("ergonomic", 'e', false, "Output ergonomic form")
	quiet := fs.boolFlag("quiet", 'q', false, "Suppress stdout output (changeset)")
	storeFlag := fs.boolFlag("store", 's', false, "Also store content at removal time (prior state is captured by default)")
	reverseFlag := fs.boolFlag("reverse", 'r', false, "Revert dir to a stored prior state (changeset file or manifest ID)")
	dryRun := fs.boolFlag("dry-run", 0, false, "Show plan without making changes")
	sourceFlags := fs.stringArrayFlag("source", "Additional content source paths (repeatable)")
	noStore := fs.boolFlag("no-store", 0, false, "Skip prior-state capture and content storage")
	modeFlag := fs.stringFlag("mode", 'm', "f", "Scan mode for directory arguments: s/m/f")
	continueFlag := fs.stringFlag("continue", 'c', "", "Reuse guide: trust unchanged size+mtime from this c4m (default: every file is hashed)")
	fs.parse(args)
	// Whether to trust size and mtime is the caller's choice, stated with
	// -c, never the default: through 1.0.23 patch trusted them silently,
	// so a file whose bytes changed under the same size and mtime was
	// reported "Reconciled" and left in place (2026-11-03).
	trust := *continueFlag != ""

	// A typed -s with no store configured is refused before anything is
	// read, written or changed, as c4 id -s and c4 diff -s refuse it. The
	// bare forms, which store by default, say instead that nothing was
	// stored. Through 1.0.27 -s with no store stored nothing and said
	// nothing, exit 0.
	if *storeFlag && getOrSetupStore() == nil {
		refuseWithoutStore()
	}

	if len(fs.args) == 0 {
		patchUsage()
		os.Exit(1)
	}

	mode, err := scan.ParseScanMode(*modeFlag)
	if err != nil {
		fatalf("Error: %v", err)
	}

	// Reverse mode: c4 patch -r <changeset.c4m|manifest-id> dir/
	if *reverseFlag {
		if len(fs.args) != 2 {
			fmt.Fprintf(os.Stderr, "Usage: c4 patch -r <changeset.c4m|manifest-id> <dir>\n")
			os.Exit(1)
		}
		runPatchReverse(fs.args[0], fs.args[1], *storeFlag, *noStore, *dryRun, *quiet, *sourceFlags, trust)
		return
	}

	switch len(fs.args) {
	case 1:
		runPatchSingle(fs.args[0], mode, *n, *ergonomic, *noStore)
	case 2:
		runPatchPair(fs.args[0], fs.args[1], mode, *ergonomic, *dryRun, *noStore, *storeFlag, *quiet, *sourceFlags, *continueFlag)
	default:
		// 3+ args: multi-file chain resolution (existing behavior).
		runPatchChain(fs.args, *n, *ergonomic)
	}
}

func patchUsage() {
	fmt.Fprintf(os.Stderr, "Usage: c4 patch [flags] <target> [<dest>]\n\n")
	fmt.Fprintf(os.Stderr, "Apply target state: resolve diffs, scan directories, or reconcile filesystems.\n\n")
	fmt.Fprintf(os.Stderr, "Argument combinations:\n")
	fmt.Fprintf(os.Stderr, "  c4 patch <file.c4m>                Resolve patch chain → stdout\n")
	fmt.Fprintf(os.Stderr, "  c4 patch <dir>                     Scan dir, store content → c4m stdout\n")
	fmt.Fprintf(os.Stderr, "  c4 patch <file.c4m> <file.c4m>     Resolve chain → write dest c4m\n")
	fmt.Fprintf(os.Stderr, "  c4 patch <file.c4m> <dir>          Reconcile dir to match c4m\n")
	fmt.Fprintf(os.Stderr, "  c4 patch <dir> <file.c4m>          Scan dir, store, write c4m\n")
	fmt.Fprintf(os.Stderr, "  c4 patch <dir> <dir>               Reconcile dest dir to match source\n")
	fmt.Fprintf(os.Stderr, "  c4 patch <file.c4m>...             Multi-file chain resolution\n")
	fmt.Fprintf(os.Stderr, "\nReconcile forms store dest's prior state before applying\n")
	fmt.Fprintf(os.Stderr, "(revert: c4 patch -r <id> <dir>). --no-store opts out. With no store, a run that\n")
	fmt.Fprintf(os.Stderr, "would leave a file's bytes nowhere in the result changes nothing unless --no-store is given.\n")
	fmt.Fprintf(os.Stderr, "Every file in dest is hashed; a byte change under the same size and mtime is a change.\n")
	fmt.Fprintf(os.Stderr, "-c GUIDE.c4m trusts unchanged size+mtime from GUIDE instead (only changed files are hashed).\n")
}

// runPatchSingle handles single-argument patch.
func runPatchSingle(path string, mode scan.ScanMode, n int, ergonomic, noStore bool) {
	if isDirectory(path) {
		// Directory: scan, store, output c4m. It only describes, so it
		// reports a file it couldn't read or store as c4 id does: written
		// with nulls, named on stderr, exit 2. Through 1.0.26 it exited 0.
		shouldStore := !noStore && mode == scan.ModeFull
		m, partial := describeDirectory(path, mode, false, shouldStore, nil, "", nil)
		outputManifest(m, ergonomic)
		sayNotStored()
		if partial {
			os.Exit(2)
		}
		return
	}

	// c4m file: chain resolution (original behavior).
	data, err := os.ReadFile(path)
	if err != nil {
		fatalf("Error reading %s: %v", path, err)
	}
	sections, err := c4m.DecodePatchChain(bytes.NewReader(data))
	if err != nil {
		fatalf("Error decoding %s: %v", path, err)
	}
	if len(sections) == 0 {
		fatalf("Error: no content found")
	}
	if backfilled := backfillBase(sections); len(backfilled) > len(sections) {
		sections = backfilled
		if n > 0 {
			n++
		}
	}
	var manifest *c4m.Manifest
	fatalOnInvalidEntry("Error resolving "+path, func() { manifest = c4m.ResolvePatchChain(sections, n) })
	outputManifest(manifest, ergonomic)
}

// backfillBase resolves a chain's external base. A first-line bare C4 ID
// names a block outside the file: the prior block this chain refines.
// Backfill it from the store, transitively (a fetched block may name its
// own base), and fail loudly, naming the ID, if it cannot be read. Through
// 1.0.26 the base was ignored and the file's own entries were presented as
// the whole tree, exit 0. Returns sections unchanged when there is no base.
func backfillBase(sections []*c4m.PatchSection) []*c4m.PatchSection {
	if len(sections) == 0 || sections[0].BaseID.IsNil() {
		return sections
	}
	base := sections[0].BaseID
	s := storeOrUnopened()
	var src store.Source
	if s != nil {
		src = s
	}
	resolved, err := c4m.ResolveBaseID(base, src)
	if err != nil {
		fatalf("Error: %v\n"+
			"The first line names a base block this chain refines; it must be in the store.", err)
	}
	return append([]*c4m.PatchSection{{Entries: resolved.Entries, RangeData: resolved.RangeData}}, readReference(sections)...)
}

// readReference returns sections with the first one's base reference
// cleared, once that base has been read and is about to be prepended: it
// was checked by being read by its C4 ID, which may be the byte ID of a
// stored description rather than its description ID, so it is not compared
// with the prepended state. Every later section's C4 ID still is.
func readReference(sections []*c4m.PatchSection) []*c4m.PatchSection {
	first := *sections[0]
	first.BaseID = c4.ID{}
	return append([]*c4m.PatchSection{&first}, sections[1:]...)
}

// runPatchPair handles two-argument patch with dispatch based on argument types.
func runPatchPair(target, dest string, mode scan.ScanMode, ergonomic, dryRun, noStore, storeRemovals, quiet bool, sources []string, guidePath string) {
	targetIsDir := isDirectory(target)
	destIsDir := isDirectory(dest)

	switch {
	case !targetIsDir && !destIsDir:
		runPatchC4mToC4m(target, dest, ergonomic)
	case !targetIsDir && destIsDir:
		runPatchC4mToDir(target, dest, mode, dryRun, noStore, storeRemovals, quiet, sources, guidePath)
	case targetIsDir && !destIsDir:
		runPatchDirToC4m(target, dest, mode, noStore)
	default:
		runPatchDirToDir(target, dest, mode, dryRun, noStore, storeRemovals, quiet, sources, guidePath != "")
	}
}

// scanDest scans a patch destination for the plan: every file hashed,
// unless the caller named a guide with -c, in which case a file whose
// size and mtime equal the guide's entry reuses the guide's C4 ID
// without being read (guidedScan), by the caller's stated choice.
func scanDest(dirPath, guidePath string) *c4m.Manifest {
	if guidePath == "" {
		return scanDirectory(dirPath, scan.ModeFull, false, nil, "", nil)
	}
	guide, err := loadManifest(guidePath)
	if err != nil {
		fatalf("Error loading guide %s: %v", guidePath, err)
	}
	return guidedScan(dirPath, guide, scan.ModeFull)
}

// runPatchC4mToC4m resolves the target manifest and writes it to dest.
func runPatchC4mToC4m(target, dest string, ergonomic bool) {
	m := resolveC4m(target)

	// dest the same file as target would replace the target with its
	// resolved state (a chain with its flattened state); through 1.0.26
	// that happened, exit 0. It is refused before anything is written.
	refuseOneFile("patch", rolePath{"the target", target}, rolePath{"the destination", dest})

	f, err := os.Create(dest)
	if err != nil {
		fatalf("Error creating %s: %v", dest, err)
	}
	defer f.Close()

	enc := c4m.NewEncoder(f)
	if ergonomic {
		enc.SetPretty(true)
	}
	if err := enc.Encode(m); err != nil {
		fatalf("Error writing %s: %v", dest, err)
	}

	fmt.Fprintf(os.Stderr, "Wrote %s\n", dest)
}

// runPatchC4mToDir reconciles a directory to match a c4m target state.
// Outputs the computed diff to stdout.
func runPatchC4mToDir(target, dirPath string, mode scan.ScanMode, dryRun, noStore, storeRemovals, quiet bool, sources []string, guidePath string) {
	targetManifest := resolveC4m(target)

	// Scan the current state: every file hashed, or the -c guide's
	// re-scan trust. The target is never an implicit guide: trusting its
	// sizes and times hid a same-size, same-mtime byte change.
	var currentManifest *c4m.Manifest
	if info, err := os.Stat(dirPath); err == nil && info.IsDir() {
		currentManifest = scanDest(dirPath, guidePath)
	} else {
		currentManifest = c4m.NewManifest()
	}

	s := reconcileStore(noStore)

	// A folder carried by reference (its line with its C4 ID, no children
	// listed) is built from its listing, at any depth, by core's one
	// expander (expandListings), which `c4 cat -r`, `c4 patch -r` and
	// reconcile.Plan also call: from the destination when the folder there
	// already derives to that C4 ID, else from the store. Expanded here,
	// before the prior state is captured and the changeset printed, so both
	// name what is built; Plan then finds nothing left to expand. A listing
	// in neither place is missing content: refused before anything is
	// written, as a file's missing content is. Through 1.0.26 such a folder
	// was built empty, exit 0, while the printed changeset stated it full.
	targetManifest = expandFolders(targetManifest, currentManifest, s)

	// A folded range is written as its frames, from its ID list (inline,
	// or from the store by the range's C4 ID). Expanded before the prior
	// state is captured and the changeset printed, so a range that cannot
	// be written refuses before anything happens, and the capture sees
	// the frames' content IDs.
	var listSource store.Source
	if s != nil {
		listSource = s
	}
	targetManifest, ranges := reconcile.ExpandRanges(targetManifest, listSource)
	refuseRanges(ranges)

	// Capture dest's prior state before anything is applied, so the
	// changeset's OldID, printed if the run reaches the target, matches
	// the stored root record.
	preID := maybeCapturePreState(s, currentManifest, targetManifest, dirPath, noStore, dryRun)

	// Build content sources. The plan trusts size+mtime only when -c
	// asked for it, consistent with the scan above.
	var opts []reconcile.Option
	opts = append(opts, reconcile.WithDryRun(dryRun))
	// The prior state was captured above, or the run was refused there,
	// or --no-store said to go on without keeping: c4 patch has settled
	// what is kept before Apply, so Apply is told not to ask again.
	opts = append(opts, reconcile.WithoutKeeping())
	opts = append(opts, reconcile.WithTrustedMetadata(guidePath != ""))
	opts = append(opts, reconcile.WithSyncMode(store.SyncBatch))
	opts = append(opts, reconcile.WithSource(reconcile.NewDirSource(currentManifest, dirPath)))

	if s != nil {
		opts = append(opts, reconcile.WithSource(s))
	}
	if storeRemovals && s != nil {
		opts = append(opts, reconcile.WithStoreRemovals(s))
	}

	for _, src := range sources {
		if isDirectory(src) {
			srcManifest := resolveManifestOrDir(src, scan.ModeFull)
			opts = append(opts, reconcile.WithSource(reconcile.NewDirSource(srcManifest, src)))
		}
	}

	r := reconcile.New(opts...)
	plan, err := r.Plan(targetManifest, dirPath)
	if err != nil {
		fatalf("Error planning reconciliation: %v", err)
	}

	exitIfIncomplete(plan)

	refused := reportRefused(plan.Refused)
	reportCollisionCandidates(plan)
	reportUnknownContent(dirPath, targetManifest, plan.Refused)

	if dryRun {
		printChangeset(currentManifest, targetManifest, dirPath, quiet, nil, refused)
		fmt.Fprintf(os.Stderr, "%d operations planned\n", len(plan.Operations))
		for _, op := range plan.Operations {
			fmt.Fprintf(os.Stderr, "  %s %s\n", opName(op.Type), op.Path)
		}
		return
	}

	result, err := r.Apply(plan, dirPath)
	if err != nil {
		fatalf("Error applying reconciliation: %v", err)
	}
	barrierErr := barrierAfterApply(s)

	printChangeset(currentManifest, targetManifest, dirPath, quiet, result, refused)
	reportResult(dirPath, result)
	reportPreState(preID, dirPath)
	exitIfBarrierFailedAfterApply(dirPath, result, barrierErr)
	exitIfFailed(result)
	exitIfRefused(refused)
}

// runPatchDirToC4m scans a directory, stores content, and writes a c4m file.
func runPatchDirToC4m(dirPath, destPath string, mode scan.ScanMode, noStore bool) {
	// It only describes, so a file it couldn't read or store is reported
	// as c4 id reports it: written with nulls, named, exit 2 (through
	// 1.0.26, exit 0).
	shouldStore := !noStore && mode == scan.ModeFull
	m, partial := describeDirectory(dirPath, mode, false, shouldStore, nil, "", nil)

	f, err := os.Create(destPath)
	if err != nil {
		fatalf("Error creating %s: %v", destPath, err)
	}
	defer f.Close()

	enc := c4m.NewEncoder(f)
	if err := enc.Encode(m); err != nil {
		fatalf("Error writing %s: %v", destPath, err)
	}

	sayNotStored()
	fmt.Fprintf(os.Stderr, "Wrote %s\n", destPath)
	if partial {
		f.Close()
		os.Exit(2)
	}
}

// runPatchDirToDir scans source directory and reconciles dest to match.
// Outputs the computed diff to stdout.
func runPatchDirToDir(srcDir, destDir string, mode scan.ScanMode, dryRun, noStore, storeRemovals, quiet bool, sources []string, trust bool) {
	// SRC is scanned, then stored, and the run goes on only if every file
	// in it was read and stored as scanned: a file it couldn't take is
	// refused before anything is stored or changed (refuseUntakenSource),
	// as missing content is. Through 1.0.26 such a file was skipped as an
	// entry with no C4 ID and the rest of DEST was made to match, exit 0.
	// A dry run stores nothing: its plan reads SRC directly. Through 1.0.26
	// it ran SRC's store pass before planning.
	shouldStore := !noStore && !dryRun && mode == scan.ModeFull
	targetManifest := scanDirectory(srcDir, mode, false, nil, "", nil)
	refuseUntakenSource(srcDir, destDir, untakenFiles(targetManifest, mode), "couldn't be read")
	if shouldStore && storeManifestContent(targetManifest, srcDir) {
		refuseUntakenSource(srcDir, destDir, untakenFiles(targetManifest, mode), "couldn't be stored as scanned")
	}

	// Scan dest for diff output and content source.
	var destManifest *c4m.Manifest
	if info, err := os.Stat(destDir); err == nil && info.IsDir() {
		destManifest = resolveManifestOrDir(destDir, scan.ModeFull)
	} else {
		destManifest = c4m.NewManifest()
	}

	s := reconcileStore(noStore)

	// Capture dest's prior state before anything is applied.
	preID := maybeCapturePreState(s, destManifest, targetManifest, destDir, noStore, dryRun)

	var opts []reconcile.Option
	opts = append(opts, reconcile.WithDryRun(dryRun))
	// The prior state was captured above, or the run was refused there,
	// or --no-store said to go on without keeping: c4 patch has settled
	// what is kept before Apply, so Apply is told not to ask again.
	opts = append(opts, reconcile.WithoutKeeping())
	opts = append(opts, reconcile.WithTrustedMetadata(trust))
	opts = append(opts, reconcile.WithSyncMode(store.SyncBatch))
	opts = append(opts, reconcile.WithSource(reconcile.NewDirSource(targetManifest, srcDir)))
	opts = append(opts, reconcile.WithSource(reconcile.NewDirSource(destManifest, destDir)))

	if s != nil {
		opts = append(opts, reconcile.WithSource(s))
	}
	if storeRemovals && s != nil {
		opts = append(opts, reconcile.WithStoreRemovals(s))
	}

	for _, src := range sources {
		if isDirectory(src) {
			srcManifest := resolveManifestOrDir(src, scan.ModeFull)
			opts = append(opts, reconcile.WithSource(reconcile.NewDirSource(srcManifest, src)))
		}
	}

	r := reconcile.New(opts...)
	plan, err := r.Plan(targetManifest, destDir)
	if err != nil {
		fatalf("Error planning reconciliation: %v", err)
	}

	exitIfIncomplete(plan)

	refused := reportRefused(plan.Refused)
	reportCollisionCandidates(plan)
	reportUnknownContent(destDir, targetManifest, plan.Refused)

	if dryRun {
		printChangeset(destManifest, targetManifest, destDir, quiet, nil, refused)
		fmt.Fprintf(os.Stderr, "%d operations planned\n", len(plan.Operations))
		for _, op := range plan.Operations {
			fmt.Fprintf(os.Stderr, "  %s %s\n", opName(op.Type), op.Path)
		}
		return
	}

	result, err := r.Apply(plan, destDir)
	if err != nil {
		fatalf("Error applying reconciliation: %v", err)
	}
	barrierErr := barrierAfterApply(s)

	printChangeset(destManifest, targetManifest, destDir, quiet, result, refused)
	reportResult(destDir, result)
	reportPreState(preID, destDir)
	sayNotStored()
	exitIfBarrierFailedAfterApply(destDir, result, barrierErr)
	exitIfFailed(result)
	exitIfRefused(refused)
}

// refuseUntakenSource ends a `c4 patch SRC/ DEST/` run whose scan or store
// pass couldn't take every file in SRC, before DEST is scanned, captured
// or changed: exit 2 (the exit `c4 id SRC` gives the same tree), the files
// named on stderr, nothing on stdout.
func refuseUntakenSource(srcDir, destDir string, paths []string, why string) {
	if len(paths) == 0 {
		return
	}
	const shown = 5
	list := strings.Join(paths, ", ")
	if len(paths) > shown {
		list = fmt.Sprintf("%s, and %d more", strings.Join(paths[:shown], ", "), len(paths)-shown)
	}
	fmt.Fprintf(os.Stderr, "Error: %s: %s %s: %s; %s is untouched\n",
		dirWithSlash(srcDir), count(len(paths), "file", "files"), why, list, dirWithSlash(destDir))
	os.Exit(2)
}

// dirWithSlash writes a folder argument as one, ending in "/".
func dirWithSlash(dir string) string {
	return strings.TrimRight(dir, "/") + "/"
}

// runPatchChain handles 3+ args: multi-file chain resolution (original behavior).
func runPatchChain(paths []string, n int, ergonomic bool) {
	var allSections []*c4m.PatchSection

	for _, path := range paths {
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
		fatalf("Error: no content found")
	}

	// Prepending a backfilled base keeps -n numbering relative to the
	// file's own sections.
	if backfilled := backfillBase(allSections); len(backfilled) > len(allSections) {
		allSections = backfilled
		if n > 0 {
			n++
		}
	}

	var manifest *c4m.Manifest
	fatalOnInvalidEntry("Error resolving chain", func() { manifest = c4m.ResolvePatchChain(allSections, n) })
	outputManifest(manifest, ergonomic)
}

// resolveC4m loads a c4m file and resolves any patch chain to a final manifest.
func resolveC4m(path string) *c4m.Manifest {
	data, err := os.ReadFile(path)
	if err != nil {
		fatalf("Error reading %s: %v", path, err)
	}

	sections, err := c4m.DecodePatchChain(bytes.NewReader(data))
	if err != nil {
		// Not a patch chain -- try loading as plain manifest.
		m, err2 := loadManifest(path)
		if err2 != nil {
			fatalf("Error loading %s: %v", path, err2)
		}
		return m
	}

	if len(sections) == 0 {
		// No patch sections -- load as plain manifest.
		m, err := loadManifest(path)
		if err != nil {
			fatalf("Error loading %s: %v", path, err)
		}
		return m
	}

	var m *c4m.Manifest
	fatalOnInvalidEntry("Error resolving "+path, func() { m = c4m.ResolvePatchChain(backfillBase(sections), 0) })
	return m
}

// opName returns a human-readable name for a reconcile operation type.
func opName(op reconcile.Op) string {
	switch op {
	case reconcile.OpMkdir:
		return "mkdir"
	case reconcile.OpCreate:
		return "create"
	case reconcile.OpMove:
		return "move"
	case reconcile.OpSymlink:
		return "symlink"
	case reconcile.OpChmod:
		return "chmod"
	case reconcile.OpChtimes:
		return "chtimes"
	case reconcile.OpRemove:
		return "remove"
	case reconcile.OpRmdir:
		return "rmdir"
	default:
		return "unknown"
	}
}

// runPatchReverse reverts a directory to a stored prior state. The first
// argument is either a changeset file — its first bare C4 ID (OldID) names
// the prior state — or the manifest ID printed by "prior state stored".
func runPatchReverse(source, dirPath string, storeRemovals, noStore bool, dryRun, quiet bool, sources []string, trust bool) {
	if !isDirectory(dirPath) {
		fatalf("Error: %s is not a directory", dirPath)
	}

	s := reconcileStore(noStore)
	if s == nil {
		fatalf("Error: no content store configured (needed to load the prior state manifest)")
	}

	// Resolve the revert target: changeset file or stored manifest ID.
	var targetManifest *c4m.Manifest
	var sections []*c4m.PatchSection
	if _, err := os.Stat(source); err == nil {
		data, err := os.ReadFile(source)
		if err != nil {
			fatalf("Error reading %s: %v", source, err)
		}
		sections, err = c4m.DecodePatchChain(bytes.NewReader(data))
		if err != nil {
			fatalf("Error decoding %s: %v", source, err)
		}
		if len(sections) == 0 {
			fatalf("Error: changeset is empty")
		}
		// The OldID is the BaseID of the first section (or we compute it
		// from the section: no base reference means it IS the base).
		oldID := sections[0].BaseID
		if oldID.IsNil() {
			base := &c4m.Manifest{Version: "1.0", Entries: sections[0].Entries}
			oldID = base.ComputeC4ID()
		}
		targetManifest = manifestFromStore(s, oldID)
	} else if looksLikeC4ID(source) {
		id, err := c4.Parse(source)
		if err != nil {
			fatalf("Error: invalid C4 ID: %v", err)
		}
		targetManifest = manifestFromStore(s, id)
	} else {
		fatalf("Error: %s is neither a changeset file nor a C4 ID", source)
	}

	// A one-level root record expands into the full tree through the
	// stored per-directory records. The whole tree or nothing: applying a
	// partially expanded one would remove every subtree the store lacks.
	targetManifest, missing := expandIfRecord(targetManifest, s)
	requireCompleteTree(source, missing)
	validateRevertTarget(targetManifest)

	// Scan current directory state.
	currentManifest := resolveManifestOrDir(dirPath, scan.ModeFull)

	// Drift check (changeset form only): has the directory changed since
	// the forward patch? The state after it is the changeset applied to
	// the prior state its first line names, which is targetManifest, just
	// loaded and expanded by that C4 ID; a first section with no base line
	// is a state itself. Through 1.0.26 the changeset was resolved alone,
	// as if its patch were the whole tree, so every revert by a changeset
	// file warned of drift.
	if sections != nil {
		chain := sections
		if !sections[0].BaseID.IsNil() {
			chain = append([]*c4m.PatchSection{{Entries: targetManifest.Entries, RangeData: targetManifest.RangeData}}, readReference(sections)...)
		}
		var changesetManifest *c4m.Manifest
		fatalOnInvalidEntry("Error resolving "+source, func() { changesetManifest = c4m.ResolvePatchChain(chain, 0) })
		if currentManifest.ComputeC4ID() != changesetManifest.ComputeC4ID() {
			fmt.Fprintf(os.Stderr, "Warning: directory has changed since this patch was applied.\n")
			fmt.Fprintf(os.Stderr, "Reverting will also undo changes made after the original patch.\n")
		}
	}

	// Capture the current (pre-revert) state — the revert itself is
	// revertible.
	preID := maybeCapturePreState(s, currentManifest, targetManifest, dirPath, noStore, dryRun)

	// Build content sources and reconcile.
	var opts []reconcile.Option
	opts = append(opts, reconcile.WithDryRun(dryRun))
	// The prior state was captured above, or the run was refused there,
	// or --no-store said to go on without keeping: c4 patch has settled
	// what is kept before Apply, so Apply is told not to ask again.
	opts = append(opts, reconcile.WithoutKeeping())
	opts = append(opts, reconcile.WithTrustedMetadata(trust))
	opts = append(opts, reconcile.WithSyncMode(store.SyncBatch))
	opts = append(opts, reconcile.WithSource(reconcile.NewDirSource(currentManifest, dirPath)))
	opts = append(opts, reconcile.WithSource(s))
	if storeRemovals {
		opts = append(opts, reconcile.WithStoreRemovals(s))
	}

	for _, src := range sources {
		if isDirectory(src) {
			srcManifest := resolveManifestOrDir(src, scan.ModeFull)
			opts = append(opts, reconcile.WithSource(reconcile.NewDirSource(srcManifest, src)))
		}
	}

	r := reconcile.New(opts...)
	plan, err := r.Plan(targetManifest, dirPath)
	if err != nil {
		fatalf("Error planning reconciliation: %v", err)
	}

	exitIfIncomplete(plan)

	refused := reportRefused(plan.Refused)
	reportCollisionCandidates(plan)
	reportUnknownContent(dirPath, targetManifest, plan.Refused)

	if dryRun {
		printChangeset(currentManifest, targetManifest, dirPath, quiet, nil, refused)
		fmt.Fprintf(os.Stderr, "%d operations planned\n", len(plan.Operations))
		for _, op := range plan.Operations {
			fmt.Fprintf(os.Stderr, "  %s %s\n", opName(op.Type), op.Path)
		}
		return
	}

	result, err := r.Apply(plan, dirPath)
	if err != nil {
		fatalf("Error applying reconciliation: %v", err)
	}
	barrierErr := barrierAfterApply(s)

	printChangeset(currentManifest, targetManifest, dirPath, quiet, result, refused)
	reportResult(dirPath, result)
	reportPreState(preID, dirPath)
	exitIfBarrierFailedAfterApply(dirPath, result, barrierErr)
	exitIfFailed(result)
	exitIfRefused(refused)
}

// reconcileStore returns the store handle for a reconcile: the prompting
// ingest handle when the prior state will be captured (a configured store
// that can't be opened stops the command there), a silent open otherwise
// (--no-store must not prompt). Under --no-store the store is only a
// content source the user didn't ask to capture into, so one that can't
// be opened is an error only if the plan needs content from it, and the
// refusal then names it (storeOrUnopened).
func reconcileStore(noStore bool) store.Store {
	if noStore {
		return storeOrUnopened()
	}
	return getOrSetupStore()
}

// maybeCapturePreState captures dest's prior state unless there is
// nothing to capture (empty dest), nothing will be destroyed (dry run),
// or the user opted out (--no-store). With no store to hold it, a run
// that would leave some file's bytes in the result nowhere (keep.Lost) is
// refused before anything changes, the dry run too, unless the caller
// said --no-store for this run. A run that only renames, swaps, copies or
// renumbers loses nothing and goes on, with a warning that it can't be
// reverted: the bytes it moves are kept meanwhile in a hidden
// .c4-stage-* folder beside each file. Through 1.0.27 every such run went
// on with that warning, and removed and overwritten bytes were kept
// nowhere.
func maybeCapturePreState(s store.Store, current, target *c4m.Manifest, dirPath string, noStore, dryRun bool) c4.ID {
	if noStore || len(current.Entries) == 0 {
		return c4.ID{}
	}
	if s == nil {
		refuseUnkept(lostFiles(current, target), dirPath)
		// c4 patch SRC/ DEST/ says once, when it is done, that nothing
		// was stored (sayNotStored), in place of this warning.
		if !dryRun && !notStored {
			fmt.Fprintf(os.Stderr, "Warning: no content store configured — prior state not stored (use --no-store to silence)\n")
		}
		return c4.ID{}
	}
	if dryRun {
		return c4.ID{}
	}
	id, err := capturePreState(s, current, target, dirPath)
	if err != nil {
		fatalf("Error: %v", err)
	}
	return id
}

// capturePreState makes a reconcile revertible before it destroys
// anything. It stores dest content that would vanish (removed or
// overwritten), each directory's one-level record, the root record, and
// the pre-state manifest text, then issues the durability barrier — the
// prior state is on stable storage before Apply mutates the directory.
// Returns the pre-state manifest's C4 ID.
//
// Capture writes ride the batch barrier like every other ingest:
// durability is one default behavior (D2). See design/safety-defaults.md.
func capturePreState(s store.Store, current, target *c4m.Manifest, dirPath string) (c4.ID, error) {
	var notStored []string          // "PATH: why"
	var queued []string             // paths whose bytes this capture stored
	vanishing := map[c4.ID]string{} // C4 ID -> a path holding it, read back below
	for _, v := range vanishingFiles(current, target) {
		e, path := v.entry, v.path
		if v.unreadable {
			notStored = append(notStored, path+": unreadable")
			continue
		}
		if !s.Has(e.C4ID) {
			if why := storeFileEntry(s, e, path, filepath.Join(dirPath, filepath.FromSlash(path))); why != "" {
				notStored = append(notStored, path+": "+why)
				continue
			}
			queued = append(queued, path)
		}
		vanishing[e.C4ID] = path
	}
	if len(notStored) > 0 {
		return c4.ID{}, priorStateNotStored(notStored, nil)
	}
	return captureRecords(s, current, notStored, queued, vanishing)
}

// vanishingFile is a file in the destination whose bytes a reconcile to
// the target would remove or overwrite, keeping them nowhere in the tree.
type vanishingFile struct {
	path       string
	entry      *c4m.Entry
	unreadable bool // the scan couldn't read it, so nothing says where else its bytes are
}

// vanishingFiles lists, by path, the destination's files whose bytes would
// vanish in a reconcile of current to target. Content is vanishing if its
// ID appears nowhere among the target's files: the post-patch tree cannot
// supply it at revert time. So is content whose path the target overwrites
// with other bytes, unless a path keeps it unchanged: elsewhere in the
// target it is reached only by a copy, after its file is overwritten, and
// a run that stops between the two must still be revertible. (A path the
// target drops is moved, never copied, so a rename keeps its bytes.)
// Through 1.0.26 only the first kind was stored, and a run that lost such
// bytes printed a revert that could not restore them.
//
// A file the scan couldn't read has no C4 ID, so nothing says its bytes
// are anywhere else. The reconcile leaves it alone only where the target
// lists the same path with no C4 ID; anywhere else it is removed or
// overwritten. Through 1.0.26 it was skipped as if there were nothing to
// store, and then removed.
func vanishingFiles(current, target *c4m.Manifest) []vanishingFile {
	targetIDs := make(map[c4.ID]bool, len(target.Entries))
	for _, e := range target.Entries {
		if !e.IsDir() && !e.C4ID.IsNil() {
			targetIDs[e.C4ID] = true
		}
	}
	targetPaths := c4m.EntryPaths(target.Entries)
	currentPaths := c4m.EntryPaths(current.Entries)
	inPlace := make(map[c4.ID]bool)
	for path, e := range currentPaths {
		if t := targetPaths[path]; t != nil && !e.IsDir() && !e.C4ID.IsNil() && t.C4ID == e.C4ID {
			inPlace[e.C4ID] = true
		}
	}

	var out []vanishingFile
	for path, e := range currentPaths {
		if e.IsDir() || e.Target != "" {
			continue
		}
		if e.C4ID.IsNil() {
			if t := targetPaths[path]; e.Mode.IsRegular() && (t == nil || !t.C4ID.IsNil()) {
				out = append(out, vanishingFile{path: path, entry: e, unreadable: true})
			}
			continue
		}
		t := targetPaths[path]
		overwritten := t != nil && t.C4ID != e.C4ID && !inPlace[e.C4ID]
		if targetIDs[e.C4ID] && !overwritten {
			continue
		}
		out = append(out, vanishingFile{path: path, entry: e})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].path < out[j].path })
	return out
}

// lostFiles lists, by path, the destination's files whose bytes a
// reconcile of current to target would leave in the result nowhere
// (keep.Lost): removed or written over, with their C4 ID among none of the
// target's files, or unreadable. A file the target lists at the same path
// with no C4 ID is left alone, so it is not lost. This is narrower than
// vanishingFiles, which the capture stores for the revert: bytes a swap or
// renumber moves to another path are not lost, only moved.
func lostFiles(current, target *c4m.Manifest) []string {
	targetIDs := keep.TargetIDs(target.Entries)
	targetPaths := c4m.EntryPaths(target.Entries)
	var lost []string
	for path, e := range c4m.EntryPaths(current.Entries) {
		if e.IsDir() || e.Target != "" {
			continue
		}
		if e.C4ID.IsNil() {
			if t := targetPaths[path]; t != nil && !t.IsDir() && t.C4ID.IsNil() {
				continue
			}
			if !e.Mode.IsRegular() {
				continue
			}
		}
		if keep.Lost(e.C4ID, targetIDs) {
			lost = append(lost, path)
		}
	}
	sort.Strings(lost)
	return lost
}

// refuseUnkept ends the run, rc 1, before anything changes, when a
// reconcile would leave files' bytes in the result nowhere and no store
// would keep them, naming them (the first five, then how many more) and
// --no-store.
func refuseUnkept(files []string, dirPath string) {
	if len(files) == 0 {
		return
	}
	names := make([]string, 0, 5)
	for i, f := range files {
		if i == 5 {
			names = append(names, fmt.Sprintf("and %d more", len(files)-5))
			break
		}
		names = append(names, f)
	}
	what := "1 file"
	if len(files) > 1 {
		what = fmt.Sprintf("%d files", len(files))
	}
	fatalf("Error: %s: the bytes of %s would be lost (%s): removed or written over, with no copy left in the result, and no content store is configured to keep them; "+
		"nothing was changed. Set C4_STORE to keep them, or pass --no-store to go on without keeping them.",
		dirWithSlash(dirPath), what, strings.Join(names, ", "))
}

// captureRecords stores the directory records and the pre-state manifest
// after capturePreState has stored the vanishing files, then publishes
// and reads them back. Returns the pre-state manifest's C4 ID.
func captureRecords(s store.Store, current *c4m.Manifest, notStored, queued []string, vanishing map[c4.ID]string) (c4.ID, error) {
	// Directory records make changeset-based -r work on nested trees.
	// Guided scans leave directory IDs nil — compute them deepest-first
	// so parent records embed child directory IDs.
	var dirs []*c4m.Entry
	for _, e := range current.Entries {
		if e.IsDir() {
			dirs = append(dirs, e)
		}
	}
	sort.SliceStable(dirs, func(i, j int) bool { return dirs[i].Depth > dirs[j].Depth })
	for _, e := range dirs {
		if !e.C4ID.IsNil() && s.Has(e.C4ID) {
			continue
		}
		if id := storeDirectoryC4m(current, e, s); e.C4ID.IsNil() {
			e.C4ID = id
		}
	}

	id := storeManifestSelf(s, current)
	// The barrier publishes everything above. If it fails, the prior state
	// is not in the store and the run stops before anything is changed.
	// Through 1.0.26 a failed barrier was a warning: the reconcile went on
	// to remove the files, -s skipped them because the store counted its
	// unpublished objects as held, and "prior state stored" was printed
	// over bytes left only in the store's temporary files.
	if sy, ok := s.(store.Syncer); ok {
		if err := sy.Sync(); err != nil {
			for _, p := range queued {
				notStored = append(notStored, p+": the store's write barrier failed")
			}
			return c4.ID{}, priorStateNotStored(notStored, err)
		}
	}
	// Every vanishing file's bytes are then read back from s and checked
	// against their C4 ID. A batching store counts an object queued for
	// its barrier as held, and serves it from the queue, so the read comes
	// after a barrier that succeeded, when nothing is queued: it reads
	// what the store holds. It also catches a store whose Has says yes for
	// an object it cannot serve (a folder at the object's path).
	for cid, path := range vanishing {
		if err := readsBack(s, cid); err != nil {
			notStored = append(notStored, fmt.Sprintf("%s: not readable back from the store (%s): %v", path, cid, err))
		}
	}
	if len(notStored) > 0 {
		return c4.ID{}, priorStateNotStored(notStored, nil)
	}
	return id, nil
}

// priorStateNotStored is the error for a prior state the store does not
// hold, naming each file whose bytes it could not store, and the barrier's
// error if that failed. Nothing has been changed.
func priorStateNotStored(notStored []string, err error) error {
	sort.Strings(notStored)
	cause := fmt.Sprintf("%d files", len(notStored))
	if len(notStored) == 1 {
		cause = "1 file"
	}
	if err != nil {
		cause = err.Error()
	}
	msg := "prior state not stored, nothing changed: " + cause
	for _, n := range notStored {
		msg += "\n  not stored: " + n
	}
	return errors.New(msg)
}

// readsBack reads id's bytes from s and checks they hash to id.
func readsBack(s store.Store, id c4.ID) error {
	rc, err := store.NewValidating(s).Open(id)
	if err != nil {
		return err
	}
	defer rc.Close()
	_, err = io.Copy(io.Discard, rc)
	return err
}

// validateRevertTarget refuses a prior state whose description is
// incomplete: a directory entry with content (a non-empty ID) but no
// children after expansion means its record is missing from the store —
// reconciling toward it would silently delete that directory's contents.
func validateRevertTarget(m *c4m.Manifest) {
	empty := c4.Identify(bytes.NewReader(nil))
	for _, e := range m.Entries {
		if !e.IsDir() || e.C4ID.IsNil() || e.C4ID == empty {
			continue
		}
		if len(m.Children(e)) == 0 {
			fatalf("Error: prior state incomplete: no stored record for directory %s (%s)", e.Name, e.C4ID)
		}
	}
}

// manifestFromStore loads and decodes a manifest stored by a prior
// state capture (or c4 id -s).
func manifestFromStore(s store.Store, id c4.ID) *c4m.Manifest {
	// "Not found" only when the store reports it absent: a store that
	// can't be read (Has answers false there too) prints its error below.
	data, err := readVerified(s, id)
	if errors.Is(err, fs.ErrNotExist) {
		fatalf("Error: prior state manifest %s not found in store\n"+
			"Was the prior state stored? (default unless --no-store)", id)
	}
	if err != nil {
		fatalf("Error loading prior state manifest: %v", err)
	}
	m, err := c4m.DecodeResolved(bytes.NewReader(data), s)
	if err != nil {
		fatalf("Error decoding prior state manifest: %v", err)
	}
	return m
}

// reportPreState prints the revert hint after a successful apply.
func reportPreState(id c4.ID, dirPath string) {
	if id.IsNil() {
		return
	}
	fmt.Fprintf(os.Stderr, "prior state stored: %s (revert: c4 patch -r %s %s)\n", id, id, dirPath)
}

// exitIfFailed exits nonzero when any operation failed. The summary and
// the revert hint print first: a partial apply is exactly when the
// prior state matters.
func exitIfFailed(result *reconcile.Result) {
	if len(result.Errors) > 0 {
		os.Exit(1)
	}
}

// reportResult prints a reconciliation summary to stderr.
// reportUnknownContent says, in one stderr line, which file entries of the
// target have a null C4 ID: content the c4m doesn't know, which reconcile
// leaves as it is (it creates nothing for such an entry and never
// overwrites an existing file). The line gives the count and the first
// paths, in the form of the normaliser's "normalized:" lines ("skipped:"); entries
// already refused for a fold are left to that report. rc and stdout are
// unchanged. Through 1.0.26 nothing named these entries.
func reportUnknownContent(dirPath string, target *c4m.Manifest, refused []reconcile.Refusal) {
	under := func(p string) bool {
		for _, r := range refused {
			if p == r.Path || (strings.HasSuffix(r.Path, "/") && strings.HasPrefix(p, r.Path)) {
				return true
			}
		}
		return false
	}
	var paths []string
	for _, e := range target.Entries {
		if e.IsDir() || e.IsSymlink() || e.IsSequence || !e.C4ID.IsNil() {
			continue
		}
		p := target.EntryPath(e)
		if under(p) {
			continue
		}
		paths = append(paths, p)
	}
	if len(paths) == 0 {
		return
	}
	sort.Strings(paths)
	const shown = 5
	list := strings.Join(paths, ", ")
	if len(paths) > shown {
		list = fmt.Sprintf("%s, and %d more", strings.Join(paths[:shown], ", "), len(paths)-shown)
	}
	if len(paths) == 1 {
		fmt.Fprintf(os.Stderr, "skipped: %s: 1 entry with a null C4 ID, left as it is: %s\n", dirPath, list)
		return
	}
	fmt.Fprintf(os.Stderr, "skipped: %s: %d entries with a null C4 ID, left as they are: %s\n", dirPath, len(paths), list)
}

// printChangeset prints the changeset on stdout, or says on stderr why
// there is none. c4 patch prints a changeset on stdout only when the
// destination now equals the target (and, for --dry-run, only for a plan
// that would pass); anything else prints nothing on stdout, with the reason
// on stderr. A refusal before any change never reaches here. result is nil
// for a dry run; refused counts the entries the fold probe refused. -q
// prints neither. Through 1.0.26 the changeset was printed before the plan,
// so a refused plan, a run that failed part way and a run with refused
// names each left on stdout a changeset naming changes that were not made.
func printChangeset(current, target *c4m.Manifest, dirPath string, quiet bool, result *reconcile.Result, refused int) {
	if quiet {
		return
	}
	failed := 0
	if result != nil {
		failed = len(result.Errors)
	}
	if failed == 0 && refused == 0 {
		diff := c4m.PatchDiff(current, target)
		if !diff.IsEmpty() {
			fmt.Println(diff.OldID)
			if err := c4m.NewEncoder(os.Stdout).Encode(diff.Patch); err != nil {
				fatalf("Error writing the changeset: %v (%s was changed)", err, dirPath)
			}
		}
		return
	}
	var why []string
	if result != nil {
		why = append(why, count(result.Created+result.Moved+result.Updated+result.Removed, "change", "changes")+" made")
	}
	if failed > 0 {
		why = append(why, fmt.Sprintf("%d failed", failed))
	}
	if refused > 0 {
		why = append(why, count(refused, "entry", "entries")+" refused")
	}
	if result == nil {
		fmt.Fprintf(os.Stderr, "no changeset: the plan does not reach the target: %s\n", strings.Join(why, ", "))
		return
	}
	fmt.Fprintf(os.Stderr, "no changeset: %s is not the target: %s\n", dirPath, strings.Join(why, ", "))
}

// count says n and its noun: "1 entry", "2 entries".
func count(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func reportResult(dirPath string, result *reconcile.Result) {
	fmt.Fprintf(os.Stderr, "Reconciled %s:", dirPath)
	if result.Created > 0 {
		fmt.Fprintf(os.Stderr, " %d created", result.Created)
	}
	if result.Moved > 0 {
		fmt.Fprintf(os.Stderr, " %d moved", result.Moved)
	}
	if result.Updated > 0 {
		fmt.Fprintf(os.Stderr, " %d updated", result.Updated)
	}
	if result.Removed > 0 {
		fmt.Fprintf(os.Stderr, " %d removed", result.Removed)
	}
	if result.Skipped > 0 {
		fmt.Fprintf(os.Stderr, " %d skipped", result.Skipped)
	}
	if len(result.Errors) > 0 {
		fmt.Fprintf(os.Stderr, " %d errors", len(result.Errors))
	}
	fmt.Fprintln(os.Stderr)

	for _, e := range result.Errors {
		fmt.Fprintf(os.Stderr, "  error: %v\n", e)
	}
}

// reportRefused names, on stderr, every target entry the destination
// folds onto a sibling's name, and returns how many entries were refused.
func reportRefused(refused []reconcile.Refusal) int {
	n := 0
	for _, r := range refused {
		n += r.Entries
		if r.Entries > 1 {
			fmt.Fprintf(os.Stderr, "refused: %s (%d entries): %s\n", r.Path, r.Entries, r.Reason)
		} else {
			fmt.Fprintf(os.Stderr, "refused: %s: %s\n", r.Path, r.Reason)
		}
	}
	return n
}

// exitIfRefused ends a run that wrote everything it could but refused some
// entries with exit 2, the code for a description the run could not fully
// realise.
func exitIfRefused(n int) {
	if n > 0 {
		fmt.Fprintf(os.Stderr, "partial: %d entries refused (names this folder takes for another's); the rest is written\n", n)
		os.Exit(2)
	}
}

// reportCollisionCandidates names, on stderr, sibling names that differ
// only in case and were not measured: in a dry run, which writes nothing
// and so does not probe the destination; or where the probe could not run.
func reportCollisionCandidates(plan *reconcile.Plan) {
	for _, c := range plan.MayCollide {
		fmt.Fprintf(os.Stderr, "may collide: %s with %s (not measured)\n", c.Path, c.With)
	}
	if len(plan.MayCollide) > 0 {
		fmt.Fprintf(os.Stderr, "a real run measures every folder, and also catches folds this hint cannot predict (Unicode forms)\n")
	}
	for _, c := range plan.Unmeasured {
		dir := c.Path
		if dir == "" {
			dir = "the destination"
		}
		fmt.Fprintf(os.Stderr, "not measured: %s: %s; its names are written as named\n", dir, c.Err)
	}
}

// exitIfIncomplete reports what a plan is missing and exits 1, before
// anything is applied: content no source holds, by C4 ID, and the folded
// ranges it cannot write, each named with its reason.
func exitIfIncomplete(plan *reconcile.Plan) {
	if plan.IsComplete() {
		return
	}
	if len(plan.Ranges) > 0 {
		refuseRanges(plan.Ranges)
	}
	fmt.Fprintf(os.Stderr, "Missing content for %d entries:\n", len(plan.Missing))
	for _, id := range plan.Missing {
		fmt.Fprintf(os.Stderr, "  %s\n", id)
	}
	os.Exit(1)
}

// destBy observes the destination for listings.Expand from patch's own
// scan of it, current: everything the scan lists under the folder at path.
// Under -c a file's C4 ID is the guide's when its size and mtime match, so
// a folder derived from such files (Expand derives every folder from its
// children, never from a folder line the scan copied) is trusted exactly
// as far as they are, by the caller's stated choice.
func destBy(current *c4m.Manifest) listings.Dest {
	paths := c4m.EntryPaths(current.Entries)
	return func(path string) *c4m.Manifest {
		d := paths[path]
		if d == nil || !d.IsDir() {
			return nil
		}
		sub := c4m.NewManifest()
		at := -1
		for i, e := range current.Entries {
			if e == d {
				at = i
				break
			}
		}
		for i := at + 1; i < len(current.Entries) && current.Entries[i].Depth > d.Depth; i++ {
			c := *current.Entries[i]
			c.Depth -= d.Depth + 1
			sub.AddEntry(&c)
		}
		return sub
	}
}

// expandFolders returns target with every folder carried by reference
// built from its listing (expandListings): the destination's own folder
// when it already derives to that C4 ID (destBy), else the store. When a
// listing is in neither, it reports each such folder, as missing content,
// and exits 1 before anything is written.
func expandFolders(target, current *c4m.Manifest, s store.Store) *c4m.Manifest {
	expanded, missing := expandListings(target, s, destBy(current))
	if len(missing) > 0 {
		fmt.Fprintf(os.Stderr, "Missing content for %d entries:\n", len(missing))
		for _, mr := range missing {
			fmt.Fprintf(os.Stderr, "  the listing of %s (%s): %s\n", mr.Path, mr.ID, mr.Why)
		}
		os.Exit(1)
	}
	return expanded
}

// refuseRanges reports the folded ranges a patch cannot write and exits 1,
// before anything is written: a range whose ID list neither the
// description nor the store holds (the missing content is the list), a
// range of symbolic links (a folded line records the members' targets as one
// range expression, not one per member, and links are not written from it),
// or one whose list does not name its frames.
func refuseRanges(ranges []reconcile.RangeProblem) {
	if len(ranges) == 0 {
		return
	}
	var noList, other []reconcile.RangeProblem
	for _, p := range ranges {
		if p.Reason == reconcile.RangeNoList {
			noList = append(noList, p)
		} else {
			other = append(other, p)
		}
	}
	if len(noList) > 0 {
		fmt.Fprintf(os.Stderr, "Missing content for %d entries:\n", len(noList))
		for _, p := range noList {
			fmt.Fprintf(os.Stderr, "  %s\n", p)
		}
	}
	if len(other) > 0 {
		fmt.Fprintf(os.Stderr, "Cannot write %d folded ranges; nothing written:\n", len(other))
		for _, p := range other {
			fmt.Fprintf(os.Stderr, "  %s\n", p)
		}
	}
	os.Exit(1)
}

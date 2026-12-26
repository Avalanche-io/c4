package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/internal/listings"
	"github.com/Avalanche-io/c4/reconcile"
	"github.com/Avalanche-io/c4/scan"
	"github.com/Avalanche-io/c4/store"
)

func runExplain(args []string) {
	if len(args) == 0 {
		explainUsage()
		return
	}

	switch args[0] {
	case "id":
		runExplainID(args[1:])
	case "diff":
		runExplainDiff(args[1:])
	case "patch":
		runExplainPatch(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "c4 explain: unknown command %q\n", args[0])
		explainUsage()
		os.Exit(1)
	}
}

func explainUsage() {
	fmt.Print(`c4 explain — see what a command would do, in plain language

Usage:
  c4 explain id <path>               What does this directory or c4m file contain?
  c4 explain diff <old> <new>         What changed between two states?
  c4 explain patch <target> [<dest>]  What would reconciliation do?

The explain command never modifies any files. It is always safe to run.
`)
}

// runExplainID describes a directory or c4m file in human terms.
func runExplainID(args []string) {
	fs := newFlags("explain id")
	modeFlag := fs.stringFlag("mode", 'm', "f", "Scan mode: s/1=structure, m/2=metadata, f/3=full")
	fs.parse(args)

	if len(fs.args) == 0 {
		fmt.Fprintf(os.Stderr, "Usage: c4 explain id <path>\n")
		os.Exit(1)
	}

	mode, err := scan.ParseScanMode(*modeFlag)
	if err != nil {
		fatalf("Error: %v", err)
	}

	p := fs.args[0]
	info, err := os.Lstat(p)
	if err != nil {
		fatalf("Error: %v", err)
	}

	var m *c4m.Manifest
	var label string

	if info.IsDir() {
		label = p
		gen := scan.NewGeneratorWithOptions(scan.WithMode(mode))
		m, err = gen.GenerateFromPath(p)
		if err != nil {
			fatalf("Error scanning %s: %v", p, err)
		}
	} else {
		label = filepath.Base(p)
		m, err = loadManifest(p)
		if err != nil {
			fatalf("Error loading %s: %v", p, err)
		}
	}

	if !info.IsDir() {
		// A c4m says what it describes; whether that is all here comes
		// first. A folder's own files are.
		s := openConfiguredStoreOrExit()
		var missing []listings.Missing
		m, missing = expandListings(m, s, nil)
		fmt.Println(stateOf(label, m, missing, func(id c4.ID) bool { return s != nil && s.Has(id) }))
	}

	files, dirs, totalSize := manifestStats(m)
	fmt.Printf("Scanning %s: %s in %s (%s)\n", label,
		pluralize(files, "file"), pluralize(dirs, "directory", "directories"),
		formatBytes(totalSize))
	fmt.Println()
	fmt.Println("This produces a c4m file — a text description of every file:")
	fmt.Println("  permissions  timestamp  size  name  identity")
	fmt.Println()
	fmt.Printf("Save it:  c4 id %s > %s\n", p, suggestC4mName(p))
	fmt.Printf("Diff it:  c4 diff %s %s\n", suggestC4mName(p), p)
}

// runExplainDiff shows a human-readable summary of changes between two states.
func runExplainDiff(args []string) {
	fs := newFlags("explain diff")
	modeFlag := fs.stringFlag("mode", 'm', "f", "Scan mode for directories: s/m/f")
	fs.parse(args)

	if len(fs.args) != 2 {
		fmt.Fprintf(os.Stderr, "Usage: c4 explain diff <old> <new>\n")
		os.Exit(1)
	}

	mode, err := scan.ParseScanMode(*modeFlag)
	if err != nil {
		fatalf("Error: %v", err)
	}

	oldArg, newArg := fs.args[0], fs.args[1]
	oldManifest, newManifest := smartResolve(oldArg, newArg, mode)

	// The listings the comparison needs are read, or explain stops, as
	// c4 diff does. The rest (a folder alike on both sides, or on one side
	// only) are read to be counted. Through 1.0.28 the files of a folder
	// given as one line were left out, and two trees that differed only
	// inside one had "No differences".
	oldManifest, newManifest = readComparedListings(oldManifest, newManifest)
	var unlisted []listings.Missing
	for _, m := range []**c4m.Manifest{&oldManifest, &newManifest} {
		if byReferenceCount(*m) == 0 {
			continue
		}
		whole, missing := expandListings(*m, storeOrUnopened(), nil)
		*m, unlisted = whole, append(unlisted, missing...)
	}

	oldFiles, _, _ := manifestStats(oldManifest)
	newFiles, _, _ := manifestStats(newManifest)

	fmt.Printf("Comparing %s (%s) against %s (%s):\n",
		oldArg, pluralize(oldFiles, "file"),
		newArg, pluralize(newFiles, "file"))
	for _, m := range unlisted {
		fmt.Printf("  not counted: %s\n", listingLine(m))
	}

	// Build path-keyed maps for detailed comparison.
	oldMap := make(map[string]*c4m.Entry)
	buildEntryMap(oldManifest, oldMap)
	newMap := make(map[string]*c4m.Entry)
	buildEntryMap(newManifest, newMap)

	type modifiedEntry struct {
		path    string
		oldSize int64
		newSize int64
	}
	type simpleEntry struct {
		path string
		size int64
	}

	var modified []modifiedEntry
	var added []simpleEntry
	var removed []simpleEntry
	unchanged := 0

	for path, ne := range newMap {
		if ne.IsDir() {
			continue
		}
		oe, exists := oldMap[path]
		if !exists {
			added = append(added, simpleEntry{path, ne.Size})
			continue
		}
		if ne.C4ID != oe.C4ID {
			modified = append(modified, modifiedEntry{path, oe.Size, ne.Size})
		} else {
			unchanged++
		}
	}

	for path, oe := range oldMap {
		if oe.IsDir() {
			continue
		}
		if _, exists := newMap[path]; !exists {
			removed = append(removed, simpleEntry{path, oe.Size})
		}
	}

	// By path, so one comparison reads the same every time. Through 1.0.28
	// the files came in a different order on each run.
	sort.Slice(modified, func(i, j int) bool { return modified[i].path < modified[j].path })
	sort.Slice(added, func(i, j int) bool { return added[i].path < added[j].path })
	sort.Slice(removed, func(i, j int) bool { return removed[i].path < removed[j].path })

	fmt.Println()

	if len(modified) > 0 {
		fmt.Printf("  %s modified\n", pluralize(len(modified), "file"))
		for _, e := range modified {
			fmt.Printf("    %-30s %s -> %s\n", e.path, formatBytes(e.oldSize), formatBytes(e.newSize))
		}
	}
	if len(added) > 0 {
		fmt.Printf("  %s added\n", pluralize(len(added), "file"))
		for _, e := range added {
			fmt.Printf("    %-30s %s\n", e.path, formatBytes(e.size))
		}
	}
	if len(removed) > 0 {
		fmt.Printf("  %s removed\n", pluralize(len(removed), "file"))
		for _, e := range removed {
			fmt.Printf("    %-30s %s\n", e.path, formatBytes(e.size))
		}
	}

	if len(modified) == 0 && len(added) == 0 && len(removed) == 0 {
		fmt.Println("  No differences.")
	}

	if unchanged > 0 {
		fmt.Printf("\n%s unchanged.\n", pluralize(unchanged, "file"))
	}
}

// runExplainPatch shows a human-readable reconciliation plan.
func runExplainPatch(args []string) {
	fs := newFlags("explain patch")
	modeFlag := fs.stringFlag("mode", 'm', "f", "Scan mode for directory arguments: s/m/f")
	sources := fs.stringArrayFlag("source", "Additional content source paths (repeatable)")
	fs.parse(args)

	if len(fs.args) == 0 || len(fs.args) > 2 {
		fmt.Fprintf(os.Stderr, "Usage: c4 explain patch <target> [<dest>]\n")
		os.Exit(1)
	}

	// The store patch would read from, opened before anything is narrated:
	// a configured store that can't be opened stops explain as it stops
	// patch, with nothing printed.
	s := openConfiguredStoreOrExit()

	mode, err := scan.ParseScanMode(*modeFlag)
	if err != nil {
		fatalf("Error: %v", err)
	}

	targetArg := fs.args[0]
	targetManifest := resolveManifestOrDir(targetArg, mode)
	isC4m := !isDirectory(targetArg)

	// Single arg: describe the manifest without reconciliation.
	if len(fs.args) == 1 {
		if isC4m {
			var missing []listings.Missing
			targetManifest, missing = expandListings(targetManifest, s, nil)
			fmt.Println(stateOf(targetArg, targetManifest, missing, func(id c4.ID) bool { return s != nil && s.Has(id) }))
		}
		targetFiles, _, targetSize := manifestStats(targetManifest)
		fmt.Printf("Target: %s (%s, %s)\n", targetArg,
			pluralize(targetFiles, "file"), formatBytes(targetSize))
		fmt.Println()
		fmt.Println("Provide a destination directory to see the reconciliation plan:")
		fmt.Printf("  c4 explain patch %s ./dest/\n", targetArg)
		return
	}

	destArg := fs.args[1]

	// Load or scan the destination.
	var destManifest *c4m.Manifest
	if info, serr := os.Stat(destArg); serr == nil && info.IsDir() {
		destManifest = scanDest(destArg, "") // every file hashed; the target is never an implicit guide
	} else {
		destManifest = c4m.NewManifest()
	}

	// A folder given as one line is counted by what it holds, as c4 patch
	// builds it. A listing neither the destination nor the store has stops
	// explain as it stops patch, after saying how far the c4m is here.
	// Through 1.0.28 the folder's files were left out of every count.
	whole, unlisted := expandListings(targetManifest, s, destBy(destManifest))
	if len(unlisted) > 0 {
		fmt.Println(stateOf(targetArg, whole, unlisted, func(id c4.ID) bool { return s != nil && s.Has(id) }))
		refuseIncomplete("this description", unlisted)
	}
	targetManifest = whole

	// What the plan patch would make lacks, from the same sources, so
	// explain never refuses what patch accepts. Content the destination
	// already holds under another name counts as local (patch moves it), as
	// does the store and any --source path.
	opts := []reconcile.Option{
		reconcile.WithTrustedMetadata(true),
		reconcile.WithSource(reconcile.NewDirSource(destManifest, destArg)),
	}
	if s != nil {
		opts = append(opts, reconcile.WithSource(s))
	}
	for _, src := range *sources {
		if isDirectory(src) {
			srcManifest := resolveManifestOrDir(src, scan.ModeFull)
			opts = append(opts, reconcile.WithSource(reconcile.NewDirSource(srcManifest, src)))
		}
	}
	plan, err := reconcile.New(opts...).Plan(targetManifest, destArg)
	if err != nil {
		fatalf("Error planning reconciliation: %v", err)
	}
	missing := make(map[c4.ID]bool, len(plan.Missing))
	for _, id := range plan.Missing {
		missing[id] = true
	}
	if isC4m {
		fmt.Println(stateOf(targetArg, targetManifest, nil, func(id c4.ID) bool { return !missing[id] }))
	}

	fmt.Printf("Reconciling %s to match %s:\n", destArg, targetArg)

	// Compare using entry maps — this works regardless of store availability.
	targetMap := make(map[string]*c4m.Entry)
	buildEntryMap(targetManifest, targetMap)
	destMap := make(map[string]*c4m.Entry)
	buildEntryMap(destManifest, destMap)

	var createCount, updateCount, removeCount, skipCount int
	var createSize, removeSize int64

	for path, te := range targetMap {
		if te.IsDir() {
			continue
		}
		de, exists := destMap[path]
		if !exists {
			createCount++
			if te.Size > 0 {
				createSize += te.Size
			}
			continue
		}
		if !te.C4ID.IsNil() && te.C4ID != de.C4ID {
			updateCount++
		} else {
			skipCount++
		}
	}

	for path, de := range destMap {
		if de.IsDir() {
			continue
		}
		if _, exists := targetMap[path]; !exists {
			removeCount++
			if de.Size > 0 {
				removeSize += de.Size
			}
		}
	}

	fmt.Println()
	if createCount > 0 {
		fmt.Printf("  %s to create (%s)\n",
			pluralize(createCount, "file"), formatBytes(createSize))
	}
	if updateCount > 0 {
		fmt.Printf("  %s to update\n", pluralize(updateCount, "file"))
	}
	if removeCount > 0 {
		fmt.Printf("  %s to remove (%s)\n",
			pluralize(removeCount, "file"), formatBytes(removeSize))
	}
	if skipCount > 0 {
		fmt.Printf("  %s already correct — skipping\n", pluralize(skipCount, "file"))
	}

	if createCount == 0 && updateCount == 0 && removeCount == 0 {
		fmt.Println("  Already up to date — nothing to do.")
	}

	var missingCount int
	var missingSize int64
	for _, te := range targetMap {
		if te.IsDir() || te.C4ID.IsNil() || !missing[te.C4ID] {
			continue
		}
		missingCount++
		if te.Size > 0 {
			missingSize += te.Size
		}
	}

	fmt.Println()
	if s == nil {
		fmt.Println("Store: not configured")
	} else {
		fmt.Printf("Store: %s\n", storeName(s))
	}
	if missingCount > 0 {
		fmt.Printf("Not local: %s (%s), looked for in the store, in %s and in any --source\n",
			pluralize(missingCount, "file"), formatBytes(missingSize), destArg)
	}

	if createCount > 0 || updateCount > 0 || removeCount > 0 {
		fmt.Println()
		fmt.Println("Run without 'explain' to apply.")
	}
}

// storeName names the store s for a person: a local store by its folder,
// any other by the setting that configured it. Through 1.0.28 explain
// printed the default store's path whichever store was configured.
func storeName(s store.Store) string {
	if t, ok := s.(interface{ Root() string }); ok {
		return t.Root()
	}
	if v := os.Getenv("C4_STORE"); v != "" {
		return v
	}
	return "the stores in ~/.c4/config"
}

// byReferenceCount is how many folders m carries by reference.
func byReferenceCount(m *c4m.Manifest) int {
	n := 0
	for _, e := range m.Entries {
		if carriedByReference(m, e) {
			n++
		}
	}
	return n
}

// manifestStats returns file count, directory count, and total file size.
func manifestStats(m *c4m.Manifest) (files, dirs int, totalSize int64) {
	for _, e := range m.Entries {
		if e.IsDir() {
			dirs++
		} else {
			files++
			if e.Size > 0 {
				totalSize += e.Size
			}
		}
	}
	return
}

// formatBytes formats a byte count with comma separators and a "bytes" suffix.
func formatBytes(n int64) string {
	if n < 0 {
		return "unknown size"
	}
	return commaFormat(n) + " bytes"
}

// commaFormat inserts commas into an integer for readability.
func commaFormat(n int64) string {
	if n < 0 {
		return "-" + commaFormat(-n)
	}
	s := fmt.Sprintf("%d", n)
	if len(s) <= 3 {
		return s
	}

	// Insert commas from right to left.
	var result []byte
	for i, ch := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			result = append(result, ',')
		}
		result = append(result, byte(ch))
	}
	return string(result)
}

// pluralize returns "N item" or "N items" as appropriate.
// Optional second argument provides custom plural form.
func pluralize(count int, singular string, plural ...string) string {
	if count == 1 {
		return fmt.Sprintf("%d %s", count, singular)
	}
	p := singular + "s"
	if len(plural) > 0 {
		p = plural[0]
	}
	return fmt.Sprintf("%s %s", commaFormat(int64(count)), p)
}

// suggestC4mName suggests a c4m filename for a given path.
func suggestC4mName(p string) string {
	base := filepath.Base(filepath.Clean(p))
	if base == "." || base == "/" {
		return "output.c4m"
	}
	return base + ".c4m"
}

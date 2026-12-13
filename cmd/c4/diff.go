package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/scan"
	"github.com/Avalanche-io/c4/store"
)

func runDiff(args []string) {
	fs := newFlags("diff")
	storeFlag := fs.boolFlag("store", 's', false, "Store content in the configured store")
	quiet := fs.boolFlag("quiet", 'q', false, "Suppress output (useful with -s)")
	reverseFlag := fs.boolFlag("reverse", 'r', false, "Reverse: diff against pre-patch state from a changeset")
	ergonomic := fs.boolFlag("ergonomic", 'e', false, "Output ergonomic form")
	modeFlag := fs.stringFlag("mode", 'm', "f", "Scan mode for directories: s/m/f")
	fs.parse(args)

	if len(fs.args) != 2 {
		fmt.Fprintf(os.Stderr, "Usage: c4 diff [-r] [-s] [-e] [-m mode] <old> <new>\n")
		fmt.Fprintf(os.Stderr, "\nProduce a c4m diff (patch). Each argument can be a c4m file or directory.\n")
		fmt.Fprintf(os.Stderr, "  -r  With a changeset as first arg: diff against the pre-patch state\n")
		fmt.Fprintf(os.Stderr, "      With two manifests/dirs: swap old and new\n")
		os.Exit(1)
	}

	mode, err := scan.ParseScanMode(*modeFlag)
	if err != nil {
		fatalf("Error: %v", err)
	}

	// Reverse mode with a changeset: extract OldID, load pre-patch manifest from store.
	if *reverseFlag && !isDirectory(fs.args[0]) && isChangesetFile(fs.args[0]) {
		runDiffReverse(fs.args[0], fs.args[1], mode, *ergonomic, *quiet)
		return
	}

	oldArg, newArg := fs.args[0], fs.args[1]
	if *reverseFlag {
		oldArg, newArg = newArg, oldArg
	}

	// In the default full mode a directory argument is always content
	// hashed; matching size and timestamp never stands in for its C4 ID.
	oldManifest, newManifest := smartResolve(oldArg, newArg, mode)

	// Store content from directory arguments if requested.
	if *storeFlag && mode == scan.ModeFull {
		for _, p := range fs.args {
			if !isDirectory(p) {
				continue
			}
			storeManifestContent(resolveManifestOrDir(p, mode), p)
		}
	}

	// A directory side's file that couldn't be read is recorded with a null
	// ID: it is named on stderr and the run exits 2, as `c4 id DIR` does.
	// Through 1.0.26 the patch carried the null ID with exit 0.
	partial := false
	for i, m := range []*c4m.Manifest{oldManifest, newManifest} {
		if isDirectory([]string{oldArg, newArg}[i]) && reportPartial(m, mode) {
			partial = true
		}
	}

	if !*quiet {
		outputDiff(oldManifest, newManifest, *ergonomic)
	}
	if partial {
		os.Exit(2)
	}
}

// runDiffReverse handles `c4 diff -r changeset.c4m dir/`.
// Loads the pre-patch manifest from the store and diffs the directory against it.
func runDiffReverse(changesetPath, dirPath string, mode scan.ScanMode, ergonomic, quiet bool) {
	// Read the changeset to extract OldID.
	data, err := os.ReadFile(changesetPath)
	if err != nil {
		fatalf("Error reading %s: %v", changesetPath, err)
	}
	sections, err := c4m.DecodePatchChain(bytes.NewReader(data))
	if err != nil {
		fatalf("Error decoding %s: %v", changesetPath, err)
	}
	if len(sections) == 0 {
		fatalf("Error: changeset is empty")
	}

	oldID := sections[0].BaseID
	if oldID.IsNil() {
		base := &c4m.Manifest{Version: "1.0", Entries: sections[0].Entries}
		oldID = base.ComputeC4ID()
	}

	// Load pre-patch manifest from store.
	// "Not found" only when the store reports it absent: a store that
	// can't be read (Has answers false there too) prints its error below.
	s, _ := store.OpenStore()
	if s != nil {
		data, err = readVerified(s, oldID)
	}
	if s == nil || errors.Is(err, fs.ErrNotExist) {
		fatalf("Error: pre-patch manifest %s not found in store\n"+
			"Was the original patch run with -s?", oldID)
	}
	if err != nil {
		fatalf("Error loading pre-patch manifest: %v", err)
	}
	prePatchManifest, err := c4m.DecodeResolved(bytes.NewReader(data), s)
	if err != nil {
		fatalf("Error decoding pre-patch manifest: %v", err)
	}

	// Diff current state against pre-patch state.
	currentManifest := resolveManifestOrDir(dirPath, mode)
	partial := isDirectory(dirPath) && reportPartial(currentManifest, mode)
	if !quiet {
		outputDiff(currentManifest, prePatchManifest, ergonomic)
	}
	if partial {
		os.Exit(2)
	}
}

// isChangesetFile returns true if the file starts with a bare C4 ID line
// (indicating it's a changeset/patch file, not a plain manifest).
func isChangesetFile(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	// Check if the first non-blank line is a bare C4 ID.
	for _, line := range bytes.Split(data, []byte("\n")) {
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) == 0 {
			continue
		}
		return len(trimmed) == 90 && trimmed[0] == 'c' && trimmed[1] == '4'
	}
	return false
}

// smartResolve loads both arguments. In full mode (the default) a
// directory is always scanned with full content hashing, so a file that
// was altered without changing its size or timestamp is still reported.
// Only in the explicitly requested metadata/structure modes, which do not
// hash, is a c4m side used as a guide that lends C4 IDs to files whose
// size and timestamp match.
func smartResolve(oldArg, newArg string, mode scan.ScanMode) (*c4m.Manifest, *c4m.Manifest) {
	oldIsDir := isDirectory(oldArg)
	newIsDir := isDirectory(newArg)

	// If neither or both are directories, no guide optimization possible.
	if oldIsDir == newIsDir {
		return resolveManifestOrDir(oldArg, mode), resolveManifestOrDir(newArg, mode)
	}

	// One is a c4m, the other is a directory.
	var ref *c4m.Manifest
	var dirPath string

	if oldIsDir {
		ref = resolveManifestOrDir(newArg, mode) // c4m side
		dirPath = oldArg
	} else {
		ref = resolveManifestOrDir(oldArg, mode) // c4m side
		dirPath = newArg
	}

	var dirManifest *c4m.Manifest
	if mode == scan.ModeFull {
		// Hash every file; never trust metadata. Timestamps are cut to
		// the second precision a c4m file carries so that an unchanged
		// file compares equal to its c4m entry.
		dirManifest = resolveManifestOrDir(dirPath, mode)
		for _, e := range dirManifest.Entries {
			e.Timestamp = e.Timestamp.Truncate(time.Second)
		}
	} else {
		// No hashing was requested: use the c4m as a guide.
		dirManifest = guidedScan(dirPath, ref, mode)
	}

	if oldIsDir {
		return dirManifest, ref
	}
	return ref, dirManifest
}

// outputDiff computes and prints a diff between two manifests.
func outputDiff(oldManifest, newManifest *c4m.Manifest, ergonomic bool) {
	result := c4m.PatchDiff(oldManifest, newManifest)
	if result.IsEmpty() {
		return
	}

	fmt.Println(result.OldID)

	enc := c4m.NewEncoder(os.Stdout)
	if ergonomic {
		enc.SetPretty(true)
	}
	if err := enc.Encode(result.Patch); err != nil {
		fatalf("Error writing output: %v", err)
	}

}

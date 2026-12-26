package main

import (
	"fmt"
	"io"
	"os"

	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/internal/opclock"
	"github.com/Avalanche-io/c4/scan"
)

func runMerge(args []string) {
	fs := newFlags("merge")
	ergonomic := fs.boolFlag("ergonomic", 'e', false, "Output ergonomic form")
	modeFlag := fs.stringFlag("mode", 'm', "f", "Scan mode for directories: s/m/f")
	fs.parse(args)

	if len(fs.args) < 2 {
		fmt.Fprintf(os.Stderr, "Usage: c4 merge [-e] [-m mode] <path>...\n")
		fmt.Fprintf(os.Stderr, "\nCombine two or more filesystem trees into one c4m.\n")
		fmt.Fprintf(os.Stderr, "Each path can be a c4m file or a real directory.\n")
		os.Exit(1)
	}

	mode, err := scan.ParseScanMode(*modeFlag)
	if err != nil {
		fatalf("Error: %v", err)
	}

	// Load all inputs as manifests.
	var manifests []*c4m.Manifest
	for _, path := range fs.args {
		m := resolveManifestOrDir(path, mode)
		manifests = append(manifests, m)
	}

	result, conflicts, err := mergeAll(manifests)
	if err != nil {
		fatalf("Error merging: %v", err)
	}
	if len(conflicts) > 0 {
		for _, c := range conflicts {
			fmt.Fprintf(os.Stderr, "conflict: %s\n", c.Path)
		}
		fatalf("Error: %d conflicts", len(conflicts))
	}

	outputManifest(result, *ergonomic)
}

// mergeAll merges the manifests in order, each a union with the result so
// far (a three-way merge with no base), stopping at the first conflict. A
// folder carried by reference is read from the store where the two differ.
//
// It is one operation, so the clock is read once for all of it: every
// folder it changes has one time. Through 1.0.28 each step read the clock,
// and a merge of three inputs could hold two times a second apart.
func mergeAll(manifests []*c4m.Manifest) (*c4m.Manifest, []c4m.Conflict, error) {
	defer opclock.Hold()()
	result := manifests[0]
	for _, m := range manifests[1:] {
		result, m = readComparedListings(result, m)
		merged, conflicts, err := c4m.Merge(nil, result, m)
		if err != nil || len(conflicts) > 0 {
			return nil, conflicts, err
		}
		result = merged
	}
	return result, nil, nil
}

// resolveManifestOrDir loads a c4m file, reads stdin, or scans a directory.
func resolveManifestOrDir(path string, mode scan.ScanMode) *c4m.Manifest {
	if path == "-" {
		// As loadManifest: a fragment is made whole from the store.
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			fatalf("Error reading stdin: %v", err)
		}
		m, err := loadDescription(data)
		if err != nil {
			fatalf("Error reading stdin: %v", err)
		}
		return m
	}

	info, err := os.Stat(path)
	if err != nil {
		fatalf("Error: %v", err)
	}

	if info.IsDir() {
		gen := scan.NewGeneratorWithOptions(scan.WithMode(mode))
		m, err := gen.GenerateFromPath(path)
		if err != nil {
			fatalf("Error scanning %s: %v", path, err)
		}
		return m
	}

	m, err := loadManifest(path)
	if err != nil {
		fatalf("Error loading %s: %v", path, err)
	}
	return m
}

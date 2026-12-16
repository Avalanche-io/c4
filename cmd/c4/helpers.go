package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/internal/identify"
	"github.com/Avalanche-io/c4/internal/listings"
	"github.com/Avalanche-io/c4/reconcile"
	"github.com/Avalanche-io/c4/scan"
	"github.com/Avalanche-io/c4/store"
)

// loadManifest reads a c4m file and resolves it (loadDescription).
func loadManifest(path string) (*c4m.Manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return loadDescription(data)
}

// loadDescription resolves c4m text for a command that reads it as a tree
// (c4 id, diff, merge, intersect, explain, and patch's -c guide). A c4m
// that names no base is decoded as it is, every patch chain applied, and no
// store is opened. A fragment (its first line a bare C4 ID: the section
// after a base, as c4 diff writes it) is made whole: its base is read from
// the configured store and resolved as c4 patch resolves it, and then every
// folder the result carries by reference is built from its listing
// (internal/listings), so the tree is the one the fragment describes, as
// its own full description gives it. A base or listing the store lacks or
// can't read refuses the file, naming each. Through 1.0.27 these commands
// refused every fragment, stored base or not.
func loadDescription(data []byte) (*c4m.Manifest, error) {
	if !opensWithBase(data) {
		return c4m.DecodeResolved(bytes.NewReader(data), nil)
	}
	src := &lazyStore{}
	m, err := c4m.DecodeResolved(bytes.NewReader(data), src)
	if err != nil {
		return nil, err
	}
	full, missing, err := listings.Expand(m, src, nil)
	if err != nil {
		return nil, err
	}
	if len(missing) > 0 {
		var parts []string
		for _, mr := range missing {
			parts = append(parts, fmt.Sprintf("the folder %s (C4 ID %s): %s", mr.Path, mr.ID, mr.Why))
		}
		return nil, fmt.Errorf("a fragment whose tree couldn't be made whole: %s", strings.Join(parts, "; "))
	}
	return full, nil
}

// opensWithBase reports whether c4m text is a fragment: its first non-blank
// line is a bare C4 ID.
func opensWithBase(data []byte) bool {
	for _, line := range bytes.Split(data, []byte("\n")) {
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) == 0 {
			continue
		}
		_, err := c4.Parse(string(trimmed))
		return err == nil
	}
	return false
}

// lazyStore is the source a fragment's base and listings are read from:
// the configured store, opened on the first read, so a fragment over the
// empty base (which needs no store) opens none. A configured store that
// couldn't be opened gives its open error; none configured gives "no
// content source to read it from".
type lazyStore struct {
	opened bool
	s      store.Store
}

var errNoContentSource = errors.New("no content source to read it from")

func (l *lazyStore) Open(id c4.ID) (io.ReadCloser, error) {
	if !l.opened {
		l.s, l.opened = storeOrUnopened(), true
	}
	if l.s == nil {
		return nil, errNoContentSource
	}
	return l.s.Open(id)
}

// filterBySubpath returns a manifest containing only entries under subPath.
func filterBySubpath(manifest *c4m.Manifest, subPath string) *c4m.Manifest {
	if !strings.HasSuffix(subPath, "/") {
		subPath += "/"
	}
	filtered := c4m.NewManifest()
	depth := strings.Count(subPath, "/")
	inSubtree := false

	for _, entry := range manifest.Entries {
		var fullPath string
		if entry.IsDir() {
			fullPath = buildFullPath(manifest, entry)
		} else {
			fullPath = buildFullPath(manifest, entry)
		}

		if strings.HasPrefix(fullPath, subPath) || fullPath == strings.TrimSuffix(subPath, "/") {
			e := *entry
			e.Depth = entry.Depth - depth
			if e.Depth < 0 {
				e.Depth = 0
			}
			filtered.AddEntry(&e)
			inSubtree = true
		} else if inSubtree {
			break
		}
	}
	return filtered
}

// buildFullPath reconstructs the full path of an entry within a manifest.
func buildFullPath(manifest *c4m.Manifest, target *c4m.Entry) string {
	var dirStack []string
	for _, entry := range manifest.Entries {
		if entry.Depth < len(dirStack) {
			dirStack = dirStack[:entry.Depth]
		}
		if entry.IsDir() {
			for len(dirStack) <= entry.Depth {
				dirStack = append(dirStack, "")
			}
			dirStack[entry.Depth] = entry.Name
		}
		if entry == target {
			if len(dirStack) > 0 {
				return strings.Join(dirStack[:entry.Depth], "") + entry.Name
			}
			return entry.Name
		}
	}
	return target.Name
}

// isDirectory returns true if the path refers to a directory, either by
// trailing slash convention or by stat on disk.
func isDirectory(path string) bool {
	if strings.HasSuffix(path, "/") {
		return true
	}
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return info.IsDir()
}

// guidedScan scans a directory using a reference manifest to avoid rehashing
// unchanged files. Files with matching size and timestamp get their C4 ID
// from the reference. Only files with changed metadata are hashed.
func guidedScan(dirPath string, ref *c4m.Manifest, mode scan.ScanMode) *c4m.Manifest {
	refPaths := c4m.EntryPaths(ref.Entries)

	// Scan in metadata mode (fast — no hashing).
	gen := scan.NewGeneratorWithOptions(scan.WithMode(scan.ModeMetadata))
	metaManifest, err := gen.GenerateFromPath(dirPath)
	if err != nil {
		fatalf("Error scanning %s: %v", dirPath, err)
	}

	scanPaths := c4m.EntryPaths(metaManifest.Entries)

	// For each entry, use the reference C4 ID if metadata matches,
	// otherwise hash the file.
	changed := make(map[string]bool) // track paths that changed
	for path, entry := range scanPaths {
		if entry.IsDir() {
			continue
		}
		refEntry, ok := refPaths[path]
		// Compare timestamps at second precision — c4m truncates to seconds.
		if ok && !refEntry.C4ID.IsNil() &&
			entry.Size == refEntry.Size &&
			entry.Timestamp.Truncate(time.Second).Equal(refEntry.Timestamp.Truncate(time.Second)) {
			entry.C4ID = refEntry.C4ID
		} else if mode == scan.ModeFull {
			fullPath := filepath.Join(dirPath, filepath.FromSlash(path))
			f, err := openIdentified(fullPath)
			if err != nil {
				continue
			}
			// A failed read leaves the ID null, and the caller names it
			// (reportPartial), as a scan does.
			entry.C4ID, _ = identify.Reader(f)
			f.Close()
			changed[path] = true
		} else {
			changed[path] = true
		}
	}

	// If nothing changed and the entry sets are identical, the scanned
	// manifest is equivalent to the reference. Return the reference to
	// preserve directory C4 IDs and canonical structure.
	if len(changed) == 0 {
		sameEntries := true
		if len(scanPaths) != len(refPaths) {
			sameEntries = false
		} else {
			for p := range scanPaths {
				if _, ok := refPaths[p]; !ok {
					sameEntries = false
					break
				}
			}
		}
		if sameEntries {
			return ref
		}
	}

	return metaManifest
}

// storeMismatchError reports a store object whose bytes do not hash to
// the ID it is stored under.
type storeMismatchError struct{ id c4.ID }

func (e storeMismatchError) Error() string {
	return fmt.Sprintf("store content for %s does not match its ID", e.id)
}

// readVerified reads the store object for id through store.Validating,
// which hashes it as it is read, and refuses it unless its bytes hash to
// id. The store is trusted to have an object, never to have the right
// one: a damaged or tampered record is rejected before anything decodes
// it.
func readVerified(s store.Store, id c4.ID) ([]byte, error) {
	rc, err := store.NewValidating(s).Open(id)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err == store.ErrInvalidID {
		return nil, storeMismatchError{id}
	}
	if err != nil {
		return nil, err
	}
	return data, nil
}

// tryParseC4m attempts to parse data as a c4m file.
// Returns the parsed manifest if successful, nil otherwise.
func tryParseC4m(data []byte) *c4m.Manifest {
	m, err := c4m.Unmarshal(data)
	if err != nil || len(m.Entries) == 0 {
		return nil
	}
	return m
}

// identifyFileBytes returns the C4 ID of a file's bytes. A file holding c4m
// text is bytes like any other: its ID is the ID that summons it. Through
// 1.0.26 a file whose bytes parsed as c4m (any name) was identified by its
// re-rendered text, so a pretty (-e) c4m file got an ID that named other
// bytes (design/no-self-id.md on master; the maintainer, 2026-11-03).
//
// A file that can't be read stops the run, as in 1.0.26. Through this
// change on the 1.0.27 line a read that failed part way gave the nil ID
// silently.
func identifyFileBytes(path string) c4.ID {
	f, err := openIdentified(path)
	if err != nil {
		fatalf("Error reading %s: %v", path, err)
	}
	defer f.Close()
	id, err := identify.Reader(f)
	if err != nil {
		fatalf("Error reading %s: %v", path, err)
	}
	return id
}

// openIdentified opens a file whose bytes are to be identified. A test
// build (testhooks.go) wraps it to make a read fail part way.
var openIdentified = func(path string) (io.ReadCloser, error) { return os.Open(path) }

// storeFileBytes stores a file's bytes and returns their C4 ID. Through
// 1.0.26 a file whose bytes parsed as c4m was stored re-rendered, so
// c4 cat of its ID returned other bytes than the file.
func storeFileBytes(s store.Store, path string) c4.ID {
	f, err := os.Open(path)
	if err != nil {
		fatalf("Error reading %s: %v", path, err)
	}
	defer f.Close()
	id, err := s.Put(f)
	if err != nil {
		fatalf("Error storing %s: %v", path, err)
	}
	return id
}

// storeContentBytes stores a reader's bytes and returns their C4 ID.
// Nothing is parsed: identify and store mean the bytes.
func storeContentBytes(s store.Store, r io.Reader) (c4.ID, error) {
	return s.Put(r)
}

// fatalOnInvalidEntry runs fn, which calls a c4m patch operation, and
// turns a panic whose value wraps c4m.ErrInvalidEntry (an entry whose
// depth skips past its parent), c4m.ErrPatchIDMismatch (a section made
// for a state other than the one the sections before it make) or
// c4m.ErrUnresolvedBase (a folder carried by reference that a section
// changes something under, whose listing couldn't be read) into a fatal
// exit 1 with the error message. Any other panic is re-raised.
func fatalOnInvalidEntry(context string, fn func()) {
	defer func() {
		r := recover()
		if r == nil {
			return
		}
		if err, ok := r.(error); ok && (errors.Is(err, c4m.ErrInvalidEntry) || errors.Is(err, c4m.ErrPatchIDMismatch) || errors.Is(err, c4m.ErrUnresolvedBase)) {
			fatalf("%s: %v", context, err)
		}
		panic(r)
	}()
	fn()
}

// fatalf prints to stderr and exits.
func fatalf(format string, args ...interface{}) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}

// ingestSync is the write-durability mode for store ingest. The default
// is batch: objects land atomically (complete or absent) during the run
// and one device flush at the end of the command makes the whole batch
// durable. See design/store-ingest-performance.md.
var ingestSync = store.SyncBatch

// applyIngestSync configures a store for the ingest durability mode.
func applyIngestSync(s store.Store) store.Store {
	if sm, ok := s.(interface{ SetSyncMode(store.SyncMode) }); ok {
		sm.SetSyncMode(ingestSync)
	}
	return s
}

// barrierOrExit issues the ingest batch barrier before anything is
// claimed: everything stored so far becomes durable, or the run ends
// with rc 1 and nothing on stdout, before any "stored:", any C4 ID that
// names stored content, or any c4m written as stored. Through 1.0.26 a
// failed barrier only warned, and the run went on to claim what the
// store didn't hold. No-op for stores without batch semantics.
func barrierOrExit(s store.Store) {
	if s == nil {
		return
	}
	sy, ok := s.(store.Syncer)
	if !ok {
		return
	}
	if err := sy.Sync(); err != nil {
		fatalf("Error: the store's write barrier failed; nothing claimed: %v", err)
	}
}

// barrierAfterApply issues the ingest batch barrier after a reconcile has
// changed the destination and returns its error, so the run can report the
// change before it says the barrier failed. No-op for stores without batch
// semantics.
func barrierAfterApply(s store.Store) error {
	if s == nil {
		return nil
	}
	sy, ok := s.(store.Syncer)
	if !ok {
		return nil
	}
	return sy.Sync()
}

// exitIfBarrierFailedAfterApply ends a run whose barrier failed after the
// destination was changed: rc 1, saying the destination is changed, with
// nothing stored during the run claimed. It is called after the result and
// the prior-state line, which are true (the capture's own barrier and its
// read-back ran before the apply); the files whose bytes were not stored
// are the "kept" errors in the result. It says the destination was
// changed only when the result counts a change. Nothing is undone.
// Through 1.0.26 such a barrier only warned, before the result.
func exitIfBarrierFailedAfterApply(dirPath string, result *reconcile.Result, err error) {
	if err == nil {
		return
	}
	if result.Created+result.Moved+result.Removed+result.Updated == 0 {
		fatalf("Error: the store's write barrier failed after an apply that changed nothing in %s: %v; nothing stored during the run is claimed (files reported kept above are still in %s)", dirPath, err, dirPath)
	}
	fatalf("Error: %s was changed; the store's write barrier failed after it: %v; nothing stored during the run is claimed (files reported kept above are still in %s)", dirPath, err, dirPath)
}

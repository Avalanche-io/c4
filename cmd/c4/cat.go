package main

import (
	"bytes"
	"crypto/sha512"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/internal/listings"
	"github.com/Avalanche-io/c4/store"
)

func runCat(args []string) {
	fs := newFlags("cat")
	ergonomic := fs.boolFlag("ergonomic", 'e', false, "Pretty-print c4m content")
	recursive := fs.boolFlag("recursive", 'r', false, "Recursively expand directory entries in c4m")
	fs.parse(args)

	if len(fs.args) != 1 {
		fmt.Fprintf(os.Stderr, "Usage: c4 cat [flags] <c4id|file.c4m>\n")
		fmt.Fprintf(os.Stderr, "\nRetrieve content by C4 ID from the configured store,\n")
		fmt.Fprintf(os.Stderr, "or display a c4m file from disk.\n")
		fmt.Fprintf(os.Stderr, "\nFlags:\n")
		fmt.Fprintf(os.Stderr, "  -e, --ergonomic    Pretty-print c4m content\n")
		fmt.Fprintf(os.Stderr, "  -r, --recursive    Recursively expand directory entries (a listing the store\n")
		fmt.Fprintf(os.Stderr, "                     lacks is named on stderr as partial: ...; exit 2)\n")
		os.Exit(1)
	}

	target := fs.args[0]

	// Check if target is a file path (c4m file on disk).
	if _, err := os.Stat(target); err == nil {
		catFile(target, *ergonomic, *recursive)
		return
	}

	// Otherwise, treat as a C4 ID to fetch from store.
	if !looksLikeC4ID(target) {
		fatalf("Error: %q is not a file path or C4 ID", target)
	}

	id, err := c4.Parse(target)
	if err != nil {
		fatalf("Error: invalid C4 ID: %v", err)
	}

	s, err := store.OpenStore()
	if err != nil {
		fatalf("Error opening store: %v", err)
	}
	if s == nil {
		fatalf("Error: no content store configured.\nSet C4_STORE=/path/to/store or s3://bucket/prefix")
	}

	catFromStore(s, id, *ergonomic, *recursive)
}

// catFile displays a c4m file from disk.
func catFile(path string, ergonomic, recursive bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		fatalf("Error reading %s: %v", path, err)
	}

	// Without a rendering flag, cat is the bytes (design/no-self-id.md on
	// master). Through 1.0.26 a file whose bytes parsed as c4m was written
	// re-rendered, so cat of a pretty (-e) file did not return the file.
	if !ergonomic && !recursive {
		os.Stdout.Write(data)
		return
	}
	m := parseShown(data, openStoreOrNil())
	if m == nil {
		// Not c4m — the formatting flags have nothing to act on.
		os.Stdout.Write(data)
		return
	}

	var missing []listings.Missing
	if recursive {
		// A nil store expands nothing and names every collapsed directory
		// as missing: -r without a store is a partial answer, not a quiet one.
		m, missing = expandListings(m, openStoreOrNil(), nil)
	}

	outputManifest(m, ergonomic)
	if reportPartialTree(missing) {
		os.Exit(2)
	}
}

// catFromStore fetches content from the store, verifies it against the
// requested ID, and displays it. Nothing is written on a failed
// verification: exit 0 means the object is present and intact.
func catFromStore(s store.Store, id c4.ID, ergonomic, recursive bool) {
	// cat returns the stored bytes. Recognizing that an object parses as
	// c4m is what enables -e and -r; it never licenses rewriting what
	// was stored. Without a formatting flag the bytes go out verbatim,
	// so an object retrieved by ID is the object that was put.
	if !ergonomic && !recursive {
		streamVerified(s, id)
		return
	}

	rc, err := s.Open(id)
	if err != nil {
		fatalOpen(id, err)
	}
	defer rc.Close()

	data, err := io.ReadAll(rc)
	if err != nil {
		fatalf("Error reading content: %v", err)
	}
	if c4.Identify(bytes.NewReader(data)) != id {
		fatalMismatch(id)
	}

	m := parseShown(data, s)
	if m == nil {
		// Not c4m — the formatting flags have nothing to act on.
		os.Stdout.Write(data)
		return
	}

	var missing []listings.Missing
	if recursive {
		m, missing = expandListings(m, s, nil)
	}

	// The tree goes out as far as the store can supply it, then every
	// listing it could not supply is named on stderr and cat exits 2:
	// partial is a valid answer, silence about it is not.
	outputManifest(m, ergonomic)
	if reportPartialTree(missing) {
		os.Exit(2)
	}
}

// fatalOpen ends cat for an object the store could not open. "Not found"
// is said only when the store reports the object absent; any other failure
// (a shard it can't read, say) is printed as the store gave it. Through
// 1.0.26 every failure read "content not found".
func fatalOpen(id c4.ID, err error) {
	if errors.Is(err, fs.ErrNotExist) {
		fatalf("Error: content not found for %s", id)
	}
	fatalf("Error: can't read %s from the store: %v", id, err)
}

// streamVerified hashes a stored object on a first pass and streams it
// to stdout on a second, so objects of any size are verified before a
// single byte is written, without holding them in memory.
func streamVerified(s store.Store, id c4.ID) {
	rc, err := s.Open(id)
	if err != nil {
		fatalOpen(id, err)
	}
	defer func() { rc.Close() }()

	h := sha512.New()
	if _, err := io.Copy(h, rc); err != nil {
		fatalf("Error reading content: %v", err)
	}
	var got c4.ID
	copy(got[:], h.Sum(nil))
	if got != id {
		fatalMismatch(id)
	}

	// Rewind the same handle when possible (a local file), so the bytes
	// streamed are the bytes hashed; otherwise open the object again.
	if sk, ok := rc.(io.Seeker); ok {
		_, err = sk.Seek(0, io.SeekStart)
	} else {
		rc.Close()
		rc, err = s.Open(id)
	}
	if err != nil {
		fatalf("Error reading content: %v", err)
	}
	if _, err := io.Copy(os.Stdout, rc); err != nil {
		fatalf("Error reading content: %v", err)
	}
}

func fatalMismatch(id c4.ID) {
	fatalf("Error: stored content for %s does not match its ID (object is damaged or altered)", id)
}

// expandListings returns m with every folder it carries by reference built
// from its listing in s, at any depth, and every folded range's ID list it
// holds inline or s holds (internal/listings, the one expander core has:
// reconcile.Plan calls it too). Each folder whose listing s cannot supply
// is returned; a stored object whose bytes do not hash to its C4 ID is
// fatal, before anything is written. dest observes the destination; nil
// observes none.
func expandListings(m *c4m.Manifest, s store.Store, dest listings.Dest) (*c4m.Manifest, []listings.Missing) {
	var src store.Source
	if s != nil {
		src = s
	}
	out, missing, err := listings.Expand(m, src, dest)
	if err != nil {
		fatalf("Error: %v", err)
	}
	return out, missing
}

// expandIfRecord turns a one-level directory record (all entries at
// depth 0) into the full tree by inlining stored per-directory records,
// reporting every listing the store could not supply. Full manifests —
// anything with nested entries — pass through unchanged.
func expandIfRecord(m *c4m.Manifest, s store.Store) (*c4m.Manifest, []listings.Missing) {
	hasDir := false
	for _, e := range m.Entries {
		if e.Depth > 0 {
			return m, nil // nested entries: already a full manifest
		}
		if e.IsDir() && !e.C4ID.IsNil() {
			hasDir = true
		}
	}
	if !hasDir {
		return m, nil
	}
	return expandListings(m, s, nil)
}

// reportPartialTree narrates every missing listing on stderr, one line
// each, and returns true when there were any. Callers that have printed
// a partial tree exit 2, as a partial scan does (c4 id's rule since
// 1.0.23); callers that need the whole tree exit 1.
func reportPartialTree(missing []listings.Missing) bool {
	for _, mr := range missing {
		fmt.Fprintf(os.Stderr, "partial: %s listing %s %s\n", mr.Path, mr.ID, mr.Why)
	}
	return len(missing) > 0
}

// requireCompleteTree exits 1 when a tree the verb must have in full has
// missing listings, naming each of them.
func requireCompleteTree(what string, missing []listings.Missing) {
	if !reportPartialTree(missing) {
		return
	}
	fatalf("Error: %s is incomplete in the store: %d listing(s) missing (see partial: lines above)", what, len(missing))
}

// parseShown parses data as cat -e and -r show it, or returns nil when it
// is not a c4m. A description whose first line names a base is shown as the
// tree it describes: the base from src, then each section, as c4 patch
// resolves it; with the base unreadable, cat refuses, naming it. Through
// 1.0.26 its sections were shown without the base, as if they were the
// whole tree.
func parseShown(data []byte, src store.Store) *c4m.Manifest {
	var source store.Source
	if src != nil {
		source = src
	}
	m, err := c4m.DecodeResolved(bytes.NewReader(data), source)
	if errors.Is(err, c4m.ErrUnresolvedBase) {
		fatalf("Error: %v", err)
	}
	if err != nil || len(m.Entries) == 0 {
		return nil
	}
	return m
}

// openStoreOrNil opens the configured store, returning nil on error or if
// no store is configured. Unlike getOrSetupStore, this never prompts.
func openStoreOrNil() store.Store {
	s, err := store.OpenStore()
	if err != nil || s == nil {
		return nil
	}
	return s
}

func looksLikeC4ID(s string) bool {
	if len(s) != 90 || !strings.HasPrefix(s, "c4") {
		return false
	}
	for _, ch := range s[2:] {
		if !isBase58(byte(ch)) {
			return false
		}
	}
	return true
}

func isBase58(b byte) bool {
	return (b >= '1' && b <= '9') ||
		(b >= 'A' && b <= 'H') ||
		(b >= 'J' && b <= 'N') ||
		(b >= 'P' && b <= 'Z') ||
		(b >= 'a' && b <= 'k') ||
		(b >= 'm' && b <= 'z')
}

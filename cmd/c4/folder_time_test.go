package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/c4m"
)

// A directory's timestamp is its own and is never derived from its
// contents; a null one stays null (ruled by the maintainer, 2026-11-24).
// Through 1.0.26 every place below filled a null directory time with its
// newest descendant's.

var (
	folderTimeOlder = time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	folderTimeNewer = time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC)
)

// folderTimeTree writes root/top.txt and root/sub/{a.txt,b.txt} with
// settled times, and dates sub/ at subTime.
func folderTimeTree(t *testing.T, root string, subTime time.Time) {
	t.Helper()
	writeTree(t, root, map[string]string{"top.txt": "top", "sub/a.txt": "abc", "sub/b.txt": "four"})
	for rel, at := range map[string]time.Time{"top.txt": folderTimeOlder, "sub/a.txt": folderTimeOlder, "sub/b.txt": folderTimeNewer, "sub": subTime} {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
}

// listingAsWritten is the canonical one-level listing of m exactly as its
// lines state it, with nothing derived or filled: for a c4m whose sizes
// are all stated, the bytes its description ID hashes.
func listingAsWritten(t *testing.T, m *c4m.Manifest) string {
	t.Helper()
	var buf bytes.Buffer
	if err := m.WriteCanonical(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

// The store pass re-derives the directories above an entry it gave up. It
// re-derives their sizes and IDs, and leaves a null directory time null.
func TestRederiveAboveKeepsNullDirectoryTime(t *testing.T) {
	m := c4m.NewManifest()
	dir := &c4m.Entry{Name: "sub/", Mode: os.ModeDir | 0o755, Size: 1, Timestamp: c4m.NullTimestamp(), Depth: 0}
	a := &c4m.Entry{Name: "a.txt", Mode: 0o644, Size: 3, Timestamp: folderTimeOlder, C4ID: c4.Identify(strings.NewReader("abc")), Depth: 1}
	b := &c4m.Entry{Name: "b.txt", Mode: 0o644, Size: 4, Timestamp: folderTimeNewer, Depth: 1}
	for _, e := range []*c4m.Entry{dir, a, b} {
		m.AddEntry(e)
	}
	rederiveAbove(m, map[*c4m.Entry]string{b: "given up"})
	if !dir.TimestampIsNull() {
		t.Errorf("sub/ is dated %v after the store pass; it was null", dir.Timestamp.UTC())
	}
	if dir.Size < 0 || dir.Size == 1 {
		t.Errorf("sub/'s size is %d; it is re-derived from its children", dir.Size)
	}
}

// Through the CLI: a folder dated the epoch scans null; a c4m with a null
// folder time keeps it in its description ID and in the record `c4 id -s`
// stores under that ID; and `c4 patch` of it into an empty folder, scanned
// again, gives back the same text and the same ID.
func TestNullFolderTimeThroughTheCLI(t *testing.T) {
	bin := buildC4(t)
	env := storePassEnv(t)
	run := func(args ...string) string {
		t.Helper()
		out, stderr, code := runC4WithEnv(t, bin, env, args...)
		if code != 0 {
			t.Fatalf("c4 %v: exit %d: %s", args, code, stderr)
		}
		return out
	}
	work := t.TempDir()

	// The epoch-dated folder, scanned and stored.
	epochTree := filepath.Join(work, "e")
	folderTimeTree(t, epochTree, time.Unix(0, 0))
	scanned := run("id", "-s", epochTree)
	m, err := c4m.Unmarshal([]byte(scanned))
	if err != nil {
		t.Fatal(err)
	}
	if sub := m.GetEntry("sub/"); sub == nil {
		t.Fatalf("no sub/ in the scan:\n%s", scanned)
	} else if !sub.TimestampIsNull() {
		t.Errorf("c4 id -s writes sub/ dated %v; its own mtime is the epoch, so it is null", sub.Timestamp.UTC())
	}

	// A c4m whose folder time is null, built with the c4m API from a scan
	// of the same tree with sub/ dated.
	datedTree := filepath.Join(work, "d")
	folderTimeTree(t, datedTree, folderTimeNewer.Add(24*time.Hour))
	dm, err := c4m.Unmarshal([]byte(run("id", "-s", datedTree)))
	if err != nil {
		t.Fatal(err)
	}
	dm.GetEntry("sub/").Timestamp = c4m.NullTimestamp()
	text, err := c4m.Marshal(dm)
	if err != nil {
		t.Fatal(err)
	}
	nullFile := filepath.Join(work, "null.c4m")
	if err := os.WriteFile(nullFile, text, 0o644); err != nil {
		t.Fatal(err)
	}

	// Its description ID is its listing as written, and the record stored
	// under that ID is that listing.
	desc := dm.ComputeC4ID()
	listing := listingAsWritten(t, dm)
	if want := c4.Identify(strings.NewReader(listing)); desc != want {
		t.Errorf("description ID %s; the listing as written hashes to %s", desc, want)
	}
	run("id", "-s", nullFile)
	if got := run("cat", desc.String()); got != listing {
		t.Errorf("c4 cat %s returns\n%s\nnot the listing as written\n%s", desc, got, listing)
	}

	// The round trip: materialise into an empty folder, scan again.
	out := filepath.Join(work, "out")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	run("patch", nullFile, out)
	again := run("id", out)
	if again != string(text) {
		t.Errorf("the rescan differs from the c4m it was made from:\n%s\nwant\n%s", again, text)
	}
	am, err := c4m.Unmarshal([]byte(again))
	if err != nil {
		t.Fatal(err)
	}
	if am.ComputeC4ID() != desc {
		t.Fatalf("the rescan's ID %s is not the c4m's %s", am.ComputeC4ID(), desc)
	}
}

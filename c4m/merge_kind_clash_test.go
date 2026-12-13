package c4m

import (
	"os"
	"testing"
	"time"
)

// A file and a folder of one name, one from each side of a merge, are a
// conflict on that name. It is reported with both entries kept as they
// are, not renamed, so every input version is in the result. Through
// 1.0.26 Merge reported nothing.

var (
	kcT1 = time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	kcT2 = time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)
)

func kcFile(ts time.Time, content string) *Entry {
	return &Entry{Mode: 0644, Name: "name", Size: int64(len(content)), C4ID: testID(content), Timestamp: ts}
}

// kcFolder is the folder name/ holding one file, x.
func kcFolder(ts time.Time) []*Entry {
	return []*Entry{
		{Mode: os.ModeDir | 0755, Name: "name/", Size: -1, Timestamp: ts},
		{Mode: 0644, Name: "x", Depth: 1, Size: 2, C4ID: testID("x\n"), Timestamp: ts},
	}
}

// kcHolds checks the result holds exactly these paths, and for each file
// path given with content, that content.
func kcHolds(t *testing.T, m *Manifest, want map[string]string) {
	t.Helper()
	paths := EntryPaths(m.Entries)
	if len(paths) != len(want) {
		var got []string
		for p := range paths {
			got = append(got, p)
		}
		t.Errorf("result holds %v; want exactly %d paths", got, len(want))
	}
	for p, content := range want {
		e := paths[p]
		if e == nil {
			t.Errorf("result lacks %s", p)
			continue
		}
		if content != "" && e.C4ID != testID(content) {
			t.Errorf("%s holds %s, want the version holding %q", p, e.C4ID, content)
		}
	}
}

// kcClash checks cs is one conflict on name, naming the file on the side
// fileSide ("local" or "remote") and the folder on the other.
func kcClash(t *testing.T, cs []Conflict, fileSide string) {
	t.Helper()
	if len(cs) != 1 {
		t.Fatalf("got %d conflicts, want 1: %+v", len(cs), cs)
	}
	c := cs[0]
	if c.Path != "name" {
		t.Errorf("conflict path %q, want %q", c.Path, "name")
	}
	if c.LocalEntry == nil || c.RemoteEntry == nil {
		t.Fatalf("conflict lacks a side: local %v, remote %v", c.LocalEntry, c.RemoteEntry)
	}
	file, folder := c.LocalEntry, c.RemoteEntry
	if fileSide == "remote" {
		file, folder = folder, file
	}
	if file.IsDir() || !folder.IsDir() {
		t.Errorf("conflict sides: local %s, remote %s; want the file on the %s side", c.LocalEntry.Name, c.RemoteEntry.Name, fileSide)
	}
}

func TestMergeKindClash_NoBase_ReportedBothKept(t *testing.T) {
	for _, ts := range []time.Time{kcT1, kcT2} {
		local := makeTestManifest(kcFile(kcT1, "f\n"))
		remote := makeTestManifest(kcFolder(ts)...)
		m, cs, err := Merge(nil, local, remote)
		if err != nil {
			t.Fatal(err)
		}
		kcClash(t, cs, "local")
		kcHolds(t, m, map[string]string{"name": "f\n", "name/": "", "name/x": "x\n"})
	}
}

func TestMergeKindClash_NoBase_FolderLocal_ReportedBothKept(t *testing.T) {
	local := makeTestManifest(kcFolder(kcT1)...)
	remote := makeTestManifest(kcFile(kcT2, "f\n"))
	m, cs, err := Merge(nil, local, remote)
	if err != nil {
		t.Fatal(err)
	}
	kcClash(t, cs, "remote")
	kcHolds(t, m, map[string]string{"name": "f\n", "name/": "", "name/x": "x\n"})
}

// A clean kind change, one side replacing the file with a folder while the
// other leaves the file alone, is not a conflict.
func TestMergeKindClash_CleanReplacementIsNotAConflict(t *testing.T) {
	base := makeTestManifest(kcFile(kcT1, "f\n"))
	local := makeTestManifest(kcFolder(kcT1)...)
	remote := makeTestManifest(kcFile(kcT1, "f\n"))
	m, cs, err := Merge(base, local, remote)
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 0 {
		t.Errorf("got conflicts %+v; want none", cs)
	}
	kcHolds(t, m, map[string]string{"name/": "", "name/x": "x\n"})
}

// One side replaces the file with a folder while the other edits the file:
// one conflict, naming both sides, and both versions kept.
func TestMergeKindClash_ReplacedAndEdited_OneConflictBothKept(t *testing.T) {
	base := makeTestManifest(kcFile(kcT1, "f\n"))
	local := makeTestManifest(kcFolder(kcT1)...)
	remote := makeTestManifest(kcFile(kcT2, "g\n"))
	m, cs, err := Merge(base, local, remote)
	if err != nil {
		t.Fatal(err)
	}
	kcClash(t, cs, "remote")
	kcHolds(t, m, map[string]string{"name": "g\n", "name/": "", "name/x": "x\n"})
}

// A name one input already holds both ways is not a clash between the
// sides; Merge leaves it as it is.
func TestMergeKindClash_OneInputHoldingBothIsLeftAlone(t *testing.T) {
	local := makeTestManifest(append([]*Entry{kcFile(kcT1, "f\n")}, kcFolder(kcT1)...)...)
	m, cs, err := Merge(nil, local, NewManifest())
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 0 {
		t.Errorf("got conflicts %+v; want none", cs)
	}
	kcHolds(t, m, map[string]string{"name": "f\n", "name/": "", "name/x": "x\n"})
}

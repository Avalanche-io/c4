package c4m

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Avalanche-io/c4"
)

// A folder's frames fold together however the folder's entries are
// ordered: AddEntry allows a frame of a/ after a/'s subfolder and its
// contents, and the fold must still see it as a/'s. Only the depth says
// which folder an entry is in, so the folder must be closed when the
// depth drops back.
func TestDetectSequencesFoldsAFoldersFramesListedAroundASubfolder(t *testing.T) {
	stamp := time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)
	file := func(name string, depth int) *Entry {
		return &Entry{Mode: 0o644, Timestamp: stamp, Size: int64(len(name)), Name: name, Depth: depth, C4ID: c4.Identify(strings.NewReader(name))}
	}
	m := NewManifest()
	m.AddEntry(&Entry{Mode: os.ModeDir | 0o755, Timestamp: stamp, Size: -1, Name: "a/", Depth: 0})
	m.AddEntry(file("f.0001.exr", 1))
	m.AddEntry(file("f.0002.exr", 1))
	m.AddEntry(&Entry{Mode: os.ModeDir | 0o755, Timestamp: stamp, Size: -1, Name: "sub/", Depth: 1})
	m.AddEntry(file("g.txt", 2))
	m.AddEntry(file("f.0003.exr", 1))

	folded := DetectSequences(m)
	var ranges []string
	for _, e := range folded.Entries {
		if e.IsSequence {
			ranges = append(ranges, e.Name)
			if e.Depth != 1 {
				t.Errorf("%s at depth %d, want 1 (in a/)", e.Name, e.Depth)
			}
		}
	}
	if len(ranges) != 1 || ranges[0] != "f.[0001-0003].exr" {
		t.Errorf("ranges %v, want [f.[0001-0003].exr]: a/'s three frames", ranges)
	}
}

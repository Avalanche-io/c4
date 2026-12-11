package c4m

import (
	"bytes"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Avalanche-io/c4"
)

// A directory's timestamp is its own and is never derived from its
// contents; a null one stays null (ruled by the maintainer, 2026-11-24).
// Through 1.0.26 ComputeC4ID filled a null directory time with its newest
// descendant's before hashing, so a description whose folder line said "-"
// had the C4 ID of a different description, one stating that time.
func TestComputeC4IDKeepsNullDirectoryTime(t *testing.T) {
	older := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	newer := time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC)
	build := func(dirTime time.Time) *Manifest {
		m := NewManifest()
		m.AddEntry(&Entry{Name: "top.txt", Mode: 0o644, Size: 3, Timestamp: older, C4ID: c4.Identify(strings.NewReader("top")), Depth: 0})
		m.AddEntry(&Entry{Name: "sub/", Mode: os.ModeDir | 0o755, Size: -1, Timestamp: dirTime, Depth: 0})
		m.AddEntry(&Entry{Name: "a.txt", Mode: 0o644, Size: 3, Timestamp: older, C4ID: c4.Identify(strings.NewReader("abc")), Depth: 1})
		m.AddEntry(&Entry{Name: "b.txt", Mode: 0o644, Size: 4, Timestamp: newer, C4ID: c4.Identify(strings.NewReader("four")), Depth: 1})
		return m
	}

	null := build(NullTimestamp())
	stated := build(newer) // what the fill used to give it

	nullID, statedID := null.ComputeC4ID(), stated.ComputeC4ID()
	if nullID == statedID {
		t.Fatalf("a folder written \"-\" and one written %s share the C4 ID %s", newer.Format(time.RFC3339), nullID)
	}

	// The ID is the ID of the listing as written: sizes derived, the
	// folder's time still null.
	cp := null.Copy()
	cp.Canonicalize()
	if sub := cp.GetEntry("sub/"); !sub.TimestampIsNull() {
		t.Fatalf("Canonicalize gave sub/ the time %v; it is null and stays null", sub.Timestamp)
	} else if sub.Size < 0 {
		t.Fatalf("Canonicalize left sub/'s size null over children of known size")
	}
	var buf bytes.Buffer
	if err := cp.WriteCanonical(&buf); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), " - ") {
		t.Fatalf("the canonical listing lost the null time:\n%s", buf.String())
	}
	if want := c4.Identify(bytes.NewReader(buf.Bytes())); nullID != want {
		t.Fatalf("ComputeC4ID = %s, the listing as written hashes to %s", nullID, want)
	}
	// The receiver is not touched.
	if sub := null.GetEntry("sub/"); !sub.TimestampIsNull() || sub.Size != -1 {
		t.Fatalf("ComputeC4ID changed its receiver: sub/ is %v, size %d", sub.Timestamp, sub.Size)
	}
}

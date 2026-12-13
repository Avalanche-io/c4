package scan

import (
	"bytes"
	"io/ioutil"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/internal/rangevector"
)

// c4m.DetectSequences on a c4m that was scanned without sequence detection
// gives what a scan with it gives (c4 id -S): every case of the
// range-roundtrip vector, byte for byte. A directory above a range lists
// the range, not its frames, so it is a different directory (ruled
// 2026-11-13 by the maintainer: "A folded sequence is a different thing
// then the original listing"): its size and C4 ID follow the folded
// listing, and its time is its own. Through 1.0.26 the library fold kept
// every directory as the unfolded c4m stated it (down1's shot/ at 441, where
// the scan gives 445), and only the scanner, which derives its directories
// from folded listings first, was right.

// unfoldedScan builds the vector case name and returns its scan without
// sequence detection, encoded and decoded again, as a c4m file holds it.
func unfoldedScan(t *testing.T, name string, extra ...rangevector.Path) *c4m.Manifest {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the vector's modes are POSIX permission bits, which Windows files cannot hold")
	}
	cases, err := rangevector.Read(filepath.Join("..", "c4m", "testdata", "range-roundtrip-vector", "trees.txt"))
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), name)
	if err := rangevector.Build(root, append(append([]rangevector.Path{}, cases[name]...), extra...)); err != nil {
		t.Fatal(err)
	}
	m, err := Dir(root, WithMode(ModeFull))
	if err != nil {
		t.Fatalf("%s: scan: %v", name, err)
	}
	var buf bytes.Buffer
	if err := c4m.NewEncoder(&buf).Encode(m); err != nil {
		t.Fatal(err)
	}
	for _, e := range m.Entries {
		if e.IsSequence {
			t.Fatalf("%s: the scan without sequence detection folded %s", name, e.Name)
		}
	}
	d, err := c4m.Unmarshal(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func encode(t *testing.T, m *c4m.Manifest) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := c4m.NewEncoder(&buf).Encode(m); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestDetectSequencesOfAnUnfoldedScanIsTheVector(t *testing.T) {
	cases := []string{"one", "down1", "down2", "two", "beside", "gaps", "unpadded", "mixed", "nulltime"}
	for _, name := range cases {
		t.Run(name, func(t *testing.T) {
			want, err := ioutil.ReadFile(filepath.Join("..", "c4m", "testdata", "range-roundtrip-vector", name+".c4m"))
			if err != nil {
				t.Fatal(err)
			}
			folded := c4m.DetectSequences(unfoldedScan(t, name))
			if got := encode(t, folded); !bytes.Equal(got, want) {
				t.Errorf("DetectSequences of the unfolded scan:\n%s\nwant %s.c4m:\n%s", got, name, want)
			}
			wantM, err := c4m.Unmarshal(want)
			if err != nil {
				t.Fatal(err)
			}
			if got, w := folded.ComputeC4ID(), wantM.ComputeC4ID(); got != w {
				t.Errorf("description ID %s, want %s", got, w)
			}
		})
	}
}

func TestDetectSequencesKeepsTheTimeOfADirectoryAboveARange(t *testing.T) {
	unfolded := unfoldedScan(t, "down2")
	folded := c4m.DetectSequences(unfolded)
	var before, after []*c4m.Entry
	for _, e := range unfolded.Entries {
		if e.IsDir() {
			before = append(before, e)
		}
	}
	for _, e := range folded.Entries {
		if e.IsDir() {
			after = append(after, e)
		}
	}
	if len(before) != 2 || len(after) != 2 {
		t.Fatalf("directories: %d before, %d after; want 2 and 2", len(before), len(after))
	}
	for i := range before {
		b, a := before[i], after[i]
		if a.Name != b.Name || !a.Timestamp.Equal(b.Timestamp) {
			t.Errorf("%s: time %v, want its own %v", a.Name, a.Timestamp, b.Timestamp)
		}
		if a.C4ID == b.C4ID {
			t.Errorf("%s: C4 ID unchanged by a fold under it", a.Name)
		}
	}
}

func TestDetectSequencesKeepsTheLineOfADirectoryWithNoRangeUnderIt(t *testing.T) {
	stamp := time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)
	extra := []rangevector.Path{
		{Rel: "aa", Kind: 'd', Mode: 0o755, MTime: stamp},
		{Rel: "aa/x.txt", Kind: 'f', Mode: 0o644, MTime: stamp, Content: "x\n"},
		{Rel: "zz", Kind: 'd', Mode: 0o755, MTime: stamp},
		{Rel: "zz/y.txt", Kind: 'f', Mode: 0o644, MTime: stamp, Content: "y\n"},
	}
	m := unfoldedScan(t, "down2", extra...)
	// Each stated with a size its children don't give, so a derivation shows.
	stated := map[string]c4m.Entry{}
	for _, e := range m.Entries {
		if e.Name == "aa/" || e.Name == "zz/" {
			e.Size = 12345
			stated[e.Name] = *e
		}
	}
	if len(stated) != 2 {
		t.Fatalf("found %d of aa/ and zz/", len(stated))
	}
	folded := c4m.DetectSequences(m)
	seen := 0
	for _, e := range folded.Entries {
		if want, ok := stated[e.Name]; ok {
			seen++
			if *e != want {
				t.Errorf("%s: %s, want its stated line %s", e.Name, e.Canonical(), want.Canonical())
			}
		}
		if e.Name == "seq/" && e.Size != 581 {
			t.Errorf("seq/ size %d, want 581: its folded listing", e.Size)
		}
	}
	if seen != 2 {
		t.Errorf("found %d of aa/ and zz/ in the fold", seen)
	}
}

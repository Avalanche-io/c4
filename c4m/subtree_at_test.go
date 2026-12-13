package c4m

import (
	"fmt"
	"math/rand"
	"os"
	"testing"
)

// referenceSubtree is how deriveDirs found a directory's subtree before:
// scan m.Entries from the start for dir, then take every entry below it.
func referenceSubtree(m *Manifest, dir *Entry) []*Entry {
	for i, e := range m.Entries {
		if e != dir {
			continue
		}
		end := i + 1
		for end < len(m.Entries) && m.Entries[end].Depth > dir.Depth {
			end++
		}
		return m.Entries[i:end]
	}
	return nil
}

// subtreeAt, at each directory's position, gives exactly the subtree the
// scan from the start gives, on random trees: depths that rise by one,
// jump, fall anywhere, and folders with nothing below them.
func TestSubtreeAtIsTheScannedSubtree(t *testing.T) {
	r := rand.New(rand.NewSource(2))
	for round := 0; round < 400; round++ {
		m := NewManifest()
		depth := 0
		for i := 0; i < 1+r.Intn(60); i++ {
			switch r.Intn(5) {
			case 0:
				depth = r.Intn(depth + 1)
			case 1:
				depth += 2
			case 2, 3:
				depth++
			}
			e := &Entry{Name: fmt.Sprintf("e%d", i), Depth: depth, Mode: 0o644}
			if r.Intn(2) == 0 {
				e.Name += "/"
				e.Mode = os.ModeDir | 0o755
			}
			m.Entries = append(m.Entries, e)
		}
		for i, e := range m.Entries {
			if !e.IsDir() {
				continue
			}
			got, want := m.subtreeAt(i), referenceSubtree(m, e)
			if len(got) != len(want) || (len(got) > 0 && (&got[0] != &want[0] || &got[len(got)-1] != &want[len(want)-1])) {
				t.Fatalf("round %d, %s at %d: subtreeAt gives %d entries, the scan %d", round, e.Name, i, len(got), len(want))
			}
		}
	}
}

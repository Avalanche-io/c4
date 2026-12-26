package listings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Avalanche-io/c4/c4m"
)

// c4m's filters derive the folders they keep with c4m's own exported
// pieces (a second copy of "keep with ancestors", pinned to intersect;
// an exported Keep would remove it). Each folder they derive equals core's
// one derivation on the same span: the C4 ID stated from its listing
// (Record), then Rederive, as intersect does.
func TestFiltersDeriveFoldersAsCoreDoes(t *testing.T) {
	var files []string
	err := filepath.Walk(filepath.Join("..", "..", "c4m", "testdata"), func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && strings.HasSuffix(p, ".c4m") {
			files = append(files, p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, p := range files {
		b, _ := os.ReadFile(p)
		m, err := c4m.Unmarshal(b)
		if err != nil || !m.Base.IsNil() {
			continue
		}
		// A folder given as one line is refused or kept as its line, not
		// derived (c4m's TestFiltersOfAFolderCarriedByReference).
		oneLine := false
		for i := range m.Entries {
			oneLine = oneLine || carriedByReference(m, i)
		}
		if oneLine {
			continue
		}
		selections := map[string]*c4m.Manifest{
			`FilterByPath("*")`:     m.FilterByPath("*"),
			`FilterByPath("*.txt")`: m.FilterByPath("*.txt"),
			`FilterByPath("*/")`:    m.FilterByPath("*/"),
		}
		for path, e := range c4m.EntryPaths(m.Entries) {
			if e.IsDir() {
				selections[`FilterByPrefix("`+path+`")`] = m.FilterByPrefix(path)
			}
		}
		for label, r := range selections {
			want := r.Copy()
			for _, sp := range Spans(want, func(int, Span) bool { return true }) {
				dir := want.Entries[sp.Start]
				_, dir.C4ID = Record(want, dir)
				Rederive(want, sp)
			}
			for i, e := range r.Entries {
				if !e.IsDir() {
					continue
				}
				checked++
				w := want.Entries[i]
				if e.Size != w.Size || e.C4ID != w.C4ID {
					t.Errorf("%s %s: folder %s is size %d, %s; core derives %d, %s", p, label, e.Name, e.Size, e.C4ID, w.Size, w.C4ID)
				}
			}
		}
	}
	if checked < 50 {
		t.Fatalf("checked %d folders, expected at least 50", checked)
	}
}

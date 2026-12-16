package reconcile

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/internal/listings"
	"github.com/Avalanche-io/c4/scan"
)

// A fragment (c4m.Decode of a patch over a base: Base set, the section's
// entries) describes no tree. Outside the c4m package, every function that
// reads a manifest as a tree refuses one, naming the base: the listing
// expander, the reconciler, and the scanner's guide. Through 1.0.27 each
// took the section for the tree; a scan of a real folder at state A guided
// by `c4 diff A B`'s output left out every file only A named.
func TestEveryTreeReaderOutsideC4mRefusesAFragment(t *testing.T) {
	st, _, aDir, d1 := basedFixture(t)
	frag, err := c4m.Unmarshal(d1)
	if err != nil {
		t.Fatal(err)
	}
	if frag.Base.IsNil() {
		t.Fatal("the decoded patch names no base")
	}
	recovered := func(fn func()) (err error) {
		defer func() {
			if r := recover(); r != nil {
				if e, ok := r.(error); ok {
					err = e
				} else {
					err = fmt.Errorf("%v", r)
				}
			}
		}()
		fn()
		return nil
	}
	rows := []struct {
		name string
		run  func() error
	}{
		{"scan.Dir guided by a fragment, a real folder at A", func() error {
			m, err := scan.Dir(aDir, scan.WithGuide(frag))
			if err == nil {
				out, _ := c4m.Marshal(m)
				return fmt.Errorf("scanned:\n%s", out)
			}
			return err
		}},
		{"Generator.GenerateFromPath guided by a fragment", func() error {
			_, err := scan.NewGeneratorWithOptions(scan.WithGuide(frag)).GenerateFromPath(aDir)
			return err
		}},
		{"listings.Expand", func() error {
			_, _, err := listings.Expand(frag, st, nil)
			return err
		}},
		{"listings.Spans", func() error {
			return recovered(func() { listings.Spans(frag, func(int, listings.Span) bool { return true }) })
		}},
		{"listings.Record", func() error {
			return recovered(func() { listings.Record(frag, frag.Entries[0]) })
		}},
		{"ExpandRanges", func() error {
			return recovered(func() { ExpandRanges(frag, st) })
		}},
		{"NewDirSource", func() error {
			return recovered(func() { NewDirSource(frag, aDir) })
		}},
		{"Plan", func() error {
			_, err := New(WithSource(st)).Plan(frag, aDir)
			return err
		}},
	}
	for _, row := range rows {
		err := row.run()
		if err == nil || !errors.Is(err, c4m.ErrUnresolvedBase) || !strings.Contains(err.Error(), frag.Base.String()) {
			t.Errorf("%s: want a refusal wrapping c4m.ErrUnresolvedBase naming %s, got %v", row.name, frag.Base, err)
		}
	}
}

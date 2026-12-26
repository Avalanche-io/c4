package c4m

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Avalanche-io/c4/internal/opclock"
)

// byReferenceCase is one merge in c4m/testdata/by-reference-vector. refused
// names the folder the merge can't do without, "" when it gives a result.
type byReferenceCase struct {
	name                string
	base, local, remote *Manifest
	refused             string
}

func byReferenceCases() []byReferenceCase {
	d := func(ts time.Time, files ...string) *Manifest {
		es := []*Entry{mfDir("d/", 0, ts)}
		for _, f := range files {
			es = append(es, mfFile(f, 1, mfL, f+"\n"))
		}
		return mfTree(es...)
	}
	// deep differs a folder down: d/ is listed on both sides, d/x/ isn't.
	deep := func(ts time.Time, listed bool, files ...string) *Manifest {
		es := []*Entry{mfDir("d/", 0, ts), mfDir("x/", 1, ts)}
		for _, f := range files {
			es = append(es, mfFile(f, 2, mfL, f+"\n"))
		}
		m := mfTree(es...)
		if listed {
			return m
		}
		out := NewManifest()
		for _, e := range m.Entries {
			if e.Depth < 2 {
				cp := *e
				out.AddEntry(&cp)
			}
		}
		return out
	}
	a, ab, ac := d(mfL, "a"), d(mfR, "a", "b"), d(mfR, "a", "c")
	none := mfTree(mfFile("top", 0, mfL, "top\n"))
	return []byReferenceCase{
		{"remote", nil, a, byRef(ab), "d/"},
		{"local", nil, byRef(ab), a, "d/"},
		{"both", nil, byRef(ab), byRef(ac), "d/"},
		{"a-folder-down", nil, deep(mfL, true, "a"), deep(mfR, false, "a", "b"), "d/x/"},
		{"same-remote", nil, ab, byRef(ab), ""},
		{"same-local", nil, byRef(ab), ab, ""},
		{"same-both", nil, byRef(ab), byRef(ab), ""},
		{"one-side-only", nil, byRef(ab), none, ""},
		{"base-local-unchanged", byRef(a), byRef(a), ab, ""},
		{"base-remote-unchanged", byRef(a), ab, byRef(a), ""},
		{"base-both-changed", byRef(a), ab, ac, "d/"},
		{"base-changed-side", byRef(a), byRef(a), byRef(ab), "d/"},
		{"base-removed", byRef(ab), byRef(ab), none, ""},
		{"base-removed-listed", byRef(ab), ab, none, ""},
		{"base-listed-remote-same", ab, ab, byRef(ab), ""},
		{"base-listed-local-same", ab, byRef(ab), ab, ""},
		{"base-local-unchanged-emptied", byRef(ab), byRef(ab), d(mfR), ""},
		{"base-remote-unchanged-emptied", byRef(ab), d(mfR), byRef(ab), ""},
		{"emptied-by-both", ab, a, d(mfR, "b"), ""},
		{"emptied-one-line-other", ab, byRef(ab), d(mfR), ""},
	}
}

// TestByReferenceVector pins c4m/testdata/by-reference-vector: a merge that
// meets a folder given as one line. `C4M_UPDATE_VECTORS=1 go test ./c4m -run
// TestByReferenceVector` rewrites it from the cases above.
func TestByReferenceVector(t *testing.T) {
	saved := opclock.Now
	opclock.Now = func() time.Time { return mergeVectorClock }
	t.Cleanup(func() { opclock.Now = saved })

	root := filepath.Join("testdata", "by-reference-vector")
	seen := map[string]bool{"README.md": true}
	for _, c := range byReferenceCases() {
		seen[c.name] = true
		files := map[string][]byte{}
		for name, m := range map[string]*Manifest{"base.c4m": c.base, "local.c4m": c.local, "remote.c4m": c.remote} {
			if m != nil {
				files[name] = []byte(mfText(t, m))
			}
		}
		read := func(name string) *Manifest {
			if files[name] == nil {
				return nil
			}
			m, err := Unmarshal(files[name])
			if err != nil {
				t.Fatalf("%s/%s: %v", c.name, name, err)
			}
			return m
		}
		merged, conflicts, err := Merge(read("base.c4m"), read("local.c4m"), read("remote.c4m"))
		switch {
		case len(conflicts) > 0:
			t.Fatalf("%s: conflicts %v", c.name, conflicts)
		case c.refused != "":
			if !errors.Is(err, ErrUnresolvedBase) || !strings.Contains(err.Error(), "the folder "+c.refused+" ") {
				t.Errorf("%s: want a refusal naming %s, got %v", c.name, c.refused, err)
			}
			files["refused.txt"] = []byte(c.refused + "\n")
		case err != nil:
			t.Fatalf("%s: %v", c.name, err)
		default:
			files["merged.c4m"] = []byte(mfText(t, merged))
		}
		dir := filepath.Join(root, c.name)
		if os.Getenv("C4M_UPDATE_VECTORS") == "1" {
			mfOK(t, os.MkdirAll(dir, 0755))
			for name, b := range files {
				mfOK(t, os.WriteFile(filepath.Join(dir, name), b, 0644))
			}
		}
		have, err := os.ReadDir(dir)
		mfOK(t, err)
		if len(have) != len(files) {
			t.Errorf("%s holds %d files; want %d", dir, len(have), len(files))
		}
		for name, want := range files {
			got, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil || !bytes.Equal(got, want) {
				t.Errorf("%s/%s: %v\nfile:\n%swant:\n%s", c.name, name, err, got, want)
			}
		}
	}
	dirs, err := os.ReadDir(root)
	mfOK(t, err)
	for _, e := range dirs {
		if !seen[e.Name()] {
			t.Errorf("%s holds %s, which no case makes", root, e.Name())
		}
	}
}

func mfOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// A filter carries a folder given as one line as it stands when it selects
// all of it, leaves it out when it selects none of it, and refuses when it
// may select some of it. Through 1.0.28 a selected one came out empty, and
// what was selected inside one was left out, without a word.
func TestFiltersOfAFolderCarriedByReference(t *testing.T) {
	whole := mfTree(mfFile("top", 0, mfL, "t"), mfDir("other/", 0, mfL), mfFile("o", 1, mfL, "o"),
		mfDir("sub/", 0, mfL), mfFile("b", 1, mfL, "b"), mfDir("deep/", 1, mfL), mfFile("c", 2, mfL, "c"))
	one := byRef(whole)
	line := func(name string) string {
		for _, l := range strings.SplitAfter(mfText(t, one), "\n") {
			if strings.Contains(l, " "+name+" ") {
				return l
			}
		}
		t.Fatalf("no %s", name)
		return ""
	}
	for _, tc := range []struct{ prefix, want string }{ // want "" is a refusal
		{"sub/", line("sub/")},
		{"s", line("sub/")},
		{"", mfText(t, one)},
		{"top", line("top")},
		{"nothing", "none"},
		{"sub/b", ""},
		{"sub/deep/", ""},
	} {
		got := filterOrRefusal(t, one, func(m *Manifest) *Manifest { return m.FilterByPrefix(tc.prefix) })
		if tc.want == "none" {
			tc.want = "\x00"
			if got == "" {
				got = "\x00"
			}
		}
		if tc.want == "" {
			if !strings.HasPrefix(got, "refused: ") || !strings.Contains(got, "the folder sub/ ") {
				t.Errorf("FilterByPrefix(%q) = %q; want a refusal naming sub/", tc.prefix, got)
			}
			continue
		}
		if got != tc.want {
			t.Errorf("FilterByPrefix(%q) =\n%s\nwant\n%s", tc.prefix, got, tc.want)
		}
	}
	// A bare name can be anywhere, so a one-line folder is always in reach.
	if got := filterOrRefusal(t, one, func(m *Manifest) *Manifest { return m.FilterByPath("*b") }); !strings.HasPrefix(got, "refused: ") {
		t.Errorf("FilterByPath of a one-level c4m = %q; want a refusal", got)
	}
	// An empty folder is listed in full as it is.
	empty := mfTree(mfDir("e/", 0, mfL), mfFile("ab", 0, mfL, "x"))
	if got := filterOrRefusal(t, empty, func(m *Manifest) *Manifest { return m.FilterByPath("*b") }); strings.HasPrefix(got, "refused: ") {
		t.Errorf("an empty folder is not in the way: %s", got)
	}
}

func filterOrRefusal(t *testing.T, m *Manifest, f func(*Manifest) *Manifest) (got string) {
	t.Helper()
	defer func() {
		if p := recover(); p != nil {
			err, ok := p.(error)
			if !ok || !errors.Is(err, ErrUnresolvedBase) {
				t.Fatalf("panic with %v; want an error wrapping ErrUnresolvedBase", p)
			}
			got = "refused: " + err.Error()
		}
	}()
	return mfText(t, f(m))
}

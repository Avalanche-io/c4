package main

import (
	"bytes"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Avalanche-io/c4/c4m"
)

// c4m's FilterByPrefix and FilterByPath keep the same entries, and write the
// same c4m, as intersect does for the same set of paths: one rule for a kept
// entry, a kept ancestor's size, C4 ID and time, written twice (the filters
// can't call intersect, which lives here; an exported c4m Keep would make it
// one). Each reads the wall clock, whole seconds, so both run within one
// second (retried across a second boundary), and every byte must match.
func TestFiltersWriteWhatIntersectWrites(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "c4m", "testdata", "changeset-vector", "base.c4m"))
	if err != nil {
		t.Fatal(err)
	}
	src, err := c4m.Unmarshal(b)
	if err != nil {
		t.Fatal(err)
	}
	defer func(f func() time.Time) { intersectNow = f }(intersectNow)
	intersectNow = time.Now

	paths := c4m.EntryPaths(src.Entries)
	written := func(m *c4m.Manifest) string {
		text, err := c4m.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		return string(text)
	}
	keepWhere := func(match func(p string, e *c4m.Entry) bool) map[string]bool {
		keep := map[string]bool{}
		for p, e := range paths {
			if match(p, e) {
				keep[p] = true
			}
		}
		return keep
	}
	type sel struct {
		label  string
		filter func() *c4m.Manifest
		keep   map[string]bool
	}
	var cases []sel
	for _, prefix := range []string{"sub/", "sub/deep/", "sub/deep/leaf.txt", "top.txt", "", "nowhere/"} {
		prefix := prefix
		cases = append(cases, sel{`FilterByPrefix("` + prefix + `")`, func() *c4m.Manifest { return src.FilterByPrefix(prefix) },
			keepWhere(func(p string, _ *c4m.Entry) bool { return strings.HasPrefix(p, prefix) })})
	}
	for _, pattern := range []string{"*.txt", "leaf.txt", "[lt]*", "deep/", "*/", "*.pdf"} {
		pattern := pattern
		cases = append(cases, sel{`FilterByPath("` + pattern + `")`, func() *c4m.Manifest { return src.FilterByPath(pattern) },
			keepWhere(func(_ string, e *c4m.Entry) bool { ok, _ := path.Match(pattern, e.Name); return ok })})
	}
	for _, c := range cases {
		var got, want string
		for try := 0; ; try++ {
			before := time.Now().Unix()
			got = written(c.filter())
			want = written(intersection(c4m.NewManifest(), src, c.keep))
			if time.Now().Unix() == before || try == 5 {
				break
			}
		}
		if got != want {
			t.Errorf("%s:\nfilter:\n%s\nintersect:\n%s", c.label, got, want)
		}
		if err := c4m.NewValidator(false).ValidateManifest(bytes.NewReader([]byte(got))); err != nil {
			t.Errorf("%s: %v", c.label, err)
		}
	}
}

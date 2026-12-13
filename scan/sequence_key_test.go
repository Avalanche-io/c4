package scan

import (
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Avalanche-io/c4"
)

// A frame name's prefix and suffix are kept apart when frames are grouped
// for folding: "f|" + "x" and "f" + "|x" are two groups. Through 1.0.26 the
// group key joined them with a bare "|", so files named f|0001x and
// f0001|x fell into one group: one range was written for both, its ID list
// naming one of each frame number, and the other files were gone from the
// scan; and frames from two groups could make up a range that names files
// that don't exist.
func TestSequenceGroupsKeepPrefixAndSuffixApart(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("| is not a valid file name character on Windows")
	}
	at := time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)
	build := func(t *testing.T, names []string) string {
		t.Helper()
		root := t.TempDir()
		for _, n := range names {
			p := filepath.Join(root, n)
			if err := os.WriteFile(p, []byte(n+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			os.Chtimes(p, at, at)
		}
		os.Chtimes(root, at, at)
		return root
	}
	idOf := func(s string) string { return c4.Identify(strings.NewReader(s)).String() }

	t.Run("two groups of three frames", func(t *testing.T) {
		names := []string{"f|0001x", "f|0002x", "f|0003x", "f0001|x", "f0002|x", "f0003|x"}
		m, err := Dir(build(t, names), WithMode(ModeFull), WithSequenceDetection(true))
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		lists := map[string]string{}
		for _, e := range m.Entries {
			got = append(got, e.Name)
			if e.IsSequence {
				lists[e.Name] = e.C4ID.String()
			}
		}
		sort.Strings(got)
		want := []string{"f[0001-0003]|x", "f|[0001-0003]x"}
		if strings.Join(got, " ") != strings.Join(want, " ") {
			t.Fatalf("entries %q, want the two ranges %q", got, want)
		}
		// Each range's C4 ID names the list of its own three files' IDs.
		for name, files := range map[string][]string{
			"f|[0001-0003]x": {"f|0001x", "f|0002x", "f|0003x"},
			"f[0001-0003]|x": {"f0001|x", "f0002|x", "f0003|x"},
		} {
			var list string
			for _, f := range files {
				list += idOf(f + "\n")
			}
			if lists[name] != idOf(list) {
				t.Errorf("%s does not name the list of %v", name, files)
			}
		}
	})

	t.Run("one prefix, two suffixes, two ranges", func(t *testing.T) {
		names := []string{"f.0001.exr", "f.0002.exr", "f.0003.exr", "f.0001.dpx", "f.0002.dpx", "f.0003.dpx"}
		m, err := Dir(build(t, names), WithMode(ModeFull), WithSequenceDetection(true))
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, e := range m.Entries {
			got = append(got, e.Name)
		}
		sort.Strings(got)
		if strings.Join(got, " ") != "f.[0001-0003].dpx f.[0001-0003].exr" {
			t.Errorf("entries %q, want f.[0001-0003].dpx and f.[0001-0003].exr", got)
		}
	})

	t.Run("one prefix and suffix at two padding widths, two ranges", func(t *testing.T) {
		names := []string{"f.01.exr", "f.02.exr", "f.03.exr", "f.0001.exr", "f.0002.exr", "f.0003.exr"}
		m, err := Dir(build(t, names), WithMode(ModeFull), WithSequenceDetection(true))
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, e := range m.Entries {
			got = append(got, e.Name)
		}
		sort.Strings(got)
		if strings.Join(got, " ") != "f.[0001-0003].exr f.[01-03].exr" {
			t.Errorf("entries %q, want f.[01-03].exr and f.[0001-0003].exr", got)
		}
	})

	t.Run("links and files of one pattern never share a range", func(t *testing.T) {
		root := build(t, []string{"f.0001.exr", "f.0002.exr", "f.0003.exr"})
		for i := 4; i <= 6; i++ {
			l := filepath.Join(root, "f.000"+string(rune('0'+i))+".exr")
			if err := os.Symlink("f.0001.exr", l); err != nil {
				t.Fatal(err)
			}
		}
		m, err := Dir(root, WithMode(ModeFull), WithSequenceDetection(true))
		if err != nil {
			t.Fatal(err)
		}
		kinds := map[string]bool{} // range name -> is a link range
		for _, e := range m.Entries {
			if e.IsSequence {
				kinds[e.Name] = e.Mode&os.ModeSymlink != 0
			}
		}
		if len(kinds) != 2 || kinds["f.[0001-0003].exr"] || !kinds["f.[0004-0006].exr"] {
			t.Errorf("ranges %v, want the files f.[0001-0003].exr and the links f.[0004-0006].exr apart", kinds)
		}
	})

	t.Run("same-named frames in two folders, two ranges", func(t *testing.T) {
		root := t.TempDir()
		for _, d := range []string{"a", "b"} {
			for i := 1; i <= 3; i++ {
				p := filepath.Join(root, d, "f.000"+string(rune('0'+i))+".exr")
				os.MkdirAll(filepath.Dir(p), 0o755)
				os.WriteFile(p, []byte(d+string(rune('0'+i))+"\n"), 0o644)
				os.Chtimes(p, at, at)
			}
			os.Chtimes(filepath.Join(root, d), at, at)
		}
		m, err := Dir(root, WithMode(ModeFull), WithSequenceDetection(true))
		if err != nil {
			t.Fatal(err)
		}
		lists := map[string]string{} // folder -> its range's C4 ID
		folder := ""
		for _, e := range m.Entries {
			if e.IsDir() {
				folder = e.Name
				continue
			}
			if e.IsSequence {
				lists[folder] = e.C4ID.String()
			}
		}
		for _, d := range []string{"a", "b"} {
			var list string
			for i := 1; i <= 3; i++ {
				list += idOf(d + string(rune('0'+i)) + "\n")
			}
			if lists[d+"/"] != idOf(list) {
				t.Errorf("%s/'s range does not name the list of its own three frames", d)
			}
		}
	})

	t.Run("frames from two groups never make one range", func(t *testing.T) {
		names := []string{"f|0001x", "f|0002x", "f0003|x"}
		m, err := Dir(build(t, names), WithMode(ModeFull), WithSequenceDetection(true))
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, e := range m.Entries {
			if e.IsSequence {
				t.Errorf("a range was written: %s", e.Name)
			}
			got = append(got, e.Name)
		}
		sort.Strings(got)
		want := append([]string(nil), names...)
		sort.Strings(want)
		if strings.Join(got, " ") != strings.Join(want, " ") {
			t.Errorf("entries %q, want each file as itself %q", got, want)
		}
	})
}

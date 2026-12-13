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

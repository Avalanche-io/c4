package scan

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Avalanche-io/c4/c4m"
)

// TestMergeVectorInputs pins the inputs of c4m/testdata/merge-vector, each
// case's local.c4m and remote.c4m, as this line's scanner writes them
// (`c4 id` on each tree). The local side is dated 2026-01-02T09:04:05Z and
// the remote 2026-01-03T10:05:06Z, so where a content conflict is settled
// by the newer entry, the remote one keeps the name; an entry alike on both
// sides carries the same time on both. `C4M_UPDATE_VECTORS=1 go test ./scan
// -run TestMergeVectorInputs` rewrites them.
func TestMergeVectorInputs(t *testing.T) {
	// Windows reports different permission bits, so the files differ there
	// for reasons unrelated to the merge.
	if runtime.GOOS == "windows" {
		return
	}
	// A file with no permissions is still readable by root, so its C4 ID
	// would not be null.
	if os.Geteuid() == 0 {
		t.Skip("running as root: an unreadable file can be read")
	}
	tl := time.Date(2026, 1, 2, 9, 4, 5, 0, time.UTC)
	tr := time.Date(2026, 1, 3, 10, 5, 6, 0, time.UTC)
	// unreadable names the files made unreadable before each side is
	// scanned, so the scan records them with a null C4 ID.
	//
	// localLinks names, on the local side, files hard-linked to the first
	// of them (made with os.Link before the scan). This line's scanner
	// records no hard-link marker, so the marker is set on those entries
	// through c4m.Entry (HardLink group 1) after the scan, before Marshal;
	// the c4m text is never edited.
	type sides struct {
		local, remote []changesetTreeEntry
		unreadable    []string
		localLinks    []string
	}
	b20, b30 := strings.Repeat("a", 19)+"\n", strings.Repeat("b", 29)+"\n"
	cases := map[string]sides{
		// No conflict: one folder, a file added on each side.
		"flat-add": {
			local:  []changesetTreeEntry{{"sub/", "", tl}, {"sub/a.txt", "a\n", tl}},
			remote: []changesetTreeEntry{{"sub/", "", tr}, {"sub/b.txt", "b\n", tr}},
		},
		// No conflict, nested: deep/x/ is merged, so deep/ above it changes
		// too; same/ is alike on both sides and onlyL/ is on one side only.
		"nested": {
			local: []changesetTreeEntry{
				{"deep/", "", tl}, {"deep/x/", "", tl}, {"deep/x/a.txt", "a\n", tl},
				{"same/", "", tl}, {"same/s.txt", "s\n", tl},
				{"onlyL/", "", tl}, {"onlyL/o.txt", "o\n", tl},
			},
			remote: []changesetTreeEntry{
				{"deep/", "", tr}, {"deep/x/", "", tr}, {"deep/x/b.txt", "b\n", tr},
				{"same/", "", tl}, {"same/s.txt", "s\n", tl},
			},
		},
		// Folders the remote side holds more of, so the result's are the
		// remote's, unchanged: one empty on the local side, one with a
		// file fewer, and one with a file fewer a folder down.
		"remote-holds-more": {
			local: []changesetTreeEntry{
				{"empty/", "", tl}, {"more/", "", tl}, {"more/a.txt", "a\n", tl},
				{"deep/", "", tl}, {"deep/x/", "", tl}, {"deep/x/a.txt", "a\n", tl},
			},
			remote: []changesetTreeEntry{
				{"empty/", "", tr}, {"empty/r.txt", "r\n", tr},
				{"more/", "", tr}, {"more/a.txt", "a\n", tl}, {"more/b.txt", "b\n", tr},
				{"deep/", "", tr}, {"deep/x/", "", tr}, {"deep/x/a.txt", "a\n", tl}, {"deep/x/b.txt", "b\n", tr},
			},
		},
		// A file and a folder of one name, one from each side, both orders.
		"kind-file-dir": {
			local:  []changesetTreeEntry{{"name", "f\n", tl}, {"keep.txt", "k\n", tl}},
			remote: []changesetTreeEntry{{"name/", "", tr}, {"name/inner.txt", "inner\n", tr}, {"keep.txt", "k\n", tl}},
		},
		"kind-dir-file": {
			local:  []changesetTreeEntry{{"name/", "", tl}, {"name/inner.txt", "inner\n", tl}, {"keep.txt", "k\n", tl}},
			remote: []changesetTreeEntry{{"name", "f\n", tr}, {"keep.txt", "k\n", tl}},
		},
		// The same, one folder down.
		"kind-deep": {
			local:  []changesetTreeEntry{{"sub/", "", tl}, {"sub/name", "f\n", tl}},
			remote: []changesetTreeEntry{{"sub/", "", tr}, {"sub/name/", "", tr}, {"sub/name/inner.txt", "inner\n", tr}},
		},
		// One name, two contents.
		"content": {
			local:  []changesetTreeEntry{{"a.txt", "one\n", tl}},
			remote: []changesetTreeEntry{{"a.txt", "two\n", tr}},
		},
		// A folder both sides add to differently, with one name in it
		// holding two contents.
		"folder-both-add": {
			local:  []changesetTreeEntry{{"sub/", "", tl}, {"sub/a.txt", "a\n", tl}, {"sub/x.txt", "one\n", tl}},
			remote: []changesetTreeEntry{{"sub/", "", tr}, {"sub/b.txt", "b\n", tr}, {"sub/x.txt", "two\n", tr}},
		},
		// One name, unreadable on each side, so each scan records it with a
		// null C4 ID: 20 bytes on one side and 30 on the other, both orders.
		// Their lines differ, so they are not the same change.
		"null-id": {
			local:      []changesetTreeEntry{{"a.txt", b20, tl}},
			remote:     []changesetTreeEntry{{"a.txt", b30, tr}},
			unreadable: []string{"a.txt"},
		},
		"null-id-swapped": {
			local:      []changesetTreeEntry{{"a.txt", b30, tl}},
			remote:     []changesetTreeEntry{{"a.txt", b20, tr}},
			unreadable: []string{"a.txt"},
		},
		// One name, unreadable on each side, with lines alike but for a
		// hard-link marker: on the local side b.txt is a hard link to a.txt.
		// The marker tells them apart, so they are not the same change.
		"null-id-hardlink": {
			local:      []changesetTreeEntry{{"a.txt", b20, tl}},
			remote:     []changesetTreeEntry{{"a.txt", b20, tl}},
			unreadable: []string{"a.txt"},
			localLinks: []string{"a.txt", "b.txt"},
		},
	}
	vec := filepath.Join("..", "c4m", "testdata", "merge-vector")
	for name, c := range cases {
		for side, entries := range map[string][]changesetTreeEntry{"local.c4m": c.local, "remote.c4m": c.remote} {
			root := filepath.Join(t.TempDir(), "tree")
			writeChangesetTree(t, root, entries)
			links := c.localLinks
			if side != "local.c4m" {
				links = nil
			}
			for i := 1; i < len(links); i++ {
				if err := os.Link(filepath.Join(root, links[0]), filepath.Join(root, links[i])); err != nil {
					t.Fatal(err)
				}
			}
			for _, u := range c.unreadable {
				if err := os.Chmod(filepath.Join(root, u), 0); err != nil {
					t.Fatal(err)
				}
			}
			m, err := NewGenerator().GenerateFromPath(root)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range m.Entries {
				for _, l := range links {
					if e.Depth == 0 && e.Name == l {
						e.HardLink = 1
					}
				}
			}
			var b bytes.Buffer
			if err := c4m.NewEncoder(&b).Encode(m); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(vec, name, side)
			if os.Getenv("C4M_UPDATE_VECTORS") != "" {
				os.MkdirAll(filepath.Dir(path), 0o755)
				if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(b.Bytes(), want) {
				t.Errorf("%s/%s differs from what the scanner writes:\n--- file\n%s--- scanner\n%s", name, side, want, b.Bytes())
			}
		}
	}
}

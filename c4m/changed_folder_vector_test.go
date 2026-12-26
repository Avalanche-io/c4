package c4m

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/Avalanche-io/c4"
)

// changedFolderCases are the shared vector testdata/changed-folder-vector:
// one change to one tree, its patch written right, and written with one
// folder line that isn't the folder it lists. refused is that folder's path.
var changedFolderCases = map[string]struct {
	refused string
	alter   func(t *testing.T, m *Manifest)
}{
	"right":     {"", func(*testing.T, *Manifest) {}},
	"null-size": {"", func(t *testing.T, m *Manifest) { mfEntry(t, m, "sub/").Size = -1 }},
	"wrong-size": {"sub/", func(t *testing.T, m *Manifest) {
		mfEntry(t, m, "sub/").Size++
	}},
	"wrong-id": {"sub/", func(t *testing.T, m *Manifest) {
		mfEntry(t, m, "sub/").C4ID = testID("another folder")
	}},
	"wrong-id-below": {"sub/deep/", func(t *testing.T, m *Manifest) {
		mfEntry(t, m, "sub/deep/").C4ID = testID("another folder")
		// sub/ is the folder it lists, this line of sub/deep/ included.
		size, id := mfDerived(t, m, "sub/")
		sub := mfEntry(t, m, "sub/")
		sub.Size = size
		var err error
		sub.C4ID, err = c4.Parse(id)
		mfOK(t, err)
	}},
	"added-wrong-size": {"new/", func(t *testing.T, m *Manifest) {
		mfEntry(t, m, "new/").Size++
	}},
	"added-wrong-id": {"new/", func(t *testing.T, m *Manifest) {
		mfEntry(t, m, "new/").C4ID = testID("another folder")
	}},
}

func changedFolderFiles(t *testing.T, name string) map[string]string {
	t.Helper()
	base := mfTree(
		mfFile("top.txt", 0, mfL, "top"),
		mfDir("sub/", 0, mfL), mfFile("a.txt", 1, mfL, "a"),
		mfDir("deep/", 1, mfL), mfFile("b.txt", 2, mfL, "b"),
	)
	after := mfTree(
		mfFile("top.txt", 0, mfL, "top"),
		mfDir("new/", 0, mfR), mfFile("n.txt", 1, mfR, "n"),
		mfDir("sub/", 0, mfR), mfFile("a.txt", 1, mfL, "a"),
		mfDir("deep/", 1, mfR), mfFile("b.txt", 2, mfL, "b"), mfFile("c.txt", 2, mfR, "c"),
	)
	c := changedFolderCases[name]
	c.alter(t, after)
	files := map[string]string{"chain.c4m": mfText(t, base) + string(patchText(t, PatchDiff(base, after)))}
	if c.refused != "" {
		files["refused.txt"] = c.refused + "\n"
	} else {
		files["resolved.c4m"] = mfText(t, after)
	}
	return files
}

// TestChangedFolderVector: a folder line a patch adds or changes, with
// children under it, states the size and C4 ID of what the folder holds
// once the patch is applied. One that doesn't is refused, naming the folder,
// and is never derived again. C4M_UPDATE_VECTORS=1 rewrites the files.
func TestChangedFolderVector(t *testing.T) {
	names := make([]string, 0, len(changedFolderCases))
	for name := range changedFolderCases {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join("testdata", "changed-folder-vector", name)
			files := changedFolderFiles(t, name)
			if os.Getenv("C4M_UPDATE_VECTORS") != "" {
				mfOK(t, os.MkdirAll(dir, 0o755))
				for f, text := range files {
					mfOK(t, os.WriteFile(filepath.Join(dir, f), []byte(text), 0o644))
				}
			}
			for f, want := range files {
				got, err := os.ReadFile(filepath.Join(dir, f))
				mfOK(t, err)
				if string(got) != want {
					t.Errorf("%s is not what the library writes:\n%s\nwant\n%s", f, got, want)
				}
			}
			m, err := Unmarshal([]byte(files["chain.c4m"]))
			if want := changedFolderCases[name].refused; want != "" {
				if !errors.Is(err, ErrInvalidEntry) || !strings.Contains(err.Error(), "the folder "+want+" ") {
					t.Fatalf("got %v; want a refusal naming %s", err, want)
				}
				return
			}
			mfOK(t, err)
			if got := mfText(t, m); got != files["resolved.c4m"] {
				t.Errorf("resolves to\n%s\nwant\n%s", got, files["resolved.c4m"])
			}
		})
	}
}

// With two wrong lines the refusal names the first in the tree, on every
// run. In 1.0.28 it named either.
func TestChangedFolderRefusalNamesTheFirst(t *testing.T) {
	base := mfTree(mfFile("top.txt", 0, mfL, "top"))
	patch := mfTree(
		mfDir("a/", 0, mfL), mfFile("f", 1, mfL, "f"),
		mfDir("b/", 0, mfL), mfFile("g", 1, mfL, "g"),
		mfDir("c/", 0, mfL), mfFile("h", 1, mfL, "h"),
	)
	for _, d := range []string{"a/", "b/", "c/"} {
		mfEntry(t, patch, d).Size++
	}
	for i := 0; i < 50; i++ {
		if _, err := applyPatchChecked(base, patch); err == nil || !strings.Contains(err.Error(), "the folder a/ ") {
			t.Fatalf("run %d: %v; want a refusal naming a/", i, err)
		}
	}
}

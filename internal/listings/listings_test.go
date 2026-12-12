package listings

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/scan"
	"github.com/Avalanche-io/c4/store"
)

// tree writes root/top/{a.txt, mid/{m.txt, deep/d.txt}}, settles every
// time, and returns its scan.
func tree(t *testing.T, root string) *c4m.Manifest {
	t.Helper()
	for p, body := range map[string]string{
		"top/a.txt":          "a\n",
		"top/mid/m.txt":      "mid file\n",
		"top/mid/deep/d.txt": "deep file\n",
	} {
		full := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Date(2021, 3, 4, 5, 6, 0, 0, time.UTC)
	for _, p := range []string{"top/mid/deep/d.txt", "top/mid/deep", "top/mid/m.txt", "top/mid", "top/a.txt", "top"} {
		os.Chtimes(filepath.Join(root, filepath.FromSlash(p)), at, at)
	}
	m, err := scan.NewGenerator().GenerateFromPath(root)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// byReference is m with everything under the folder at path dropped,
// through the c4m API.
func byReference(t *testing.T, m *c4m.Manifest, path string) (*c4m.Manifest, *c4m.Entry) {
	t.Helper()
	dir := c4m.EntryPaths(m.Entries)[path]
	if dir == nil {
		t.Fatalf("no %s", path)
	}
	out := c4m.NewManifest()
	under := false
	for _, e := range m.Entries {
		if under && e.Depth <= dir.Depth {
			under = false
		}
		if !under {
			cp := *e
			out.AddEntry(&cp)
		}
		under = under || e == dir
	}
	return out, dir
}

// listingStore holds the stored listing of every folder in m.
func listingStore(t *testing.T, m *c4m.Manifest) *store.RAM {
	t.Helper()
	s := store.NewRAM()
	for _, e := range m.Entries {
		if !e.IsDir() {
			continue
		}
		text, id := Record(m, e)
		if id != e.C4ID {
			t.Fatalf("%s: Record gives %s, the scan %s", e.Name, id, e.C4ID)
		}
		if _, err := s.Put(strings.NewReader(text)); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

// observe is a Dest over a folder on disk, scanned.
func observe(root string) Dest {
	return func(path string) *c4m.Manifest {
		p := filepath.Join(root, filepath.FromSlash(strings.TrimSuffix(path, "/")))
		if fi, err := os.Stat(p); err != nil || !fi.IsDir() {
			return nil
		}
		m, err := scan.NewGenerator().GenerateFromPath(p)
		if err != nil {
			return nil
		}
		return m
	}
}

func text(t *testing.T, m *c4m.Manifest) string {
	t.Helper()
	b, err := c4m.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A folder the destination holds in the described state and the store
// holds too gives the same expansion whichever is consulted: the
// destination alone, the store alone, or both (the destination first).
func TestExpandGivesOneAnswerWhicheverSourceHoldsTheFolder(t *testing.T) {
	root := t.TempDir()
	full := tree(t, root)
	byref, _ := byReference(t, full, "top/mid/")
	want := text(t, full)
	for _, c := range []struct {
		name string
		src  store.Source
		dest Dest
	}{
		{"the store alone", listingStore(t, full), nil},
		{"the destination alone", nil, observe(root)},
		{"both, the destination first", listingStore(t, full), observe(root)},
	} {
		got, missing, err := Expand(byref, c.src, c.dest)
		if err != nil || len(missing) != 0 {
			t.Fatalf("%s: err %v, missing %v", c.name, err, missing)
		}
		if g := text(t, got); g != want {
			t.Errorf("%s gives:\n%s\nwant:\n%s", c.name, g, want)
		}
	}
}

// The destination is used only when the folder there derives to the
// line's C4 ID: in another state, the store's listing is used; with
// neither, the listing is missing, named with its path and C4 ID.
func TestExpandTriesTheDestinationThenTheStoreThenMissing(t *testing.T) {
	root := t.TempDir()
	full := tree(t, root)
	byref, mid := byReference(t, full, "top/mid/")
	if err := os.WriteFile(filepath.Join(root, "top", "mid", "m.txt"), []byte("CHANGED\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, missing, err := Expand(byref, listingStore(t, full), observe(root))
	if err != nil || len(missing) != 0 || text(t, got) != text(t, full) {
		t.Errorf("a destination folder in another state was used, or the store's listing was not: err %v, missing %v", err, missing)
	}
	_, missing, err = Expand(byref, store.NewRAM(), observe(root))
	if err != nil || len(missing) != 1 || missing[0].Path != "top/mid/" || missing[0].ID != mid.C4ID {
		t.Errorf("with neither: err %v, missing %v; want top/mid/ (%s) missing", err, missing, mid.C4ID)
	}
}

// lying answers one C4 ID with other bytes.
type lying struct {
	*store.RAM
	id   c4.ID
	body string
}

func (l lying) Open(id c4.ID) (io.ReadCloser, error) {
	if id == l.id {
		return io.NopCloser(strings.NewReader(l.body)), nil
	}
	return l.RAM.Open(id)
}

// A stored listing whose bytes do not hash to its C4 ID is an error, not a
// missing listing, and is never used, even when it parses as a listing.
func TestExpandRefusesAListingThatIsNotItsID(t *testing.T) {
	root := t.TempDir()
	full := tree(t, root)
	byref, mid := byReference(t, full, "top/mid/")
	deep := c4m.EntryPaths(full.Entries)["top/mid/deep/"]
	deepText, _ := Record(full, deep) // parses as a listing; not mid's
	src := lying{listingStore(t, full), mid.C4ID, deepText}
	got, missing, err := Expand(byref, src, nil)
	var mm mismatchError
	if !errors.As(err, &mm) || mm.ID != mid.C4ID {
		t.Fatalf("err %v, missing %v, got %v: want a mismatch naming %s", err, missing, got, mid.C4ID)
	}
}

// failing answers one C4 ID with an error: from Open, or from the read
// after a successful Open.
type failing struct {
	*store.RAM
	id     c4.ID
	inRead bool
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, syscall.EIO }

func (f failing) Open(id c4.ID) (io.ReadCloser, error) {
	if id != f.id {
		return f.RAM.Open(id)
	}
	if f.inRead {
		return io.NopCloser(failingReader{}), nil
	}
	return nil, &fs.PathError{Op: "open", Path: id.String(), Err: syscall.EIO}
}

// A listing the store can't read is missing, and why says so with the
// store's error; only a listing the store doesn't hold is "not in store".
// Through this change both read "not in store", so an unreadable store was
// reported as absent content.
func TestExpandSaysWhyAListingCouldNotBeRead(t *testing.T) {
	root := t.TempDir()
	full := tree(t, root)
	byref, mid := byReference(t, full, "top/mid/")
	for _, inRead := range []bool{false, true} {
		_, missing, err := Expand(byref, failing{listingStore(t, full), mid.C4ID, inRead}, nil)
		if err != nil || len(missing) != 1 || missing[0].ID != mid.C4ID {
			t.Fatalf("inRead %v: err %v, missing %v; want top/mid/ missing", inRead, err, missing)
		}
		why := missing[0].Why
		if strings.Contains(why, "not in store") || !strings.Contains(why, "can't read") || !strings.Contains(why, syscall.EIO.Error()) {
			t.Errorf("inRead %v: why %q; want \"can't read\" with the store's error, not \"not in store\"", inRead, why)
		}
	}
	_, missing, err := Expand(byref, store.NewRAM(), nil)
	if err != nil || len(missing) != 1 || missing[0].Why != "not in store" {
		t.Errorf("absent: err %v, missing %v; want why \"not in store\"", err, missing)
	}
}

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/internal/listings"
)

// normFixture builds a settled nested tree, docs/readme.txt and
// shots/{s010/{a.exr, b.exr}, s020/c.exr}, each folder's time its own and
// older than its children's, and returns its scan (`c4 id DIR`).
func normFixture(t *testing.T, bin string, env map[string]string, root string) string {
	t.Helper()
	dir := filepath.Join(root, "tree")
	for _, d := range []string{"docs", "shots/s010", "shots/s020"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	at := func(y int) time.Time { return time.Date(y, 1, 2, 3, 4, 5, 0, time.UTC) }
	for _, f := range []struct {
		path, body string
		year       int
	}{
		{"docs/readme.txt", "readme\n", 2020},
		{"shots/s010/a.exr", "frame a\n", 2021},
		{"shots/s010/b.exr", "frame b\n", 2022},
		{"shots/s020/c.exr", "frame c\n", 2024},
	} {
		p := filepath.Join(dir, f.path)
		if err := os.WriteFile(p, []byte(f.body), 0o644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(p, at(f.year), at(f.year))
	}
	for _, d := range []struct {
		path string
		year int
	}{{"shots/s010", 2017}, {"shots/s020", 2016}, {"shots", 2018}, {"docs", 2019}, {".", 2015}} {
		p := filepath.Join(dir, d.path)
		os.Chtimes(p, at(d.year), at(d.year))
	}
	out, stderr, code := runC4WithEnv(t, bin, env, "id", dir)
	if code != 0 {
		t.Fatalf("c4 id DIR: exit %d\n%s", code, stderr)
	}
	return out
}

// mutated returns full with the entry at path changed by f, through the
// c4m package, written to a file under root.
func mutated(t *testing.T, root, name, full string, f func(m *c4m.Manifest)) string {
	t.Helper()
	m, err := c4m.Unmarshal([]byte(full))
	if err != nil {
		t.Fatal(err)
	}
	f(m)
	text, err := c4m.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(root, name+".c4m")
	if err := os.WriteFile(p, text, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func entryAt(t *testing.T, m *c4m.Manifest, path string) *c4m.Entry {
	t.Helper()
	e := c4m.EntryPaths(m.Entries)[path]
	if e == nil {
		t.Fatalf("no %s", path)
	}
	return e
}

func decodeText(t *testing.T, text string) *c4m.Manifest {
	t.Helper()
	m, err := c4m.Unmarshal([]byte(text))
	if err != nil {
		t.Fatalf("decode: %v\n%s", err, text)
	}
	return m
}

// `c4 id FILE.c4m` does the tree walk: a null or stale directory value its
// listed children determine is filled or corrected, a correction is
// narrated on stderr, a stated directory time and a collapsed directory
// are kept, and the result is idempotent. Through 06f5f8f it fixed form
// only and passed every value through.
func TestNormaliserTreeWalk(t *testing.T) {
	bin := buildC4(t)
	root := t.TempDir()
	env := map[string]string{"HOME": filepath.Join(root, "home"), "USERPROFILE": filepath.Join(root, "home"), "C4_STORE": filepath.Join(root, "store")}
	os.MkdirAll(env["HOME"], 0o755)
	full := normFixture(t, bin, env, root)
	fm := decodeText(t, full)
	s010 := entryAt(t, fm, "shots/s010/")

	normalise := func(t *testing.T, path string) (string, string) {
		t.Helper()
		out, stderr, code := runC4WithEnv(t, bin, env, "id", path)
		if code != 0 {
			t.Fatalf("c4 id %s: exit %d\n%s", filepath.Base(path), code, stderr)
		}
		// Idempotent: the output normalises to itself, byte for byte,
		// with nothing on stderr.
		again := filepath.Join(root, "again-"+filepath.Base(path))
		os.WriteFile(again, []byte(out), 0o644)
		if out2, stderr2, _ := runC4WithEnv(t, bin, env, "id", again); out2 != out || stderr2 != "" {
			t.Errorf("a second run changes the output (stderr %q):\n%s\n---\n%s", stderr2, out, out2)
		}
		return out, stderr
	}

	t.Run("scan passes through unchanged", func(t *testing.T) {
		p := filepath.Join(root, "full.c4m")
		os.WriteFile(p, []byte(full), 0o644)
		out, stderr := normalise(t, p)
		if out != full || stderr != "" {
			t.Errorf("the scan changed (stderr %q):\n%s", stderr, out)
		}
	})

	fills := []struct {
		name, path string
		f          func(e *c4m.Entry)
	}{
		{"null size", "shots/s010/", func(e *c4m.Entry) { e.Size = -1 }},
		{"null C4 ID", "shots/s010/", func(e *c4m.Entry) { e.C4ID = c4.ID{} }},
		{"null size above a derived folder", "shots/", func(e *c4m.Entry) { e.Size = -1 }},
	}
	for _, c := range fills {
		t.Run("fills "+c.name, func(t *testing.T) {
			p := mutated(t, root, strings.ReplaceAll(c.name, " ", "-"), full, func(m *c4m.Manifest) { c.f(entryAt(t, m, c.path)) })
			out, stderr := normalise(t, p)
			if out != full {
				t.Errorf("not filled back to the scan:\n%s", out)
			}
			if stderr != "" {
				t.Errorf("a filled null is narrated as a change: %q", stderr)
			}
		})
	}

	// A folder's time is never derived from its contents (the maintainer,
	// 2026-11-24: "the mod time should NEVER be based on contents, that
	// has bad side effects."). A null one stays null, and each parent's
	// size and C4 ID are those of its listing as written, the null line
	// included: nothing is hashed or sized over a filled time.
	for _, c := range []struct {
		name  string
		nulls []string
	}{
		{"keeps a null time null", []string{"shots/s010/"}},
		{"keeps nested null times null", []string{"shots/", "shots/s010/"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := mutated(t, root, strings.ReplaceAll(c.name, " ", "-"), full, func(m *c4m.Manifest) {
				for _, d := range c.nulls {
					entryAt(t, m, d).Timestamp = c4m.NullTimestamp()
				}
			})
			out, _ := normalise(t, p)
			om := decodeText(t, out)
			for _, d := range c.nulls {
				if got := entryAt(t, om, d); !got.TimestampIsNull() {
					t.Errorf("%s time %s: filled, want null", d, got.Timestamp)
				}
			}
			for _, d := range []string{"shots/s010/", "shots/"} {
				e := entryAt(t, om, d)
				listing, id := listings.Record(om, e)
				if e.C4ID != id {
					t.Errorf("%s C4 ID is not its listing's as written (stale hash)", d)
				}
				if want := listingSize(om.Children(e), listing); e.Size != want {
					t.Errorf("%s size %d, its listing as written gives %d (stale size)", d, e.Size, want)
				}
			}
		})
	}

	stale := []struct {
		name, path, field string
		f                 func(e *c4m.Entry)
	}{
		{"stale size", "shots/s010/", "size", func(e *c4m.Entry) { e.Size += 100 }},
		{"stale C4 ID", "shots/s010/", "id", func(e *c4m.Entry) { e.C4ID = entryAt(t, fm, "docs/").C4ID }},
	}
	for _, c := range stale {
		t.Run("corrects "+c.name, func(t *testing.T) {
			p := mutated(t, root, strings.ReplaceAll(c.name, " ", "-"), full, func(m *c4m.Manifest) { c.f(entryAt(t, m, c.path)) })
			out, stderr := normalise(t, p)
			if out != full {
				t.Errorf("not corrected to the scan:\n%s", out)
			}
			if !strings.Contains(stderr, "normalized: "+p+": shots/s010/: "+c.field+" ") {
				t.Errorf("the correction is not narrated on stderr: %q", stderr)
			}
		})
	}

	t.Run("keeps a stated directory time", func(t *testing.T) {
		old := time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)
		p := mutated(t, root, "stated-time", full, func(m *c4m.Manifest) { entryAt(t, m, "shots/s010/").Timestamp = old })
		out, _ := normalise(t, p)
		if got := entryAt(t, decodeText(t, out), "shots/s010/").Timestamp; !got.Equal(old) {
			t.Errorf("stated s010/ time replaced by %s", got)
		}
	})

	t.Run("keeps a collapsed directory", func(t *testing.T) {
		p := mutated(t, root, "collapsed", full, func(m *c4m.Manifest) {
			drop := map[*c4m.Entry]bool{}
			for p, e := range c4m.EntryPaths(m.Entries) {
				if strings.HasPrefix(p, "shots/s010/") && p != "shots/s010/" {
					drop[e] = true
				}
			}
			var kept []*c4m.Entry
			for _, e := range m.Entries {
				if !drop[e] {
					kept = append(kept, e)
				}
			}
			m.Entries = kept
			m.InvalidateIndex()
			entryAt(t, m, "shots/s010/").Size = 7 // stated, and nothing listed can say otherwise
		})
		out, _ := normalise(t, p)
		got := entryAt(t, decodeText(t, out), "shots/s010/")
		if got.Size != 7 || got.C4ID != s010.C4ID || !got.Timestamp.Equal(s010.Timestamp) {
			t.Errorf("collapsed s010/ not kept as stated: %s", got.Canonical())
		}
	})

	// Ruled 2026-11-03 ("Re-derive to null"): a stated size whose children
	// cannot support one is re-derived to null, and reported.
	t.Run("re-derives a stated size over a null-size child to null", func(t *testing.T) {
		p := mutated(t, root, "child-null-size", full, func(m *c4m.Manifest) { entryAt(t, m, "shots/s010/a.exr").Size = -1 })
		out, stderr := normalise(t, p)
		om := decodeText(t, out)
		for _, d := range []string{"shots/s010/", "shots/"} {
			if got := entryAt(t, om, d); got.Size != -1 {
				t.Errorf("%s size %d, want null: a child's size is null", d, got.Size)
			}
		}
		want := fmt.Sprintf("normalized: %s: shots/s010/: size %d -> -", p, s010.Size)
		if !strings.Contains(stderr, want) {
			t.Errorf("the replacement is not narrated: want %q in %q", want, stderr)
		}
	})
	// Not ruled, so kept exactly as 06f5f8f keeps it: a directory over a
	// null-ID child keeps its stated C4 ID.
	t.Run("left out: the C4 ID over a null-ID child", func(t *testing.T) {
		p := mutated(t, root, "child-null-id", full, func(m *c4m.Manifest) { entryAt(t, m, "shots/s010/a.exr").C4ID = c4.ID{} })
		out, _ := normalise(t, p)
		if got := entryAt(t, decodeText(t, out), "shots/s010/"); got.C4ID != s010.C4ID {
			t.Errorf("s010/ C4 ID re-derived over a null-ID child: %s", got.C4ID)
		}
	})
}

// The normaliser changes no correct file: every description this line's
// own tools write comes back from `c4 id FILE` byte for byte, on a settled
// tree holding nesting, an empty folder, a zero-byte file, links to a file
// and to a folder, a 0750 folder with an old time, and a three-frame
// sequence.
func TestNormaliserPassesTheLinesOwnOutputs(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links need privileges on Windows")
	}
	bin := buildC4(t)
	root := t.TempDir()
	env := map[string]string{"HOME": filepath.Join(root, "home"), "USERPROFILE": filepath.Join(root, "home"), "C4_STORE": filepath.Join(root, "store")}
	os.MkdirAll(env["HOME"], 0o755)
	dir := filepath.Join(root, "tree")
	for _, d := range []string{"docs", "empty", "shots/s010", "plates"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	at := func(y int) time.Time { return time.Date(y, 1, 2, 3, 4, 5, 0, time.UTC) }
	for _, f := range []struct {
		path, body string
		year       int
	}{
		{"docs/readme.txt", "readme\n", 2020},
		{"docs/zero.bin", "", 2021},
		{"shots/s010/a.exr", "frame a\n", 2022},
		{"plates/f.001.exr", "frame 1\n", 2023},
		{"plates/f.002.exr", "frame 2\n", 2023},
		{"plates/f.003.exr", "frame 3\n", 2023},
	} {
		p := filepath.Join(dir, f.path)
		if err := os.WriteFile(p, []byte(f.body), 0o644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(p, at(f.year), at(f.year))
	}
	for _, l := range []struct{ target, path string }{{"readme.txt", "docs/to-file"}, {"../shots", "docs/to-folder"}} {
		p := filepath.Join(dir, l.path)
		if err := os.Symlink(l.target, p); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("touch", "-h", "-t", at(2019).Format("200601021504.05"), p)
		cmd.Env = append(os.Environ(), "TZ=UTC")
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
	}
	os.Chmod(filepath.Join(dir, "shots"), 0o750)
	for _, d := range []struct {
		path string
		year int
	}{{"shots/s010", 2017}, {"shots", 2010}, {"plates", 2016}, {"empty", 2014}, {"docs", 2018}, {".", 2015}} {
		os.Chtimes(filepath.Join(dir, d.path), at(d.year), at(d.year))
	}

	for _, scan := range [][]string{{"id", dir}, {"id", "-S", dir}, {"id", "-m", "m", dir}, {"id", "-m", "s", dir}, {"id", "-s", dir}} {
		name := strings.Join(scan[:len(scan)-1], " ")
		t.Run(name, func(t *testing.T) {
			out, stderr, code := runC4WithEnv(t, bin, env, scan...)
			if code != 0 {
				t.Fatalf("c4 %s: exit %d\n%s", name, code, stderr)
			}
			scanned := filepath.Join(root, strings.ReplaceAll(name, " ", "")+".c4m")
			os.WriteFile(scanned, []byte(out), 0o644)
			// What each level states for sizes, measured on this line: a
			// metadata scan (-m m) records file and folder sizes with null
			// C4 IDs; a structure scan (-m s) records every file's size
			// null, so each folder holding one is the null-size case the
			// normaliser re-derives to null, and must already be null (an
			// empty folder is size 0).
			sm := decodeText(t, out)
			for p, e := range c4m.EntryPaths(sm.Entries) {
				switch {
				case name == "id -m s" && p != "empty/" && e.Size != -1:
					t.Errorf("-m s: %s states size %d; this test expects it null", p, e.Size)
				case name == "id -m m" && e.Size < 0:
					t.Errorf("-m m: %s states a null size; this test expects sizes recorded", p)
				}
			}
			flat, stderr, code := runC4WithEnv(t, bin, env, "patch", scanned)
			if code != 0 {
				t.Fatalf("c4 patch %s: exit %d\n%s", filepath.Base(scanned), code, stderr)
			}
			flattened := filepath.Join(root, strings.ReplaceAll(name, " ", "")+"-flat.c4m")
			os.WriteFile(flattened, []byte(flat), 0o644)
			for _, f := range []string{scanned, flattened} {
				// The normaliser prints each writer's output exactly as
				// written, and says nothing: what the form-only c4 id
				// FILE.c4m printed before the tree walk (measured on
				// 0bfb081).
				raw, _ := os.ReadFile(f)
				if out, stderr, code := runC4WithEnv(t, bin, env, "id", f); code != 0 || out != string(raw) || stderr != "" {
					t.Errorf("c4 id %s: exit %d, stderr %q, output differs from the file:\n%s", filepath.Base(f), code, stderr, out)
				}
			}
		})
	}
}

// The store pass's re-derivation above a file it gives up leaves a folder
// time as it is: a folder whose own mtime is the epoch, so reads as null,
// stays null, and is never given its newest child's time. #224 pinned the
// released fill here before the change that removed it from the library;
// the line no longer derives a folder time from its contents (the
// maintainer, 2026-11-24: "the mod time should NEVER be based on contents,
// that has bad side effects.").
func TestStorePassKeepsANullFolderTimeNull(t *testing.T) {
	bin := buildC4Hooked(t)
	tree := filepath.Join(t.TempDir(), "sp")
	writeTree(t, tree, map[string]string{"a.txt": "alpha", "sub/b.txt": "beta", "sub/c.txt": "gamma"})
	older := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	newest := time.Date(2021, 2, 3, 4, 5, 6, 0, time.UTC)
	for p, at := range map[string]time.Time{"a.txt": older, "sub/b.txt": older, "sub/c.txt": newest, "sub": time.Unix(0, 0), "": older} {
		if err := os.Chtimes(filepath.Join(tree, p), at, at); err != nil {
			t.Fatal(err)
		}
	}
	env := storePassEnv(t)
	env["C4_TEST_STORE_PASS"] = "write sub/b.txt bytes the scan never saw"
	out, stderr, code := runC4WithEnv(t, bin, env, "id", "-s", tree)
	if code != 2 {
		t.Fatalf("exit %d, want 2 (a file given up)\n%s", code, stderr)
	}
	sub := entryAt(t, decodeText(t, out), "sub/")
	if !sub.TimestampIsNull() {
		t.Errorf("sub/ time %s; its own mtime is the epoch, so it stays null", sub.Timestamp)
	}
}

// listingSize is a directory's size computed from scratch, as the spec
// states it ("Directory Sizes"): its children's sizes (a subdirectory's
// already counts its own listings) plus its one-level listing's bytes,
// null when a child's is null. The derivation is checked against it.
func listingSize(children []*c4m.Entry, listing string) int64 {
	total := int64(len(listing))
	for _, c := range children {
		if c.Size < 0 {
			return -1
		}
		total += c.Size
	}
	return total
}

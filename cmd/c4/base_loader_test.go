package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// c4 id, diff, merge, intersect and explain read a fragment (a c4m that
// opens with a bare C4 ID: here d1, `c4 diff A.c4m B/`) whole: its base is
// read from the store, every folder in the result is read from its listing,
// and each command answers exactly as it does for B.c4m, B's own full
// description. With the store lacking the base or a listing, each refuses,
// naming what is missing, with nothing on stdout. Through 1.0.27 each
// refused every fragment, stored base or not; a first loader took the base
// as its one-level listing and answered for a tree holding only the
// section's files in sub/ and nothing in other/.

type loaderFixture struct {
	bin, work string
	env       map[string]string
	d1, b     string // d1 and B.c4m, both named T.c4m in their own folders
	a, c, p   string // A.c4m; C.c4m, a tree beside them; P.c4m, a path list
	aText     string
}

func newLoaderFixture(t *testing.T) *loaderFixture {
	t.Helper()
	f := &loaderFixture{bin: buildC4(t), work: t.TempDir(), env: storePassEnv(t)}
	trees := map[string]map[string]string{
		"A": {"one.txt": "a", "sub/s.txt": "s", "sub/deep/d.txt": "d", "other/x.txt": "x"},
		"B": {"one.txt": "changed", "sub/s.txt": "s", "sub/new.txt": "n", "sub/deep/d.txt": "d", "other/x.txt": "x"},
		"C": {"z.txt": "z"},
	}
	for name, files := range trees {
		root := filepath.Join(f.work, name)
		writeTree(t, root, files)
		settleTree(t, root)
	}
	run := func(env map[string]string, args ...string) string {
		t.Helper()
		out, stderr, code := runC4Env(t, f.bin, env, "", args...)
		if code != 0 {
			t.Fatalf("c4 %v: exit %d: %s", args, code, stderr)
		}
		return out
	}
	elsewhere := storePassEnv(t) // B and C are described, never stored where A is
	f.aText = run(f.env, "id", "-s", filepath.Join(f.work, "A")+"/")
	f.a = f.write(t, "A.c4m", f.aText)
	f.b = f.write(t, filepath.Join("y", "T.c4m"), run(elsewhere, "id", filepath.Join(f.work, "B")+"/"))
	f.c = f.write(t, "C.c4m", run(elsewhere, "id", filepath.Join(f.work, "C")+"/"))
	f.d1 = f.write(t, filepath.Join("x", "T.c4m"), run(elsewhere, "diff", f.a, filepath.Join(f.work, "B")+"/"))
	out, stderr, code := runC4Env(t, f.bin, elsewhere, "one.txt\nother/x.txt\n", "paths")
	if code != 0 {
		t.Fatalf("c4 paths: exit %d: %s", code, stderr)
	}
	f.p = f.write(t, "P.c4m", out)
	return f
}

func (f *loaderFixture) write(t *testing.T, name, text string) string {
	t.Helper()
	p := filepath.Join(f.work, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// commands are the readers, each with T standing for the description read.
func (f *loaderFixture) commands() map[string][]string {
	return map[string][]string{
		"id":            {"id", "T"},
		"diff T B/":     {"diff", "T", filepath.Join(f.work, "B") + "/"},
		"diff A.c4m T":  {"diff", f.a, "T"},
		"merge T C.c4m": {"merge", "T", f.c},
		"intersect":     {"intersect", "path", f.p, "T"},
		"explain id":    {"explain", "id", "T"},
	}
}

func with(args []string, file string) []string {
	out := make([]string, len(args))
	for i, a := range args {
		if a == "T" {
			a = file
		}
		out[i] = a
	}
	return out
}

func TestEveryReaderReadsAFragmentWhole(t *testing.T) {
	f := newLoaderFixture(t)
	for name, args := range f.commands() {
		t.Run(name, func(t *testing.T) {
			want, wantErr, wantCode := runC4Env(t, f.bin, f.env, "", with(args, f.b)...)
			got, gotErr, gotCode := runC4Env(t, f.bin, f.env, "", with(args, f.d1)...)
			// c4 explain echoes the path it was given.
			want, got = strings.ReplaceAll(want, f.b, "T"), strings.ReplaceAll(got, f.d1, "T")
			if gotCode != wantCode || got != want {
				t.Errorf("c4 %s of d1: exit %d, %s\n%swant, as for B.c4m (exit %d, %s):\n%s", name, gotCode, gotErr, got, wantCode, wantErr, want)
			}
		})
	}
}

// listingID returns the C4 ID of A's folder line name.
func (f *loaderFixture) listingID(t *testing.T, name string) string {
	t.Helper()
	for _, line := range strings.Split(f.aText, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 5 && !strings.HasPrefix(line, " ") && fields[3] == name {
			return fields[len(fields)-1]
		}
	}
	t.Fatalf("no %s line in A", name)
	return ""
}

func (f *loaderFixture) removeObject(t *testing.T, id string) {
	t.Helper()
	n := 0
	filepath.Walk(f.env["C4_STORE"], func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && filepath.Base(p) == id && os.Remove(p) == nil {
			n++
		}
		return nil
	})
	if n != 1 {
		t.Fatalf("removed %d copies of %s", n, id)
	}
}

// Without the base, without the listing of sub/ (which the section changes
// something under), or without other/'s (which it doesn't, and which the
// whole tree still needs), each reader refuses, naming the C4 ID missing.
func TestEveryReaderRefusesAFragmentItCannotMakeWhole(t *testing.T) {
	for _, tc := range []string{"base", "sub/", "other/"} {
		t.Run(tc, func(t *testing.T) {
			f := newLoaderFixture(t)
			var named string
			switch tc {
			case "base":
				named = strings.TrimSpace(strings.SplitN(readText(t, f.d1), "\n", 2)[0])
				f.env = storePassEnv(t)
			default:
				named = f.listingID(t, tc)
				f.removeObject(t, named)
			}
			for name, args := range f.commands() {
				out, stderr, code := runC4Env(t, f.bin, f.env, "", with(args, f.d1)...)
				if code == 0 || out != "" || !strings.Contains(stderr, named) {
					t.Errorf("c4 %s of d1 without %s: exit %d, stdout\n%s\nstderr\n%s", name, tc, code, out, stderr)
				}
			}
		})
	}
}

func readText(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/c4m"
)

// A c4m that opens with a bare C4 ID is a fragment: the section after a
// base. It is made whole by constructing its base, or it is refused; no
// command reads it as a whole c4m. Two places did through 1.0.27:
//   - a folder carried by reference whose C4 ID names a stored fragment
//     was built from the fragment's own entries, its base never built
//     (c4 patch, c4 cat -r, and reconcile.Plan through the listing
//     expander);
//   - c4 paths of a fragment listed the section's names alone.

// fragmentFixture is A and B (overBaseShapes[0]) scanned with c4 id -s, and
// d1, `c4 diff A.c4m B/`, written to a file and stored by its bytes. It
// returns the fixture, d1's path, and d1's byte ID.
func fragmentFixture(t *testing.T, bin string) (*overBase, string, c4.ID) {
	t.Helper()
	f := newOverBase(t, bin, overBaseShapes[0].states)
	// A store holding A alone, so nothing can be borrowed from B's objects.
	f.env = storePassEnv(t)
	if _, stderr, code := runC4Env(t, bin, f.env, "", "id", "-s", f.trees[0]+"/"); code != 0 {
		t.Fatalf("c4 id -s A/: exit %d: %s", code, stderr)
	}
	data, err := os.ReadFile(f.chain)
	if err != nil {
		t.Fatal(err)
	}
	out, stderr, code := runC4Env(t, bin, f.env, string(data), "-s")
	if code != 0 {
		t.Fatalf("c4 -s: exit %d: %s", code, stderr)
	}
	id, err := c4.Parse(strings.TrimSpace(out))
	if err != nil {
		t.Fatal(err)
	}
	return f, f.chain, id
}

// fragmentAsListing writes, with the c4m package, a description holding
// keep.txt (its content stored) and odd/, a folder carried by reference
// whose C4 ID is the stored fragment's.
func fragmentAsListing(t *testing.T, f *overBase, frag c4.ID) string {
	t.Helper()
	out, stderr, code := runC4Env(t, f.bin, f.env, "kept", "-s")
	if code != 0 {
		t.Fatalf("c4 -s: exit %d: %s", code, stderr)
	}
	keep, err := c4.Parse(strings.TrimSpace(out))
	if err != nil {
		t.Fatal(err)
	}
	desc := c4m.NewManifest()
	desc.AddEntry(&c4m.Entry{Name: "keep.txt", Mode: 0o644, Timestamp: overBaseTime, Size: 4, C4ID: keep})
	desc.AddEntry(&c4m.Entry{Name: "odd/", Mode: os.ModeDir | 0o755, Timestamp: overBaseTime, Size: -1, C4ID: frag})
	text, err := c4m.Marshal(desc)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(f.work, "desc.c4m")
	if err := os.WriteFile(p, text, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// wantFragmentRefused checks a refusal of the folder odd/ whose C4 ID names
// a fragment: nonzero exit, nothing on stdout, odd/ and the C4 ID named.
func wantFragmentRefused(t *testing.T, what, out, stderr string, code int, frag c4.ID) {
	t.Helper()
	if code == 0 || out != "" {
		t.Errorf("%s: exit %d, stdout\n%s", what, code, out)
	}
	for _, want := range []string{"odd/", frag.String(), "is a patch over a base, not a listing"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("%s: stderr does not say %q:\n%s", what, want, stderr)
		}
	}
}

func TestAFolderWhoseIDNamesAFragmentIsRefused(t *testing.T) {
	bin := buildC4(t)
	f, _, frag := fragmentFixture(t, bin)
	desc := fragmentAsListing(t, f, frag)

	for _, start := range []string{"empty", "existing"} {
		d := filepath.Join(f.work, "out-"+start)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if start == "existing" {
			writeTree(t, d, map[string]string{"keep.txt": "kept", "other.txt": "o", "odd/x.txt": "x"})
			settleTree(t, d)
		}
		before := f.scan(t, d)
		out, stderr, code := runC4Env(t, bin, f.env, "", "patch", "--dry-run", desc, d+"/")
		wantFragmentRefused(t, "c4 patch --dry-run onto an "+start+" folder", out, stderr, code, frag)
		out, stderr, code = runC4Env(t, bin, f.env, "", "patch", desc, d+"/")
		wantFragmentRefused(t, "c4 patch onto an "+start+" folder", out, stderr, code, frag)
		if after := f.scan(t, d); after != before {
			t.Errorf("c4 patch onto an %s folder changed it:\n%swas\n%s", start, after, before)
		}
	}

	out, stderr, code := runC4Env(t, bin, f.env, "", "cat", "-r", desc)
	wantFragmentRefused(t, "c4 cat -r", out, stderr, code, frag)

	// With a store holding only the fragment (and keep.txt's content):
	// still refused as a fragment, not reported as missing content.
	only := storePassEnv(t)
	for _, body := range []string{"kept"} {
		runC4Env(t, bin, only, body, "-s")
	}
	data, err := os.ReadFile(f.chain)
	if err != nil {
		t.Fatal(err)
	}
	runC4Env(t, bin, only, string(data), "-s")
	out, stderr, code = runC4Env(t, bin, only, "", "cat", "-r", desc)
	wantFragmentRefused(t, "c4 cat -r, the store holding only the fragment", out, stderr, code, frag)
	d := filepath.Join(f.work, "out-only")
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	out, stderr, code = runC4Env(t, bin, only, "", "patch", desc, d+"/")
	wantFragmentRefused(t, "c4 patch, the store holding only the fragment", out, stderr, code, frag)
}

// c4 paths of a fragment lists the paths of the whole tree it makes, its
// base read from the store, or refuses naming the base.
func TestPathsOfAFragmentIsTheWholeTree(t *testing.T) {
	bin := buildC4(t)
	f, d1, _ := fragmentFixture(t, bin)

	want, stderr, code := runC4Env(t, bin, f.env, "", "paths", f.trees[1]+".c4m")
	if code != 0 {
		t.Fatalf("c4 paths B.c4m: exit %d: %s", code, stderr)
	}
	if strings.Count(want, "\n") != 5 {
		t.Fatalf("B's paths:\n%s", want)
	}
	text, err := os.ReadFile(d1)
	if err != nil {
		t.Fatal(err)
	}
	for _, how := range []string{"file", "stdin"} {
		var out string
		if how == "file" {
			out, stderr, code = runC4Env(t, bin, f.env, "", "paths", d1)
		} else {
			out, stderr, code = runC4Env(t, bin, f.env, string(text), "paths")
		}
		if code != 0 || out != want {
			t.Errorf("c4 paths of the fragment (%s): exit %d, %s\n%swant B's\n%s", how, code, stderr, out, want)
		}
	}

	// With no store holding the base: refused, naming it.
	base := strings.TrimSpace(strings.SplitN(string(text), "\n", 2)[0])
	empty := storePassEnv(t)
	out, stderr, code := runC4Env(t, bin, empty, "", "paths", d1)
	if code == 0 || out != "" || !strings.Contains(stderr, base) {
		t.Errorf("c4 paths of the fragment, base not stored: exit %d, stdout\n%s\nstderr\n%s", code, out, stderr)
	}
}

// A c4m requires LF line endings; c4 paths reads a path list's CRLF lines,
// but a c4m with CR in it is refused, as every other reader refuses it,
// whether it is a fragment or a whole c4m. Through 1.0.27 c4 paths read a
// CRLF c4m's lines leniently and printed its paths, rc 0.
func TestPathsRefusesACRLFc4mAndReadsACRLFPathList(t *testing.T) {
	bin := buildC4(t)
	f, d1, _ := fragmentFixture(t, bin)
	for _, src := range []string{d1, f.trees[1] + ".c4m"} {
		text, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		crlf := strings.ReplaceAll(string(text), "\n", "\r\n")
		p := filepath.Join(f.work, "crlf-"+filepath.Base(src))
		if err := os.WriteFile(p, []byte(crlf), 0o644); err != nil {
			t.Fatal(err)
		}
		for _, how := range []string{"file", "stdin"} {
			var out, stderr string
			var code int
			if how == "file" {
				out, stderr, code = runC4Env(t, bin, f.env, "", "paths", p)
			} else {
				out, stderr, code = runC4Env(t, bin, f.env, crlf, "paths")
			}
			if code == 0 || out != "" || !strings.Contains(stderr, "CR (0x0D)") {
				t.Errorf("c4 paths of %s with CRLF (%s): exit %d, stdout\n%s\nstderr\n%s", filepath.Base(src), how, code, out, stderr)
			}
		}
	}

	// A CRLF path list reads as its LF form.
	out, stderr, code := runC4Env(t, bin, f.env, "a.txt\r\nsub/b.txt\r\n", "paths")
	lf, _, _ := runC4Env(t, bin, f.env, "a.txt\nsub/b.txt\n", "paths")
	if code != 0 || out != lf || !strings.Contains(out, " sub/") {
		t.Errorf("c4 paths of a CRLF path list: exit %d, %s\n%swant\n%s", code, stderr, out, lf)
	}
}

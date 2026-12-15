package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// `c4 diff E/ T/`, E an empty folder, writes a patch whose first line is the
// empty content's C4 ID. With no store configured, every reader resolves it
// to T's description, as `c4 patch` flattens it. Through 1.0.27 each refused
// it as an unresolved external base ("no content source to read it from"),
// and with the empty object stored, id, diff, merge and intersect still did.
func TestChainOverTheEmptyBaseNeedsNoStore(t *testing.T) {
	bin := buildC4(t)
	dir := t.TempDir()
	env := map[string]string{"HOME": filepath.Join(dir, "home")}
	run := func(args ...string) string {
		t.Helper()
		out, stderr, code := runC4WithEnv(t, bin, env, args...)
		if code != 0 {
			t.Fatalf("c4 %s: rc %d: %s", strings.Join(args, " "), code, stderr)
		}
		return out
	}
	e, tt := filepath.Join(dir, "E"), filepath.Join(dir, "T")
	for _, d := range []string{e, filepath.Join(tt, "sub")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, body := range map[string]string{"a.txt": "a\n", "sub/b.txt": "b\n"} {
		if err := os.WriteFile(filepath.Join(tt, filepath.FromSlash(name)), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	d := write("d.c4m", run("diff", e+"/", tt+"/"))
	if first := strings.SplitN(readFile(t, d), "\n", 2)[0]; first != "c459dsjfscH38cYeXXYogktxf4Cd9ibshE3BHUo6a58hBXmRQdZrAkZzsWcbWtDg5oQstpDuni4Hirj75GEmTc1sFT" {
		t.Fatalf("c4 diff E/ T/ opens with %q, want the empty content's C4 ID", first)
	}
	scan := write("T.c4m", run("id", tt+"/"))

	flat := run("patch", d)
	if flat != readFile(t, scan) {
		t.Errorf("c4 patch d.c4m gives\n%s\nwant the scan of T\n%s", flat, readFile(t, scan))
	}
	if got := run("id", d); got != flat {
		t.Errorf("c4 id d.c4m gives\n%s\nwant\n%s", got, flat)
	}
	if got := run("diff", d, scan); got != "" {
		t.Errorf("c4 diff d.c4m T.c4m gives %q, want nothing", got)
	}
	if got := run("merge", d, scan); got != flat {
		t.Errorf("c4 merge d.c4m T.c4m gives\n%s\nwant\n%s", got, flat)
	}
	if got := run("intersect", "path", d, scan); got != flat {
		t.Errorf("c4 intersect path d.c4m T.c4m gives\n%s\nwant\n%s", got, flat)
	}
	run("log", d)
	run("cat", "-e", d)
	run("split", d, "1", filepath.Join(dir, "s1.c4m"), filepath.Join(dir, "s2.c4m"))
	if _, err := os.Stat(filepath.Join(dir, "home", ".c4", "store")); err == nil {
		t.Error("a store was created")
	}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

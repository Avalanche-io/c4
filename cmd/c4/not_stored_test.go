package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A command that stores content by default when a store is configured
// says so when none is: `c4 patch DIR`, `c4 patch DIR OUT.c4m` and
// `c4 patch SRC/ DEST/` write the one line bare `echo data | c4` writes
// (notStoredNote), once, on stderr; stdout, the files written and the exit
// code are what they were. --no-store says nothing, since the caller said
// so. A typed -s, here `c4 diff -s`, refuses as `c4 id -s` does. Through
// 1.0.27 each stored nothing and said nothing, exit 0, so a description
// read as backed by content that existed nowhere.

func TestCommandsThatStoreSayWhenNothingIsStored(t *testing.T) {
	bin := buildC4(t)
	work := t.TempDir()
	writeTree(t, filepath.Join(work, "D"), map[string]string{"a.txt": "a", "sub/s.txt": "s"})
	settleTree(t, filepath.Join(work, "D"))
	home := filepath.Join(work, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	none := map[string]string{"HOME": home, "USERPROFILE": home, "XDG_CONFIG_HOME": filepath.Join(home, ".config")}
	d := filepath.Join(work, "D") + "/"
	run := func(env map[string]string, args ...string) (string, string, int) {
		return runC4Env(t, bin, env, "", args...)
	}
	notes := func(stderr string) int { return strings.Count(stderr, notStoredNote+"\n") }

	// c4 patch DIR: stdout as under --no-store, one note.
	want, _, _ := run(none, "patch", "--no-store", d)
	out, stderr, code := run(none, "patch", d)
	if code != 0 || out != want || notes(stderr) != 1 {
		t.Errorf("c4 patch DIR: exit %d, stdout same: %v, stderr %q", code, out == want, stderr)
	}
	if _, stderr, _ := run(none, "patch", "--no-store", d); notes(stderr) != 0 {
		t.Errorf("c4 patch --no-store DIR: stderr %q", stderr)
	}

	// c4 patch DIR OUT.c4m: the file as under --no-store, one note.
	wantFile, gotFile := filepath.Join(work, "want.c4m"), filepath.Join(work, "got.c4m")
	run(none, "patch", "--no-store", d, wantFile)
	out, stderr, code = run(none, "patch", d, gotFile)
	if a, b := readText(t, wantFile), readText(t, gotFile); code != 0 || out != "" || a != b || notes(stderr) != 1 {
		t.Errorf("c4 patch DIR OUT.c4m: exit %d, file same: %v, stderr %q", code, a == b, stderr)
	}

	// c4 patch SRC/ DEST/ into an empty folder: one note.
	dest := filepath.Join(work, "E") + "/"
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, stderr, code := run(none, "patch", d, dest); code != 0 || notes(stderr) != 1 {
		t.Errorf("c4 patch SRC/ DEST/: exit %d, stderr %q", code, stderr)
	}

	// c4 diff -s: a typed -s refuses, as c4 id -s does.
	other := filepath.Join(work, "F")
	writeTree(t, other, map[string]string{"f.txt": "f"})
	out, stderr, code = run(none, "diff", "-s", d, other+"/")
	if code == 0 || out != "" || !strings.Contains(stderr, "-s needs a content store") {
		t.Errorf("c4 diff -s with no store: exit %d, stdout %q, stderr %q", code, out, stderr)
	}

	// With a store configured: stored, and no note.
	stored := storePassEnv(t)
	if _, stderr, code := run(stored, "patch", d, filepath.Join(work, "s.c4m")); code != 0 || notes(stderr) != 0 || !strings.Contains(stderr, "Wrote") {
		t.Errorf("c4 patch DIR OUT.c4m with a store: exit %d, stderr %q", code, stderr)
	}
	if ents, _ := os.ReadDir(stored["C4_STORE"]); len(ents) == 0 {
		t.Error("c4 patch DIR OUT.c4m with a store stored nothing")
	}
}

// A typed -s on c4 patch with no store configured refuses, as c4 id -s and
// c4 diff -s do: exit 1, nothing on stdout, nothing written or changed.
// Through 1.0.27 it stored nothing and said nothing, exit 0.
func TestPatchTypedStoreFlagRefusesWithoutAStore(t *testing.T) {
	bin := buildC4(t)
	work := t.TempDir()
	writeTree(t, filepath.Join(work, "D"), map[string]string{"a.txt": "a"})
	home := filepath.Join(work, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	none := map[string]string{"HOME": home, "USERPROFILE": home, "XDG_CONFIG_HOME": filepath.Join(home, ".config")}
	d := filepath.Join(work, "D") + "/"
	dest := filepath.Join(work, "E")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(work, "out.c4m")
	for _, args := range [][]string{
		{"patch", "-s", d},
		{"patch", "-s", d, out},
		{"patch", "-s", d, dest + "/"},
	} {
		stdout, stderr, code := runC4Env(t, bin, none, "", args...)
		if code != 1 || stdout != "" || !strings.Contains(stderr, "-s needs a content store and none is configured") {
			t.Errorf("c4 %v with no store: exit %d, stdout %q, stderr %q", args, code, stdout, stderr)
		}
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("c4 patch -s DIR OUT.c4m wrote OUT.c4m")
	}
	if ents, _ := os.ReadDir(dest); len(ents) != 0 {
		t.Error("c4 patch -s SRC/ DEST/ changed DEST")
	}
}

// c4 patch SRC/ DEST/ with no store has two outcomes. A run that would
// leave some file's bytes nowhere is refused before anything changes,
// naming the files, and says nothing about storing. A run that loses
// nothing goes on and writes the not-stored line once, in place of the
// "prior state not stored" warning a run onto a folder that holds files
// gave through 1.0.27. No refused run writes the line.
func TestPatchSrcDestWithoutAStoreRefusesOrSaysOnce(t *testing.T) {
	bin := buildC4(t)
	work := t.TempDir()
	home := filepath.Join(work, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	none := map[string]string{"HOME": home, "USERPROFILE": home, "XDG_CONFIG_HOME": filepath.Join(home, ".config")}
	src := filepath.Join(work, "S")
	writeTree(t, src, map[string]string{"a.txt": "a", "b.txt": "b"})

	// Loses e.txt: refused, no note.
	lossy := filepath.Join(work, "L")
	writeTree(t, lossy, map[string]string{"a.txt": "a", "e.txt": "e"})
	out, stderr, code := runC4Env(t, bin, none, "", "patch", src+"/", lossy+"/")
	if code != 1 || out != "" || !strings.Contains(stderr, "e.txt") || strings.Contains(stderr, notStoredNote) || strings.Contains(stderr, "prior state not stored") {
		t.Errorf("c4 patch SRC/ DEST/ losing e.txt: exit %d, stdout %q, stderr %q", code, out, stderr)
	}
	if ents, _ := os.ReadDir(lossy); len(ents) != 2 {
		t.Errorf("the refused run changed DEST: %d entries", len(ents))
	}

	// Loses nothing (DEST holds a.txt, which SRC holds too): goes on, one
	// note, no prior-state warning.
	keep := filepath.Join(work, "K")
	writeTree(t, keep, map[string]string{"a.txt": "a"})
	_, stderr, code = runC4Env(t, bin, none, "", "patch", src+"/", keep+"/")
	if code != 0 || strings.Count(stderr, notStoredNote+"\n") != 1 || strings.Contains(stderr, "prior state not stored") {
		t.Errorf("c4 patch SRC/ DEST/ losing nothing: exit %d, stderr %q", code, stderr)
	}

	// No refused run writes the line.
	for _, args := range [][]string{
		{"patch", "-s", src + "/"},
		{"patch", "-s", src + "/", filepath.Join(work, "o.c4m")},
		{"diff", "-s", src + "/", keep + "/"},
		{"id", "-s", src + "/"},
	} {
		_, stderr, code := runC4Env(t, bin, none, "", args...)
		if code == 0 || strings.Contains(stderr, notStoredNote) {
			t.Errorf("c4 %v: exit %d, stderr %q", args, code, stderr)
		}
	}
}

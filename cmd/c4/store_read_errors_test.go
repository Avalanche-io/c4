package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Avalanche-io/c4"
)

// A store that can't be read is not a store that lacks the object. Each
// command says "not found" only when the store reports the object absent
// (fs.ErrNotExist); any other failure is printed as it is. Through this
// change `c4 cat`, `c4 patch -r` and `c4 diff -r` said "not found" for a
// store whose shard couldn't be read, though the store's Open returned
// "permission denied" (since #235).

// shardOf returns the folder holding the stored object id.
func shardOf(t *testing.T, storeDir, id string) string {
	t.Helper()
	// A sentinel ends the walk (filepath.SkipAll needs Go 1.20; this line
	// is tested on Go 1.16).
	stop := errors.New("found")
	var found string
	filepath.WalkDir(storeDir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && d.Name() == id {
			found = filepath.Dir(p)
			return stop
		}
		return nil
	})
	if found == "" {
		t.Fatalf("object %s not under %s", id, storeDir)
	}
	return found
}

// lockShard makes the folder holding id unreadable until the test ends.
func lockShard(t *testing.T, storeDir, id string) {
	t.Helper()
	shard := shardOf(t, storeDir, id)
	if err := os.Chmod(shard, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(shard, 0o755) })
}

func storeEnv(t *testing.T) (map[string]string, string, string) {
	t.Helper()
	dir := t.TempDir()
	storeDir := filepath.Join(dir, "store")
	home := filepath.Join(dir, "home")
	os.MkdirAll(home, 0o755)
	return map[string]string{"C4_STORE": storeDir, "HOME": home, "USERPROFILE": home}, storeDir, dir
}

// wantReadError checks a run that failed on an unreadable store.
func wantStoreReadError(t *testing.T, code int, stderr string) {
	t.Helper()
	if code == 0 {
		t.Fatalf("exit 0:\n%s", stderr)
	}
	if strings.Contains(stderr, "not found") {
		t.Fatalf("said \"not found\" for a store it could not read:\n%s", stderr)
	}
	if !strings.Contains(stderr, "permission denied") {
		t.Fatalf("the store's error is not printed:\n%s", stderr)
	}
}

func TestCatSaysNotFoundOnlyWhenTheObjectIsAbsent(t *testing.T) {
	skipUnlessModesRefuseReads(t)
	bin := buildC4(t)
	env, storeDir, dir := storeEnv(t)
	f := filepath.Join(dir, "a.txt")
	os.WriteFile(f, []byte("stored bytes\n"), 0o644)
	if _, stderr, code := runC4WithEnv(t, bin, env, "id", "-s", f); code != 0 {
		t.Fatalf("id -s exit %d: %s", code, stderr)
	}
	id := c4.Identify(strings.NewReader("stored bytes\n")).String()
	absent := c4.Identify(strings.NewReader("never stored\n")).String()

	for _, form := range [][]string{{"cat"}, {"cat", "-e"}} {
		name := strings.Join(form, " ")
		t.Run(name+"/absent", func(t *testing.T) {
			_, stderr, code := runC4WithEnv(t, bin, env, append(form, absent)...)
			if code == 0 || !strings.Contains(stderr, "content not found for "+absent) {
				t.Fatalf("exit %d, want \"content not found\":\n%s", code, stderr)
			}
		})
	}
	lockShard(t, storeDir, id)
	for _, form := range [][]string{{"cat"}, {"cat", "-e"}} {
		t.Run(strings.Join(form, " ")+"/unreadable", func(t *testing.T) {
			_, stderr, code := runC4WithEnv(t, bin, env, append(form, id)...)
			wantStoreReadError(t, code, stderr)
		})
	}
}

func TestPatchRevertSaysNotFoundOnlyWhenTheStateIsAbsent(t *testing.T) {
	skipUnlessModesRefuseReads(t)
	bin := buildC4(t)
	env, storeDir, dir := storeEnv(t)
	tree := filepath.Join(dir, "tree")
	os.MkdirAll(tree, 0o755)
	os.WriteFile(filepath.Join(tree, "a.txt"), []byte("a\n"), 0o644)
	_, stderr, code := runC4WithEnv(t, bin, env, "id", "-s", tree)
	if code != 0 {
		t.Fatalf("id -s exit %d: %s", code, stderr)
	}
	id := storedID(t, stderr)
	dest := filepath.Join(dir, "dest")
	os.MkdirAll(dest, 0o755)

	t.Run("absent", func(t *testing.T) {
		absent := c4.Identify(strings.NewReader("never stored\n")).String()
		_, stderr, code := runC4WithEnv(t, bin, env, "patch", "-r", absent, dest)
		if code == 0 || !strings.Contains(stderr, "not found in store") {
			t.Fatalf("exit %d, want \"not found in store\":\n%s", code, stderr)
		}
	})
	t.Run("unreadable", func(t *testing.T) {
		lockShard(t, storeDir, id)
		_, stderr, code := runC4WithEnv(t, bin, env, "patch", "-r", id, dest)
		wantStoreReadError(t, code, stderr)
	})
}

func TestDiffReverseSaysNotFoundOnlyWhenTheStateIsAbsent(t *testing.T) {
	skipUnlessModesRefuseReads(t)
	bin := buildC4(t)
	env, storeDir, dir := storeEnv(t)
	t0 := filepath.Join(dir, "t0")
	t1 := filepath.Join(dir, "t1")
	os.MkdirAll(t0, 0o755)
	os.MkdirAll(t1, 0o755)
	os.WriteFile(filepath.Join(t0, "in.txt"), []byte("in\n"), 0o644)
	os.WriteFile(filepath.Join(t1, "in.txt"), []byte("in\n"), 0o644)
	os.WriteFile(filepath.Join(t1, "a.txt"), []byte("a\n"), 0o644)
	changes, stderr, code := runC4WithEnv(t, bin, env, "diff", t0, t1)
	if code != 0 {
		t.Fatalf("diff exit %d: %s", code, stderr)
	}
	changeset := filepath.Join(dir, "d1.c4m")
	os.WriteFile(changeset, []byte(changes), 0o644)

	t.Run("absent", func(t *testing.T) {
		_, stderr, code := runC4WithEnv(t, bin, env, "diff", "-r", changeset, t1)
		if code == 0 || !strings.Contains(stderr, "not found in store") {
			t.Fatalf("exit %d, want \"not found in store\":\n%s", code, stderr)
		}
	})
	t.Run("unreadable", func(t *testing.T) {
		_, stderr, code := runC4WithEnv(t, bin, env, "id", "-s", t0)
		if code != 0 {
			t.Fatalf("id -s exit %d: %s", code, stderr)
		}
		lockShard(t, storeDir, storedID(t, stderr))
		_, stderr, code = runC4WithEnv(t, bin, env, "diff", "-r", changeset, t1)
		wantStoreReadError(t, code, stderr)
	})
}

// With several stores (C4_STORE=A,B), one that holds the object but can't
// serve it is an error too: c4 cat prints B's error, where it said "content
// not found" (through 1.0.26). Absent from both stays "content not found";
// held in A stays found.
func TestCatWithTwoStoresSaysNotFoundOnlyWhenTheObjectIsAbsent(t *testing.T) {
	skipUnlessModesRefuseReads(t)
	bin := buildC4(t)
	env, _, dir := storeEnv(t)
	a, b := filepath.Join(dir, "A"), filepath.Join(dir, "B")
	put := func(storeDir, text string) string {
		f := filepath.Join(t.TempDir(), "f.txt")
		os.WriteFile(f, []byte(text), 0o644)
		e := map[string]string{"C4_STORE": storeDir, "HOME": env["HOME"], "USERPROFILE": env["USERPROFILE"]}
		if _, stderr, code := runC4WithEnv(t, bin, e, "id", "-s", f); code != 0 {
			t.Fatalf("id -s exit %d: %s", code, stderr)
		}
		return c4.Identify(strings.NewReader(text)).String()
	}
	inB := put(b, "held only in B\n")
	inA := put(a, "held in A\n")
	env["C4_STORE"] = storeList(t, a, b)

	t.Run("absent from both", func(t *testing.T) {
		absent := c4.Identify(strings.NewReader("never stored\n")).String()
		_, stderr, code := runC4WithEnv(t, bin, env, "cat", absent)
		if code == 0 || !strings.Contains(stderr, "content not found for "+absent) {
			t.Fatalf("exit %d, want \"content not found\":\n%s", code, stderr)
		}
	})
	lockShard(t, b, inB)
	t.Run("held in B, which can't read it", func(t *testing.T) {
		_, stderr, code := runC4WithEnv(t, bin, env, "cat", inB)
		wantStoreReadError(t, code, stderr)
	})
	t.Run("held in A", func(t *testing.T) {
		out, stderr, code := runC4WithEnv(t, bin, env, "cat", inA)
		if code != 0 || out != "held in A\n" {
			t.Fatalf("exit %d, stdout %q, stderr %q", code, out, stderr)
		}
	})
}

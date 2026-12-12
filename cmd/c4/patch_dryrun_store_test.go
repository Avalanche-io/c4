package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// c4 patch --dry-run SRC/ DEST/ writes nothing anywhere: not DEST, and not
// the store. Its plan reads SRC directly, so it is the same with the store
// empty as with SRC stored.
//
// Through 1.0.26 the dry run ran SRC's store pass before planning: an empty
// store gained SRC's bytes, its listings and its description, and stderr
// said "stored: …", while the docs say --dry-run changes and captures
// nothing.

func storeObjects(t *testing.T, dir string) int {
	t.Helper()
	n := 0
	filepath.Walk(dir, func(_ string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			n++
		}
		return nil
	})
	return n
}

func TestPatchDryRunStoresNothing(t *testing.T) {
	bin := buildC4(t)
	root := t.TempDir()
	src, dst := unreadTrees(t, root) // every file readable here
	home := t.TempDir()
	plan := func(store string, args ...string) (string, string) {
		t.Helper()
		out, stderr, code := runC4WithEnv(t, bin, map[string]string{"HOME": home, "C4_STORE": store}, append([]string{"patch"}, args...)...)
		if code != 0 {
			t.Fatalf("c4 patch %v: rc %d: %s", args, code, stderr)
		}
		return out, stderr
	}
	before, _, _ := runC4WithEnv(t, bin, map[string]string{"HOME": home}, "id", dst)

	// The plan with no store pass at all is the reference.
	empty := filepath.Join(root, "empty")
	os.MkdirAll(empty, 0755)
	wantOut, wantErr := plan(filepath.Join(root, "unused"), "--dry-run", "--no-store", src+"/", dst+"/")

	// With the store empty: nothing written, the same plan.
	out, stderr := plan(empty, "--dry-run", src+"/", dst+"/")
	if n := storeObjects(t, empty); n != 0 {
		t.Errorf("a dry run wrote %d objects into the store:\n%s", n, stderr)
	}
	if strings.Contains(stderr, "stored:") {
		t.Errorf("a dry run says it stored something:\n%s", stderr)
	}
	if out != wantOut || stderr != wantErr {
		t.Errorf("the dry-run plan with an empty store differs from the plan with no store:\n%s%s\nwant:\n%s%s", out, stderr, wantOut, wantErr)
	}

	// With SRC already stored: nothing more written, the same plan.
	full := filepath.Join(root, "full")
	if _, errs, rc := runC4WithEnv(t, bin, map[string]string{"HOME": home, "C4_STORE": full}, "id", "-s", src); rc != 0 {
		t.Fatalf("c4 id -s SRC: rc %d: %s", rc, errs)
	}
	held := storeObjects(t, full)
	out, stderr = plan(full, "--dry-run", src+"/", dst+"/")
	if n := storeObjects(t, full); n != held {
		t.Errorf("a dry run changed the store from %d objects to %d", held, n)
	}
	if out != wantOut || stderr != wantErr {
		t.Errorf("the dry-run plan with SRC stored differs from the plan with no store:\n%s%s\nwant:\n%s%s", out, stderr, wantOut, wantErr)
	}

	if after, _, _ := runC4WithEnv(t, bin, map[string]string{"HOME": home}, "id", dst); after != before {
		t.Errorf("a dry run changed DEST")
	}
}

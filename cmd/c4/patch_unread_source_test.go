package main

import (
	"io/ioutil"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// c4 patch SRC/ DEST/ with a file in SRC it couldn't read refuses having
// changed nothing: exit 2, the file named on stderr, DEST untouched,
// nothing on stdout and nothing stored. It is known before any plan, as
// missing content and a folder it can't list are, and `c4 id SRC` exits 2
// for the same tree. A file the store pass gives up (gone, changed or
// unreadable since the scan) is refused the same way.
//
// Through 1.0.26 the run exited 0: the file was skipped as an entry with
// no C4 ID, everything else in DEST was made to match SRC (files only DEST
// held were removed), and stdout carried a changeset naming the file.

var unreadStamp = time.Date(2021, 3, 4, 5, 6, 0, 0, time.UTC)

// unreadTrees writes SRC = {a.txt, sub/b.txt, sub/c.txt} and DEST =
// {a.txt, keep.txt}, every file and folder at one time, under root.
func unreadTrees(t *testing.T, root string) (src, dst string) {
	t.Helper()
	src, dst = filepath.Join(root, "src"), filepath.Join(root, "dst")
	for rel, body := range map[string]string{
		"src/a.txt": "alpha\n", "src/sub/b.txt": "beta\n", "src/sub/c.txt": "gamma\n",
		"dst/a.txt": "alpha\n", "dst/keep.txt": "only in DEST\n",
	} {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := ioutil.WriteFile(p, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(p, unreadStamp, unreadStamp)
	}
	for _, d := range []string{"src/sub", "src", "dst"} {
		os.Chtimes(filepath.Join(root, filepath.FromSlash(d)), unreadStamp, unreadStamp)
	}
	return src, dst
}

// expectRefusedUntouched: exit 2, nothing on stdout, b.txt named with
// why, DEST as scanned before, and nothing claimed stored or changed.
func expectRefusedUntouched(t *testing.T, bin, home, src, dst, before, out, stderr string, code int, why string) {
	t.Helper()
	if code != 2 {
		t.Errorf("rc %d, want 2:\n%s", code, stderr)
	}
	if out != "" {
		t.Errorf("stdout carries a changeset for a refused run:\n%s", out)
	}
	want := src + "/: 1 file " + why + ": sub/b.txt; " + dst + "/ is untouched"
	if !strings.Contains(stderr, want) {
		t.Errorf("stderr doesn't name the file and say DEST is untouched (want %q):\n%s", want, stderr)
	}
	for _, claim := range []string{"Reconciled", "prior state stored", "operations planned"} {
		if strings.Contains(stderr, claim) {
			t.Errorf("a refused run says %q:\n%s", claim, stderr)
		}
	}
	after, errs, rc := runC4WithEnv(t, bin, map[string]string{"HOME": home}, "id", dst)
	if rc != 0 {
		t.Fatalf("c4 id DEST: rc %d: %s", rc, errs)
	}
	if after != before {
		t.Errorf("DEST changed in a refused run:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

func TestPatchRefusesASourceFileItCouldNotRead(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("chmod 000 does not make a file unreadable here")
	}
	bin := buildC4(t)
	for _, flag := range []string{"", "--no-store", "--dry-run"} {
		t.Run("flag "+flag, func(t *testing.T) {
			root := t.TempDir()
			src, dst := unreadTrees(t, root)
			home := t.TempDir()
			env := map[string]string{"HOME": home, "C4_STORE": filepath.Join(root, "store")}
			before, errs, rc := runC4WithEnv(t, bin, map[string]string{"HOME": home}, "id", dst)
			if rc != 0 {
				t.Fatalf("c4 id DEST: rc %d: %s", rc, errs)
			}
			b := filepath.Join(src, "sub", "b.txt")
			os.Chmod(b, 0)
			defer os.Chmod(b, 0644)
			args := []string{"patch", src + "/", dst + "/"}
			if flag != "" {
				args = []string{"patch", flag, src + "/", dst + "/"}
			}
			out, stderr, code := runC4WithEnv(t, bin, env, args...)
			expectRefusedUntouched(t, bin, home, src, dst, before, out, stderr, code, "couldn't be read")
			if strings.Contains(stderr, "stored:") {
				t.Errorf("a refused run claims something stored:\n%s", stderr)
			}
			// The control: the same trees, every file readable, reach
			// SRC's state.
			os.Chmod(b, 0644)
			if flag == "--dry-run" {
				return
			}
			if _, stderr, code := runC4WithEnv(t, bin, env, args...); code != 0 {
				t.Fatalf("the readable run: rc %d: %s", code, stderr)
			}
			got, _, _ := runC4WithEnv(t, bin, map[string]string{"HOME": home}, "id", dst)
			want, _, _ := runC4WithEnv(t, bin, map[string]string{"HOME": home}, "id", src)
			if got != want {
				t.Errorf("the readable run didn't make DEST equal SRC:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}

func TestPatchRefusesASourceFileTheStorePassGaveUp(t *testing.T) {
	bin := buildC4Hooked(t)
	for _, c := range []struct{ name, hook string }{
		{"gone", "rm sub/b.txt"},
		{"changed", "write sub/b.txt bytes the scan never saw"},
	} {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			src, dst := unreadTrees(t, root)
			home := t.TempDir()
			before, errs, rc := runC4WithEnv(t, bin, map[string]string{"HOME": home}, "id", dst)
			if rc != 0 {
				t.Fatalf("c4 id DEST: rc %d: %s", rc, errs)
			}
			env := map[string]string{"HOME": home, "C4_STORE": filepath.Join(root, "store"), "C4_TEST_STORE_PASS": c.hook}
			out, stderr, code := runC4WithEnv(t, bin, env, "patch", src+"/", dst+"/")
			expectRefusedUntouched(t, bin, home, src, dst, before, out, stderr, code, "couldn't be stored as scanned")
		})
	}
}

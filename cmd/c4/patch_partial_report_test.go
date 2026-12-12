package main

import (
	"io/ioutil"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// c4 patch DIR and c4 patch DIR OUT.c4m only describe DIR, as `c4 id DIR`
// does, so they report a file they couldn't read as `c4 id` does: the
// description is still written, with that file as its null entry, the
// file is named on stderr ("partial: … recorded with nulls (…)"), and the
// run exits 2. A file the store pass gives up is reported the same way.
// Through 1.0.26 both exited 0 and named nothing.

// reportForms runs one description form on src: "stdout" (c4 patch DIR)
// or "file" (c4 patch DIR OUT.c4m), returning the description it wrote.
func reportForm(t *testing.T, bin string, env map[string]string, form string, args []string, src string) (desc, stderr string, code int) {
	t.Helper()
	if form == "stdout" {
		return runC4WithEnv(t, bin, env, append(append([]string{"patch"}, args...), src+"/")...)
	}
	out := filepath.Join(t.TempDir(), "out.c4m")
	_, stderr, code = runC4WithEnv(t, bin, env, append(append([]string{"patch"}, args...), src+"/", out)...)
	data, err := ioutil.ReadFile(out)
	if err != nil {
		t.Fatalf("OUT.c4m was not written: %v\n%s", err, stderr)
	}
	return string(data), stderr, code
}

// expectReported: exit 2, b.txt named with why, and the description is
// the scan's, b.txt a null entry, and it decodes.
func expectReported(t *testing.T, bin, home, src, desc, stderr string, code int, why string) {
	t.Helper()
	if code != 2 {
		t.Errorf("rc %d, want 2:\n%s", code, stderr)
	}
	if want := "partial: sub/b.txt recorded with nulls (" + why + ")"; !strings.Contains(stderr, want) {
		t.Errorf("stderr doesn't name the file (want %q):\n%s", want, stderr)
	}
	line := lineFor(desc, "b.txt")
	if line == "" || !strings.HasSuffix(strings.TrimSpace(line), " -") {
		t.Errorf("b.txt is not a null entry in the description: %q\n%s", line, desc)
	}
	if lineFor(desc, "c.txt") == "" {
		t.Errorf("the description lacks the files that were read:\n%s", desc)
	}
	p := filepath.Join(t.TempDir(), "desc.c4m")
	ioutil.WriteFile(p, []byte(desc), 0644)
	if _, errs, rc := runC4WithEnv(t, bin, map[string]string{"HOME": home}, "id", p); rc != 0 {
		t.Errorf("the description doesn't decode: rc %d: %s", rc, errs)
	}
}

func TestPatchDescribingADirReportsAFileItCouldNotRead(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("chmod 000 does not make a file unreadable here")
	}
	bin := buildC4(t)
	for _, form := range []string{"stdout", "file"} {
		for _, flag := range []string{"", "--no-store"} {
			t.Run(form+" "+flag, func(t *testing.T) {
				root := t.TempDir()
				src, _ := unreadTrees(t, root)
				home := t.TempDir()
				env := map[string]string{"HOME": home, "C4_STORE": filepath.Join(root, "store")}
				var args []string
				if flag != "" {
					args = []string{flag}
				}
				// The control first: every file readable, exit 0, and the
				// description is `c4 id DIR`'s.
				want, errs, rc := runC4WithEnv(t, bin, map[string]string{"HOME": home}, "id", src)
				if rc != 0 {
					t.Fatalf("c4 id SRC: rc %d: %s", rc, errs)
				}
				desc, stderr, code := reportForm(t, bin, env, form, args, src)
				if code != 0 || desc != want {
					t.Errorf("readable: rc %d, description:\n%s\nwant c4 id's:\n%s%s", code, desc, want, stderr)
				}
				b := filepath.Join(src, "sub", "b.txt")
				os.Chmod(b, 0)
				defer os.Chmod(b, 0644)
				desc, stderr, code = reportForm(t, bin, env, form, args, src)
				expectReported(t, bin, home, src, desc, stderr, code, "unreadable")
				idOut, _, _ := runC4WithEnv(t, bin, map[string]string{"HOME": home}, "id", src)
				if desc != idOut {
					t.Errorf("the description differs from c4 id's for the same tree:\n%s\nwant:\n%s", desc, idOut)
				}
			})
		}
	}
}

func TestPatchDescribingADirReportsAFileTheStorePassGaveUp(t *testing.T) {
	bin := buildC4Hooked(t)
	for _, form := range []string{"stdout", "file"} {
		t.Run(form, func(t *testing.T) {
			root := t.TempDir()
			src, _ := unreadTrees(t, root)
			home := t.TempDir()
			env := map[string]string{"HOME": home, "C4_STORE": filepath.Join(root, "store"), "C4_TEST_STORE_PASS": "rm sub/b.txt"}
			desc, stderr, code := reportForm(t, bin, env, form, nil, src)
			expectReported(t, bin, home, src, desc, stderr, code, "gone at the store pass")
		})
	}
}

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// A tree holding links round-trips through `c4 patch FILE DIR`: scanned,
// materialised into an empty folder, and scanned again, it gives the same
// description, every link line included. Through 1.0.26 each link kept the
// time it was written at, so the rescan differed, with exit 0.
func TestPatchRoundTripsLinks(t *testing.T) {
	bin := buildC4(t)
	root := t.TempDir()
	env := map[string]string{"HOME": filepath.Join(root, "home"), "C4_STORE": filepath.Join(root, "store")}
	os.MkdirAll(env["HOME"], 0o755)
	src := filepath.Join(root, "src")
	writeTree(t, src, map[string]string{"target.txt": "target\n", "sub/f.txt": "f\n"})
	for link, target := range map[string]string{"link-file": "target.txt", "link-dir": "sub"} {
		// On GitHub Actions a failure is fatal, not a skip: CI runs go test
		// without -v, so a skip there would be invisible, and a green
		// windows leg must mean the windows route ran.
		err := os.Symlink(target, filepath.Join(src, link))
		switch {
		case err == nil:
		case os.Getenv("GITHUB_ACTIONS") == "true":
			t.Fatalf("CI can't create a symbolic link, so the link-time route is untested: %v", err)
		default:
			t.Skipf("this platform can't create a symbolic link here, so a link's time can't be tested: %v", err)
		}
	}
	at := time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC)
	for _, p := range []string{"target.txt", "sub/f.txt", "sub", "."} {
		os.Chtimes(filepath.Join(src, filepath.FromSlash(p)), at, at)
	}
	// The links' own times: set apart from their targets' with touch -h
	// where there is one; on Windows they keep the time they were made at,
	// and the test waits past that second, so a link materialised at its
	// write time could not match by chance.
	settled := false
	if runtime.GOOS != "windows" {
		if _, err := exec.LookPath("touch"); err == nil {
			for _, l := range []string{"link-file", "link-dir"} {
				cmd := exec.Command("touch", "-h", "-t", "202401020304", filepath.Join(src, l))
				cmd.Env = append(os.Environ(), "TZ=UTC")
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("touch -h: %v: %s", err, out)
				}
			}
			os.Chtimes(src, at, at)
			settled = true
		}
	}
	full, stderr, code := runC4WithEnv(t, bin, env, "id", "-s", src)
	if code != 0 {
		t.Fatalf("c4 id -s: exit %d\n%s", code, stderr)
	}
	if !settled {
		time.Sleep(1100 * time.Millisecond)
	}
	in := filepath.Join(root, "full.c4m")
	os.WriteFile(in, []byte(full), 0o644)
	dest := filepath.Join(root, "dest")
	if _, stderr, code := runC4WithEnv(t, bin, env, "patch", in, dest+"/"); code != 0 {
		t.Fatalf("c4 patch: exit %d\n%s", code, stderr)
	}
	rescan, _, _ := runC4WithEnv(t, bin, env, "id", dest)
	if rescan != full {
		t.Errorf("the materialised tree is not the description:\nwant:\n%s\ngot:\n%s", full, rescan)
	}
}

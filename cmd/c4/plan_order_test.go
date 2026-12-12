package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// `c4 patch --dry-run` prints the plan in one order for one input, and a
// run refused for missing content names it in one order. Through 1.0.26
// both came out in Go map order, different from run to run.
func TestPatchDryRunPrintsOnePlanInOneOrder(t *testing.T) {
	bin := buildC4(t)
	dir := t.TempDir()
	env := map[string]string{"HOME": filepath.Join(dir, "home"), "USERPROFILE": filepath.Join(dir, "home"), "TZ": "UTC", "C4_STORE": filepath.Join(dir, "store")}
	os.MkdirAll(filepath.Join(dir, "home"), 0o755)
	os.MkdirAll(filepath.Join(dir, "store"), 0o755)
	tgt := filepath.Join(dir, "target")
	at := time.Date(2021, 3, 4, 5, 6, 0, 0, time.UTC)
	for _, d := range []string{"a", "b", "c"} {
		for i := 0; i < 12; i++ {
			p := filepath.Join(tgt, d, fmt.Sprintf("f%02d.txt", i))
			os.MkdirAll(filepath.Dir(p), 0o755)
			os.WriteFile(p, []byte(p+"\n"), 0o644)
			os.Chtimes(p, at, at)
		}
		os.Chtimes(filepath.Join(tgt, d), at, at)
	}
	os.Chtimes(tgt, at, at)
	out, stderr, code := runC4Env(t, bin, env, "", "id", "-s", tgt)
	if code != 0 {
		t.Fatalf("c4 id -s: exit %d\n%s", code, stderr)
	}
	c4mPath := filepath.Join(dir, "t.c4m")
	os.WriteFile(c4mPath, []byte(out), 0o644)
	dest := filepath.Join(dir, "dest")
	os.MkdirAll(dest, 0o755)

	var first string
	for run := 0; run < 6; run++ {
		_, stderr, code := runC4Env(t, bin, env, "", "patch", "--dry-run", c4mPath, dest+"/")
		if code != 0 {
			t.Fatalf("c4 patch --dry-run: exit %d\n%s", code, stderr)
		}
		if run == 0 {
			first = stderr
			continue
		}
		if stderr != first {
			t.Fatalf("run %d printed the plan in another order:\nfirst:\n%s\nnow:\n%s", run, first, stderr)
		}
	}

	// With no store holding the content, the run is refused, naming it.
	empty := map[string]string{}
	for k, v := range env {
		empty[k] = v
	}
	empty["C4_STORE"] = filepath.Join(dir, "empty-store")
	os.MkdirAll(empty["C4_STORE"], 0o755)
	first = ""
	for run := 0; run < 6; run++ {
		_, stderr, code := runC4Env(t, bin, empty, "", "patch", "--no-store", c4mPath, dest+"/")
		if code == 0 {
			t.Fatalf("c4 patch with no content: exit 0")
		}
		if run == 0 {
			first = stderr
			continue
		}
		if stderr != first {
			t.Fatalf("run %d named the missing content in another order:\nfirst:\n%s\nnow:\n%s", run, first, stderr)
		}
	}
}

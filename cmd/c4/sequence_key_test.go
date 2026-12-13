package main

import (
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

// `c4 id -S` keeps frames whose prefix and suffix differ only in where a
// "|" falls (f|0001x and f0001|x) in two ranges, and a folded scan of them
// round-trips: stored with -s, patched into an empty folder, scanned again
// with -S, the same description. Through 1.0.26 they were folded into one
// range naming one file of each frame number, the other files gone from
// the scan, and the patch wrote nothing.
func TestFoldedScanKeepsFramesWhoseNamesDifferOnlyInThePipe(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("| is not a valid file name character on Windows")
	}
	bin := buildC4(t)
	root := scratchDir(t)
	env := map[string]string{"HOME": filepath.Join(root, "home"), "TZ": "UTC", "C4_STORE": filepath.Join(root, "store")}
	os.MkdirAll(env["HOME"], 0o755)
	at := time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)
	src := filepath.Join(root, "src")
	os.MkdirAll(src, 0o755)
	names := []string{"f|0001x", "f|0002x", "f|0003x", "f0001|x", "f0002|x", "f0003|x"}
	for _, n := range names {
		p := filepath.Join(src, n)
		os.WriteFile(p, []byte(n+"\n"), 0o644)
		os.Chtimes(p, at, at)
	}
	os.Chtimes(src, at, at)

	desc, stderr, code := runC4WithEnv(t, bin, env, "id", "-S", "-s", src)
	if code != 0 {
		t.Fatalf("c4 id -S -s: exit %d\n%s", code, stderr)
	}
	var ranges []string
	for _, line := range strings.Split(desc, "\n") {
		if strings.Contains(line, "[0001-0003]") {
			f := strings.Fields(line)
			ranges = append(ranges, f[3])
		}
	}
	sort.Strings(ranges)
	if strings.Join(ranges, " ") != "f[0001-0003]|x f|[0001-0003]x" {
		t.Fatalf("range lines %q, want f[0001-0003]|x and f|[0001-0003]x\n%s", ranges, desc)
	}

	descPath := filepath.Join(root, "t.c4m")
	os.WriteFile(descPath, []byte(desc), 0o644)
	dest := filepath.Join(root, "dest")
	os.MkdirAll(dest, 0o755)
	if _, stderr, code := runC4WithEnv(t, bin, env, "patch", descPath, dest+"/"); code != 0 {
		t.Fatalf("c4 patch: exit %d\n%s", code, stderr)
	}
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join(dest, n))
		if err != nil || string(b) != n+"\n" {
			t.Errorf("%s: %q, %v; want its own content", n, b, err)
		}
	}
	again, _, _ := runC4WithEnv(t, bin, env, "id", "-S", dest)
	if again != desc {
		t.Errorf("c4 id -S of the patched folder differs from the description:\n%s\nwant:\n%s", again, desc)
	}
}

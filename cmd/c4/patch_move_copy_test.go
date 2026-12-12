package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Avalanche-io/c4"
)

// `c4 patch` where the plan moves a file over a path whose old bytes the
// target still needs elsewhere: the destination holds x.txt=X and y.txt=Y,
// the target y.txt=X and z.txt=Y. Through 1.0.26 x.txt was moved onto
// y.txt before z.txt was copied from it, so the copy was refused, the
// patch exited 1, and Y was in no file and no store: the revert it printed
// failed for Y's missing content.

var moveCopyPrior = map[string]string{"x.txt": "X\n", "y.txt": "Y\n"}
var moveCopyTarget = map[string]string{"y.txt": "X\n", "z.txt": "Y\n"}

// settledTree writes files into dir with every time settled.
func settledTree(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	writeTree(t, dir, files)
	at := time.Date(2021, 3, 4, 5, 6, 0, 0, time.UTC)
	for name := range files {
		os.Chtimes(filepath.Join(dir, name), at, at)
	}
	os.Chtimes(dir, at, at)
}

// moveCopyCase returns a c4 binary, its scratch env, the target's c4m
// path and text, and a fresh destination holding the prior tree.
func moveCopyCase(t *testing.T) (bin string, env map[string]string, tgtC4m, tgtText, dest string) {
	t.Helper()
	bin = buildC4(t)
	root := t.TempDir()
	env = map[string]string{"HOME": filepath.Join(root, "home"), "C4_STORE": filepath.Join(root, "store")}
	os.MkdirAll(env["HOME"], 0o755)
	os.MkdirAll(env["C4_STORE"], 0o755)
	tgtDir := filepath.Join(root, "target")
	settledTree(t, tgtDir, moveCopyTarget)
	tgtText, stderr, code := runC4WithEnv(t, bin, env, "id", tgtDir)
	if code != 0 {
		t.Fatalf("c4 id: exit %d\n%s", code, stderr)
	}
	tgtC4m = filepath.Join(root, "target.c4m")
	os.WriteFile(tgtC4m, []byte(tgtText), 0o644)
	dest = filepath.Join(root, "dest")
	settledTree(t, dest, moveCopyPrior)
	return
}

func TestPatchMovesNoBytesTheTargetStillNeeds(t *testing.T) {
	for _, c := range []struct {
		name string
		args []string
	}{
		{"with the store", nil},
		{"with --no-store", []string{"--no-store"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			bin, env, tgtC4m, tgtText, dest := moveCopyCase(t)
			args := append(append([]string{"patch"}, c.args...), tgtC4m, dest+"/")
			if _, stderr, code := runC4WithEnv(t, bin, env, args...); code != 0 {
				t.Errorf("c4 patch: exit %d\n%s", code, stderr)
			}
			if got, _, _ := runC4WithEnv(t, bin, env, "id", dest); got != tgtText {
				t.Errorf("the destination is not the target:\nwant:\n%s\ngot:\n%s", tgtText, got)
			}
		})
	}
}

// Every byte of the prior tree survives a patch with the store: on disk
// in the destination, or in the store the prior state was captured to;
// and the revert the patch prints brings the prior tree back.
func TestPatchRevertRestoresTheTreeAMoveOverwrote(t *testing.T) {
	bin, env, tgtC4m, _, dest := moveCopyCase(t)
	prior, stderr, code := runC4WithEnv(t, bin, env, "id", dest)
	if code != 0 {
		t.Fatalf("c4 id: exit %d\n%s", code, stderr)
	}
	_, stderr, _ = runC4WithEnv(t, bin, env, "patch", tgtC4m, dest+"/")
	revert := revertCommand(t, stderr)

	onDisk := map[string]bool{}
	entries, _ := os.ReadDir(dest)
	for _, e := range entries {
		if b, err := os.ReadFile(filepath.Join(dest, e.Name())); err == nil {
			onDisk[string(b)] = true
		}
	}
	for name, body := range moveCopyPrior {
		id := c4.Identify(strings.NewReader(body))
		if onDisk[body] {
			continue
		}
		if _, _, code := runC4WithEnv(t, bin, env, "cat", id.String()); code != 0 {
			t.Errorf("the prior %s's bytes (%s) are in no file and not in the store", name, id)
		}
	}

	if _, stderr, code := runC4WithEnv(t, bin, env, revert...); code != 0 {
		t.Fatalf("the printed revert %v: exit %d\n%s", revert, code, stderr)
	}
	if got, _, _ := runC4WithEnv(t, bin, env, "id", dest); got != prior {
		t.Errorf("the revert did not restore the prior tree:\nwant:\n%s\ngot:\n%s", prior, got)
	}
}

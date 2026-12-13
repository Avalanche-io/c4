package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Avalanche-io/c4"
)

// `c4 patch` where the destination's own files are the only copy of bytes
// the target puts at other names. Through 1.0.26 a move onto a name whose
// old bytes another file needed overwrote them first: the patch exited 1,
// the bytes were in no file and no store, and the printed revert failed for
// them. A swap or rotation of names depended on the creates running at once.

var moveCopyCases = []struct {
	name          string
	prior, target map[string]string
}{
	{"a move onto a name whose old bytes another file needs",
		map[string]string{"x.txt": "X\n", "y.txt": "Y\n"},
		map[string]string{"y.txt": "X\n", "z.txt": "Y\n"}},
	{"a swap",
		map[string]string{"a.txt": "A\n", "b.txt": "B\n"},
		map[string]string{"a.txt": "B\n", "b.txt": "A\n"}},
	{"a three-way rotation",
		map[string]string{"a.txt": "A\n", "b.txt": "B\n", "c.txt": "C\n"},
		map[string]string{"a.txt": "C\n", "b.txt": "A\n", "c.txt": "B\n"}},
	// In a folder the description records, so the rescan checks its time:
	// the hidden folder is made and removed inside it.
	{"in a folder, a move onto a name whose old bytes another file needs",
		map[string]string{"sub/x.txt": "X\n", "sub/y.txt": "Y\n", "keep.txt": "K\n"},
		map[string]string{"sub/y.txt": "X\n", "sub/z.txt": "Y\n", "keep.txt": "K\n"}},
}

// settledTree writes files into dir with every time settled.
func settledTree(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	writeTree(t, dir, files)
	at := time.Date(2021, 3, 4, 5, 6, 0, 0, time.UTC)
	for name := range files {
		os.Chtimes(filepath.Join(dir, filepath.FromSlash(name)), at, at)
	}
	for name := range files {
		for d := filepath.Dir(filepath.Join(dir, filepath.FromSlash(name))); len(d) > len(dir); d = filepath.Dir(d) {
			os.Chtimes(d, at, at)
		}
	}
	os.Chtimes(dir, at, at)
}

// moveCopyCase returns a c4 binary's scratch env, the target's c4m path
// and text (a scan of a real tree), and a destination holding prior.
func moveCopyCase(t *testing.T, bin string, prior, target map[string]string) (env map[string]string, tgtC4m, tgtText, dest string) {
	t.Helper()
	root := scratchDir(t)
	env = map[string]string{"HOME": filepath.Join(root, "home"), "C4_STORE": filepath.Join(root, "store")}
	os.MkdirAll(env["HOME"], 0o755)
	os.MkdirAll(env["C4_STORE"], 0o755)
	tgtDir := filepath.Join(root, "target")
	settledTree(t, tgtDir, target)
	tgtText, stderr, code := runC4WithEnv(t, bin, env, "id", tgtDir)
	if code != 0 {
		t.Fatalf("c4 id: exit %d\n%s", code, stderr)
	}
	tgtC4m = filepath.Join(root, "target.c4m")
	os.WriteFile(tgtC4m, []byte(tgtText), 0o644)
	dest = filepath.Join(root, "dest")
	settledTree(t, dest, prior)
	return
}

// revertIfStored holds every run that reports "prior state stored" to its
// word: the revert it prints, run into the destination, gives back the
// prior scan byte for byte.
func revertIfStored(t *testing.T, bin string, env map[string]string, stderr, dest, prior string) {
	t.Helper()
	if !strings.Contains(stderr, "prior state stored: ") {
		return
	}
	revert := revertCommand(t, stderr)
	if _, out, code := runC4WithEnv(t, bin, env, revert...); code != 0 {
		t.Fatalf("the printed revert %v: exit %d\n%s", revert, code, out)
	}
	if got, _, _ := runC4WithEnv(t, bin, env, "id", dest); got != prior {
		t.Errorf("the revert did not restore the prior tree:\nwant:\n%s\ngot:\n%s", prior, got)
	}
}

func TestPatchMovesNoBytesTheTargetStillNeeds(t *testing.T) {
	bin := buildC4(t)
	for _, c := range moveCopyCases {
		for _, flags := range [][]string{nil, {"--no-store"}} {
			name := c.name + ", with the store"
			if flags != nil {
				name = c.name + ", with --no-store"
			}
			t.Run(name, func(t *testing.T) {
				env, tgtC4m, tgtText, dest := moveCopyCase(t, bin, c.prior, c.target)
				prior, _, _ := runC4WithEnv(t, bin, env, "id", dest)
				args := append(append([]string{"patch"}, flags...), tgtC4m, dest+"/")
				_, stderr, code := runC4WithEnv(t, bin, env, args...)
				if code != 0 {
					t.Errorf("c4 patch: exit %d\n%s", code, stderr)
				}
				if got, _, _ := runC4WithEnv(t, bin, env, "id", dest); got != tgtText {
					t.Errorf("the destination is not the target:\nwant:\n%s\ngot:\n%s", tgtText, got)
				}
				left, _ := filepath.Glob(filepath.Join(dest, ".c4-stage-*"))
				deeper, _ := filepath.Glob(filepath.Join(dest, "*", ".c4-stage-*"))
				if left = append(left, deeper...); len(left) > 0 {
					t.Errorf("staging left behind: %v", left)
				}
				if flags == nil {
					revertCommand(t, stderr) // with the store, a prior state is reported
					requireStored(t, env["C4_STORE"], priorState(t, stderr))
				}
				revertIfStored(t, bin, env, stderr, dest, prior)
			})
		}
	}
}

// After a run that reports "prior state stored", every byte of the prior
// tree is on disk or in the store, and the printed revert restores the
// prior tree exactly.
func TestPatchRevertRestoresTheTreeAMoveOverwrote(t *testing.T) {
	bin := buildC4(t)
	for _, c := range moveCopyCases {
		t.Run(c.name, func(t *testing.T) {
			env, tgtC4m, _, dest := moveCopyCase(t, bin, c.prior, c.target)
			prior, stderr, code := runC4WithEnv(t, bin, env, "id", dest)
			if code != 0 {
				t.Fatalf("c4 id: exit %d\n%s", code, stderr)
			}
			_, stderr, _ = runC4WithEnv(t, bin, env, "patch", tgtC4m, dest+"/")
			revertCommand(t, stderr) // the run must report a prior state
			requireStored(t, env["C4_STORE"], priorState(t, stderr))

			onDisk := map[string]bool{}
			filepath.Walk(dest, func(p string, info os.FileInfo, err error) error {
				if err == nil && info.Mode().IsRegular() {
					if b, err := os.ReadFile(p); err == nil {
						onDisk[string(b)] = true
					}
				}
				return nil
			})
			for name, body := range c.prior {
				id := c4.Identify(strings.NewReader(body))
				if onDisk[body] {
					continue
				}
				if _, _, code := runC4WithEnv(t, bin, env, "cat", id.String()); code != 0 {
					t.Errorf("the prior %s's bytes (%s) are in no file and not in the store", name, id)
				}
			}

			revertIfStored(t, bin, env, stderr, dest, prior)
		})
	}
}

// A target that needs bytes found nowhere (not in the destination, not in
// the store) is refused before anything is destroyed: non-zero, the
// missing content named, every prior file as it was.
func TestPatchRefusesUnplaceableContentBeforeDestroyingAnything(t *testing.T) {
	bin := buildC4(t)
	target := map[string]string{"y.txt": "X\n", "z.txt": "Y\n", "w.txt": "W, held nowhere\n"}
	prior := map[string]string{"x.txt": "X\n", "y.txt": "Y\n"}
	env, tgtC4m, _, dest := moveCopyCase(t, bin, prior, target)
	priorScan, _, _ := runC4WithEnv(t, bin, env, "id", dest)
	_, stderr, code := runC4WithEnv(t, bin, env, "patch", tgtC4m, dest+"/")
	if code == 0 {
		t.Fatalf("c4 patch exited 0 with W held nowhere\n%s", stderr)
	}
	w := c4.Identify(strings.NewReader("W, held nowhere\n")).String()
	if !strings.Contains(stderr, w) {
		t.Errorf("the refusal does not name W (%s):\n%s", w, stderr)
	}
	entries, _ := os.ReadDir(dest)
	got := map[string]string{}
	for _, e := range entries {
		b, _ := os.ReadFile(filepath.Join(dest, e.Name()))
		got[e.Name()] = string(b)
	}
	if len(got) != len(prior) {
		t.Errorf("the destination holds %v, want the prior %v", got, prior)
	}
	for name, body := range prior {
		if got[name] != body {
			t.Errorf("%s holds %q, it held %q", name, got[name], body)
		}
	}
	revertIfStored(t, bin, env, stderr, dest, priorScan)
}

// frames is n names shot.NNNN.exr from first, holding "frame K" for K
// from 1: a frame sequence.
func frames(first, n int) map[string]string {
	m := make(map[string]string, n)
	for k := 1; k <= n; k++ {
		m[fmt.Sprintf("shot.%04d.exr", first+k-1)] = fmt.Sprintf("frame %d\n", k)
	}
	return m
}

// rotation is n names f00..f(n-1), holding "content K", each content moved
// one name along when shift is 1.
func rotation(n, shift int) map[string]string {
	m := make(map[string]string, n)
	for k := 0; k < n; k++ {
		m[fmt.Sprintf("f%02d.txt", (k+shift)%n)] = fmt.Sprintf("content %d\n", k)
	}
	return m
}

// Renumbering a frame sequence, and moving contents among names, with one
// worker and with the default (GOMAXPROCS, at most 16), with the store
// and without: each ends in the target, rc 0, and loses nothing. Through
// 1.0.26 a copy whose source another copy had already replaced lost its
// bytes: renumbering 100 frames by one lost a third of them at the default
// setting, and any swap lost one with a single worker.
func TestPatchRenumberingAndRotatingLoseNothing(t *testing.T) {
	bin := buildC4(t)
	cases := []struct {
		name          string
		prior, target map[string]string
	}{
		{"100 frames renumbered +1", frames(1, 100), frames(2, 100)},
		{"100 frames renumbered -1", frames(1, 100), frames(0, 100)},
		{"100 frames renumbered +20, more than the workers", frames(1, 100), frames(21, 100)},
		{"a swap", rotation(2, 0), rotation(2, 1)},
		{"a three-way rotation", rotation(3, 0), rotation(3, 1)},
		{"64 names rotated by one", rotation(64, 0), rotation(64, 1)},
	}
	for _, c := range cases {
		for _, workers := range []string{"1", ""} {
			for _, flags := range [][]string{nil, {"--no-store"}} {
				name := c.name
				if workers == "1" {
					name += ", GOMAXPROCS=1"
				} else {
					name += ", default workers"
				}
				if flags == nil {
					name += ", with the store"
				} else {
					name += ", with --no-store"
				}
				t.Run(name, func(t *testing.T) {
					env, tgtC4m, tgtText, dest := moveCopyCase(t, bin, c.prior, c.target)
					prior, _, _ := runC4WithEnv(t, bin, env, "id", dest)
					if workers != "" {
						env["GOMAXPROCS"] = workers
					}
					args := append(append([]string{"patch"}, flags...), tgtC4m, dest+"/")
					_, stderr, code := runC4WithEnv(t, bin, env, args...)
					if code != 0 {
						t.Errorf("c4 patch: exit %d\n%s", code, firstLines(stderr, 4))
					}
					if got, _, _ := runC4WithEnv(t, bin, env, "id", dest); got != tgtText {
						t.Errorf("the destination is not the target (%d of %d contents lost)", lost(t, dest, c.target), len(c.target))
					}
					if left, _ := filepath.Glob(filepath.Join(dest, ".c4-stage-*")); len(left) > 0 {
						t.Errorf("staging left behind: %v", left)
					}
					if flags == nil {
						revertCommand(t, stderr)
						requireStored(t, env["C4_STORE"], priorState(t, stderr))
					}
					revertIfStored(t, bin, env, stderr, dest, prior)
				})
			}
		}
	}
}

// lost counts the target's contents found in no file under dest.
func lost(t *testing.T, dest string, target map[string]string) int {
	t.Helper()
	have := map[string]bool{}
	filepath.Walk(dest, func(p string, info os.FileInfo, err error) error {
		if err == nil && info.Mode().IsRegular() {
			if b, err := os.ReadFile(p); err == nil {
				have[string(b)] = true
			}
		}
		return nil
	})
	n := 0
	for _, body := range target {
		if !have[body] {
			n++
		}
	}
	return n
}

func firstLines(s string, n int) string {
	lines := strings.SplitN(s, "\n", n+1)
	if len(lines) > n {
		lines = lines[:n]
	}
	return strings.Join(lines, "\n")
}

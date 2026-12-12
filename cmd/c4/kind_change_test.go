package main

import (
	"io/ioutil"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// c4 patch writes a name that changes kind, both ways, on the release
// lead's shapes (fronts/vfy-kind-change-s43.sh): t0 = {x (a file), keep},
// t1 = {x/ = {y}, keep}, each made by c4 id -s on a real tree, applied onto
// a copy of the other. A scan afterwards is the target, under the default
// and --no-store; and the revert c4 patch prints brings the start back
// exactly. Through 1.0.26 both ways failed part way with rc 1.

func kindShapes(t *testing.T, bin string, env map[string]string) (root, t0, t1 string) {
	t.Helper()
	root = t.TempDir()
	files := map[string]string{
		"t0/x": "a file named x\n", "t0/keep": "other\n",
		"t1/x/y": "inside the folder x\n", "t1/keep": "other\n",
	}
	for rel, body := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := ioutil.WriteFile(p, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	files1 := time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)
	folders := time.Date(2025, 1, 1, 1, 1, 0, 0, time.UTC)
	for _, rel := range []string{"t0/x", "t0/keep", "t1/x/y", "t1/keep"} {
		os.Chtimes(filepath.Join(root, filepath.FromSlash(rel)), files1, files1)
	}
	for _, rel := range []string{"t1/x", "t0", "t1"} {
		os.Chtimes(filepath.Join(root, filepath.FromSlash(rel)), folders, folders)
	}
	for _, name := range []string{"t0", "t1"} {
		out, stderr, code := runC4WithEnv(t, bin, env, "id", "-s", filepath.Join(root, name))
		if code != 0 {
			t.Fatalf("c4 id -s %s: rc %d: %s", name, code, stderr)
		}
		if err := ioutil.WriteFile(filepath.Join(root, name+".c4m"), []byte(out), 0644); err != nil {
			t.Fatal(err)
		}
	}
	return root, filepath.Join(root, "t0"), filepath.Join(root, "t1")
}

func copyTree(t *testing.T, from, to string) {
	t.Helper()
	if out, err := exec.Command("cp", "-Rp", from, to).CombinedOutput(); err != nil {
		t.Fatalf("cp -Rp: %v %s", err, out)
	}
}

func TestPatchKindChangeRoundTrips(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("cp -Rp")
	}
	bin := buildC4(t)
	for _, dir := range []struct{ name, from, to string }{
		{"file to folder", "t0", "t1"},
		{"folder to file", "t1", "t0"},
	} {
		for _, flag := range []string{"default", "--no-store"} {
			t.Run(dir.name+" "+flag, func(t *testing.T) {
				env := map[string]string{"HOME": t.TempDir()}
				env["C4_STORE"] = filepath.Join(env["HOME"], "store")
				root, _, _ := kindShapes(t, bin, env)
				d := filepath.Join(root, "D")
				copyTree(t, filepath.Join(root, dir.from), d)
				args := []string{"patch", filepath.Join(root, dir.to+".c4m"), d + "/"}
				if flag != "default" {
					args = []string{"patch", flag, filepath.Join(root, dir.to+".c4m"), d + "/"}
				}
				_, stderr, code := runC4WithEnv(t, bin, env, args...)
				if code != 0 {
					t.Fatalf("c4 patch: rc %d:\n%s", code, stderr)
				}
				scan, _, _ := runC4WithEnv(t, bin, env, "id", d)
				want, _ := ioutil.ReadFile(filepath.Join(root, dir.to+".c4m"))
				if scan != string(want) {
					t.Errorf("a scan of D is not the target:\n%s\nwant:\n%s", scan, want)
				}
				if flag != "default" {
					return
				}
				prior := ""
				for _, f := range strings.Fields(stderr) {
					if strings.HasPrefix(f, "c4") && len(f) == 90 {
						prior = f
					}
				}
				if prior == "" {
					t.Fatalf("no prior state printed:\n%s", stderr)
				}
				_, stderr, code = runC4WithEnv(t, bin, env, "patch", "-r", prior, d+"/")
				if code != 0 {
					t.Fatalf("c4 patch -r: rc %d:\n%s", code, stderr)
				}
				back, _, _ := runC4WithEnv(t, bin, env, "id", d)
				start, _ := ioutil.ReadFile(filepath.Join(root, dir.from+".c4m"))
				if back != string(start) {
					t.Errorf("the revert did not bring the start back:\n%s\nwant:\n%s", back, start)
				}
			})
		}
	}
}

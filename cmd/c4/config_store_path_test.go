package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// `store = ~/x` in the config file is the folder x in the home folder, and
// a relative value is refused, naming the file and the value, before
// anything is made or stored. Through 1.0.27 `c4 id -s DIR/` with
// `store = ~/x` exited 0 having made a folder literally named "~" under
// the folder the command ran in, and stored there.
func TestConfigStorePathsFromTheCommandLine(t *testing.T) {
	bin := buildC4(t)
	tree := filepath.Join(t.TempDir(), "t")
	writeTree(t, tree, map[string]string{"a.txt": "a"})
	run := func(value string) (home, cwd, stderr string, code int) {
		home, cwd = t.TempDir(), t.TempDir()
		if err := os.MkdirAll(filepath.Join(home, ".c4"), 0o755); err != nil {
			t.Fatal(err)
		}
		// The user's own config file, one line.
		if err := os.WriteFile(filepath.Join(home, ".c4", "config"), []byte("store = "+value+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(bin, "id", "-s", tree+"/")
		cmd.Dir = cwd
		env := []string{}
		for _, kv := range os.Environ() {
			if !strings.HasPrefix(kv, "C4_STORE=") {
				env = append(env, kv)
			}
		}
		cmd.Env = append(env, "HOME="+home, "USERPROFILE="+home, "XDG_CONFIG_HOME="+filepath.Join(home, ".config"))
		var errb strings.Builder
		cmd.Stderr = &errb
		err := cmd.Run()
		code = 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		return home, cwd, errb.String(), code
	}
	entries := func(dir string) []string {
		ents, _ := os.ReadDir(dir)
		var names []string
		for _, e := range ents {
			names = append(names, e.Name())
		}
		return names
	}

	home, cwd, stderr, code := run("~/x")
	if code != 0 {
		t.Fatalf("store = ~/x: exit %d: %s", code, stderr)
	}
	if got := entries(cwd); len(got) != 0 {
		t.Errorf("store = ~/x made %v in the folder the command ran in", got)
	}
	if len(entries(filepath.Join(home, "x"))) == 0 {
		t.Errorf("store = ~/x stored nothing in %s", filepath.Join(home, "x"))
	}

	home, cwd, stderr, code = run("rel/s")
	config := filepath.Join(home, ".c4", "config")
	if code == 0 || !strings.Contains(stderr, config) || !strings.Contains(stderr, "rel/s") ||
		!strings.Contains(stderr, "a store in the config file is an absolute path, a path under ~/, or an s3:// address") {
		t.Errorf("store = rel/s: exit %d: %s", code, stderr)
	}
	if got := entries(cwd); len(got) != 0 {
		t.Errorf("store = rel/s made %v in the folder the command ran in", got)
	}
}

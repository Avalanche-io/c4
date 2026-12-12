package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Avalanche-io/c4"
)

// c4 patch removes a file only once its bytes are in the store: the prior
// state capture's (by default), or the removal's own with -s. A store that
// refuses one object keeps that object's file, and the run exits nonzero.
// Through 1.0.26, with the store refusing the object: a capture's failed
// barrier was a warning, the file was removed, "prior state stored" was
// printed and the run exited 0; with -s --no-store the file was removed
// and the run exited 1.
func TestPatchKeepsAFileTheStoreRefuses(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a folder's mode does not refuse writes on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("root writes into a read-only folder")
	}
	bin := buildC4(t)
	const only = "the only copy"
	onlyID := c4.Identify(strings.NewReader(only)).String()

	for _, form := range []string{"c4m", "dir", "revert"} {
		for _, flags := range [][]string{{}, {"-s"}, {"-s", "--no-store"}} {
			name := strings.TrimSpace(form + " " + strings.Join(flags, " "))
			t.Run(name, func(t *testing.T) {
				dir := t.TempDir()
				storeDir := filepath.Join(dir, "store")
				env := map[string]string{"C4_STORE": storeDir}
				target := filepath.Join(dir, "target")
				dest := filepath.Join(dir, "dest")
				writeTree(t, target, map[string]string{"keep.txt": "keeper"})
				writeTree(t, dest, map[string]string{"keep.txt": "keeper", "only-copy.txt": only})

				var tgt string
				switch form {
				case "c4m":
					out, stderr, code := runC4WithEnv(t, bin, env, "id", target)
					if code != 0 {
						t.Fatalf("id exit %d: %s", code, stderr)
					}
					tgt = filepath.Join(dir, "target.c4m")
					if err := os.WriteFile(tgt, []byte(out), 0644); err != nil {
						t.Fatal(err)
					}
				case "dir":
					tgt = target
				case "revert":
					_, stderr, code := runC4WithEnv(t, bin, env, "id", "-s", target)
					if code != 0 {
						t.Fatalf("id -s exit %d: %s", code, stderr)
					}
					tgt = storedID(t, stderr)
				}

				// The store's trie routes the only copy's C4 ID into a
				// read-only shard; every other object lands beside it.
				shard := filepath.Join(storeDir, "c4", onlyID[2:4])
				if err := os.MkdirAll(shard, 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(shard, 0555); err != nil {
					t.Fatal(err)
				}
				defer os.Chmod(shard, 0755)

				args := append([]string{"patch"}, flags...)
				if form == "revert" {
					args = append(args, "-r")
				}
				args = append(args, tgt, dest)
				_, stderr, code := runC4WithEnv(t, bin, env, args...)

				data, err := os.ReadFile(filepath.Join(dest, "only-copy.txt"))
				if err != nil || string(data) != only {
					t.Fatalf("only-copy.txt is gone or changed (%v), exit %d, the store refused its bytes:\n%s", err, code, stderr)
				}
				if code == 0 {
					t.Fatalf("exit 0 with only-copy.txt kept:\n%s", stderr)
				}
				if strings.Contains(stderr, "prior state stored") {
					t.Fatalf("claimed a prior state the store does not hold:\n%s", stderr)
				}
			})
		}
	}
}

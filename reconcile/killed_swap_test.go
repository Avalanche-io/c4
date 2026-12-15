package reconcile

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A swap with no store, stopped part way (the process ends after its first
// create, as a kill would end it), leaves every byte the destination held
// either in the destination or in the hidden .c4-stage-* folder beside the
// files. That folder is where the moved bytes are kept meanwhile, so a run
// killed part way loses nothing. The child process runs the swap; the test
// reads what it left.
func TestSwapKilledPartWayKeepsEveryByte(t *testing.T) {
	if dir := os.Getenv("C4_TEST_KILLED_SWAP_DIR"); dir != "" {
		killedSwapChild(t, dir)
		return
	}
	root := t.TempDir()
	dest, tgt := filepath.Join(root, "dest"), filepath.Join(root, "tgt")
	mcTree(t, dest, map[string]string{"x.txt": "X bytes\n", "y.txt": "Y bytes\n"})
	mcTree(t, tgt, map[string]string{"x.txt": "Y bytes\n", "y.txt": "X bytes\n"})

	cmd := exec.Command(os.Args[0], "-test.run=^TestSwapKilledPartWayKeepsEveryByte$")
	cmd.Env = append(os.Environ(), "C4_TEST_KILLED_SWAP_DIR="+root)
	out, err := cmd.CombinedOutput()
	if exitErr, ok := err.(*exec.ExitError); !ok || exitErr.ExitCode() != 3 {
		t.Fatalf("the child should end part way with exit 3: %v\n%s", err, out)
	}

	// Every byte the destination held is in it or in a stage folder.
	found := map[string][]string{}
	stageFolders := 0
	filepath.WalkDir(dest, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), stagePrefix) {
				stageFolders++
			}
			return nil
		}
		b, _ := os.ReadFile(p)
		rel, _ := filepath.Rel(dest, p)
		found[string(b)] = append(found[string(b)], rel)
		return nil
	})
	for _, want := range []string{"X bytes\n", "Y bytes\n"} {
		if len(found[want]) == 0 {
			t.Errorf("%q is in no file of the destination or its stage folder: %v", want, found)
		}
	}
	if stageFolders == 0 {
		t.Errorf("no %s* folder: the run ended before it staged anything, so the test shows nothing: %v", stagePrefix, found)
	}
	t.Logf("after the kill: %v (stage folders: %d)", found, stageFolders)
}

// killedSwapChild plans and applies the swap with no store, one create at a
// time, and ends the process after the first file it writes.
func killedSwapChild(t *testing.T, root string) {
	dest, tgt := filepath.Join(root, "dest"), filepath.Join(root, "tgt")
	target := mcScan(t, tgt)
	r := New(WithSource(NewDirSource(mcScan(t, dest), dest)), WithMaxConcurrency(1))
	plan, err := r.Plan(target, dest)
	if err != nil {
		t.Fatal(err)
	}
	afterCreate = func() { os.Exit(3) }
	r.Apply(plan, dest)
	t.Fatal("the swap ran to the end; the test needs it stopped after one create")
}

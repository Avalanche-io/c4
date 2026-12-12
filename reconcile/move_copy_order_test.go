package reconcile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/scan"
	"github.com/Avalanche-io/c4/store"
)

// A file the plan moves over a path whose old bytes another target path
// still needs: the destination holds x.txt=X and y.txt=Y, the target
// y.txt=X and z.txt=Y. x.txt is not in the target, so it is moved to
// y.txt; y.txt is, so z.txt is copied from it. Through 1.0.26 the move
// ran first, the copy read X where Y had been, the content check refused
// it, and Y, needed by the target itself, was in no file and no store.

var mcTime = time.Date(2021, 3, 4, 5, 6, 0, 0, time.UTC)

// mcTree writes files (name -> bytes) into dir, every time settled.
func mcTree(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(p, mcTime, mcTime)
	}
	os.Chtimes(dir, mcTime, mcTime)
}

func mcScan(t *testing.T, dir string) *c4m.Manifest {
	t.Helper()
	m, err := scan.NewGenerator().GenerateFromPath(dir)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// mcFiles is every regular file under dir, by name, with its bytes.
func mcFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		out[e.Name()] = string(b)
	}
	return out
}

func TestApplyMovesNoBytesTheTargetStillNeeds(t *testing.T) {
	prior := map[string]string{"x.txt": "X\n", "y.txt": "Y\n"}
	want := map[string]string{"y.txt": "X\n", "z.txt": "Y\n"}
	root := t.TempDir()
	tgtDir := filepath.Join(root, "target")
	mcTree(t, tgtDir, want)
	target := mcScan(t, tgtDir)

	for _, c := range []struct {
		name  string
		saver bool
	}{
		{"without store removals", false},
		{"with store removals", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			dest := filepath.Join(root, strings.ReplaceAll(c.name, " ", "-"))
			mcTree(t, dest, prior)
			current := mcScan(t, dest)
			opts := []Option{WithSource(NewDirSource(current, dest))}
			saved := store.NewRAM()
			if c.saver {
				opts = append(opts, WithStoreRemovals(saved))
			}
			r := New(opts...)
			plan, err := r.Plan(target, dest)
			if err != nil {
				t.Fatal(err)
			}
			if !plan.IsComplete() {
				t.Fatalf("missing %v", plan.Missing)
			}
			res, err := r.Apply(plan, dest)
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Errors) > 0 {
				t.Errorf("apply: %v", res.Errors)
			}
			got := mcFiles(t, dest)
			for name, body := range want {
				if got[name] != body {
					t.Errorf("%s holds %q, the target says %q", name, got[name], body)
				}
			}
			if _, ok := got["x.txt"]; ok {
				t.Error("x.txt is still there")
			}
			// Nothing the prior tree held is lost: every byte of it is in
			// the destination, or in the store when removals are stored.
			for name, body := range prior {
				id := c4.Identify(strings.NewReader(body))
				onDisk := false
				for _, b := range got {
					onDisk = onDisk || b == body
				}
				if !onDisk && !(c.saver && saved.Has(id)) {
					t.Errorf("%s's bytes (%s) are in no file and no store", name, id)
				}
			}
		})
	}
}

package c4m

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Avalanche-io/c4/internal/opclock"
)

// mergeVectorClock is the time of the merge in c4m/testdata/merge-vector:
// every folder the merge changes carries it. An implementation runs the
// vector with its merge clock set to it, as these tests set opclock.Now.
var mergeVectorClock = time.Date(2026, 1, 5, 12, 0, 0, 0, time.UTC)

// mergeVectorConflicts writes conflicts one per line, sorted: the path, and
// the entry name each side holds there ("-" for none).
func mergeVectorConflicts(conflicts []Conflict) []byte {
	name := func(e *Entry) string {
		if e == nil {
			return "-"
		}
		return e.Name
	}
	var lines []string
	for _, c := range conflicts {
		lines = append(lines, fmt.Sprintf("%s local=%s remote=%s", c.Path, name(c.LocalEntry), name(c.RemoteEntry)))
	}
	sort.Strings(lines)
	if len(lines) == 0 {
		return nil
	}
	return []byte(strings.Join(lines, "\n") + "\n")
}

// TestMergeVector pins each case of c4m/testdata/merge-vector: merged.c4m
// is Marshal(Merge(nil, local, remote)) with the merge clock at
// mergeVectorClock, and conflicts.txt the conflicts it reports.
// `C4M_UPDATE_VECTORS=1 go test ./c4m -run TestMergeVector` rewrites them;
// the inputs are pinned by ./scan's TestMergeVectorInputs.
func TestMergeVector(t *testing.T) {
	saved := opclock.Now
	opclock.Now = func() time.Time { return mergeVectorClock }
	t.Cleanup(func() { opclock.Now = saved })

	dirs, err := filepath.Glob(filepath.Join("testdata", "merge-vector", "*", "local.c4m"))
	if err != nil || len(dirs) < 7 {
		t.Fatalf("merge vector: %v, %d cases", err, len(dirs))
	}
	for _, l := range dirs {
		dir := filepath.Dir(l)
		t.Run(filepath.Base(dir), func(t *testing.T) {
			read := func(name string) *Manifest {
				b, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil {
					t.Fatal(err)
				}
				m, err := Unmarshal(b)
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				return m
			}
			merged, conflicts, err := Merge(nil, read("local.c4m"), read("remote.c4m"))
			if err != nil {
				t.Fatal(err)
			}
			got, err := Marshal(merged)
			if err != nil {
				t.Fatal(err)
			}
			gotConflicts := mergeVectorConflicts(conflicts)
			if os.Getenv("C4M_UPDATE_VECTORS") != "" {
				os.WriteFile(filepath.Join(dir, "merged.c4m"), got, 0o644)
				os.WriteFile(filepath.Join(dir, "conflicts.txt"), gotConflicts, 0o644)
			}
			want, _ := os.ReadFile(filepath.Join(dir, "merged.c4m"))
			if !bytes.Equal(got, want) {
				t.Errorf("merged.c4m differs from Merge's result:\n--- file\n%s--- Merge\n%s", want, got)
			}
			wantConflicts, _ := os.ReadFile(filepath.Join(dir, "conflicts.txt"))
			if !bytes.Equal(gotConflicts, wantConflicts) {
				t.Errorf("conflicts.txt differs:\n--- file\n%s--- Merge\n%s", wantConflicts, gotConflicts)
			}
		})
	}
}

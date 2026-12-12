package reconcile

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/scan"
	"github.com/Avalanche-io/c4/store"
)

// Plan lists its operations, and the content it is missing, in one order
// for one input: byte-identical plans at any run. Through 1.0.26 each kind
// of operation was listed in Go map order, so `c4 patch --dry-run` printed
// the same operations in a different order from run to run.

// orderScene writes a target tree and a destination that differs from it
// in every way Plan has an operation for, and returns the target (a full
// scan) and a store holding its content.
func orderScene(t *testing.T) (target *c4m.Manifest, dest string, src *store.RAM) {
	t.Helper()
	root := t.TempDir()
	tgt := filepath.Join(root, "target")
	dest = filepath.Join(root, "dest")
	at := time.Date(2021, 3, 4, 5, 6, 0, 0, time.UTC)
	other := time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC)
	write := func(p, body string, mode os.FileMode, when time.Time) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(body), 0o644)
		os.Chmod(p, mode)
		os.Chtimes(p, when, when)
	}
	for _, d := range []string{"a", "b", "c"} {
		for i := 0; i < 12; i++ {
			name := fmt.Sprintf("%s/f%02d.txt", d, i)
			body := fmt.Sprintf("%s\n", name)
			write(filepath.Join(tgt, name), body, 0o644, at)
			switch i % 6 {
			case 0: // the same: nothing to do
				write(filepath.Join(dest, name), body, 0o644, at)
			case 1: // other bytes: a create
				write(filepath.Join(dest, name), "old "+body, 0o644, at)
			case 2: // under another name: a move
				write(filepath.Join(dest, d, fmt.Sprintf("was%02d.txt", i)), body, 0o644, at)
			case 3: // another mode: a chmod
				write(filepath.Join(dest, name), body, 0o600, at)
			case 4: // another time: a chtimes
				write(filepath.Join(dest, name), body, 0o644, other)
			case 5: // absent: a create
			}
			// Files the target doesn't name: removes.
			write(filepath.Join(dest, d, fmt.Sprintf("extra%02d.txt", i)), "extra "+name+"\n", 0o644, at)
		}
		// A folder only the target has: mkdirs.
		write(filepath.Join(tgt, d, "new", "n.txt"), d+" new\n", 0o644, at)
		// Folders only the destination has: rmdirs.
		os.MkdirAll(filepath.Join(dest, d, "gone", "deeper"), 0o755)
	}
	if runtime.GOOS != "windows" {
		for _, d := range []string{"a", "b", "c"} {
			os.Symlink("f00.txt", filepath.Join(tgt, d, "link"))
		}
	}
	settleDirs := func(dir string) {
		var dirs []string
		filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
			if err == nil && info.IsDir() {
				dirs = append(dirs, p)
			}
			return nil
		})
		for i := len(dirs) - 1; i >= 0; i-- {
			os.Chtimes(dirs[i], at, at)
		}
	}
	settleDirs(tgt)
	settleDirs(dest)
	m, err := scan.NewGenerator().GenerateFromPath(tgt)
	if err != nil {
		t.Fatal(err)
	}
	src = store.NewRAM()
	filepath.Walk(tgt, func(p string, info os.FileInfo, err error) error {
		if err == nil && info.Mode().IsRegular() {
			b, _ := os.ReadFile(p)
			src.Put(strings.NewReader(string(b)))
		}
		return nil
	})
	return m, dest, src
}

func opLines(p *Plan) string {
	var b strings.Builder
	for _, op := range p.Operations {
		fmt.Fprintf(&b, "%d %s %s\n", op.Type, op.Path, op.SrcPath)
	}
	return b.String()
}

func TestPlanListsOperationsInOneOrder(t *testing.T) {
	target, dest, src := orderScene(t)
	var first string
	kinds := map[Op]int{}
	for run := 0; run < 8; run++ {
		plan, err := New(WithSource(src), WithDryRun(true)).Plan(target, dest)
		if err != nil {
			t.Fatal(err)
		}
		got := opLines(plan)
		if run == 0 {
			first = got
			for _, op := range plan.Operations {
				kinds[op.Type]++
			}
			continue
		}
		if got != first {
			t.Fatalf("run %d listed the operations in another order:\nfirst:\n%s\nnow:\n%s", run, first, got)
		}
	}
	// The scene exercises every kind it can, so the order of each is held.
	want := []Op{OpMkdir, OpMove, OpCreate, OpChtimes, OpRemove, OpRmdir}
	if runtime.GOOS != "windows" {
		want = append(want, OpChmod) // Plan plans no chmod on Windows
	}
	for _, k := range want {
		if kinds[k] < 2 {
			t.Errorf("the scene planned %d operations of kind %d; want two or more", kinds[k], k)
		}
	}
}

func TestPlanListsMissingContentInOneOrder(t *testing.T) {
	target, dest, _ := orderScene(t)
	var first string
	for run := 0; run < 8; run++ {
		plan, err := New(WithDryRun(true)).Plan(target, dest)
		if err != nil {
			t.Fatal(err)
		}
		if len(plan.Missing) < 2 {
			t.Fatalf("%d missing; the scene needs content from an empty source", len(plan.Missing))
		}
		var b strings.Builder
		for _, id := range plan.Missing {
			b.WriteString(id.String() + "\n")
		}
		if run == 0 {
			first = b.String()
			continue
		}
		if b.String() != first {
			t.Fatalf("run %d listed the missing content in another order", run)
		}
	}
}

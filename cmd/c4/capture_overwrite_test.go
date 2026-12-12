package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/scan"
	"github.com/Avalanche-io/c4/store"
)

// The prior state c4 patch captures holds every byte the patch's own
// overwrites could destroy: a file whose path the target gives other bytes
// is stored unless a path keeps its bytes unchanged, even when the target
// names its bytes elsewhere, since they reach that place only by a copy
// after the overwrite. A rename (a path the target drops) and an ordinary
// edit store what they always did.
func TestCaptureStoresWhatAnOverwriteDestroys(t *testing.T) {
	for _, c := range []struct {
		name          string
		prior, target map[string]string
		stored        []string // prior bytes the capture must store
		notStored     []string // prior bytes it must not
	}{
		{"a move onto a name whose old bytes another file needs",
			map[string]string{"x.txt": "X\n", "y.txt": "Y\n"},
			map[string]string{"y.txt": "X\n", "z.txt": "Y\n"},
			[]string{"Y\n"}, []string{"X\n"}},
		{"a swap",
			map[string]string{"a.txt": "A\n", "b.txt": "B\n"},
			map[string]string{"a.txt": "B\n", "b.txt": "A\n"},
			[]string{"A\n", "B\n"}, nil},
		{"a three-way rotation",
			map[string]string{"a.txt": "A\n", "b.txt": "B\n", "c.txt": "C\n"},
			map[string]string{"a.txt": "C\n", "b.txt": "A\n", "c.txt": "B\n"},
			[]string{"A\n", "B\n", "C\n"}, nil},
		{"a rename (control)",
			map[string]string{"a.txt": "A\n", "k.txt": "K\n"},
			map[string]string{"b.txt": "A\n", "k.txt": "K\n"},
			nil, []string{"A\n", "K\n"}},
		{"an edit (control)",
			map[string]string{"a.txt": "A\n", "k.txt": "K\n"},
			map[string]string{"a.txt": "A2\n", "k.txt": "K\n"},
			[]string{"A\n"}, []string{"K\n"}},
		{"an overwrite whose bytes stay in place elsewhere (control)",
			map[string]string{"a.txt": "A\n", "b.txt": "A\n", "k.txt": "K\n"},
			map[string]string{"a.txt": "K\n", "b.txt": "A\n", "k.txt": "K\n"},
			nil, []string{"A\n", "K\n"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			priorDir, targetDir := filepath.Join(root, "prior"), filepath.Join(root, "target")
			settledTree(t, priorDir, c.prior)
			settledTree(t, targetDir, c.target)
			current, err := scan.NewGenerator().GenerateFromPath(priorDir)
			if err != nil {
				t.Fatal(err)
			}
			target, err := scan.NewGenerator().GenerateFromPath(targetDir)
			if err != nil {
				t.Fatal(err)
			}
			// The capture reads its objects back through the configured
			// store, so it is given that store.
			old, had := os.LookupEnv("C4_STORE")
			os.Setenv("C4_STORE", filepath.Join(root, "store"))
			defer func() {
				if had {
					os.Setenv("C4_STORE", old)
				} else {
					os.Unsetenv("C4_STORE")
				}
			}()
			os.MkdirAll(filepath.Join(root, "store"), 0o755)
			s, err := store.OpenStore()
			if err != nil || s == nil {
				t.Fatalf("store: %v", err)
			}
			capturePreState(s, current, target, priorDir)
			for _, body := range c.stored {
				if !s.Has(c4.Identify(strings.NewReader(body))) {
					t.Errorf("the capture did not store %q, which the patch overwrites", body)
				}
			}
			for _, body := range c.notStored {
				if s.Has(c4.Identify(strings.NewReader(body))) {
					t.Errorf("the capture stored %q, which stays in the destination", body)
				}
			}
		})
	}
}

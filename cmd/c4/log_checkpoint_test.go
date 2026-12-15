package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/store"
)

// c4 log compares each checkpoint itself, since it prints the rows before
// the bad section first. Its refusal is pinned to the library's: for the
// same chain, c4m.DecodeResolved refuses with ErrPatchIDMismatch, c4 log
// exits 1, and log's message carries the library's mismatch text, the C4 ID
// the section names and the state the sections before it make, word for
// word. The chains cover a mismatch at the second section, one at a later
// section, and one after an external base read from the store.
func TestLogRefusesTheMismatchTheLibraryRefuses(t *testing.T) {
	bin := buildC4(t)
	dir := t.TempDir()
	storeDir := filepath.Join(dir, "store")
	env := map[string]string{"HOME": filepath.Join(dir, "home"), "C4_STORE": storeDir}
	stamp := time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)
	for rel, body := range map[string]string{"a/f": "f\n", "b/k": "k\n", "y/f": "f\n", "y/j": "j\n"} {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(p, stamp, stamp)
	}
	scan := map[string]string{}
	for _, d := range []string{"a", "b", "y"} {
		os.Chtimes(filepath.Join(dir, d), stamp, stamp)
		out, stderr, code := runC4WithEnv(t, bin, env, "id", "-s", filepath.Join(dir, d)+"/")
		if code != 0 {
			t.Fatalf("c4 id -s %s: rc %d: %s", d, code, stderr)
		}
		scan[d] = out
	}
	d := func(from, to string) string {
		t.Helper()
		f, g := filepath.Join(dir, from+".c4m"), filepath.Join(dir, to+".c4m")
		os.WriteFile(f, []byte(scan[from]), 0o644)
		os.WriteFile(g, []byte(scan[to]), 0o644)
		out, stderr, code := runC4WithEnv(t, bin, env, "diff", f, g)
		if code != 0 {
			t.Fatalf("c4 diff %s %s: rc %d: %s", from, to, code, stderr)
		}
		return out
	}
	ab := d("a", "b")

	src, err := store.NewTreeStore(storeDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, chain string
	}{
		{"a patch for a after y", scan["y"] + ab},
		{"a patch for a after a then b", scan["a"] + ab + ab},
		{"over a's stored state, a patch for a after b", ab + ab},
	} {
		path := filepath.Join(dir, "chain.c4m")
		if err := os.WriteFile(path, []byte(c.chain), 0o644); err != nil {
			t.Fatal(err)
		}

		_, libErr := c4m.DecodeResolved(bytes.NewReader([]byte(c.chain)), src)
		if !errors.Is(libErr, c4m.ErrPatchIDMismatch) {
			t.Errorf("%s: DecodeResolved: %v, want ErrPatchIDMismatch", c.name, libErr)
			continue
		}
		msg := libErr.Error()
		mismatch := msg[strings.Index(msg, c4m.ErrPatchIDMismatch.Error()):]

		out, stderr, code := runC4WithEnv(t, bin, env, "log", path)
		if code != 1 {
			t.Errorf("%s: c4 log rc %d, want 1 (stdout %q, stderr %q)", c.name, code, out, stderr)
		}
		if !strings.HasSuffix(strings.TrimSpace(stderr), mismatch) {
			t.Errorf("%s: c4 log doesn't refuse with the library's mismatch\n log: %q\n library: %q", c.name, stderr, mismatch)
		}
	}
}

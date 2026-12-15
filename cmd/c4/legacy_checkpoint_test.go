package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Avalanche-io/c4/c4m"
)

// c4 patch FILE refuses a chain whose patches c4 1.0.26 wrote over a
// top-level folder with a null time, rc 1 and nothing on stdout, naming the
// C4 ID 1.0.26 wrote and the one this state has, which is the one c4 1.0.27
// wrote at the same line; the chain 1.0.27 wrote wholly resolves, rc 0
// (c4m/testdata/legacy-checkpoint/README.md).
func TestPatchLegacyCheckpointOverNullTimeFolder(t *testing.T) {
	bin := buildC4(t)
	dir := t.TempDir()
	env := map[string]string{"HOME": filepath.Join(dir, "home"), "C4_STORE": filepath.Join(dir, "store")}
	vec := filepath.Join("..", "..", "c4m", "testdata", "legacy-checkpoint")
	refused := filepath.Join(vec, "refused-1.0.26-diffs.c4m")
	resolves := filepath.Join(vec, "resolves-1.0.27.c4m")

	second := func(path string) string {
		t.Helper()
		sections, err := c4m.DecodePatchChain(bytes.NewReader([]byte(readFile(t, path))))
		if err != nil || len(sections) < 2 {
			t.Fatalf("%s: %d sections, %v", path, len(sections), err)
		}
		return sections[1].BaseID.String()
	}
	named, made := second(refused), second(resolves)

	out, stderr, code := runC4WithEnv(t, bin, env, "patch", refused)
	if code != 1 || out != "" {
		t.Errorf("c4 patch, 1.0.26's patches: rc %d, stdout %q; want 1 and nothing (stderr %q)", code, out, stderr)
	}
	if !strings.Contains(stderr, c4m.ErrPatchIDMismatch.Error()) || !strings.Contains(stderr, named) || !strings.Contains(stderr, made) {
		t.Errorf("c4 patch, 1.0.26's patches: stderr doesn't name the mismatch, %s and %s: %q", named, made, stderr)
	}

	out, stderr, code = runC4WithEnv(t, bin, env, "patch", resolves)
	if code != 0 || out == "" {
		t.Errorf("c4 patch, 1.0.27's chain: rc %d, stdout %q, stderr %q; want 0 and the state", code, out, stderr)
	}
}

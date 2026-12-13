//go:build !windows
// +build !windows

package main

import (
	"bytes"
	"context"
	"io/ioutil"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A named pipe where the target wants folder x/ is refused, naming it,
// with nothing changed, and the run doesn't hang (no one opens the pipe).
func TestPatchKindChangeRefusesANamedPipe(t *testing.T) {
	bin := buildC4(t)
	env := map[string]string{"HOME": t.TempDir()}
	env["C4_STORE"] = filepath.Join(env["HOME"], "store")
	root, _, _ := kindShapes(t, bin, env)
	d := filepath.Join(root, "D")
	if err := os.MkdirAll(d, 0755); err != nil {
		t.Fatal(err)
	}
	if err := ioutil.WriteFile(filepath.Join(d, "keep"), []byte("other\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(d, "x"), 0644); err != nil {
		t.Skipf("no named pipes here: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "patch", filepath.Join(root, "t1.c4m"), d+"/")
	cmd.Env = childEnv(t, env)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		t.Fatal("c4 patch did not finish within 60 s with a named pipe at x: something opened it")
	}
	if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 1 {
		t.Errorf("err %v, want rc 1:\n%s", err, stderr.String())
	}
	if !strings.Contains(stderr.String(), "named pipe") || !strings.Contains(stderr.String(), filepath.Join(d, "x")) {
		t.Errorf("stderr does not name the path and its kind:\n%s", stderr.String())
	}
	if info, err := os.Lstat(filepath.Join(d, "x")); err != nil || info.Mode()&os.ModeNamedPipe == 0 {
		t.Errorf("x is no longer the named pipe: %v %v", info, err)
	}
}

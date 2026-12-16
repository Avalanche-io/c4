package main

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// On a real terminal with no store configured, a typed -s asks whether to
// create the default store, through the one question c4 id -s asks
// (openOrSetupStore): Enter creates it and the content is stored; "n"
// refuses, as off a terminal. c4 id -s, c4 diff -s and c4 patch -s are run
// under script(1), which gives them a terminal, and answered only once the
// question has been printed.
func TestTypedStoreFlagAsksOnATerminal(t *testing.T) {
	scriptArgs := func(bin string, args ...string) []string {
		switch runtime.GOOS {
		case "darwin", "freebsd":
			return append([]string{"-q", "/dev/null", bin}, args...)
		case "linux":
			return []string{"-q", "-e", "-c", strings.Join(append([]string{bin}, args...), " "), "/dev/null"}
		}
		return nil
	}
	if scriptArgs("x") == nil {
		t.Skipf("no script(1) form known on %s", runtime.GOOS)
	}
	if _, err := exec.LookPath("script"); err != nil {
		t.Skip("script(1) is not installed")
	}
	bin := buildC4(t)
	work := t.TempDir()
	writeTree(t, filepath.Join(work, "D"), map[string]string{"a.txt": "a"})
	writeTree(t, filepath.Join(work, "E"), map[string]string{"e.txt": "e"})

	for _, args := range [][]string{
		{"id", "-s", "D/"},
		{"diff", "-s", "D/", "E/"},
		{"patch", "-s", "D/", "out.c4m"},
	} {
		for _, answer := range []string{"", "n"} {
			home := t.TempDir()
			cmd := exec.Command("script", scriptArgs(bin, args...)...)
			cmd.Dir = work
			env := []string{}
			for _, kv := range os.Environ() {
				if !strings.HasPrefix(kv, "C4_STORE=") {
					env = append(env, kv)
				}
			}
			cmd.Env = append(env, "HOME="+home, "USERPROFILE="+home, "XDG_CONFIG_HOME="+filepath.Join(home, ".config"))
			stdin, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			var mu sync.Mutex
			var out bytes.Buffer
			stdout, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			done := make(chan struct{})
			go func() {
				buf := make([]byte, 4096)
				for {
					n, err := stdout.Read(buf)
					mu.Lock()
					out.Write(buf[:n])
					mu.Unlock()
					if err != nil {
						close(done)
						return
					}
				}
			}()
			asked := false
			for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
				mu.Lock()
				asked = strings.Contains(out.String(), "[Y/n]")
				mu.Unlock()
				if asked {
					break
				}
			}
			io.WriteString(stdin, answer+"\n")
			time.Sleep(200 * time.Millisecond)
			stdin.Close()
			<-done
			err = cmd.Wait()
			code := 0
			if ee, ok := err.(*exec.ExitError); ok {
				code = ee.ExitCode()
			}
			mu.Lock()
			text := out.String()
			mu.Unlock()
			objects := 0
			filepath.Walk(filepath.Join(home, ".c4", "store"), func(p string, info os.FileInfo, err error) error {
				if err == nil && info.Mode().IsRegular() {
					objects++
				}
				return nil
			})
			switch {
			case !asked:
				t.Errorf("c4 %v on a terminal: the store question was not asked:\n%s", args, text)
			case answer == "" && (code != 0 || objects == 0):
				t.Errorf("c4 %v, answered Enter: exit %d, %d objects stored:\n%s", args, code, objects, text)
			case answer == "n" && (code != 1 || objects != 0 || !strings.Contains(text, "-s needs a content store")):
				t.Errorf("c4 %v, answered n: exit %d, %d objects stored:\n%s", args, code, objects, text)
			}
		}
	}
}

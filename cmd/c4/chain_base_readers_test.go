package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/c4m"
)

// A c4m whose first line names a base, with one, two or three sections
// after it, made with this line's own c4 id -s and c4 diff. c4 patch
// resolves it from the store: the base, then each section. Every other
// reader of a state either gives that same state or refuses, naming the
// base. Through 1.0.26, with two or more sections, c4 id, diff, merge,
// intersect, explain, log, split and cat -e took the sections alone for
// the whole tree, exit 0.

// runC4Env runs bin with env and stdin.
func runC4Env(t *testing.T, bin string, env map[string]string, stdin string, args ...string) (string, string, int) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Env = childEnv(t, env)
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if err == nil {
		return stdout.String(), stderr.String(), 0
	}
	exitErr, ok := err.(*exec.ExitError)
	if !ok {
		t.Fatalf("exec %v: %v", args, err)
	}
	return stdout.String(), stderr.String(), exitErr.ExitCode()
}

// descID is the description ID of c4m text.
func descID(t *testing.T, text string) c4.ID {
	t.Helper()
	m, err := c4m.Unmarshal([]byte(text))
	if err != nil {
		t.Fatalf("%v:\n%s", err, text)
	}
	return m.ComputeC4ID()
}

type chainFixture struct {
	bin    string
	env    map[string]string // the store holding every state
	work   string
	states []c4.ID  // t0..t3's description IDs
	scans  []string // t0..t3 scanned, plain c4m files
	chains []string
}

// newChainFixture scans t0..t3 into one store and writes chains of 1, 2
// and 3 sections over t0, each the concatenation of c4 diff outputs.
func newChainFixture(t *testing.T) *chainFixture {
	t.Helper()
	f := &chainFixture{bin: buildC4(t), env: storePassEnv(t), work: t.TempDir()}
	trees := []map[string]string{
		{"in.txt": "in"},
		{"in.txt": "in", "d/e/f000.txt": "f0"},
		{"in.txt": "in", "d/e/f000.txt": "f0", "d/e/f001.txt": "f1"},
		{"in.txt": "in", "d/e/f000.txt": "f0", "d/e/f001.txt": "f1", "d/e/f002.txt": "f2"},
	}
	at := time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)
	var scans []string
	for i, files := range trees {
		root := filepath.Join(f.work, "t"+strconv.Itoa(i))
		writeTree(t, root, files)
		err := filepath.Walk(root, func(p string, _ os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			return os.Chtimes(p, at, at)
		})
		if err != nil {
			t.Fatal(err)
		}
		out, stderr, code := runC4Env(t, f.bin, f.env, "", "id", "-s", root)
		if code != 0 {
			t.Fatalf("c4 id -s: exit %d: %s", code, stderr)
		}
		scan := filepath.Join(f.work, "t"+strconv.Itoa(i)+".c4m")
		if err := os.WriteFile(scan, []byte(out), 0o644); err != nil {
			t.Fatal(err)
		}
		scans = append(scans, scan)
		f.scans = append(f.scans, scan)
		f.states = append(f.states, descID(t, out))
	}
	var chain string
	for i := 1; i < len(scans); i++ {
		out, stderr, code := runC4Env(t, f.bin, f.env, "", "diff", scans[i-1], scans[i])
		if code != 0 && code != 1 {
			t.Fatalf("c4 diff: exit %d: %s", code, stderr)
		}
		chain += out
		p := filepath.Join(f.work, "chain"+strconv.Itoa(i)+".c4m")
		if err := os.WriteFile(p, []byte(chain), 0o644); err != nil {
			t.Fatal(err)
		}
		f.chains = append(f.chains, p)
	}
	return f
}

func TestChainOverAStoredBaseThroughEveryReader(t *testing.T) {
	f := newChainFixture(t)
	base := f.states[0].String()
	for n := 1; n <= 3; n++ {
		chain := f.chains[n-1]
		want := f.states[n]
		run := func(stdin string, args ...string) (string, string, int) {
			return runC4Env(t, f.bin, f.env, stdin, args...)
		}

		out, stderr, code := run("", "patch", chain)
		if code != 0 || descID(t, out) != want {
			t.Fatalf("%d sections: c4 patch: exit %d, %s; want %s", n, code, stderr, want)
		}

		// c4 log: layer 0 is the base, the last layer the whole chain.
		out, stderr, code = run("", "log", chain)
		lines := strings.Split(strings.TrimSpace(out), "\n")
		if code != 0 || len(lines) != n+1 ||
			!strings.HasPrefix(lines[0], "0  "+base) ||
			!strings.HasPrefix(lines[n], strconv.Itoa(n)+"  "+want.String()) {
			t.Errorf("%d sections: c4 log: exit %d, %s\n%s\nwant layer 0 %s and layer %d %s", n, code, stderr, out, base, n, want)
		}

		// c4 split k: before is c4 patch -n k.
		for k := 1; k <= n; k++ {
			before := filepath.Join(t.TempDir(), "before.c4m")
			after := filepath.Join(t.TempDir(), "after.c4m")
			if _, stderr, code := run("", "split", chain, strconv.Itoa(k), before, after); code != 0 {
				t.Fatalf("%d sections: c4 split %d: exit %d: %s", n, k, code, stderr)
			}
			text, err := os.ReadFile(before)
			if err != nil {
				t.Fatal(err)
			}
			if got := descID(t, string(text)); got != f.states[k] {
				t.Errorf("%d sections: c4 split %d writes before as %s, want %s", n, k, got, f.states[k])
			}
		}

		// The chain stored by its bytes and named by ID: c4 patch -r builds
		// the whole tree from it. Through 1.0.26 it built the sections
		// alone, so reverting a folder to it deleted the base's files.
		idOut, stderr, code := run(mustRead(t, chain), "id", "-s")
		if code != 0 {
			t.Fatalf("%d sections: c4 id -s < chain: exit %d: %s", n, code, stderr)
		}
		dest := filepath.Join(t.TempDir(), "rev")
		if err := os.MkdirAll(dest, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, stderr, code := run("", "patch", "-r", strings.TrimSpace(idOut), dest); code != 0 {
			t.Fatalf("%d sections: c4 patch -r: exit %d: %s", n, code, stderr)
		}
		if _, err := os.Stat(filepath.Join(dest, "in.txt")); err != nil {
			t.Errorf("%d sections: c4 patch -r of the stored chain left out the base's in.txt: %v", n, err)
		}

		// cat -e shows the tree the chain describes.
		out, stderr, code = run("", "cat", "-e", chain)
		if code != 0 || descID(t, out) != want {
			t.Errorf("%d sections: c4 cat -e: exit %d, %s\n%s", n, code, stderr, out)
		}

		// The other readers read the chain whole, its base from the store,
		// and answer as for the scan of its state. Through 1.0.27 they
		// refused it, naming the base, stored or not.
		data, err := os.ReadFile(chain)
		if err != nil {
			t.Fatal(err)
		}
		scan := f.scans[n]
		for _, pair := range [][2][]string{
			{{"id", chain}, {"id", scan}},
			{{"diff", chain, chain}, {"diff", scan, scan}},
			{{"diff", chain, scan}, {"diff", scan, scan}},
			{{"merge", chain, chain}, {"merge", scan, scan}},
			{{"intersect", "path", chain, chain}, {"intersect", "path", scan, scan}},
			// stdin against a plain c4m
			{{"diff", "-", f.scans[3]}, {"diff", scan, f.scans[3]}},
		} {
			stdin := ""
			if pair[0][1] == "-" {
				stdin = string(data)
			}
			got, stderr, code := run(stdin, pair[0]...)
			want, _, wantCode := run("", pair[1]...)
			if code != wantCode || got != want {
				t.Errorf("%d sections: c4 %v: exit %d, %s\n%swant, as for the scan (exit %d):\n%s", n, pair[0], code, stderr, got, wantCode, want)
			}
		}
		counts := func(out string) string { // "Scanning NAME: COUNTS"
			first := strings.SplitN(out, "\n", 2)[0]
			return first[strings.LastIndex(first, ": ")+2:]
		}
		scanOut, _, _ := run("", "explain", "id", scan)
		if out, stderr, code := run("", "explain", "id", chain); code != 0 || counts(out) != counts(scanOut) {
			t.Errorf("%d sections: c4 explain id: exit %d, %s; want %q, as for the scan\n%s", n, code, stderr, counts(scanOut), out)
		}
	}
}

func TestChainOverAMissingBaseIsRefusedByEveryReader(t *testing.T) {
	f := newChainFixture(t)
	base := f.states[0].String()
	empty := storePassEnv(t) // a store without the base
	for n := 1; n <= 3; n++ {
		chain := f.chains[n-1]
		for _, args := range [][]string{
			{"patch", chain},
			{"log", chain},
			{"split", chain, "1", filepath.Join(t.TempDir(), "b.c4m"), filepath.Join(t.TempDir(), "a.c4m")},
			{"cat", "-e", chain},
			{"id", chain},
			{"diff", chain, chain},
			{"merge", chain, chain},
			{"intersect", "path", chain, chain},
			{"explain", "id", chain},
		} {
			out, stderr, code := runC4Env(t, f.bin, empty, "", args...)
			if code == 0 || !strings.Contains(stderr, base) {
				t.Errorf("%d sections: c4 %v: exit %d, stderr %q; want a refusal naming %s", n, args, code, stderr, base)
			}
			if strings.Contains(out, "f000.txt") {
				t.Errorf("%d sections: c4 %v printed a state:\n%s", n, args, out)
			}
		}
	}
}

// mustRead returns a file's text.
func mustRead(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

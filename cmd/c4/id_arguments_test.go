package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// c4 id describes every path it is given, or refuses and reads none.
func TestIDRefusesPathsItCantDescribeTogether(t *testing.T) {
	bin := buildC4(t)
	root := t.TempDir()
	store := filepath.Join(root, "store")
	env := map[string]string{"HOME": filepath.Join(root, "home"), "C4_STORE": store}
	for p, text := range map[string]string{"x": "1", "y": "2", "d/in": "3", "e/x": "4", "home/h": "", "store/s": ""} {
		p = filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	os.Remove(filepath.Join(store, "s"))
	at := func(p string) string { return filepath.Join(root, p) }
	scan, _, code := runC4WithEnv(t, bin, env, "id", at("d"))
	if code != 0 {
		t.Fatal("c4 id d")
	}
	if err := os.WriteFile(at("t.c4m"), []byte(scan), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct {
		paths []string
		say   string
	}{
		{[]string{"x", "d"}, at("d") + " is a folder"},
		{[]string{"d", "x"}, at("d") + " is a folder"},
		{[]string{"d", "e"}, at("d") + " is a folder"},
		{[]string{"x", "t.c4m"}, at("t.c4m") + " is a c4m file"},
		{[]string{"x", "e/x"}, at("x") + " and " + at("e/x") + " have one name"},
	} {
		for _, form := range [][]string{{"id"}, {"id", "-s"}, {}} { // {} is the bare c4 PATH...
			args := append([]string{}, form...)
			for _, p := range c.paths {
				args = append(args, at(p))
			}
			out, stderr, code := runC4WithEnv(t, bin, env, args...)
			if code != 1 || out != "" || !strings.Contains(stderr, c.say) {
				t.Errorf("c4 %v %v: exit %d, stdout %q, stderr %q; want exit 1 saying %q", form, c.paths, code, out, stderr, c.say)
			}
		}
	}
	if left, _ := os.ReadDir(store); len(left) != 0 {
		t.Errorf("a refused run stored something: %v", left)
	}

	out, stderr, code := runC4WithEnv(t, bin, env, "id", at("x"), at("y"))
	if code != 0 || stderr != "" || strings.Count(out, "\n") != 2 {
		t.Errorf("two files: exit %d, stderr %q, stdout:\n%s", code, stderr, out)
	}
	if _, stderr, code := runC4WithEnv(t, bin, env, "id", at("x"), at("absent")); code != 1 || !strings.Contains(stderr, "absent") {
		t.Errorf("a missing file: exit %d, stderr %q", code, stderr)
	}
}

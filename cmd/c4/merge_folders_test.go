package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// c4 merge gives a folder it changes the size and C4 ID of what the result
// holds under it, as a scan of that tree states them, and core's normaliser
// finds nothing to correct. Through 1.0.26, with L holding sub/a.txt and R
// sub/b.txt, the merged sub/ had L's size (133) and C4 ID, and `c4 id` of
// the result said "size 133 -> 266".
func TestMergeStatesAMergedFolderAsAScanDoes(t *testing.T) {
	bin := buildC4(t)
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	os.MkdirAll(home, 0o755)
	env := map[string]string{"HOME": home, "USERPROFILE": home, "C4_STORE": ""}
	tL := time.Date(2021, 3, 4, 11, 6, 0, 0, time.UTC)
	tR := time.Date(2021, 3, 4, 11, 7, 0, 0, time.UTC)
	write := func(rel, body string, ts time.Time) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(p, ts, ts)
	}
	write("L/sub/a.txt", "a\n", tL)
	write("R/sub/b.txt", "b\n", tR)
	write("both/sub/a.txt", "a\n", tL) // the tree the merge describes
	write("both/sub/b.txt", "b\n", tR)
	// Each folder's own time is stated too, so a folder the merge changes
	// can be told from one it carried over.
	for rel, ts := range map[string]time.Time{"L/sub": tL, "L": tL, "R/sub": tR, "R": tR, "both/sub": tR, "both": tR} {
		os.Chtimes(filepath.Join(dir, filepath.FromSlash(rel)), ts, ts)
	}
	scan := func(name string) string {
		out, stderr, code := runC4Env(t, bin, env, "", "id", filepath.Join(dir, name))
		if code != 0 {
			t.Fatalf("c4 id %s: %d %s", name, code, stderr)
		}
		return out
	}
	lPath, rPath := filepath.Join(dir, "L.c4m"), filepath.Join(dir, "R.c4m")
	os.WriteFile(lPath, []byte(scan("L")), 0o644)
	os.WriteFile(rPath, []byte(scan("R")), 0o644)
	before := time.Now().UTC().Truncate(time.Second)
	merged, stderr, code := runC4Env(t, bin, env, "", "merge", lPath, rPath)
	after := time.Now().UTC()
	if code != 0 {
		t.Fatalf("c4 merge: %d %s", code, stderr)
	}
	subLine := func(c4m string) []string {
		for _, l := range strings.Split(c4m, "\n") {
			f := strings.Fields(l)
			if len(f) == 5 && f[3] == "sub/" {
				return f
			}
		}
		t.Fatalf("no sub/ line in:\n%s", c4m)
		return nil
	}
	got, want := subLine(merged), subLine(scan("both"))
	if got[2] != want[2] || got[4] != want[4] {
		t.Errorf("merged sub/ states size %s C4 ID %s; a scan of the tree it describes, %s %s\n%s", got[2], got[4], want[2], want[4], merged)
	}
	ts, err := time.Parse(time.RFC3339, got[1])
	if err != nil || ts.Before(before) || ts.After(after) {
		t.Errorf("a changed folder's time is %s, want the time of the merge (%s to %s)", got[1], before, after)
	}
	mPath := filepath.Join(dir, "M.c4m")
	os.WriteFile(mPath, []byte(merged), 0o644)
	norm, nerr, code := runC4Env(t, bin, env, "", "id", mPath)
	if code != 0 || norm != merged || strings.Contains(nerr, "normalized") {
		t.Errorf("core's normaliser changes the merge's output (rc %d):\n%s", code, nerr)
	}
}

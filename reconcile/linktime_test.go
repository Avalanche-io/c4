package reconcile

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/scan"
)

// A materialised symbolic link takes its own recorded time, set on the
// link without following it, so a tree holding links reads back as its
// description. Through 1.0.26 a link kept the time it was written at.

var (
	linkTime   = time.Date(2024, 1, 2, 3, 4, 0, 0, time.UTC)
	targetTime = time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC)
)

// linkTree writes root/target.txt, root/sub/f.txt, root/link-file ->
// target.txt and root/link-dir -> sub, with the files and folders dated
// targetTime and the links' own times set apart from their targets'. It
// returns the time the links were given. On a platform that can't create
// a link (Windows without the privilege) the test is skipped, saying so,
// except on CI (see linkOrSkip).
func linkTree(t *testing.T, root string) time.Time {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	for p, body := range map[string]string{"target.txt": "target\n", "sub/f.txt": "f\n"} {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(p)), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for link, target := range map[string]string{"link-file": "target.txt", "link-dir": "sub"} {
		linkOrSkip(t, target, filepath.Join(root, link))
	}
	for _, p := range []string{"target.txt", "sub/f.txt", "sub", "."} {
		os.Chtimes(filepath.Join(root, filepath.FromSlash(p)), targetTime, targetTime)
	}
	// The links' own times, set by a tool outside this package where there
	// is one. On Windows there is none: the links keep the time they were
	// made at, and the test waits past that second, so a link that kept
	// its write time when materialised could not match by chance.
	if runtime.GOOS != "windows" {
		if _, err := exec.LookPath("touch"); err == nil {
			for _, l := range []string{"link-file", "link-dir"} {
				cmd := exec.Command("touch", "-h", "-t", linkTime.Format("200601021504"), filepath.Join(root, l))
				cmd.Env = append(os.Environ(), "TZ=UTC")
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("touch -h: %v: %s", err, out)
				}
			}
			return linkTime
		}
	}
	fi, err := os.Lstat(filepath.Join(root, "link-file"))
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(1100 * time.Millisecond)
	return fi.ModTime().UTC().Truncate(time.Second)
}

// linkOrSkip makes a symbolic link, or skips the test where the platform
// can't. On GitHub Actions a failure is fatal instead: CI runs go test
// without -v, so a skip there would be invisible, and a green windows leg
// must mean the windows route ran.
func linkOrSkip(t *testing.T, target, link string) {
	t.Helper()
	err := os.Symlink(target, link)
	switch {
	case err == nil:
	case os.Getenv("GITHUB_ACTIONS") == "true":
		t.Fatalf("CI can't create a symbolic link, so the link-time route is untested: %v", err)
	default:
		t.Skipf("this platform can't create a symbolic link here, so a link's time can't be tested: %v", err)
	}
}

func scanTree(t *testing.T, root string) *c4m.Manifest {
	t.Helper()
	m, err := scan.NewGenerator().GenerateFromPath(root)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func apply(t *testing.T, target *c4m.Manifest, src, dest string) {
	t.Helper()
	r := New(WithSource(NewDirSource(target, src)))
	plan, err := r.Plan(target, dest)
	if err != nil {
		t.Fatal(err)
	}
	res, err := r.Apply(plan, dest)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Errors) > 0 {
		t.Fatalf("apply: %v", res.Errors)
	}
}

func ownTime(t *testing.T, p string) time.Time {
	t.Helper()
	fi, err := os.Lstat(p)
	if err != nil {
		t.Fatal(err)
	}
	return fi.ModTime().UTC().Truncate(time.Second)
}

func followedTime(t *testing.T, p string) time.Time {
	t.Helper()
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	return fi.ModTime().UTC().Truncate(time.Second)
}

// withLinkTime is m with each link's timestamp set to ts, through the c4m
// package.
func withLinkTime(m *c4m.Manifest, ts time.Time) *c4m.Manifest {
	out := c4m.NewManifest()
	for _, e := range m.Entries {
		c := *e
		if c.IsSymlink() {
			c.Timestamp = ts
		}
		out.AddEntry(&c)
	}
	return out
}

func TestApplySetsALinksOwnTime(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src")
	want := linkTree(t, src)
	full := scanTree(t, src)

	t.Run("a created link takes its recorded time; the target keeps its own", func(t *testing.T) {
		dest := filepath.Join(root, "dest")
		apply(t, full, src, dest)
		for _, l := range []string{"link-file", "link-dir"} {
			if got := ownTime(t, filepath.Join(dest, l)); !got.Equal(want) {
				t.Errorf("%s's own time is %s, recorded %s", l, got, want)
			}
		}
		if got := followedTime(t, filepath.Join(dest, "target.txt")); !got.Equal(targetTime) {
			t.Errorf("target.txt's time is %s, recorded %s: the link was followed", got, targetTime)
		}
		if got := followedTime(t, filepath.Join(dest, "sub")); !got.Equal(targetTime) {
			t.Errorf("sub/'s time is %s, recorded %s: the link was followed", got, targetTime)
		}
		rescan := scanTree(t, dest)
		if rescan.ComputeC4ID() != full.ComputeC4ID() {
			a, _ := c4m.Marshal(full)
			b, _ := c4m.Marshal(rescan)
			t.Errorf("the materialised tree is not the description:\nwant:\n%s\ngot:\n%s", a, b)
		}
	})

	t.Run("a link created from a null time takes the epoch", func(t *testing.T) {
		dest := filepath.Join(root, "null")
		nulled := withLinkTime(full, c4m.NullTimestamp())
		apply(t, nulled, src, dest)
		for _, l := range []string{"link-file", "link-dir"} {
			if got := ownTime(t, filepath.Join(dest, l)); !got.Equal(time.Unix(0, 0).UTC()) {
				t.Errorf("%s's own time is %s, want the epoch", l, got)
			}
		}
		if rescan := scanTree(t, dest); rescan.ComputeC4ID() != nulled.ComputeC4ID() {
			t.Errorf("the rescan does not read the links' times back as null")
		}
	})

	t.Run("an existing link keeps its time where the description's is null", func(t *testing.T) {
		dest := filepath.Join(root, "keep")
		apply(t, full, src, dest)
		apply(t, withLinkTime(full, c4m.NullTimestamp()), src, dest)
		for _, l := range []string{"link-file", "link-dir"} {
			if got := ownTime(t, filepath.Join(dest, l)); !got.Equal(want) {
				t.Errorf("%s's own time is %s; a null overwrote %s", l, got, want)
			}
		}
	})

	t.Run("an existing link with another time takes the stated one", func(t *testing.T) {
		dest := filepath.Join(root, "update")
		apply(t, full, src, dest)
		other := time.Date(2023, 5, 6, 7, 8, 0, 0, time.UTC)
		apply(t, withLinkTime(full, other), src, dest)
		for _, l := range []string{"link-file", "link-dir"} {
			if got := ownTime(t, filepath.Join(dest, l)); !got.Equal(other) {
				t.Errorf("%s's own time is %s, stated %s", l, got, other)
			}
		}
		if got := followedTime(t, filepath.Join(dest, "target.txt")); !got.Equal(targetTime) {
			t.Errorf("target.txt's time is %s: the link was followed", got)
		}
	})
}

package reconcile

import (
	"errors"
	"io/ioutil"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/scan"
)

// Plan refuses, naming the folder, when it can't list a destination folder.
// Through 1.0.26 its walk skipped what it couldn't read, so nothing under
// such a folder was known: a file the target doesn't name was never
// planned for removal, every listed file was planned as a create, and a
// caller that plans and applies directly (c4sh, the operator) was told the
// folder was reconciled while it still held the stray file. c4 patch never
// met it: its own scan of the destination refuses first. A folder Plan can
// list but not write (0555) is still opened and worked in, as since D12.

func skipUnlessModesRefuse(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("mode bits don't refuse a listing on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("root lists through mode bits")
	}
}

// unlistedCase scans t/{a.txt, sub/x.txt} and makes d/{a.txt, sub/x.txt,
// sub/stray.txt}, every time 2021-03-04T05:06:00Z. It returns the target,
// a reconciler whose source is t, t and d.
func unlistedCase(t *testing.T) (*c4m.Manifest, *Reconciler, string, string) {
	t.Helper()
	root := t.TempDir()
	src := filepath.Join(root, "t")
	dst := filepath.Join(root, "d")
	stamp := time.Date(2021, 3, 4, 5, 6, 0, 0, time.UTC)
	files := map[string]string{
		"t/a.txt": "a\n", "t/sub/x.txt": "x\n",
		"d/a.txt": "a\n", "d/sub/x.txt": "x\n", "d/sub/stray.txt": "stray\n",
	}
	for rel, body := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := ioutil.WriteFile(p, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	for _, rel := range []string{"t/a.txt", "t/sub/x.txt", "t/sub", "t", "d/a.txt", "d/sub/x.txt", "d/sub/stray.txt", "d/sub", "d"} {
		if err := os.Chtimes(filepath.Join(root, filepath.FromSlash(rel)), stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	m, err := scan.NewGenerator().GenerateFromPath(src)
	if err != nil {
		t.Fatal(err)
	}
	return m, New(WithSource(NewDirSource(m, src))), src, dst
}

func TestPlanRefusesAFolderItCannotList(t *testing.T) {
	skipUnlessModesRefuse(t)
	for _, tc := range []struct {
		name   string
		folder string // relative to d
		mode   os.FileMode
	}{
		{"unreadable folder", "sub", 0},
		{"folder whose entries can't be examined", "sub", 0444},
		{"unreadable destination", ".", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, r, _, dst := unlistedCase(t)
			folder := filepath.Join(dst, tc.folder)
			before, err := os.Stat(dst)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(folder, tc.mode); err != nil {
				t.Fatal(err)
			}
			defer os.Chmod(folder, 0755)
			p, err := r.Plan(m, dst)
			if err == nil {
				t.Fatalf("Plan: no error, %d operations: a folder it couldn't list was planned as if empty", len(p.Operations))
			}
			msg := err.Error()
			if !strings.Contains(msg, "can't read the folder "+folder+":") {
				t.Errorf("Plan error %q does not name the folder %s", msg, folder)
			}
			if !errors.Is(err, os.ErrPermission) {
				t.Errorf("Plan error %q does not carry the listing's error", msg)
			}
			if err := os.Chmod(folder, 0755); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(dst, "sub", "stray.txt")); err != nil {
				t.Errorf("stray.txt after a refused plan: %v", err)
			}
			after, err := os.Stat(dst)
			if err != nil {
				t.Fatal(err)
			}
			if !after.ModTime().Equal(before.ModTime()) {
				t.Errorf("the destination's time changed from %v to %v in a refused plan", before.ModTime(), after.ModTime())
			}
			if probes, _ := filepath.Glob(filepath.Join(dst, "*", ".c4-fold-probe*")); len(probes) > 0 {
				t.Errorf("fold probes left after a refused plan: %v", probes)
			}
		})
	}
}

// As c4sh and the operator call it: plan, then apply what was planned.
func TestPlanAndApplyNeverReportAnUnlistedFolderReconciled(t *testing.T) {
	skipUnlessModesRefuse(t)
	m, r, _, dst := unlistedCase(t)
	sub := filepath.Join(dst, "sub")
	if err := os.Chmod(sub, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(sub, 0755)
	p, err := r.Plan(m, dst)
	if err != nil {
		if !strings.Contains(err.Error(), "can't read the folder "+sub+":") {
			t.Errorf("Plan error %q does not name %s", err, sub)
		}
		return
	}
	res, err := r.Apply(p, dst)
	os.Chmod(sub, 0755)
	_, strayErr := os.Stat(filepath.Join(sub, "stray.txt"))
	if err == nil && len(res.Errors) == 0 && strayErr == nil {
		t.Fatalf("Plan refused nothing, and Apply reported %d created, %d removed, no errors, while sub/stray.txt, which the target doesn't name, is still there", res.Created, res.Removed)
	}
	t.Fatalf("Plan refused nothing for a folder it couldn't list (Apply: err %v, %d errors, stray %v)", err, len(res.Errors), strayErr)
}

// The control: a folder Plan can list but not write is planned and worked
// in, and gets its own mode back, as since D12.
func TestPlanWorksInAFolderItCanListButNotWrite(t *testing.T) {
	skipUnlessModesRefuse(t)
	m, r, src, dst := unlistedCase(t)
	if err := os.Remove(filepath.Join(dst, "sub", "x.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dst, "sub", "stray.txt")); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(dst, "sub")
	srcSub := filepath.Join(src, "sub")
	for _, d := range []string{sub, srcSub} {
		if err := os.Chmod(d, 0555); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(d, 0755)
	}
	m, err := scan.NewGenerator().GenerateFromPath(src) // sub/ recorded 0555
	if err != nil {
		t.Fatal(err)
	}
	r = New(WithSource(NewDirSource(m, src)))
	p, err := r.Plan(m, dst)
	if err != nil {
		t.Fatalf("Plan: %v; a folder it can list is planned as before", err)
	}
	res, err := r.Apply(p, dst)
	if err != nil || len(res.Errors) != 0 {
		t.Fatalf("Apply: %v %v", err, res.Errors)
	}
	if b, err := ioutil.ReadFile(filepath.Join(sub, "x.txt")); err != nil || string(b) != "x\n" {
		t.Errorf("sub/x.txt: %q %v", b, err)
	}
	info, err := os.Stat(sub)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0555 {
		t.Errorf("sub's mode %v after the apply, want its recorded 0555", info.Mode().Perm())
	}
}

// A walk error's decision, tested directly, since a race through the walk
// can't be made deterministic: an entry that vanished (its lstat or its
// folder's listing not-exist) is absent and refuses nothing; any other
// error refuses, naming the folder that couldn't be read, or the folder
// holding an entry that couldn't be examined.
func TestUnlistedFolderOfAWalkError(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0755); err != nil {
		t.Fatal(err)
	}
	subInfo, err := os.Lstat(sub)
	if err != nil {
		t.Fatal(err)
	}
	rootInfo, err := os.Lstat(root)
	if err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(sub, "renamed-away.tmp")
	_, vanished := os.Lstat(gone) // a real lstat of an entry that isn't there
	if !os.IsNotExist(vanished) {
		t.Fatalf("precondition: lstat of a missing entry gave %v", vanished)
	}
	_, vanishedDir := os.Open(filepath.Join(root, "removed-folder"))
	denied := func(op, p string) error { return &os.PathError{Op: op, Path: p, Err: os.ErrPermission} }
	for _, tc := range []struct {
		name       string
		path       string
		info       os.FileInfo
		err        error
		wantRefuse bool
		wantFolder string
	}{
		{"an entry that vanished after its folder was listed", gone, nil, vanished, false, ""},
		{"a folder removed before it was read", filepath.Join(root, "removed-folder"), subInfo, vanishedDir, false, ""},
		{"a folder that couldn't be read", sub, subInfo, denied("open", sub), true, sub},
		{"an entry that couldn't be examined", filepath.Join(sub, "x.txt"), nil, denied("lstat", filepath.Join(sub, "x.txt")), true, sub},
		{"a destination that couldn't be read", root, rootInfo, denied("open", root), true, root},
	} {
		t.Run(tc.name, func(t *testing.T) {
			folder, refuse := unlistedFolder(root, tc.path, tc.info, tc.err)
			if refuse != tc.wantRefuse || folder != tc.wantFolder {
				t.Errorf("unlistedFolder(%s, %v) = (%q, %v), want (%q, %v)", tc.path, tc.err, folder, refuse, tc.wantFolder, tc.wantRefuse)
			}
		})
	}
}

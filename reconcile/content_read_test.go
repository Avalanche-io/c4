package reconcile

import (
	"bytes"
	"errors"
	"io"
	"io/ioutil"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/scan"
)

// A source can hold an object, lack it, or fail to say. Through 1.0.26
// the planner asked only Has, so a source that failed (a store it
// couldn't read) was taken as lacking the object
// and the run was refused as "Missing content"; and openContent returned
// not-exist whenever no source opened, so Apply named "file does not
// exist" for a store that had refused the read. Now a source's own error
// is carried: absent stays Missing, a failure refuses the plan naming the
// C4 ID and the error, and Apply names the error the source gave.

var errStoreRefused = errors.New("the store refused the read: permission denied")

// readSource answers Has from has and Open from open, per C4 ID.
type readSource struct {
	has  map[c4.ID]bool
	open func(id c4.ID) (io.ReadCloser, error)
}

func (s readSource) Has(id c4.ID) bool { return s.has[id] }

func (s readSource) Open(id c4.ID) (io.ReadCloser, error) { return s.open(id) }

func notHere(c4.ID) (io.ReadCloser, error) { return nil, os.ErrNotExist }

func refused(c4.ID) (io.ReadCloser, error) { return nil, errStoreRefused }

// contentTarget scans a tree holding keep.txt and new.txt, and returns its
// description, a destination holding only keep.txt, and new.txt's C4 ID
// and bytes.
func contentTarget(t *testing.T) (*c4m.Manifest, string, c4.ID, []byte) {
	t.Helper()
	root := t.TempDir()
	src := filepath.Join(root, "t")
	dst := filepath.Join(root, "d")
	for _, d := range []string{src, dst} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	newBytes := []byte("new\n")
	stamp := time.Date(2021, 3, 4, 5, 6, 0, 0, time.UTC)
	for _, f := range []struct {
		path string
		body []byte
	}{
		{filepath.Join(src, "keep.txt"), []byte("keep\n")},
		{filepath.Join(src, "new.txt"), newBytes},
		{filepath.Join(dst, "keep.txt"), []byte("keep\n")},
	} {
		if err := ioutil.WriteFile(f.path, f.body, 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(f.path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []string{src, dst} {
		if err := os.Chtimes(d, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	m, err := scan.NewGenerator().GenerateFromPath(src)
	if err != nil {
		t.Fatal(err)
	}
	return m, dst, c4.Identify(bytes.NewReader(newBytes)), newBytes
}

func TestPlanRefusesContentASourceCannotRead(t *testing.T) {
	m, dst, id, _ := contentTarget(t)
	r := New(WithSource(readSource{open: refused}))
	p, err := r.Plan(m, dst)
	if err == nil {
		t.Fatalf("Plan: no error; Missing %v, %d operations: a source that refused the read was taken as lacking the content", p.Missing, len(p.Operations))
	}
	for _, want := range []string{id.String(), errStoreRefused.Error()} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("Plan error %q does not name %q", err, want)
		}
	}
	if !errors.Is(err, errStoreRefused) {
		t.Errorf("Plan error %q does not carry the source's error", err)
	}
	if _, serr := os.Stat(filepath.Join(dst, "new.txt")); !os.IsNotExist(serr) {
		t.Errorf("new.txt is in the destination after a refused plan: %v", serr)
	}
}

func TestPlanMissingWhenNoSourceHoldsTheContent(t *testing.T) {
	m, dst, id, _ := contentTarget(t)
	r := New(WithSource(readSource{open: notHere}))
	p, err := r.Plan(m, dst)
	if err != nil {
		t.Fatalf("Plan: %v; content no source holds is Missing, not an error", err)
	}
	if len(p.Missing) != 1 || p.Missing[0] != id {
		t.Fatalf("Missing = %v, want [%s]", p.Missing, id)
	}
	if len(p.Operations) != 0 {
		t.Errorf("%d operations planned with content missing", len(p.Operations))
	}
}

func TestPlanPresentWhenASourceOpensWhatHasDenied(t *testing.T) {
	m, dst, id, b := contentTarget(t)
	src := readSource{open: func(got c4.ID) (io.ReadCloser, error) {
		if got != id {
			return nil, os.ErrNotExist
		}
		return ioutil.NopCloser(bytes.NewReader(b)), nil
	}}
	p, err := New(WithSource(src)).Plan(m, dst)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if len(p.Missing) != 0 {
		t.Fatalf("Missing = %v for content a source serves", p.Missing)
	}
	created := false
	for _, op := range p.Operations {
		if op.Type == OpCreate && filepath.Base(op.Path) == "new.txt" {
			created = true
		}
	}
	if !created {
		t.Errorf("no create of new.txt planned: %v", p.Operations)
	}
}

func TestOpenContentCarriesASourcesError(t *testing.T) {
	id := c4.Identify(strings.NewReader("x"))
	served := readSource{open: func(c4.ID) (io.ReadCloser, error) {
		return ioutil.NopCloser(strings.NewReader("x")), nil
	}}
	for _, tc := range []struct {
		name     string
		sources  []ContentSource
		wantErr  error // nil: opens
		notExist bool
	}{
		{"none holds it", []ContentSource{readSource{open: notHere}, readSource{open: notHere}}, os.ErrNotExist, true},
		{"one refuses after one lacks it", []ContentSource{readSource{open: notHere}, readSource{open: refused}}, errStoreRefused, false},
		{"one refuses before one lacks it", []ContentSource{readSource{open: refused}, readSource{open: notHere}}, errStoreRefused, false},
		{"one refuses, a later one serves", []ContentSource{readSource{open: refused}, served}, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &Reconciler{sources: tc.sources}
			rc, _, err := r.openContent(id)
			if tc.wantErr == nil {
				if err != nil {
					t.Fatalf("openContent: %v; a later source serves it", err)
				}
				rc.Close()
				return
			}
			if err == nil {
				rc.Close()
				t.Fatal("openContent: no error")
			}
			if !errors.Is(err, tc.wantErr) {
				t.Errorf("openContent error %q, want %q", err, tc.wantErr)
			}
			if errors.Is(err, os.ErrNotExist) != tc.notExist {
				t.Errorf("openContent error %q: not-exist is %v, want %v", err, !tc.notExist, tc.notExist)
			}
		})
	}
}

// The known limit: a source that says it holds the object (Has) and then
// refuses the read fails in Apply, not in Plan. The error Apply names is
// the source's own; through 1.0.26 it was "file does not exist".
func TestApplyNamesTheErrorASourceGave(t *testing.T) {
	m, dst, id, _ := contentTarget(t)
	r := New(WithSource(readSource{has: map[c4.ID]bool{id: true}, open: refused}))
	p, err := r.Plan(m, dst)
	if err != nil {
		t.Fatalf("Plan: %v; Has said held, so the plan proceeds", err)
	}
	res, err := r.Apply(p, dst)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if len(res.Errors) == 0 {
		t.Fatal("Apply reported no error for content the source refused")
	}
	all := ""
	for _, e := range res.Errors {
		all += e.Error() + "\n"
	}
	if !strings.Contains(all, errStoreRefused.Error()) {
		t.Errorf("Apply errors do not name the source's error:\n%s", all)
	}
	if strings.Contains(all, "file does not exist") {
		t.Errorf("Apply errors say the file does not exist:\n%s", all)
	}
}

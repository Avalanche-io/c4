package reconcile

import (
	"bytes"
	"errors"
	"io"
	"io/ioutil"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/c4m"
)

// With store-before-removing on (WithStoreRemovals), a file is removed
// only after its bytes are in the store. Anything that prevents or fails
// that store keeps the file and reports it in Result.Errors. Through
// 1.0.26 a failed Put was reported and the file removed anyway, a file
// that could not be opened was removed silently, and a file with no
// content ID in the plan was removed without being stored.

// memSaver is a Saver over a map. Put refuses every object when full is
// set, and any object whose bytes are listed in refuse.
type memSaver struct {
	objects map[c4.ID][]byte
	refuse  map[c4.ID]bool
	full    bool
	puts    int
}

func newMemSaver() *memSaver {
	return &memSaver{objects: map[c4.ID][]byte{}, refuse: map[c4.ID]bool{}}
}

func (s *memSaver) Has(id c4.ID) bool { _, ok := s.objects[id]; return ok }

func (s *memSaver) Put(r io.Reader) (c4.ID, error) {
	s.puts++
	data, err := ioutil.ReadAll(r)
	if err != nil {
		return c4.ID{}, err
	}
	id := c4.Identify(bytes.NewReader(data))
	if s.full || s.refuse[id] {
		return c4.ID{}, errors.New("store full")
	}
	s.objects[id] = data
	return id, nil
}

// targetKeeping returns a description holding only keep.txt, written
// into dir with the description's time so the plan leaves it alone.
func targetKeeping(t *testing.T, dir string) *c4m.Manifest {
	t.Helper()
	id := writeFile(t, dir, "keep.txt", "keeper")
	m := buildManifest(t, []testEntry{{name: "keep.txt", content: "keeper", id: id, mode: 0644}})
	ts := m.Entries[0].Timestamp
	os.Chtimes(filepath.Join(dir, "keep.txt"), ts, ts)
	return m
}

func applyStoringRemovals(t *testing.T, s Saver, target *c4m.Manifest, dir string) *Result {
	t.Helper()
	r := New(WithStoreRemovals(s))
	plan, err := r.Plan(target, dir)
	if err != nil {
		t.Fatal(err)
	}
	res, err := r.Apply(plan, dir)
	if err != nil {
		t.Fatalf("Apply returned err=%v; a kept file is reported in Result.Errors, not as Apply's error", err)
	}
	return res
}

func requireOnDisk(t *testing.T, path, content string) {
	t.Helper()
	data, err := ioutil.ReadFile(path)
	if err != nil {
		t.Fatalf("%s is gone (%v); its bytes were never stored", filepath.Base(path), err)
	}
	if string(data) != content {
		t.Fatalf("%s holds %q, want %q", filepath.Base(path), data, content)
	}
}

// requireKeptError checks Errors holds exactly one error, naming path.
func requireKeptError(t *testing.T, res *Result, path string) {
	t.Helper()
	if len(res.Errors) != 1 {
		t.Fatalf("Errors = %v, want exactly one, naming %s", res.Errors, path)
	}
	if !strings.Contains(res.Errors[0].Error(), path) {
		t.Fatalf("error %q does not name %s", res.Errors[0], path)
	}
}

func skipUnlessChmodBlocksReads(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("a mode does not block reads on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("root reads a file whatever its mode")
	}
}

// 1. Put fails: the file stays, is not counted removed, and is reported.
func TestStoreRemovalsKeepsFileWhenPutFails(t *testing.T) {
	dir := t.TempDir()
	target := targetKeeping(t, dir)
	only := filepath.Join(dir, "only-copy.txt")
	writeFile(t, dir, "only-copy.txt", "the only copy")

	s := newMemSaver()
	s.full = true
	res := applyStoringRemovals(t, s, target, dir)

	requireOnDisk(t, only, "the only copy")
	if res.Removed != 0 {
		t.Errorf("Removed = %d, want 0", res.Removed)
	}
	requireKeptError(t, res, only)
	requireOnDisk(t, filepath.Join(dir, "keep.txt"), "keeper")
}

// 2. The file cannot be opened for the store: it stays and is reported.
// Two ways in. The plan hashed the file, which became unreadable before
// Apply (the plan carries its content ID); or it was unreadable when
// planned (the plan carries no content ID).
func TestStoreRemovalsKeepsFileThatCannotBeOpened(t *testing.T) {
	skipUnlessChmodBlocksReads(t)
	for _, when := range []string{"after the plan", "before the plan"} {
		t.Run(when, func(t *testing.T) {
			dir := t.TempDir()
			target := targetKeeping(t, dir)
			locked := filepath.Join(dir, "locked.txt")
			writeFile(t, dir, "locked.txt", "unreadable")
			defer os.Chmod(locked, 0644)

			s := newMemSaver()
			r := New(WithStoreRemovals(s))
			if when == "before the plan" {
				os.Chmod(locked, 0)
			}
			plan, err := r.Plan(target, dir)
			if err != nil {
				t.Fatal(err)
			}
			if when == "after the plan" {
				os.Chmod(locked, 0)
			}
			res, err := r.Apply(plan, dir)
			if err != nil {
				t.Fatalf("Apply: %v", err)
			}

			if _, err := os.Lstat(locked); err != nil {
				t.Fatalf("locked.txt is gone (%v); its bytes were never stored", err)
			}
			os.Chmod(locked, 0644)
			requireOnDisk(t, locked, "unreadable")
			if res.Removed != 0 {
				t.Errorf("Removed = %d, want 0", res.Removed)
			}
			requireKeptError(t, res, locked)
		})
	}
}

// 3. A remove with no content ID. Storing needs no ID: Put files the
// bytes under the ID they have. So the file is stored and then removed,
// never removed unstored.
func TestStoreRemovalsStoresAFileWithNoContentID(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "unhashed.txt")
	id := writeFile(t, dir, "unhashed.txt", "never hashed")

	s := newMemSaver()
	r := New(WithStoreRemovals(s))
	plan := &Plan{Operations: []Operation{{Type: OpRemove, Path: path}}}
	res, err := r.Apply(plan, dir)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if len(res.Errors) != 0 {
		t.Fatalf("Errors = %v", res.Errors)
	}
	if !s.Has(id) {
		if _, err := os.Lstat(path); err != nil {
			t.Fatal("unhashed.txt was removed and its bytes are not in the store")
		}
		t.Fatal("unhashed.txt was not stored")
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("unhashed.txt was stored but not removed (%v)", err)
	}
	if res.Removed != 1 {
		t.Errorf("Removed = %d, want 1", res.Removed)
	}

	// And with the store refusing it, it stays.
	writeFile(t, dir, "unhashed.txt", "never hashed")
	s2 := newMemSaver()
	s2.full = true
	res, err = New(WithStoreRemovals(s2)).Apply(plan, dir)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	requireOnDisk(t, path, "never hashed")
	if res.Removed != 0 {
		t.Errorf("Removed = %d, want 0", res.Removed)
	}
	requireKeptError(t, res, path)
}

// 4. A folder being removed, one file inside it unstorable: that file and
// the folders above it stay, everything else goes. The folders kept
// because they still hold it are counted as skipped, not as failures:
// the one error names the file.
func TestStoreRemovalsKeepsUnstorableFileAndItsFolders(t *testing.T) {
	dir := t.TempDir()
	target := targetKeeping(t, dir)
	writeFile(t, dir, "gone/c.txt", "c")
	writeFile(t, dir, "gone/sub/a.txt", "a")
	badID := writeFile(t, dir, "gone/sub/b.txt", "b, refused by the store")
	writeFile(t, dir, "gone/other/d.txt", "d")
	writeFile(t, dir, "top.txt", "top")

	s := newMemSaver()
	s.refuse[badID] = true
	res := applyStoringRemovals(t, s, target, dir)

	bad := filepath.Join(dir, "gone", "sub", "b.txt")
	requireOnDisk(t, bad, "b, refused by the store")
	requireKeptError(t, res, bad)
	for _, gone := range []string{"top.txt", "gone/c.txt", "gone/sub/a.txt", "gone/other/d.txt", "gone/other"} {
		if _, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(gone))); !os.IsNotExist(err) {
			t.Errorf("%s still exists (%v)", gone, err)
		}
	}
	for _, d := range []string{"gone", "gone/sub"} {
		if fi, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(d))); err != nil || !fi.IsDir() {
			t.Errorf("folder %s, which holds the kept file, is gone (%v)", d, err)
		}
	}
	// top, c, a, d, and the folder other/.
	if res.Removed != 5 {
		t.Errorf("Removed = %d, want 5", res.Removed)
	}
	// gone/ and gone/sub/, kept because they are not empty.
	if res.Skipped != 2 {
		t.Errorf("Skipped = %d, want 2", res.Skipped)
	}
	for _, c := range []string{"top", "c", "a", "d"} {
		if !s.Has(c4.Identify(strings.NewReader(c))) {
			t.Errorf("%s was removed without being stored", c)
		}
	}
}

// 5. Control: with the store working, a removed file's bytes are stored
// and it is removed, as before.
func TestStoreRemovalsStoresThenRemoves(t *testing.T) {
	dir := t.TempDir()
	target := targetKeeping(t, dir)
	only := filepath.Join(dir, "only-copy.txt")
	id := writeFile(t, dir, "only-copy.txt", "the only copy")
	stored := writeFile(t, dir, "stored.txt", "already stored")

	s := newMemSaver()
	s.objects[stored] = []byte("already stored")
	res := applyStoringRemovals(t, s, target, dir)

	if len(res.Errors) != 0 {
		t.Fatalf("Errors = %v", res.Errors)
	}
	if res.Removed != 2 {
		t.Errorf("Removed = %d, want 2", res.Removed)
	}
	if !s.Has(id) {
		t.Error("only-copy.txt was not stored")
	}
	if s.puts != 1 {
		t.Errorf("Put called %d times, want 1 (stored.txt was already in the store)", s.puts)
	}
	if _, err := os.Lstat(only); !os.IsNotExist(err) {
		t.Errorf("only-copy.txt still exists (%v)", err)
	}
}

// 6. The plan's content ID is a claim about the bytes when it was made,
// not when Apply removes them. A file rewritten between Plan and Apply,
// whose planned bytes the store already holds, has new bytes the store
// does not: they are stored before the file goes.
func TestStoreRemovalsStoresTheBytesBeingRemoved(t *testing.T) {
	dir := t.TempDir()
	target := targetKeeping(t, dir)
	path := filepath.Join(dir, "rewritten.txt")
	old := writeFile(t, dir, "rewritten.txt", "planned bytes")

	s := newMemSaver()
	s.objects[old] = []byte("planned bytes")
	r := New(WithStoreRemovals(s))
	plan, err := r.Plan(target, dir)
	if err != nil {
		t.Fatal(err)
	}
	now := writeFile(t, dir, "rewritten.txt", "bytes written after the plan")
	res, err := r.Apply(plan, dir)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if len(res.Errors) != 0 {
		t.Fatalf("Errors = %v", res.Errors)
	}
	if !s.Has(now) {
		if _, err := os.Lstat(path); err != nil {
			t.Fatal("rewritten.txt was removed and its present bytes are not in the store")
		}
		t.Fatal("rewritten.txt's present bytes were not stored")
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Errorf("rewritten.txt still exists (%v)", err)
	}
}

// batchSaver queues each Put for a barrier, as a batch-mode store does,
// and counts a queued object as held. Its barrier fails when broken.
type batchSaver struct {
	memSaver
	queued map[c4.ID][]byte
	broken bool
}

func (s *batchSaver) Has(id c4.ID) bool {
	_, q := s.queued[id]
	return q || s.memSaver.Has(id)
}

func (s *batchSaver) Put(r io.Reader) (c4.ID, error) {
	data, err := ioutil.ReadAll(r)
	if err != nil {
		return c4.ID{}, err
	}
	id := c4.Identify(bytes.NewReader(data))
	s.queued[id] = data
	return id, nil
}

func (s *batchSaver) Sync() error {
	if s.broken {
		return errors.New("barrier: permission denied")
	}
	for id, data := range s.queued {
		s.objects[id] = data
		delete(s.queued, id)
	}
	return nil
}

// 7. A store that batches writes holds nothing until its barrier: the
// barrier runs before the file goes, and when it fails the file stays.
// That covers an object queued earlier (by a prior-state capture whose
// barrier failed) as well as one queued by the removal itself.
func TestStoreRemovalsWaitsForTheBarrier(t *testing.T) {
	for _, queuedEarlier := range []bool{false, true} {
		dir := t.TempDir()
		target := targetKeeping(t, dir)
		only := filepath.Join(dir, "only-copy.txt")
		id := writeFile(t, dir, "only-copy.txt", "the only copy")

		s := &batchSaver{memSaver: *newMemSaver(), queued: map[c4.ID][]byte{}, broken: true}
		if queuedEarlier {
			s.queued[id] = []byte("the only copy")
		}
		res := applyStoringRemovals(t, s, target, dir)
		requireOnDisk(t, only, "the only copy")
		if res.Removed != 0 {
			t.Errorf("queued earlier %v: Removed = %d, want 0", queuedEarlier, res.Removed)
		}
		requireKeptError(t, res, only)

		s.broken = false
		res = applyStoringRemovals(t, s, target, dir)
		if len(res.Errors) != 0 || res.Removed != 1 || !s.memSaver.Has(id) {
			t.Errorf("queued earlier %v, barrier working: Removed = %d, Errors = %v, published = %v",
				queuedEarlier, res.Removed, res.Errors, s.memSaver.Has(id))
		}
	}
}

// 8. A remove whose path can't be examined: the folder above the planned
// file became a plain file after the plan, so Lstat fails with "not a
// directory", not "does not exist". Nothing is removed, the error names
// the path, and Apply does not panic. (A folder of mode 000 doesn't reach
// this: reconcile opens such a folder itself, and Lstat succeeds.)
func TestStoreRemovalsReportsAPathItCannotExamine(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("on Windows a path through a file reads as not found")
	}
	for _, dry := range []bool{false, true} {
		dir := t.TempDir()
		target := targetKeeping(t, dir)
		sub := filepath.Join(dir, "sub")
		writeFile(t, dir, "sub/only-copy.txt", "the only copy")

		r := New(WithStoreRemovals(newMemSaver()), WithDryRun(dry))
		plan, err := r.Plan(target, dir)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(sub); err != nil {
			t.Fatal(err)
		}
		if err := ioutil.WriteFile(sub, []byte("now a file"), 0644); err != nil {
			t.Fatal(err)
		}

		var res *Result
		func() {
			defer func() {
				if p := recover(); p != nil {
					t.Fatalf("dry run %v: Apply panicked: %v", dry, p)
				}
			}()
			res, err = r.Apply(plan, dir)
		}()
		if err != nil {
			t.Fatalf("dry run %v: Apply: %v", dry, err)
		}
		requireOnDisk(t, sub, "now a file")
		if res.Removed != 0 {
			t.Errorf("dry run %v: Removed = %d, want 0", dry, res.Removed)
		}
		var named int
		for _, e := range res.Errors {
			if strings.Contains(e.Error(), filepath.Join(sub, "only-copy.txt")) {
				named++
			}
		}
		if named != 1 {
			t.Errorf("dry run %v: Errors = %v, want one naming %s", dry, res.Errors, filepath.Join(sub, "only-copy.txt"))
		}
	}
}

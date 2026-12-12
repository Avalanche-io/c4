package main

import (
	"bytes"
	"errors"
	"io"
	"io/ioutil"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/scan"
	"github.com/Avalanche-io/c4/store"
)

// c4 patch changes the destination only once the bytes of every file it
// will remove or overwrite are in the store, published and readable back:
// the prior-state capture's (by default), or the removal's own with -s
// --no-store. Otherwise nothing changes (with --no-store, nothing but
// what can go without that file), the run exits nonzero, no prior state
// is claimed, and the file is named.
//
// Through 1.0.26, with the store refusing the only copy's object (or a
// folder squatting on its path, or the file unreadable), the file was
// removed: the capture's failed barrier was a warning, the store counted
// an unpublished or squatted object as held, an unreadable file was
// skipped as having nothing to store, "prior state stored" was printed,
// and the run exited 0.

const onlyCopy = "the only copy"

// destSnapshot records every path under root with its mode and bytes, or
// that its bytes could not be read.
func destSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			t.Fatalf("walk %s: %v", p, err)
		}
		rel, _ := filepath.Rel(root, p)
		v := info.Mode().String()
		if info.Mode().IsRegular() {
			if data, err := ioutil.ReadFile(p); err != nil {
				v += " unreadable"
			} else {
				v += " " + string(data)
			}
		}
		out[filepath.ToSlash(rel)] = v
		return nil
	})
	return out
}

func only(snap map[string]string) map[string]string {
	return map[string]string{"only-copy.txt": snap["only-copy.txt"]}
}

// patchCase lays out target/ (keep.txt, sub/new.txt) and dest/ (keep.txt,
// only-copy.txt, sub/old.txt, sub/deep/d.txt) with a store, and returns
// the patch's target argument for form: a c4m file, the folder, or a
// stored C4 ID for -r.
func patchCase(t *testing.T, bin, form string) (env map[string]string, storeDir, dest, tgt string) {
	t.Helper()
	dir := t.TempDir()
	storeDir = filepath.Join(dir, "store")
	env = map[string]string{"C4_STORE": storeDir}
	target := filepath.Join(dir, "target")
	dest = filepath.Join(dir, "dest")
	writeTree(t, target, map[string]string{"keep.txt": "keeper", "sub/new.txt": "new"})
	writeTree(t, dest, map[string]string{
		"keep.txt": "keeper", "only-copy.txt": onlyCopy,
		"sub/old.txt": "old", "sub/deep/d.txt": "deep bytes",
	})
	switch form {
	case "c4m":
		out, stderr, code := runC4WithEnv(t, bin, env, "id", "-s", target)
		if code != 0 {
			t.Fatalf("id -s exit %d: %s", code, stderr)
		}
		tgt = filepath.Join(dir, "target.c4m")
		if err := os.WriteFile(tgt, []byte(out), 0644); err != nil {
			t.Fatal(err)
		}
	case "dir":
		// Stored before the fault goes in, as the other forms are, so the
		// scan of the target under the fault stores nothing new. Its
		// listings' C4 IDs change with each run's file times, and one
		// landing in a faulted shard made the scan's own barrier fail
		// first (fatal since the barrier rule): right behaviour, but not
		// the failure these cases are about, about 1 run in 150.
		_, stderr, code := runC4WithEnv(t, bin, env, "id", "-s", target)
		if code != 0 {
			t.Fatalf("id -s exit %d: %s", code, stderr)
		}
		tgt = target
	case "revert":
		_, stderr, code := runC4WithEnv(t, bin, env, "id", "-s", target)
		if code != 0 {
			t.Fatalf("id -s exit %d: %s", code, stderr)
		}
		tgt = storedID(t, stderr)
	}
	return env, storeDir, dest, tgt
}

func patchArgs(form string, flags []string, tgt, dest string) []string {
	args := append([]string{"patch"}, flags...)
	if form == "revert" {
		args = append(args, "-r")
	}
	return append(args, tgt, dest)
}

var patchFlagSets = [][]string{{}, {"-s"}, {"-s", "--no-store"}}

func TestPatchChangesNothingWhenTheOnlyCopyIsNotStored(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a mode does not refuse access on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("root reads and writes whatever the mode")
	}
	bin := buildC4(t)
	onlyID := c4.Identify(strings.NewReader(onlyCopy)).String()

	faults := map[string]func(t *testing.T, storeDir, dest string){
		// The store's trie routes the only copy's C4 ID into a read-only
		// shard; every other object lands beside it.
		"unwritable shard": func(t *testing.T, storeDir, dest string) {
			shard := filepath.Join(storeDir, "c4", onlyID[2:4])
			if err := os.MkdirAll(shard, 0755); err != nil {
				t.Fatal(err)
			}
			os.Chmod(shard, 0555)
			t.Cleanup(func() { os.Chmod(shard, 0755) })
		},
		"unreadable file": func(t *testing.T, storeDir, dest string) {
			p := filepath.Join(dest, "only-copy.txt")
			os.Chmod(p, 0)
			t.Cleanup(func() { os.Chmod(p, 0644) })
		},
		// A folder at the object's path, which the store's Has took for
		// the object through 1.0.26.
		"folder at the object's path": func(t *testing.T, storeDir, dest string) {
			if err := os.MkdirAll(filepath.Join(storeDir, onlyID), 0755); err != nil {
				t.Fatal(err)
			}
		},
	}
	for _, fault := range []string{"unwritable shard", "unreadable file", "folder at the object's path"} {
		for _, form := range []string{"c4m", "dir", "revert"} {
			for _, flags := range patchFlagSets {
				// With no capture, only the removal's own store stands
				// between the file and its loss. For a folder at the
				// object's path that is the store's Has, which no longer
				// takes the folder for the object.
				noCapture := len(flags) == 2
				name := strings.TrimSpace(fault + "/" + form + " " + strings.Join(flags, " "))
				t.Run(name, func(t *testing.T) {
					env, storeDir, dest, tgt := patchCase(t, bin, form)
					faults[fault](t, storeDir, dest)
					before := destSnapshot(t, dest)

					_, stderr, code := runC4WithEnv(t, bin, env, patchArgs(form, flags, tgt, dest)...)

					after := destSnapshot(t, dest)
					if noCapture {
						// No capture: the rest of the reconcile goes ahead,
						// and only the file whose bytes weren't stored stays.
						before, after = only(before), only(after)
					}
					if !reflect.DeepEqual(before, after) {
						t.Fatalf("the destination changed, exit %d:\nbefore %v\nafter  %v\n%s", code, before, after, stderr)
					}
					if code == 0 {
						t.Fatalf("exit 0:\n%s", stderr)
					}
					if strings.Contains(stderr, "prior state stored") {
						t.Fatalf("claimed a prior state the store does not hold:\n%s", stderr)
					}
					if !strings.Contains(stderr, "only-copy.txt") {
						t.Fatalf("the message does not name only-copy.txt:\n%s", stderr)
					}
				})
			}
		}
	}
}

// Control: with the store working, the prior state the run reports is
// the destination as it was. `c4 patch -r <that ID>` gives back the prior
// scan byte for byte.
func TestPatchPriorStateRevertsToThePriorScan(t *testing.T) {
	bin := buildC4(t)
	for _, form := range []string{"c4m", "dir", "revert"} {
		for _, flags := range patchFlagSets[:2] {
			name := strings.TrimSpace(form + " " + strings.Join(flags, " "))
			t.Run(name, func(t *testing.T) {
				env, _, dest, tgt := patchCase(t, bin, form)
				prior, stderr, code := runC4WithEnv(t, bin, env, "id", dest)
				if code != 0 {
					t.Fatalf("id exit %d: %s", code, stderr)
				}
				_, stderr, code = runC4WithEnv(t, bin, env, patchArgs(form, flags, tgt, dest)...)
				if code != 0 {
					t.Fatalf("patch exit %d: %s", code, stderr)
				}
				if _, err := os.Stat(filepath.Join(dest, "only-copy.txt")); !os.IsNotExist(err) {
					t.Fatalf("only-copy.txt was not removed (%v)", err)
				}
				revert := revertCommand(t, stderr)
				if _, stderr, code := runC4WithEnv(t, bin, env, revert...); code != 0 {
					t.Fatalf("%v exit %d: %s", revert, code, stderr)
				}
				back, stderr, code := runC4WithEnv(t, bin, env, "id", dest)
				if code != 0 {
					t.Fatalf("id exit %d: %s", code, stderr)
				}
				if back != prior {
					t.Fatalf("revert did not give back the prior scan:\nprior\n%s\nback\n%s", prior, back)
				}
			})
		}
	}
}

// The prior state is the destination's description as well as its bytes.
// A store that refuses the description itself (its barrier fails on it)
// leaves nothing to revert to: nothing changes, and no prior state is
// claimed. The file the reconcile removes is already in the store, so
// only the barrier's failure can stop the run.
func TestPatchChangesNothingWhenThePriorStateIsNotStored(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a folder's mode does not refuse writes on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("root writes into a read-only folder")
	}
	bin := buildC4(t)
	for _, form := range []string{"c4m", "dir", "revert"} {
		t.Run(form, func(t *testing.T) {
			dir := t.TempDir()
			storeDir := filepath.Join(dir, "store")
			env := map[string]string{"C4_STORE": storeDir}
			target := filepath.Join(dir, "target")
			dest := filepath.Join(dir, "dest")
			held := filepath.Join(dir, "held")
			writeTree(t, target, map[string]string{"keep.txt": "keeper"})
			writeTree(t, dest, map[string]string{"keep.txt": "keeper", "sub/old.txt": "old"})
			writeTree(t, held, map[string]string{"old.txt": "old"})
			if _, stderr, code := runC4WithEnv(t, bin, env, "id", "-s", held); code != 0 {
				t.Fatalf("id -s exit %d: %s", code, stderr)
			}
			var tgt string
			out, stderr, code := runC4WithEnv(t, bin, env, "id", "-s", target)
			if code != 0 {
				t.Fatalf("id -s exit %d: %s", code, stderr)
			}
			switch form {
			case "c4m":
				tgt = filepath.Join(dir, "target.c4m")
				if err := os.WriteFile(tgt, []byte(out), 0644); err != nil {
					t.Fatal(err)
				}
			case "dir":
				tgt = target
			case "revert":
				tgt = storedID(t, stderr)
			}

			// The prior state's C4 ID, learned in a store of its own, and
			// the shard the real store would publish it in made read-only.
			probe := map[string]string{"C4_STORE": filepath.Join(dir, "probe")}
			_, stderr, code = runC4WithEnv(t, bin, probe, "id", "-s", dest)
			if code != 0 {
				t.Fatalf("id -s exit %d: %s", code, stderr)
			}
			prior := storedID(t, stderr)
			shard := filepath.Join(storeDir, "c4", prior[2:4])
			if err := os.MkdirAll(shard, 0755); err != nil {
				t.Fatal(err)
			}
			os.Chmod(shard, 0555)
			defer os.Chmod(shard, 0755)

			before := destSnapshot(t, dest)
			_, stderr, code = runC4WithEnv(t, bin, env, patchArgs(form, nil, tgt, dest)...)
			if after := destSnapshot(t, dest); !reflect.DeepEqual(before, after) {
				t.Fatalf("the destination changed, exit %d:\nbefore %v\nafter  %v\n%s", code, before, after, stderr)
			}
			if code == 0 || strings.Contains(stderr, "prior state stored") {
				t.Fatalf("exit %d:\n%s", code, stderr)
			}
		})
	}
}

// queueStore is an in-memory store that batches as the folder store does:
// Put queues an object for the barrier, and Has and Open count and serve
// queued objects. Its barrier fails when broken. lies makes Has claim an
// object Open cannot serve.
type queueStore struct {
	*store.RAM
	queued map[c4.ID][]byte
	broken bool
	lies   c4.ID
}

func (q *queueStore) Has(id c4.ID) bool {
	_, ok := q.queued[id]
	return ok || id == q.lies || q.RAM.Has(id)
}

func (q *queueStore) Open(id c4.ID) (io.ReadCloser, error) {
	if data, ok := q.queued[id]; ok {
		return ioutil.NopCloser(bytes.NewReader(data)), nil
	}
	return q.RAM.Open(id)
}

func (q *queueStore) Put(r io.Reader) (c4.ID, error) {
	data, err := ioutil.ReadAll(r)
	if err != nil {
		return c4.ID{}, err
	}
	id := c4.Identify(bytes.NewReader(data))
	q.queued[id] = data
	return id, nil
}

func (q *queueStore) Sync() error {
	if q.broken {
		return errors.New("barrier failed")
	}
	for id, data := range q.queued {
		if _, err := q.RAM.Put(bytes.NewReader(data)); err != nil {
			return err
		}
		delete(q.queued, id)
	}
	return nil
}

// capturePreState checks the store it is handed, whatever store the
// configuration names, and reports a prior state it could not store as an
// error, leaving the exit to its caller.
func TestCapturePreStateChecksTheStoreItIsHanded(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	dest := filepath.Join(dir, "dest")
	writeTree(t, target, map[string]string{"keep.txt": "keeper"})
	writeTree(t, dest, map[string]string{"keep.txt": "keeper", "only-copy.txt": onlyCopy})
	onlyID := c4.Identify(strings.NewReader(onlyCopy))
	scanBoth := func() (cur, tgt *c4m.Manifest) {
		return resolveManifestOrDir(dest, scan.ModeFull), resolveManifestOrDir(target, scan.ModeFull)
	}

	for _, tc := range []struct {
		name  string
		s     store.Store
		fails bool
	}{
		{"in-memory store", store.NewRAM(), false},
		{"batching store", &queueStore{RAM: store.NewRAM(), queued: map[c4.ID][]byte{}}, false},
		{"batching store whose barrier fails", &queueStore{RAM: store.NewRAM(), queued: map[c4.ID][]byte{}, broken: true}, true},
		{"store whose Has lies", &queueStore{RAM: store.NewRAM(), queued: map[c4.ID][]byte{}, lies: onlyID}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cur, tgt := scanBoth()
			id, err := capturePreState(tc.s, cur, tgt, dest)
			if !tc.fails {
				if err != nil || id.IsNil() {
					t.Fatalf("id %v, err %v", id, err)
				}
				if rc, err := tc.s.Open(onlyID); err != nil {
					t.Fatalf("only-copy.txt's bytes are not in the handed store: %v", err)
				} else {
					rc.Close()
				}
				return
			}
			if err == nil || !id.IsNil() {
				t.Fatalf("id %v, err %v: want an error and no prior state", id, err)
			}
			if !strings.Contains(err.Error(), "only-copy.txt") {
				t.Fatalf("error does not name only-copy.txt: %v", err)
			}
		})
	}
}

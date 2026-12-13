package main

import (
	"io/ioutil"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// c4 patch tells content a store lacks from content it can't read. Each
// state is a real run of c4 patch on a target needing new.txt, on a folder
// store and on a local fake S3 (loopback only): absent is "Missing content",
// present is written, and a store that can't be read refuses the run
// before anything changes, naming the C4 ID and the store's own error.
// Through 1.0.26, an unreadable store was
// reported as "Missing content", and an object whose read the store
// refused after saying it held it failed in Apply as "file does not exist".

// readFakeS3 stores PUTs and serves HEAD and GET; an object whose key ends
// with a denied C4 ID is answered 403 AccessDenied. Loopback only.
type readFakeS3 struct {
	mu      sync.Mutex
	objects map[string][]byte
	denied  map[string]bool
	srv     *httptest.Server
}

func newReadFakeS3(t *testing.T) *readFakeS3 {
	t.Helper()
	f := &readFakeS3{objects: map[string][]byte{}, denied: map[string]bool{}}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := ioutil.ReadAll(r.Body)
		f.mu.Lock()
		defer f.mu.Unlock()
		for id := range f.denied {
			if strings.HasSuffix(r.URL.Path, id) {
				w.WriteHeader(http.StatusForbidden)
				if r.Method != "HEAD" {
					w.Write([]byte("<Error><Code>AccessDenied</Code><Message>Access Denied</Message></Error>"))
				}
				return
			}
		}
		switch r.Method {
		case "PUT":
			f.objects[r.URL.Path] = body
		case "HEAD", "GET":
			b, ok := f.objects[r.URL.Path]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				if r.Method == "GET" {
					w.Write([]byte("<Error><Code>NoSuchKey</Code><Message>The specified key does not exist.</Message></Error>"))
				}
				return
			}
			w.Write(b)
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *readFakeS3) url() string {
	return "s3://bucket/c4/?region=us-east-1&endpoint=" + f.srv.URL
}

// drop removes every object whose key ends with id.
func (f *readFakeS3) drop(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for k := range f.objects {
		if strings.HasSuffix(k, id) {
			delete(f.objects, k)
		}
	}
}

func (f *readFakeS3) deny(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.denied[id] = true
}

// readCase makes t/{keep.txt, new.txt} and d/{keep.txt}, stores t with
// c4 id -s under env, writes c4's own output to T.c4m, and returns its
// path, d, and new.txt's C4 ID.
func readCase(t *testing.T, bin string, env map[string]string) (string, string, string) {
	t.Helper()
	root := t.TempDir()
	src := filepath.Join(root, "t")
	dst := filepath.Join(root, "d")
	stamp := time.Date(2021, 3, 4, 5, 6, 0, 0, time.UTC)
	for _, d := range []string{src, dst} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	for path, body := range map[string]string{
		filepath.Join(src, "keep.txt"): "keep\n",
		filepath.Join(src, "new.txt"):  "new\n",
		filepath.Join(dst, "keep.txt"): "keep\n",
	} {
		if err := ioutil.WriteFile(path, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(path, stamp, stamp)
	}
	os.Chtimes(src, stamp, stamp)
	os.Chtimes(dst, stamp, stamp)
	out, stderr, code := runC4WithEnv(t, bin, env, "id", "-s", src)
	if code != 0 {
		t.Fatalf("c4 id -s: rc %d: %s", code, stderr)
	}
	target := filepath.Join(root, "T.c4m")
	if err := ioutil.WriteFile(target, []byte(out), 0644); err != nil {
		t.Fatal(err)
	}
	newID := ""
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Fields(line); len(f) >= 5 && f[3] == "new.txt" {
			newID = f[len(f)-1]
		}
	}
	if !strings.HasPrefix(newID, "c4") {
		t.Fatalf("no C4 ID for new.txt in:\n%s", out)
	}
	return target, dst, newID
}

// storeObject finds id's object file under a folder store.
func storeObject(t *testing.T, root, id string) string {
	t.Helper()
	found := ""
	filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && info.Name() == id {
			found = p
		}
		return nil
	})
	if found == "" {
		t.Fatalf("object %s is not in the store at %s", id, root)
	}
	return found
}

func skipPermissionCases(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("mode bits don't refuse a read on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("root reads through mode bits")
	}
}

// expectRead checks one run's outcome for state: "absent", "present" or
// "unreadable", with realErr the store's own words for the last.
func expectRead(t *testing.T, state, id, dst string, stderr string, code int, realErr string) {
	t.Helper()
	_, statErr := os.Stat(filepath.Join(dst, "new.txt"))
	written := statErr == nil
	switch state {
	case "absent":
		if code != 1 || !strings.Contains(stderr, "Missing content for 1 entries") || !strings.Contains(stderr, id) {
			t.Errorf("absent: rc %d, want 1 with \"Missing content for 1 entries\" naming %s:\n%s", code, id, stderr)
		}
		if strings.Contains(stderr, "can't read") {
			t.Errorf("absent: content no store holds reported as unreadable:\n%s", stderr)
		}
	case "present":
		if code != 0 || !written {
			t.Errorf("present: rc %d, new.txt written %v; want rc 0 and written:\n%s", code, written, stderr)
		}
		return
	case "unreadable":
		if code != 1 || !strings.Contains(stderr, id) || !strings.Contains(stderr, realErr) {
			t.Errorf("unreadable: rc %d, want 1 naming %s and %q:\n%s", code, id, realErr, stderr)
		}
		if strings.Contains(stderr, "Missing content") {
			t.Errorf("unreadable: a store that couldn't be read reported as lacking the content:\n%s", stderr)
		}
	}
	if written {
		t.Errorf("%s: new.txt written by a refused run", state)
	}
}

func TestPatchTellsUnreadableFromAbsentFolderStore(t *testing.T) {
	skipPermissionCases(t)
	bin := buildC4(t)
	for _, state := range []string{"absent", "present", "unreadable"} {
		t.Run(state, func(t *testing.T) {
			st := filepath.Join(t.TempDir(), "store")
			env := map[string]string{"HOME": t.TempDir(), "C4_STORE": st}
			target, dst, id := readCase(t, bin, env)
			switch state {
			case "absent":
				if err := os.Remove(storeObject(t, st, id)); err != nil {
					t.Fatal(err)
				}
			case "unreadable":
				if err := os.Chmod(st, 0); err != nil {
					t.Fatal(err)
				}
				defer os.Chmod(st, 0755)
			}
			_, stderr, code := runC4WithEnv(t, bin, env, "patch", "--no-store", target, dst+"/")
			expectRead(t, state, id, dst, stderr, code, "permission denied")
		})
	}
}

func TestPatchTellsUnreadableFromAbsentS3Store(t *testing.T) {
	bin := buildC4(t)
	for _, state := range []string{"absent", "present", "unreadable"} {
		for _, flag := range []string{"--no-store", ""} {
			name := state + " " + flag
			if flag == "" {
				name = state + " default"
			}
			t.Run(name, func(t *testing.T) {
				fake := newReadFakeS3(t)
				env := s3Env(t.TempDir(), fake.url())
				target, dst, id := readCase(t, bin, env)
				switch state {
				case "absent":
					fake.drop(id)
				case "unreadable":
					fake.deny(id)
				}
				args := []string{"patch", target, dst + "/"}
				if flag != "" {
					args = []string{"patch", flag, target, dst + "/"}
				}
				_, stderr, code := runC4WithEnv(t, bin, env, args...)
				expectRead(t, state, id, dst, stderr, code, "AccessDenied")
			})
		}
	}
}

// A multi-store (a folder store, then S3) that holds the content in
// neither, or in the second: absent and present only. A member that can't
// be read is skipped by MultiStore itself (its Has is false there), which
// is outside the planner.
func TestPatchTellsAbsentFromPresentMultiStore(t *testing.T) {
	bin := buildC4(t)
	for _, state := range []string{"absent", "present"} {
		t.Run(state, func(t *testing.T) {
			fake := newReadFakeS3(t)
			home := t.TempDir()
			target, dst, id := readCase(t, bin, s3Env(home, fake.url()))
			if state == "absent" {
				fake.drop(id)
			}
			env := s3Env(home, storeList(t, filepath.Join(scratchDir(t), "store"), fake.url()))
			_, stderr, code := runC4WithEnv(t, bin, env, "patch", "--no-store", target, dst+"/")
			expectRead(t, state, id, dst, stderr, code, "")
		})
	}
}

// The known limit: a folder store whose object file can't be read says it
// holds the object, so the plan proceeds and the create fails in Apply.
// The error names the store's refusal, not "file does not exist".
func TestPatchApplyNamesAnUnreadableObject(t *testing.T) {
	skipPermissionCases(t)
	bin := buildC4(t)
	st := filepath.Join(t.TempDir(), "store")
	env := map[string]string{"HOME": t.TempDir(), "C4_STORE": st}
	target, dst, id := readCase(t, bin, env)
	obj := storeObject(t, st, id)
	if err := os.Chmod(obj, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(obj, 0644)
	_, stderr, code := runC4WithEnv(t, bin, env, "patch", "--no-store", target, dst+"/")
	if code != 1 || !strings.Contains(stderr, "permission denied") {
		t.Errorf("rc %d, want 1 naming \"permission denied\":\n%s", code, stderr)
	}
	if strings.Contains(stderr, "file does not exist") {
		t.Errorf("Apply says the file does not exist for an object the store refused:\n%s", stderr)
	}
}

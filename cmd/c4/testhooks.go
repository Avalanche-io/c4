//go:build c4testhooks
// +build c4testhooks

package main

// Test-only hooks, compiled in only with -tags c4testhooks (buildC4Hooked in
// the tests). A release build has none of this.
//
// C4_TEST_FAIL_READ: see failingRead below.
//
// C4_TEST_STORE_PASS names actions to run between the scan and the store
// pass of `c4 id -s`, separated by ";". Paths are relative to the scanned
// directory:
//
//	rm PATH          remove a file
//	unreadable PATH  make a file unreadable (chmod 000)
//	write PATH TEXT  replace a file's bytes with TEXT
//	breakstore       replace the store's root with a regular file, so every
//	                 later Put fails
//
// C4_TEST_NOW, an RFC 3339 time, is the clock `c4 intersect` reads, and
// C4_TEST_FOLDER_TIME=null selects the null alternative for a folder it
// makes or changes.
//
// This makes the window a scan cannot see (a file that changes or goes
// between the two passes) deterministic in a test.

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Avalanche-io/c4/store"
)

// C4_TEST_FAIL_READ names a file (its base name) whose reads, through
// openIdentified, fail after its first 10 bytes.
//
// The failing reader wraps the opened file and does not embed it. An
// embedded *os.File would give the wrapper a WriteTo method, so io.Copy
// would call the file's own WriteTo, never this Read, and the failure
// would never fire: an instrument built that way measured nothing.
type failingRead struct {
	rc io.ReadCloser
	n  int
}

func (f *failingRead) Read(p []byte) (int, error) {
	if f.n >= 10 {
		return 0, fmt.Errorf("injected read failure (C4_TEST_FAIL_READ)")
	}
	if len(p) > 10-f.n {
		p = p[:10-f.n]
	}
	k, err := f.rc.Read(p)
	f.n += k
	return k, err
}

func (f *failingRead) Close() error { return f.rc.Close() }

func init() {
	if name := os.Getenv("C4_TEST_FAIL_READ"); name != "" {
		open := openIdentified
		openIdentified = func(path string) (io.ReadCloser, error) {
			rc, err := open(path)
			if err != nil || filepath.Base(path) != name {
				return rc, err
			}
			return &failingRead{rc: rc}, nil
		}
	}
	// C4_TEST_NOW (RFC 3339) is the clock an intersection reads.
	if v := os.Getenv("C4_TEST_NOW"); v != "" {
		at, err := time.Parse(time.RFC3339, v)
		if err != nil {
			fmt.Fprintf(os.Stderr, "c4testhooks: C4_TEST_NOW %q: %v\n", v, err)
			os.Exit(99)
		}
		intersectNow = func() time.Time { return at }
	}
	// C4_TEST_FOLDER_TIME=null selects the null alternative for a folder an
	// intersection makes or changes (measurement only).
	if os.Getenv("C4_TEST_FOLDER_TIME") == "null" {
		madeFolderTime = folderTimeNull
	}
	storePassHook = func(baseDir string, s store.Store) {
		spec := os.Getenv("C4_TEST_STORE_PASS")
		if spec == "" {
			return
		}
		for _, action := range strings.Split(spec, ";") {
			f := strings.SplitN(strings.TrimSpace(action), " ", 3)
			if len(f) == 0 || f[0] == "" {
				continue
			}
			var err error
			switch {
			case f[0] == "rm" && len(f) == 2:
				err = os.Remove(filepath.Join(baseDir, f[1]))
			case f[0] == "unreadable" && len(f) == 2:
				err = os.Chmod(filepath.Join(baseDir, f[1]), 0)
			case f[0] == "write" && len(f) == 3:
				err = os.WriteFile(filepath.Join(baseDir, f[1]), []byte(f[2]), 0o644)
			case f[0] == "breakstore" && len(f) == 1:
				r, ok := s.(interface{ Root() string })
				if !ok {
					err = fmt.Errorf("store has no root")
					break
				}
				if err = os.RemoveAll(r.Root()); err == nil {
					err = os.WriteFile(r.Root(), []byte("not a store\n"), 0o644)
				}
			default:
				err = fmt.Errorf("unknown action")
			}
			if err != nil {
				fmt.Fprintf(os.Stderr, "c4testhooks: %q: %v\n", action, err)
				os.Exit(99)
			}
		}
	}
}

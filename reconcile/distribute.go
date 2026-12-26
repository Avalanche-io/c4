package reconcile

import (
	"crypto/sha512"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/internal/identify"
	"github.com/Avalanche-io/c4/internal/keep"
	"github.com/Avalanche-io/c4/scan"
	"github.com/Avalanche-io/c4/store"
)

// Target is a destination for distributed content.
type Target interface {
	// Kind returns a description of the target (path or store name).
	Kind() string
}

// DirTarget writes files to a directory on disk.
type DirTarget struct {
	Path string
}

func (d DirTarget) Kind() string { return d.Path }

// StoreTarget stores content by C4 ID in a content store.
type StoreTarget struct {
	Store store.Store
}

func (s StoreTarget) Kind() string { return "store" }

// ToDir creates a directory target.
func ToDir(path string) DirTarget { return DirTarget{Path: path} }

// ToStore creates a store target.
func ToStore(s store.Store) StoreTarget { return StoreTarget{Store: s} }

// DistributeResult holds the outcome of a Distribute operation.
type DistributeResult struct {
	Manifest *c4m.Manifest // the source's scan: what c4 id gives for it
	Targets  []TargetResult
}

// TargetResult reports per-target outcomes.
type TargetResult struct {
	Target  string  // target description
	Created int     // files, links and objects created
	Errors  []error // per-file errors (non-fatal)
}

// Distribute copies a source folder to every target.
//
// The tree is the scanner's: scan.Dir with its defaults, so links, the
// racy re-observation and C4_EXCLUDE_FILE are what c4 id does, and the
// returned manifest is the c4m c4 id gives for the source. Distribute
// only fans the content out. Through 1.0.26 it walked the source with a
// walker of its own, which left out links, named pipes, files it couldn't
// open and folders it couldn't list, without a word, and left folder
// sizes and C4 IDs underived.
//
// Before any target is touched, Distribute refuses a source the scan
// couldn't take whole: a folder it couldn't list (the scan's error), or
// an entry it recorded with a null C4 ID because it couldn't read it
// (an unreadable file, a named pipe). This is the rule c4 patch SRC/ DEST/
// follows.
//
// Each file is hashed as it is copied. One that no longer hashes to the
// scan's C4 ID (it changed after the scan) is written to no target and is
// an error in every target: "couldn't be stored as scanned". A link is
// made in each folder target as the scan recorded it; a link to a file
// also gives store targets the bytes it opens to, as c4 id -s stores them.
//
// Distribute writes over no file whose bytes would be lost (keep.Lost): a
// regular file a folder target holds where the source has a file, holding
// other bytes that no file in the source holds, or that can't be read.
// Every folder target is read before any target is written, and one such
// file refuses the whole copy, naming each, with no target written. A
// caller that wants such files replaced keeps their bytes and clears those
// paths first. Through 1.0.27 they were written over with no copy kept.
//
// Every folder target exists afterwards, even for an empty source
// (makeRoot). One that can't be made is that target's error, and nothing
// is copied to it.
func Distribute(srcPath string, targets ...Target) (*DistributeResult, error) {
	srcPath, err := filepath.Abs(srcPath)
	if err != nil {
		return nil, err
	}

	info, err := os.Stat(srcPath)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, os.ErrInvalid
	}

	manifest, err := scan.Dir(srcPath, scan.WithMode(scan.ModeFull))
	if err != nil {
		return nil, err
	}
	if untaken := untakenEntries(manifest); len(untaken) > 0 {
		return nil, &untakenError{Source: srcPath, Paths: untaken}
	}

	var dirTargets []int
	var storeTargets []int
	results := make([]TargetResult, len(targets))
	for i, t := range targets {
		results[i].Target = t.Kind()
		switch t.(type) {
		case DirTarget:
			dirTargets = append(dirTargets, i)
		case StoreTarget:
			storeTargets = append(storeTargets, i)
		}
	}
	if lost := lostInTargets(manifest, targets, dirTargets); len(lost) > 0 {
		return nil, lostError(lost)
	}
	fail := func(i int, err error) { results[i].Errors = append(results[i].Errors, err) }
	failAll := func(err error) {
		for i := range results {
			fail(i, err)
		}
	}
	dirPath := func(i int, rel string) string {
		return filepath.Join(targets[i].(DirTarget).Path, filepath.FromSlash(rel))
	}

	made := dirTargets[:0]
	for _, i := range dirTargets {
		if err := makeRoot(targets[i].(DirTarget).Path); err != nil {
			fail(i, err)
			continue
		}
		made = append(made, i)
	}
	dirTargets = made

	var dirs []string
	dirEntries := map[string]*c4m.Entry{}
	for _, e := range manifest.Entries {
		rel := manifest.EntryPath(e)
		switch {
		case e.IsDir():
			rel = strings.TrimSuffix(rel, "/")
			for _, i := range dirTargets {
				// Made writable by its owner while it is filled, whatever
				// the source folder's mode (a read-only source folder made
				// a read-only copy that refused its own files), with missing
				// parents at the default; the post-pass sets its mode.
				dst := dirPath(i, rel)
				mkErr := os.MkdirAll(filepath.Dir(dst), 0755)
				if mkErr == nil {
					if mkErr = os.Mkdir(dst, e.Mode.Perm()|0o700); os.IsExist(mkErr) {
						mkErr = nil
					}
				}
				if mkErr != nil {
					fail(i, mkErr)
				}
			}
			dirs = append(dirs, rel)
			dirEntries[rel] = e
		case e.Target != "":
			for _, i := range dirTargets {
				if err := makeLink(dirPath(i, rel), e); err != nil {
					fail(i, err)
				} else {
					results[i].Created++
				}
			}
			if len(storeTargets) > 0 && !e.C4ID.IsNil() {
				// The bytes the link opens to, if it opens to a file.
				p := filepath.Join(srcPath, filepath.FromSlash(rel))
				if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
					fanOut(p, rel, e, nil, storeTargets, targets, results, failAll)
				}
			}
		default:
			fanOut(filepath.Join(srcPath, filepath.FromSlash(rel)), rel, e, dirTargets, storeTargets, targets, results, failAll)
		}
	}

	// Post-pass: each folder target's folders take their recorded mode and
	// time, deepest first, so writing a child doesn't move its parent's.
	sort.Slice(dirs, func(a, b int) bool { return len(dirs[a]) > len(dirs[b]) })
	for _, rel := range dirs {
		e := dirEntries[rel]
		ts := e.Timestamp
		if e.TimestampIsNull() {
			ts = c4m.NullTimestamp()
		}
		for _, i := range dirTargets {
			dst := dirPath(i, rel)
			os.Chtimes(dst, ts, ts)
			if e.Mode != 0 {
				os.Chmod(dst, e.Mode.Perm())
			}
		}
	}

	return &DistributeResult{Manifest: manifest, Targets: results}, nil
}

// fanOut reads the file at path once, writing it to every folder target
// in dirs (at rel) and to every store target in stores, hashing it as it
// goes. Bytes that don't hash to e's C4 ID are kept by no target.
func fanOut(path, rel string, e *c4m.Entry, dirs, stores []int, targets []Target, results []TargetResult, failAll func(error)) {
	src, err := os.Open(path)
	if err != nil {
		failAll(fmt.Errorf("%s: couldn't be stored as scanned: %w", rel, err))
		return
	}
	defer src.Close()

	type dirWriter struct {
		dw  *store.DurableWriter
		idx int
		dst string
	}
	var dws []dirWriter
	writers := []io.Writer{}
	hasher := sha512.New()
	writers = append(writers, hasher)
	for _, i := range dirs {
		dst := filepath.Join(targets[i].(DirTarget).Path, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
			results[i].Errors = append(results[i].Errors, err)
			continue
		}
		dw, err := store.NewDurableWriter(dst)
		if err != nil {
			results[i].Errors = append(results[i].Errors, err)
			continue
		}
		dws = append(dws, dirWriter{dw, i, dst})
		writers = append(writers, dw)
	}
	var tmp *os.File
	if len(stores) > 0 {
		tmp, err = os.CreateTemp("", "c4dist.*")
		if err != nil {
			for _, i := range stores {
				results[i].Errors = append(results[i].Errors, err)
			}
		} else {
			defer func() { tmp.Close(); os.Remove(tmp.Name()) }()
			writers = append(writers, tmp)
		}
	}

	_, copyErr := io.Copy(io.MultiWriter(writers...), src)
	var id c4.ID
	copy(id[:], hasher.Sum(nil))
	if copyErr == nil && id != e.C4ID {
		copyErr = errors.New("its content changed after the scan")
	}
	if copyErr != nil {
		for _, w := range dws {
			w.dw.Abort()
		}
		failAll(fmt.Errorf("%s: couldn't be stored as scanned: %w", rel, copyErr))
		return
	}

	ts := e.Timestamp
	if e.TimestampIsNull() {
		ts = c4m.NullTimestamp()
	}
	for _, w := range dws {
		if err := w.dw.Close(); err != nil {
			results[w.idx].Errors = append(results[w.idx].Errors, err)
			continue
		}
		results[w.idx].Created++
		if e.Mode != 0 {
			os.Chmod(w.dst, e.Mode.Perm())
		}
		os.Chtimes(w.dst, ts, ts)
	}
	if tmp == nil {
		return
	}
	for _, i := range stores {
		st := targets[i].(StoreTarget).Store
		if st.Has(id) {
			results[i].Created++ // already present counts
			continue
		}
		if _, err := tmp.Seek(0, 0); err != nil {
			results[i].Errors = append(results[i].Errors, err)
			continue
		}
		if _, err := st.Put(tmp); err != nil {
			results[i].Errors = append(results[i].Errors, err)
		} else {
			results[i].Created++
		}
	}
}

// makeLink makes at dst the link e records, with e's time on the link
// itself, as the materialiser does (applySymlink): from a null time, the
// epoch, which scans back as null.
func makeLink(dst string, e *c4m.Entry) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}
	if err := os.Symlink(e.Target, dst); err != nil {
		return err
	}
	ts := e.Timestamp
	if e.TimestampIsNull() {
		ts = c4m.NullTimestamp()
	}
	return setLinkTime(dst, ts)
}

// untakenEntries lists, sorted, the entries a full scan recorded with a
// null C4 ID because it couldn't read them: c4 id's rule (a folder, a
// folded sequence and a link carry no content of their own).
func untakenEntries(m *c4m.Manifest) []string {
	var paths []string
	for path, e := range c4m.EntryPaths(m.Entries) {
		if e.IsDir() || e.IsSequence || e.Target != "" || !e.C4ID.IsNil() {
			continue
		}
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return paths
}

// untakenError is Distribute's refusal of a source holding entries the
// scan couldn't read. Nothing was written to any target.
type untakenError struct {
	Source string   // the source folder
	Paths  []string // the entries, relative to it, sorted
}

func (e *untakenError) Error() string {
	const shown = 5
	list := strings.Join(e.Paths, ", ")
	if len(e.Paths) > shown {
		list = fmt.Sprintf("%s, and %d more", strings.Join(e.Paths[:shown], ", "), len(e.Paths)-shown)
	}
	noun := "entries"
	if len(e.Paths) == 1 {
		noun = "entry"
	}
	return fmt.Sprintf("%s: %d %s couldn't be read: %s; no target was touched", e.Source, len(e.Paths), noun, list)
}

// lostInTargets lists, sorted, each regular file a folder target holds
// where the source (m, its scan) has a file, whose bytes would be lost if
// it were written over: bytes no file in the source holds (keep.Lost), or
// bytes that can't be read. A file already holding its source file's bytes
// loses nothing.
func lostInTargets(m *c4m.Manifest, targets []Target, dirTargets []int) []string {
	if len(dirTargets) == 0 {
		return nil
	}
	inSource := keep.TargetIDs(m.Entries)
	var lost []string
	for rel, e := range c4m.EntryPaths(m.Entries) {
		if e.IsDir() || e.Target != "" {
			continue
		}
		for _, i := range dirTargets {
			p := filepath.Join(targets[i].(DirTarget).Path, filepath.FromSlash(rel))
			info, err := os.Lstat(p)
			if err != nil || !info.Mode().IsRegular() {
				continue
			}
			var id c4.ID
			if f, err := os.Open(p); err == nil {
				id, _ = identify.Reader(f) // the nil ID when the read fails
				f.Close()
			}
			if keep.Lost(id, inSource) {
				lost = append(lost, p)
			}
		}
	}
	sort.Strings(lost)
	return lost
}

// lostError names the files Distribute would lose (the first five, then
// how many more).
func lostError(lost []string) error {
	names, more := lost, ""
	if len(names) > 5 {
		names, more = names[:5], fmt.Sprintf(" and %d more", len(lost)-5)
	}
	what := "1 file"
	if len(lost) != 1 {
		what = fmt.Sprintf("%d files", len(lost))
	}
	return fmt.Errorf("reconcile: the bytes of %s a target holds would be written over with no copy left (the source holds them nowhere), so no target was written: %s%s", what, strings.Join(names, ", "), more)
}

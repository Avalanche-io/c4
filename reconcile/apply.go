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
	"sync"
	"syscall"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/internal/keep"
	"github.com/Avalanche-io/c4/store"
)

// makeRoot makes the folder a run writes into, with any missing parents, at
// the platform's default mode; one that is already there is left alone. The
// root is not a line of the description, so it takes no mode or time from
// one: a root made here has the time of the run. Through 1.0.28 the root
// was made only as the parent of something written into it, so a
// description of an empty folder made nothing, without a word.
func makeRoot(dir string) error { return os.MkdirAll(dir, 0755) }

// Apply executes the plan against the filesystem.
// Each operation checks if already done before executing (idempotent).
// dirPath exists afterwards, even when the plan has no operations.
func (r *Reconciler) Apply(plan *Plan, dirPath string) (*Result, error) {
	dirPath, err := filepath.Abs(dirPath)
	if err != nil {
		return nil, err
	}

	// The boundary every write is checked against. Set here because it is
	// Apply's argument, not the Reconciler's configuration.
	r.root = dirPath

	res := &Result{}

	// A plan that would lose a file's bytes, with nothing to keep them
	// and no word from the caller, changes nothing.
	if !r.dryRun && r.storeRemovals == nil && !r.withoutKeeping {
		if lost := r.unkept(plan); len(lost) > 0 {
			return nil, unkeptError(lost)
		}
	}

	if !r.dryRun {
		if err := makeRoot(dirPath); err != nil {
			return nil, err
		}
	}

	// Folders that exist and lack owner write or search, where the plan
	// must work inside them, are opened for the duration; the post-pass
	// sets each back (or to its recorded mode), deepest first.
	opened, err := r.openFolders(plan, dirPath)
	if err != nil {
		return nil, err
	}

	// Bytes a create still reads are kept before anything destroys the
	// file holding them (stage). If they cannot be kept, nothing is done.
	unstage, err := r.stage(plan)
	if err != nil {
		folderPostPass(nil, opened, nil, res, func(Operation) {})
		return nil, err
	}

	// Collect directory operations for a post-pass. Directory metadata
	// (especially timestamps) must be set AFTER all children are written,
	// because writing children updates the directory mtime.
	var dirOps []Operation

	// Consecutive creates batch for parallel execution. The batch flushes
	// before any other operation type, preserving plan order between
	// creates and everything else.
	var creates []Operation
	// Directories this apply made: a null timestamp on one of them
	// becomes the epoch, so the tree reads back at the target's ID; on
	// a directory that already existed a null never overwrites.
	freshDirs := make(map[string]bool)
	// Folders this apply removed: the post-pass has nothing to set back
	// for them.
	removedDirs := make(map[string]bool)
	failedDirs := make(map[string]bool) // folders whose mkdir failed: nothing of theirs is set
	flush := func() {
		r.applyCreates(creates, res)
		creates = creates[:0]
	}

	for _, op := range plan.Operations {
		if op.Type == OpCreate {
			creates = append(creates, op)
			continue
		}
		flush()
		switch op.Type {
		case OpMkdir:
			made, err := r.applyMkdir(op, res)
			if err != nil {
				res.Errors = append(res.Errors, err)
				failedDirs[op.Path] = true
			}
			if made {
				freshDirs[op.Path] = true
			}
			dirOps = append(dirOps, op)
		case OpMove:
			if err := r.applyMove(op, res); err != nil {
				res.Errors = append(res.Errors, err)
			}
		case OpSymlink:
			if err := r.applySymlink(op, res); err != nil {
				res.Errors = append(res.Errors, err)
			}
		case OpChmod:
			// A folder's mode is set in the post-pass, after everything
			// written into, moved out of or removed from it: a folder made
			// read-only first would refuse them.
			if op.Entry != nil && op.Entry.IsDir() {
				dirOps = append(dirOps, op)
				continue
			}
			if err := r.applyChmod(op, res); err != nil {
				res.Errors = append(res.Errors, err)
			}
		case OpChtimes:
			// Defer directory chtimes to the post-pass (children may update mtime).
			if op.Entry != nil && op.Entry.IsDir() {
				dirOps = append(dirOps, op)
			} else {
				if err := r.applyChtimes(op, res); err != nil {
					res.Errors = append(res.Errors, err)
				}
			}
		case OpRemove:
			if err := r.applyRemove(op, res); err != nil {
				res.Errors = append(res.Errors, err)
			}
		case OpRmdir:
			before := res.Removed
			if err := r.applyRmdir(op, res); err != nil {
				res.Errors = append(res.Errors, err)
			}
			if res.Removed > before {
				removedDirs[op.Path] = true
			}
		}
	}
	flush()
	unstage(res)

	// A collision set's winner is listed under exactly its own spelling,
	// even where the folder already held the same file under another one
	// (a leftover of an earlier run, say): writing through a folding
	// lookup keeps the old spelling.
	if !r.dryRun {
		for _, p := range plan.Respell {
			if err := respell(filepath.Join(dirPath, filepath.FromSlash(strings.TrimSuffix(p, "/")))); err != nil {
				res.Errors = append(res.Errors, err)
			}
		}
	}

	// Post-pass: set directory metadata. Process deepest first so that
	// setting a child directory's timestamp doesn't reset its parent's.
	if !r.dryRun {
		folderPostPass(dirOps, opened, removedDirs, res, func(op Operation) {
			if failedDirs[op.Path] {
				return // its mkdir failed, and said so: nothing of the folder's is set there
			}
			if op.Type == OpChmod {
				if err := r.applyChmod(op, res); err != nil {
					res.Errors = append(res.Errors, err)
				}
				return
			}
			if err := kindMismatch(op.Path, op.Entry); err != nil {
				res.Errors = append(res.Errors, err)
				return
			}
			r.setMetadata(op.Path, op.Entry, freshDirs[op.Path])
		})
	}

	// Batch barrier: created files were handed to the device with cheap
	// flushes; one device-cache flush makes the whole batch durable
	// before Apply returns. Skipped when nothing was written. No-op on
	// Windows, where per-file Sync already reaches stable storage.
	if !r.dryRun && r.syncMode == store.SyncBatch && r.wroteFiles {
		if err := store.SyncDir(dirPath); err != nil {
			res.Errors = append(res.Errors, fmt.Errorf("durability barrier: %w", err))
		}
	}

	return res, nil
}

// beneath refuses any path that leaves the directory being reconciled, or
// that reaches it through a symbolic link.
//
// Restore materialises whatever a description names, and a description is
// supplied by whoever supplies the snapshot. Without this check a symbolic
// link already sitting in the destination becomes a path the reconciler
// writes *through*, landing content outside the directory it was told to
// reconcile — the archive-extraction traversal, reachable by supplying two
// ordinary snapshots in sequence. Only the final component may legitimately
// be a link, so every component above it is checked.
//
// This closes the reachable hole. It is not a defence against an attacker
// swapping a component between this check and the write; that needs openat
// with O_NOFOLLOW per component and is tracked separately in
// design/c4m-symlinks.md (R12).
func (r *Reconciler) beneath(path string) error {
	if r.root == "" {
		return nil
	}
	rel, err := filepath.Rel(r.root, path)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("refusing to operate on %s: outside %s", path, r.root)
	}
	cur := r.root
	parts := strings.Split(filepath.ToSlash(rel), "/")
	for _, p := range parts[:len(parts)-1] {
		if p == "." || p == "" {
			continue
		}
		cur = filepath.Join(cur, p)
		fi, err := os.Lstat(cur)
		if os.IsNotExist(err) {
			return nil // nothing below it exists either
		}
		if err != nil {
			return err
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to write through symbolic link %s", cur)
		}
	}
	return nil
}

// applyMkdir makes the directory; made reports whether it did (false
// when it already existed or in a dry run).
func (r *Reconciler) applyMkdir(op Operation, res *Result) (made bool, err error) {
	if err := r.beneath(op.Path); err != nil {
		return false, err
	}
	// Lstat, not Stat. Stat follows, so a symbolic link to a directory read
	// as "already a directory" and was left in place — becoming the path
	// every subsequent create wrote through. The target records a directory
	// at this name, so a link here is stale and must be replaced.
	info, err := os.Lstat(op.Path)
	if err == nil && info.IsDir() {
		res.Skipped++
		return false, nil
	}
	// A file (any non-folder but a link) at the folder's path is not the
	// folder, and nothing of the folder's is set on it. Through 1.0.26
	// the mkdir met it, counted it as skipped, and the post-pass set the
	// folder's mode and time on the file.
	if err == nil && info.Mode()&os.ModeSymlink == 0 {
		return false, fmt.Errorf("can't make the folder %s: a file is there, and nothing of the folder's was set on it", op.Path)
	}
	if r.dryRun {
		res.Created++
		return false, nil
	}
	if err == nil && info.Mode()&os.ModeSymlink != 0 {
		if rmErr := os.Remove(op.Path); rmErr != nil {
			return false, fmt.Errorf("replacing symbolic link %s with a directory: %w",
				op.Path, rmErr)
		}
	}
	// The folder is made writable and searchable by its owner, whatever
	// mode it records, so its children can be written into it; the
	// recorded mode is set in the post-pass, after them (a folder recorded
	// 0555 or 0000 used to refuse its own children: permission denied).
	// A missing parent, such as a target folder that does not exist yet,
	// is made with the default mode: MkdirAll gives every folder it makes
	// the one mode it is passed, so a read-only child used to make the
	// target itself read-only before anything was written into it.
	mode := os.FileMode(0755)
	if op.Entry != nil && op.Entry.Mode != 0 {
		mode = op.Entry.Mode.Perm() | 0o700
	}
	if err := os.MkdirAll(filepath.Dir(op.Path), 0755); err != nil {
		return false, err
	}
	if err := os.Mkdir(op.Path, mode.Perm()); err != nil {
		if os.IsExist(err) {
			if fi, lerr := os.Lstat(op.Path); lerr == nil && fi.IsDir() {
				res.Skipped++
				return false, nil
			}
			return false, fmt.Errorf("can't make the folder %s: something other than a folder is there, and nothing of the folder's was set on it", op.Path)
		}
		return false, err
	}
	res.Created++
	return true, nil
}

// applyCreates executes create operations, in parallel when the worker
// count allows. Counters and errors merge in operation order regardless
// of completion order, so results are deterministic.
func (r *Reconciler) applyCreates(ops []Operation, res *Result) {
	if len(ops) > 0 && !r.dryRun {
		r.wroteFiles = true
	}
	workers := r.workers(len(ops))
	if workers <= 1 || r.dryRun {
		for _, op := range ops {
			if err := r.applyCreate(op, res); err != nil {
				res.Errors = append(res.Errors, fmt.Errorf("create %s: %w", op.Path, err))
			}
		}
		return
	}

	results := make([]Result, len(ops))
	errs := make([]error, len(ops))
	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	for i := range ops {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer func() { <-sem; wg.Done() }()
			errs[i] = r.applyCreate(ops[i], &results[i])
		}(i)
	}
	wg.Wait()

	for i := range ops {
		res.Created += results[i].Created
		res.Skipped += results[i].Skipped
		if errs[i] != nil {
			res.Errors = append(res.Errors, fmt.Errorf("create %s: %w", ops[i].Path, errs[i]))
		}
	}
}

func (r *Reconciler) applyCreate(op Operation, res *Result) error {
	if err := r.beneath(op.Path); err != nil {
		return err
	}
	// Idempotent: check if file already has correct content.
	size := int64(-1)
	if op.Entry != nil {
		size = op.Entry.Size
	}
	if !op.ContentID.IsNil() && fileMatchesID(op.Path, op.ContentID, size) {
		res.Skipped++
		return nil
	}
	if r.dryRun {
		res.Created++
		return nil
	}
	if err := r.keepBeforeOverwrite(op.Path); err != nil {
		return err
	}

	// Local fast path: copy file-to-file from a LocalSource, falling back
	// to streaming on any failure.
	if src, ok := r.localPath(op.ContentID); ok {
		if err := r.copyFile(src, op.Path, op.ContentID, ""); err == nil {
			r.setMetadata(op.Path, op.Entry, true)
			res.Created++
			afterCreate()
			return nil
		}
	}

	rc, src, err := r.openContent(op.ContentID)
	if err != nil {
		return err
	}
	defer rc.Close()

	dw, err := r.newWriter(op.Path)
	if err != nil {
		return err
	}
	if err := copyVerified(dw, rc, op.ContentID, sourceKind(src)); err != nil {
		return err
	}

	// Set metadata: the file is new, so a null timestamp becomes the epoch.
	r.setMetadata(op.Path, op.Entry, true)
	res.Created++
	afterCreate()
	return nil
}

// afterCreate runs after each file a create writes; a variable so a test
// can stop the run there, as a kill part way would.
var afterCreate = func() {}

func (r *Reconciler) applyMove(op Operation, res *Result) error {
	if err := r.beneath(op.Path); err != nil {
		return err
	}
	// Idempotent: check if dest already correct.
	size := int64(-1)
	if op.Entry != nil {
		size = op.Entry.Size
	}
	if !op.ContentID.IsNil() && fileMatchesID(op.Path, op.ContentID, size) {
		res.Skipped++
		return nil
	}
	if r.dryRun {
		res.Moved++
		return nil
	}

	// Ensure parent directory exists.
	if err := os.MkdirAll(filepath.Dir(op.Path), 0755); err != nil {
		return err
	}

	err := os.Rename(op.SrcPath, op.Path)
	if err != nil {
		// Cross-device: fall back to copy + remove.
		if isEXDEV(err) {
			if err := r.copyFile(op.SrcPath, op.Path, op.ContentID, "moved"); err != nil {
				return err
			}
			if err := os.Remove(op.SrcPath); err != nil && !os.IsNotExist(err) {
				return err
			}
		} else {
			return err
		}
	}

	// Moved content existed before: a null never overwrites its time.
	r.setMetadata(op.Path, op.Entry, false)
	res.Moved++
	return nil
}

func (r *Reconciler) applySymlink(op Operation, res *Result) error {
	if err := r.beneath(op.Path); err != nil {
		return err
	}
	if op.Entry == nil {
		return nil
	}
	target, err := os.Readlink(op.Path)
	if err == nil && target == op.Entry.Target {
		// The link is right; the plan schedules it only when its own time
		// differs from a stated one. A null never overwrites.
		if op.Entry.TimestampIsNull() {
			res.Skipped++
			return nil
		}
		if r.dryRun {
			res.Updated++
			return nil
		}
		if err := setLinkTime(op.Path, op.Entry.Timestamp); err != nil {
			return err
		}
		res.Updated++
		return nil
	}
	if r.dryRun {
		res.Created++
		return nil
	}
	if err := r.keepBeforeOverwrite(op.Path); err != nil {
		return err
	}

	if err := os.Remove(op.Path); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(op.Path), 0755); err != nil {
		return err
	}
	if err := os.Symlink(op.Entry.Target, op.Path); err != nil {
		return err
	}
	// A link takes its own recorded time, set on the link without
	// following it (setLinkTime). From a null time, a created link takes
	// the epoch, which scans back as null, as a created file does. Through
	// 1.0.26 a link kept the time it was written at, so no tree holding
	// one read back as its description.
	ts := op.Entry.Timestamp
	if op.Entry.TimestampIsNull() {
		ts = c4m.NullTimestamp()
	}
	if err := setLinkTime(op.Path, ts); err != nil {
		return err
	}
	res.Created++
	return nil
}

func (r *Reconciler) applyChmod(op Operation, res *Result) error {
	if err := r.beneath(op.Path); err != nil {
		return err
	}
	if op.Entry == nil {
		return nil
	}
	if err := kindMismatch(op.Path, op.Entry); err != nil {
		return err
	}
	info, err := os.Stat(op.Path)
	if err != nil {
		return err
	}
	if info.Mode().Perm() == op.Entry.Mode.Perm() {
		res.Skipped++
		return nil
	}
	if r.dryRun {
		res.Updated++
		return nil
	}
	if err := os.Chmod(op.Path, op.Entry.Mode.Perm()); err != nil {
		return err
	}
	res.Updated++
	return nil
}

func (r *Reconciler) applyChtimes(op Operation, res *Result) error {
	if err := r.beneath(op.Path); err != nil {
		return err
	}
	if op.Entry == nil {
		return nil
	}
	if err := kindMismatch(op.Path, op.Entry); err != nil {
		return err
	}
	if op.Entry.TimestampIsNull() {
		res.Skipped++
		return nil
	}
	if r.dryRun {
		res.Updated++
		return nil
	}
	if err := os.Chtimes(op.Path, op.Entry.Timestamp, op.Entry.Timestamp); err != nil {
		return err
	}
	res.Updated++
	return nil
}

func (r *Reconciler) applyRemove(op Operation, res *Result) error {
	if err := r.beneath(op.Path); err != nil {
		return err
	}
	info, err := os.Lstat(op.Path)
	if os.IsNotExist(err) {
		res.Skipped++
		return nil
	}
	// Any other failure (a folder above it is now a file, say) means
	// nothing can say what is there, so it stays, and the error names it.
	if err != nil {
		return err
	}
	if r.dryRun {
		res.Removed++
		return nil
	}
	// With store-before-removing on, a file is removed only once its bytes
	// are in the store. Anything that prevents or fails that store keeps
	// the file, and the error names it. Through 1.0.26 a failed Put was
	// reported and the file removed anyway, a file that could not be
	// opened was removed silently, and one with no content ID in the plan
	// was removed unstored.
	if r.storeRemovals != nil && info.Mode().IsRegular() {
		if err := r.storeBeforeRemove(op.Path); err != nil {
			return fmt.Errorf("kept %s: its bytes could not be stored before removal: %w", op.Path, err)
		}
	}
	if err := os.Remove(op.Path); err != nil {
		return err
	}
	res.Removed++
	return nil
}

// keepBeforeOverwrite, with store-before-removing on, stores the bytes of
// a regular file at path before a create or a link replaces it: other
// bytes written over a file lose its own as surely as removing it does.
// Anything that prevents or fails that store keeps the file, and the error
// names it. Through 1.0.27 only removals were stored, and an overwritten
// file's bytes were kept nowhere.
func (r *Reconciler) keepBeforeOverwrite(path string) error {
	if r.storeRemovals == nil {
		return nil
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil // nothing there to lose, or not a file's bytes
	}
	if err := r.storeBeforeRemove(path); err != nil {
		return fmt.Errorf("kept %s: its bytes could not be stored before it was overwritten: %w", path, err)
	}
	return nil
}

// storeBeforeRemove makes sure the store holds the bytes at path now.
// The plan's content ID describes the file when it was planned (or, with
// trusted metadata, its guide's claim), and may be absent; so the bytes
// are hashed here, and stored unless the store already holds that ID.
// A store that batches writes (a store.Syncer) counts an object queued
// for its barrier as held, so the barrier runs before the file goes; it
// returns at once when nothing is queued. The file is closed before
// returning: Windows cannot remove an open file.
func (r *Reconciler) storeBeforeRemove(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	id := c4.Identify(f)
	if id.IsNil() {
		return errors.New("reading it failed")
	}
	if !r.storeRemovals.Has(id) {
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return err
		}
		if _, err := r.storeRemovals.Put(f); err != nil {
			return err
		}
	}
	if sy, ok := r.storeRemovals.(store.Syncer); ok {
		return sy.Sync()
	}
	return nil
}

func (r *Reconciler) applyRmdir(op Operation, res *Result) error {
	if err := r.beneath(op.Path); err != nil {
		return err
	}
	entries, err := os.ReadDir(op.Path)
	if os.IsNotExist(err) {
		res.Skipped++ // already gone: nothing to do
		return nil
	}
	// Any other failure (a folder above it is now a file, or it can't be
	// read) means nothing can say whether it is empty, so it stays, and
	// the error names it. Through 1.0.26 it was counted as skipped with no
	// error.
	if err != nil {
		return err
	}
	if len(entries) != 0 {
		res.Skipped++ // not empty: kept, by design
		return nil
	}
	if r.dryRun {
		res.Removed++
		return nil
	}
	if err := os.Remove(op.Path); err != nil {
		return err
	}
	res.Removed++
	return nil
}

// setMetadata applies mode and timestamp from an entry to a file path.
// A null mode or timestamp never overwrites what the path already
// has. When the path is fresh (made by this apply), a null timestamp
// becomes the epoch, which scans back as null, so a tree materialised
// from a null-dated description reads back at the description's ID.
func (r *Reconciler) setMetadata(path string, entry *c4m.Entry, fresh bool) {
	if entry == nil {
		return
	}
	if entry.Mode != 0 {
		os.Chmod(path, entry.Mode.Perm())
	}
	switch {
	case !entry.TimestampIsNull():
		os.Chtimes(path, entry.Timestamp, entry.Timestamp)
	case fresh:
		os.Chtimes(path, c4m.NullTimestamp(), c4m.NullTimestamp())
	}
}

// copyFile copies src to dst atomically, verifying the bytes against id
// in the same pass (see copyVerified); from names the kind of source in
// a mismatch error. A copy-on-write clone is only attempted when there
// is no ID to verify against: a clone never reads the bytes, so it
// cannot check them.
func (r *Reconciler) copyFile(src, dst string, id c4.ID, from string) error {
	if id.IsNil() {
		if err := cloneFile(src, dst); err == nil {
			return nil
		}
	}

	sf, err := os.Open(src)
	if err != nil {
		return err
	}
	defer sf.Close()

	dw, err := r.newWriter(dst)
	if err != nil {
		return err
	}
	return copyVerified(dw, sf, id, from)
}

// mismatchError reports content whose bytes do not hash to the ID it was
// requested by. A source is trusted to have content, never to have the
// right content.
type mismatchError struct {
	id   c4.ID
	from string // "store", "source", "moved"
}

func (e *mismatchError) Error() string {
	from := e.from
	if from == "" {
		from = "store"
	}
	return fmt.Sprintf("%s content for %s does not match its ID", from, e.id)
}

// sourceKind names a content source for error messages: directory
// sources are files described by a scan; anything else is a store.
func sourceKind(src ContentSource) string {
	if _, ok := src.(*DirSource); ok {
		return "source"
	}
	return "store"
}

// copyVerified streams src into dw, hashing the bytes as they pass, and
// publishes dw only when they hash to id. On any failure the temp file
// is discarded and the destination path is left untouched. A nil id
// cannot be checked and is copied as-is.
func copyVerified(dw *store.DurableWriter, src io.Reader, id c4.ID, from string) error {
	h := sha512.New()
	if _, err := io.Copy(dw, io.TeeReader(src, h)); err != nil {
		dw.Abort()
		return err
	}
	if !id.IsNil() {
		var got c4.ID
		copy(got[:], h.Sum(nil))
		if got != id {
			dw.Abort()
			return &mismatchError{id: id, from: from}
		}
	}
	return dw.Close()
}

// isEXDEV returns true if err is an EXDEV (cross-device link) error.
func isEXDEV(err error) bool {
	lerr, ok := err.(*os.LinkError)
	if !ok {
		return false
	}
	errno, ok := lerr.Err.(syscall.Errno)
	return ok && errno == syscall.EXDEV
}

// kindMismatch reports a path that holds another kind of thing than entry
// says: a non-folder where a folder entry is, or a folder where a file (or
// link) entry is. Nothing of entry's is set on such a path: its mode and
// time belong to another kind of thing. A path that isn't there is left to
// the operation's own error.
func kindMismatch(path string, e *c4m.Entry) error {
	info, err := os.Lstat(path)
	if err != nil {
		return nil
	}
	switch {
	case e.IsDir() && !info.IsDir():
		return fmt.Errorf("%s is not a folder, so the folder %s's mode and time were not set on it", path, e.Name)
	case !e.IsDir() && info.IsDir():
		return fmt.Errorf("%s is a folder, so the file %s's mode and time were not set on it", path, e.Name)
	}
	return nil
}

// unkept lists the paths of regular files the plan would remove, or write
// other bytes or a link over, whose bytes would be in the result nowhere
// (keep.Lost, the same test c4 patch makes with no store): their C4 ID is
// among none of the target's files, as Plan recorded them (for a plan
// built by hand, none of the content its creates write), or they can't be
// read. It reads each such file to learn its C4 ID. Bytes the target holds
// at another path are not lost: Apply keeps them meanwhile in a hidden
// .c4-stage-* folder beside the file.
func (r *Reconciler) unkept(plan *Plan) []string {
	written := plan.targetIDs
	if written == nil {
		written = make(map[c4.ID]bool)
		for _, op := range plan.Operations {
			if op.Type == OpCreate && !op.ContentID.IsNil() {
				written[op.ContentID] = true
			}
		}
	}
	var lost []string
	for _, op := range plan.Operations {
		if op.Type != OpRemove && op.Type != OpCreate && op.Type != OpSymlink {
			continue
		}
		info, err := os.Lstat(op.Path)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		f, err := os.Open(op.Path)
		if err != nil {
			lost = append(lost, op.Path)
			continue
		}
		id := c4.Identify(f)
		f.Close()
		if op.Type == OpCreate && id == op.ContentID {
			continue // already holds the target's bytes: nothing is overwritten
		}
		if keep.Lost(id, written) {
			lost = append(lost, op.Path)
		}
	}
	sort.Strings(lost)
	return lost
}

// unkeptError names the files a plan would lose (the first five, then how
// many more) and the two options that settle it.
func unkeptError(lost []string) error {
	names := lost
	more := ""
	if len(names) > 5 {
		names, more = names[:5], fmt.Sprintf(" and %d more", len(lost)-5)
	}
	what := "1 file"
	if len(lost) != 1 {
		what = fmt.Sprintf("%d files", len(lost))
	}
	return fmt.Errorf("reconcile: the bytes of %s would be lost, removed or written over with no copy left in the result, so nothing was changed "+
		"(WithStoreRemovals keeps them; WithoutKeeping goes on without): %s%s", what, strings.Join(names, ", "), more)
}

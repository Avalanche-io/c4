package reconcile

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/Avalanche-io/c4"
)

// No operation destroys the last copy of bytes the target still needs.
// Before Apply overwrites, moves away or removes anything, it stages the
// bytes of every file it is about to destroy that a create in the plan
// still reads: a hard link in a hidden folder beside the file (or, where
// the filesystem has no links, a verified copy). Creates read staged
// bytes before any other source. A link shares the file's data, so it
// costs no space; a copy costs the size of the bytes it holds.
//
// Through 1.0.26 nothing was staged. A move onto a name whose old bytes
// another file needed overwrote them before the copy read them, and a
// swap or rotation of names lost a file's bytes whenever Apply ran its
// creates one at a time.

// stagePrefix names the hidden folders staged bytes are kept in.
const stagePrefix = ".c4-stage-"

// makeStageDir makes a staging folder; a variable so a test can make it
// fail.
var makeStageDir = os.MkdirTemp

// destroys returns the paths op overwrites, moves away or removes.
func destroys(op Operation) []string {
	switch op.Type {
	case OpCreate, OpSymlink, OpRemove:
		return []string{op.Path}
	case OpMove:
		return []string{op.SrcPath, op.Path}
	}
	return nil
}

// stage keeps the bytes the plan's creates read from files it is about to
// destroy, and makes them the first source creates read. It returns
// unstage, which removes what was staged once its bytes are in place
// elsewhere and names in res what it keeps. An error means nothing was
// destroyed: no operation has run.
func (r *Reconciler) stage(plan *Plan) (unstage func(res *Result), err error) {
	r.staged = nil
	noop := func(*Result) {}
	if r.dryRun || len(plan.held) == 0 {
		return noop, nil
	}
	needed := make(map[c4.ID]bool)
	for _, op := range plan.Operations {
		if op.Type == OpCreate && !op.ContentID.IsNil() {
			needed[op.ContentID] = true
		}
	}
	if len(needed) == 0 {
		return noop, nil
	}

	staged := make(map[c4.ID]string)
	folders := make(map[string]string)  // a destroyed file's folder -> its stage folder
	times := make(map[string]time.Time) // that folder's time before its stage folder was made
	// undo takes everything staged away and gives each folder back its
	// time: when staging fails, nothing has run, and nothing is changed.
	undo := func() {
		for _, sf := range folders {
			os.RemoveAll(sf)
		}
		for dir, t := range times {
			os.Chtimes(dir, t, t)
		}
	}
	for _, op := range plan.Operations {
		for _, p := range destroys(op) {
			id, ok := plan.held[p]
			if !ok || !needed[id] || staged[id] != "" {
				continue
			}
			// What Plan read here is gone, or can't be told: a file the
			// target still needs bytes from must be kept before anything
			// destroys it, and one that can't be is not destroyed. So
			// nothing runs.
			info, err := os.Lstat(p)
			if err != nil {
				undo()
				return nil, fmt.Errorf("%s, which holds bytes the target still needs (%s), can't be read as Plan read it, so nothing is changed: %w", p, id, err)
			}
			if !info.Mode().IsRegular() {
				undo()
				return nil, fmt.Errorf("%s, which held bytes the target still needs (%s), is no longer a file, so nothing is changed", p, id)
			}
			dir := filepath.Dir(p)
			if c := outermostCleared(dir, plan.clearing); c != "" {
				dir = filepath.Dir(c) // beside the folder being cleared, not in it
			}
			sf, ok := folders[dir]
			if !ok {
				if info, err := os.Stat(dir); err == nil {
					times[dir] = info.ModTime()
				}
				sf, err = makeStageDir(dir, stagePrefix)
				if err != nil {
					undo()
					return nil, fmt.Errorf("staging the bytes of %s, which the target still needs, before it is overwritten: %w", p, err)
				}
				folders[dir] = sf
			}
			kept := filepath.Join(sf, id.String())
			if err := os.Link(p, kept); err != nil {
				if err := r.copyFile(p, kept, id, "staged"); err != nil {
					undo()
					return nil, fmt.Errorf("staging the bytes of %s (%s), which the target still needs, before it is overwritten: %w", p, id, err)
				}
			}
			staged[id] = kept
		}
	}
	if len(staged) == 0 {
		return noop, nil
	}
	r.staged = staged

	return func(res *Result) {
		r.staged = nil
		for id, kept := range staged {
			if placed(plan, id) {
				os.Remove(kept)
				continue
			}
			res.Errors = append(res.Errors, fmt.Errorf("kept %s: the bytes of %s are in no file the target names", kept, id))
		}
		for _, sf := range folders {
			os.Remove(sf) // only when empty: a kept file stays
		}
	}, nil
}

// placed reports whether a file the plan creates with id now holds it.
func placed(plan *Plan, id c4.ID) bool {
	for _, op := range plan.Operations {
		if op.Type != OpCreate || op.ContentID != id {
			continue
		}
		size := int64(-1)
		if op.Entry != nil {
			size = op.Entry.Size
		}
		if fileMatchesID(op.Path, id, size) {
			return true
		}
	}
	return false
}

// outermostCleared returns the outermost of dir and its parents that is a
// folder being cleared for a file of its name, or "".
func outermostCleared(dir string, clearing map[string]bool) string {
	found := ""
	for d := dir; ; {
		if clearing[d] || clearing[d+string(filepath.Separator)] {
			found = d
		}
		parent := filepath.Dir(d)
		if parent == d {
			return found
		}
		d = parent
	}
}

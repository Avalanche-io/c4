package main

import (
	"os"
	"path/filepath"
)

// A command that reads one path and writes others must not write over what
// it still needs. c4 split writes its before file in full and then its
// after file; c4 patch FILE OUT writes OUT. When two of those paths are one
// file, by name, through a link, or because the volume folds two names into
// one, one write replaces what another needed: the input cut to its before
// section, or one output's content in no file. So any two of them being one
// file is refused before anything is written.

// rolePath is a path a command is given, with what it is to the command.
type rolePath struct {
	role string
	path string
}

// refuseOneFile exits 1, naming both paths, when any two of paths are one
// file. It writes nothing, except while measuring whether two new names are
// one file (newNamesAreOneFile), which leaves the folder as it was when they
// are.
func refuseOneFile(verb string, paths ...rolePath) {
	for i := range paths {
		for j := i + 1; j < len(paths); j++ {
			a, b := paths[i], paths[j]
			if sameFile(a.path, b.path) || newNamesAreOneFile(a.path, b.path) {
				fatalf("Error: %s %s and %s %s are one file; %s writes each in full, so one would replace the other. Use different files; nothing was written.",
					a.role, a.path, b.role, b.path, verb)
			}
		}
	}
}

// sameFile reports whether a and b name one file. Where both exist that is
// os.SameFile, so links count. Where neither exists, it is where each would
// be created: its folder, links resolved, and its name. A path that exists
// and one that doesn't are different files.
func sameFile(a, b string) bool {
	ai, aerr := os.Stat(a)
	bi, berr := os.Stat(b)
	if aerr == nil && berr == nil {
		return os.SameFile(ai, bi)
	}
	if aerr == nil || berr == nil {
		return false
	}
	return wouldCreate(a) == wouldCreate(b)
}

// wouldCreate is the cleaned absolute path a create of p writes: a dangling
// link is followed to its target, and the folder is resolved through links.
func wouldCreate(p string) string {
	for hops := 0; hops < 40; hops++ {
		info, err := os.Lstat(p)
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			break
		}
		target, err := os.Readlink(p)
		if err != nil {
			break
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(p), target)
		}
		p = target
	}
	dir, name := filepath.Split(p)
	if dir == "" {
		dir = "."
	}
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	if abs, err := filepath.Abs(filepath.Join(dir, name)); err == nil {
		return abs
	}
	return filepath.Clean(filepath.Join(dir, name))
}

// newNamesAreOneFile measures whether two names that don't exist yet, in one
// folder, are one file (B.c4m and b.c4m on a volume that folds case, or two
// Unicode forms of a name). Which names a volume folds is measured, never
// predicted: a is created empty, and if b then exists and is a, they are
// one. Then a is removed and the folder's time put back, so the folder is as
// it was. Otherwise a is left empty, to be written next.
func newNamesAreOneFile(a, b string) bool {
	pa, pb := wouldCreate(a), wouldCreate(b)
	if pa == pb {
		return false // sameFile has answered
	}
	if _, err := os.Lstat(pa); err == nil {
		return false
	}
	if _, err := os.Lstat(pb); err == nil {
		return false
	}
	da, err := os.Stat(filepath.Dir(pa))
	if err != nil {
		return false
	}
	db, err := os.Stat(filepath.Dir(pb))
	if err != nil || !os.SameFile(da, db) {
		return false
	}
	f, err := os.OpenFile(pa, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		return false // the write itself will report why
	}
	f.Close()
	ai, aerr := os.Stat(pa)
	bi, berr := os.Stat(pb)
	one := aerr == nil && berr == nil && os.SameFile(ai, bi)
	if one {
		os.Remove(pa)
		os.Chtimes(filepath.Dir(pa), da.ModTime(), da.ModTime())
	}
	return one
}

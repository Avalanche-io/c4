package reconcile

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"github.com/Avalanche-io/c4/c4m"
)

// A folder may take two different names for one: a case-insensitive
// volume folds case (README.md, readme.md), APFS folds Unicode forms (the
// NFC and NFD spellings of é), and some volumes fold ß and ss or σ and ς.
// Writing both paired one file's name with the other's bytes, or merged
// two directories into one, and through 1.0.25 `c4 patch` did that with
// exit 0.
//
// The collision is measured on the destination before anything is
// written, never predicted from a rule: in a throwaway folder at each
// destination directory (or its nearest existing ancestor), that
// directory's names are made as empty files in byte order, and a name that
// resolves to a file already made for an earlier name (the same file, by
// os.SameFile) is folded onto it. Nothing is removed while measuring, so a
// file system that reuses inodes cannot fake a match. In each set the last
// name in byte order is written whole (name and bytes); the others are
// refused and reported, with their subtrees, and are never written.
//
// Measuring writes into the folder, so a folder is measured only where two
// names that would be siblings there could fold: equal under foldKey, the
// one list of the ways of folding the probe is there to find. And a
// measured folder is given its time back. Through 1.0.26 every folder
// whose target listed two or more children was measured and kept the time
// of planning, so re-planning a settled tree was not empty, and a run
// refused for missing content left the destination changed.

// foldCollisions finds the target paths the destination folds onto a
// sibling's name. It returns the refused entries (a directory once, with
// its entry count) and every path to skip.
//
// A dry run writes nothing, so it measures nothing: names that differ only
// in case are returned in maybe as a hint, unmeasured, and nothing is
// refused. A real run measures every directory; a directory it could not
// measure is returned in unmeasured, with why, and nothing in it is
// refused on a guess.
func foldCollisions(dirPath string, targetPaths map[string]*c4m.Entry, measure bool) (refusals []Refusal, skip map[string]bool, maybe, unmeasured []Collision, winners []string) {
	skip = make(map[string]bool)
	siblings := make(map[string][]string) // parent path -> its children's paths
	for p := range targetPaths {
		siblings[parentOf(p)] = append(siblings[parentOf(p)], p)
	}

	winnerOf := make(map[string]string) // loser path -> winner path
	var losers []string
	for parent, members := range siblings {
		if len(members) < 2 {
			continue
		}
		sort.Strings(members)
		if !measure {
			maybe = append(maybe, caseHints(members)...)
			continue
		}
		dir := filepath.Join(dirPath, filepath.FromSlash(parent))
		if !measureEveryFolder && !mayFold(dir, members) {
			continue // no two names there could fold: nothing to measure
		}
		sets, err := measureFolds(dir, members)
		if err != nil {
			unmeasured = append(unmeasured, Collision{Path: parent, Err: err.Error()})
			continue
		}
		for _, set := range sets {
			winner := set[len(set)-1]
			winners = append(winners, winner)
			for _, l := range set[:len(set)-1] {
				winnerOf[l] = winner
				losers = append(losers, l)
			}
		}
	}

	sort.Strings(losers)
	for _, l := range losers {
		if skip[l] {
			continue // already refused under a refused ancestor
		}
		r := Refusal{Path: l, Reason: "this folder takes it for " + lastSegment(winnerOf[l]) + " (measured)"}
		for p := range targetPaths {
			if p == l || (strings.HasSuffix(l, "/") && strings.HasPrefix(p, l)) {
				skip[p] = true
				r.Entries++
			}
		}
		refusals = append(refusals, r)
	}
	sortCollisions(maybe)
	sortCollisions(unmeasured)
	sort.Strings(winners)
	return refusals, skip, maybe, unmeasured, winners
}

// caseHints returns, for a dry run, the sibling names that differ only in
// case: a hint, not a measurement. Folds the hint cannot predict (Unicode
// forms) are caught by a real run.
func caseHints(members []string) []Collision {
	byFold := make(map[string][]string)
	for _, m := range members {
		k := strings.ToLower(lastSegment(m))
		byFold[k] = append(byFold[k], m)
	}
	var out []Collision
	for _, set := range byFold {
		if len(set) < 2 {
			continue
		}
		sort.Strings(set)
		for _, m := range set[:len(set)-1] {
			out = append(out, Collision{Path: m, With: set[len(set)-1]})
		}
	}
	return out
}

// measureFolds makes members' names (siblings, in byte order) as empty
// files in a throwaway folder at destDir, or at its nearest existing
// ancestor, and returns the sets of two or more names the folder takes for
// one, each in byte order. A name whose lookup already resolves to a file
// made for an earlier name joins that name's set; nothing is removed
// until the measurement is done.
func measureFolds(destDir string, members []string) ([][]string, error) {
	at := destDir
	for {
		info, err := os.Lstat(at)
		if err == nil && info.IsDir() {
			break
		}
		if err == nil {
			// A link or file stands where a directory goes: measure beside
			// it, never through it.
			at = filepath.Dir(at)
			continue
		}
		next := filepath.Dir(at)
		if next == at {
			return nil, os.ErrNotExist
		}
		at = next
	}
	// The folder's time before the probe, given back once it is gone:
	// making and removing the probe changes it. Its access time becomes
	// that time too, and its change time moves; neither is recorded.
	before, statErr := os.Stat(at)
	probe, err := makeProbeDir(at, probePrefix)
	if err != nil {
		return nil, err
	}
	defer func() {
		os.RemoveAll(probe)
		if statErr == nil {
			os.Chtimes(at, before.ModTime(), before.ModTime())
		}
	}()

	type made struct {
		path string
		info os.FileInfo
	}
	var files []made
	setOf := make(map[string]int) // made path -> index into sets
	var sets [][]string
	for _, m := range members {
		name := lastSegment(m)
		p := filepath.Join(probe, name)
		if info, err := os.Lstat(p); err == nil {
			// The folder already lists a file this probe made for an
			// earlier name: find which, by identity.
			for _, f := range files {
				if os.SameFile(f.info, info) {
					i, ok := setOf[f.path]
					if !ok {
						i = len(sets)
						sets = append(sets, []string{f.path})
						setOf[f.path] = i
					}
					sets[i] = append(sets[i], m)
					setOf[m] = i
					break
				}
			}
			continue
		}
		f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return nil, err
		}
		f.Close()
		info, err := os.Lstat(p)
		if err != nil {
			return nil, err
		}
		files = append(files, made{m, info})
	}
	return sets, nil
}

// mayFold reports whether two names that would be siblings in dir (the
// target's members, and the names dir already lists) are equal under
// foldKey, at least one of them not listed in dir under exactly that
// spelling. Two names dir already lists exactly are already told apart.
// It only reads dir; one it cannot read is measured, as before.
func mayFold(dir string, members []string) bool {
	listed := make(map[string]bool)
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return true
	}
	for _, e := range entries {
		listed[e.Name()] = true
	}
	names := make(map[string]bool) // name -> not listed under exactly that spelling
	for _, m := range members {
		n := lastSegment(m)
		names[n] = names[n] || !listed[n]
	}
	for n := range listed {
		if _, ok := names[n]; !ok {
			names[n] = false
		}
	}
	type group struct {
		count int
		fresh bool
	}
	groups := make(map[string]*group)
	for n, fresh := range names {
		k := foldKey(n)
		g := groups[k]
		if g == nil {
			g = &group{}
			groups[k] = g
		}
		g.count++
		g.fresh = g.fresh || fresh
		if g.count >= 2 && g.fresh {
			return true
		}
	}
	return false
}

// foldKey maps a name to a key under which every name a folder might take
// for it is equal. It is the one list of the ways of folding the probe is
// there to measure:
//   - case, by Unicode simple case folding (README.md and readme.md; σ, ς
//     and Σ; the Ångström sign and Å; the Kelvin sign and K);
//   - ß and ss;
//   - Unicode forms (the NFC and NFD spellings of é). The standard library
//     carries no normalisation tables, so a letter followed by combining
//     marks, and any run of other characters outside ASCII, is one
//     placeholder (as are ';' and '`', which a non-ASCII character
//     decomposes to). That keys more names alike than any folder folds,
//     never fewer.
//
// Equal keys say only that a folder may fold the names; the probe measures
// whether it does.
func foldKey(name string) string {
	const placeholder = '\uFFFD'
	out := make([]rune, 0, len(name))
	putPlaceholder := func() {
		if n := len(out); n > 0 && out[n-1] == placeholder {
			return
		}
		out = append(out, placeholder)
	}
	for _, r := range name {
		r = foldMin(r)
		switch {
		case unicode.Is(unicode.M, r):
			// A combining mark: it and the character before it are one.
			if n := len(out); n > 0 {
				out = out[:n-1]
			}
			putPlaceholder()
		case r == foldMin('\u00df'): // ß
			s := foldMin('s')
			out = append(out, s, s)
		case r > unicode.MaxASCII || r == ';' || r == '`':
			putPlaceholder()
		default:
			out = append(out, r)
		}
	}
	return string(out)
}

// foldMin is the least rune of r's simple case-folding orbit, so every
// case of a letter maps to one rune.
func foldMin(r rune) rune {
	m := r
	for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
		if f < m {
			m = f
		}
	}
	return m
}

// probePrefix names the throwaway folders the measurement makes.
const probePrefix = ".c4-fold-probe-"

// makeProbeDir makes a probe folder; a variable so a test can count them.
var makeProbeDir = os.MkdirTemp

// measureEveryFolder makes a real Plan measure every folder whose target
// lists two or more children, skipping none; a test sets it to check that
// skipping changes only the writes, never the answer.
var measureEveryFolder = false

func parentOf(p string) string {
	b := strings.TrimSuffix(p, "/")
	if i := strings.LastIndex(b, "/"); i >= 0 {
		return b[:i+1]
	}
	return ""
}

func lastSegment(p string) string {
	b := strings.TrimSuffix(p, "/")
	if i := strings.LastIndex(b, "/"); i >= 0 {
		return b[i+1:]
	}
	return b
}

func sortCollisions(c []Collision) {
	sort.Slice(c, func(i, j int) bool { return c[i].Path < c[j].Path })
}

// respell makes the folder list path's entry under exactly path's name.
// When the folder lists the same file under another spelling, it is
// renamed in two steps through a temporary name, since a rename between
// two spellings of one name is not reliably a rename everywhere.
func respell(path string) error {
	dir, want := filepath.Split(path)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	target, err := os.Lstat(path)
	if err != nil {
		return nil // not written; nothing to respell
	}
	for _, e := range entries {
		if e.Name() == want {
			return nil // already listed exactly
		}
	}
	for _, e := range entries {
		info, err := os.Lstat(filepath.Join(dir, e.Name()))
		if err != nil || !os.SameFile(info, target) {
			continue
		}
		tmp := filepath.Join(dir, ".c4-respell-"+want)
		if err := os.Rename(filepath.Join(dir, e.Name()), tmp); err != nil {
			return err
		}
		return os.Rename(tmp, path)
	}
	return nil
}

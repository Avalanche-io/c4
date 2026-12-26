package main

import (
	"fmt"
	"os"
	"sort"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/internal/listings"
)

// The words for what a c4m needs and this machine doesn't have, in one
// place, so every command says them alike.
//
// A c4m made here is whole here: a capture stores every folder's listing,
// and a command that needs one reads it and says nothing. A c4m that came
// from elsewhere may have arrived ahead of what it names, in two ways that
// are kept apart:
//   - a folder's listing is not local: the description is not complete here;
//   - a file's content is not local: the description is complete, and only
//     making the files needs the bytes.
//
// A store that can't be read is neither. It is an error, and what it holds
// is unknown.

// listingLine says why the listing of one folder can't be used.
func listingLine(m listings.Missing) string {
	switch {
	case m.Err != nil:
		return fmt.Sprintf("%s: can't read its listing from the store: %s: %v", m.Path, m.ID, m.Err)
	case m.Why == listings.NoStore:
		return fmt.Sprintf("%s: listing not local (no store configured): %s", m.Path, m.ID)
	}
	return fmt.Sprintf("%s: listing not local: %s", m.Path, m.ID)
}

// refuseIncomplete names each listing a command needs and can't have, then
// exits 1. what is the subject of the closing sentence: "this c4m", say.
// It is for a command that has printed nothing and changed nothing.
func refuseIncomplete(what string, missing []listings.Missing) {
	sort.SliceStable(missing, func(i, j int) bool { return missing[i].Path < missing[j].Path })
	unread := false
	for _, m := range missing {
		fmt.Fprintln(os.Stderr, listingLine(m))
		unread = unread || m.Err != nil
	}
	if unread {
		fatalf("Error: the store couldn't be read. Nothing was done.")
	}
	are := "folder listing is"
	if len(missing) != 1 {
		are = "folder listings are"
	}
	fatalf("Error: %s is not complete here: %d %s not local. Nothing was done.", what, len(missing), are)
}

// contentLines names each content in ids that target needs: a path that
// needs it, how many more do, and its C4 ID. files counts the paths.
func contentLines(target *c4m.Manifest, ids []c4.ID, noStore bool) (lines []string, files int) {
	want := make(map[c4.ID][]string, len(ids))
	for _, id := range ids {
		want[id] = nil
	}
	for p, e := range c4m.EntryPaths(target.Entries) {
		if ps, ok := want[e.C4ID]; ok && !e.IsDir() {
			want[e.C4ID] = append(ps, p)
		}
	}
	words := "content not local"
	if noStore {
		words += " (no store configured)"
	}
	for id, ps := range want {
		sort.Strings(ps)
		switch len(ps) {
		case 0:
			lines = append(lines, fmt.Sprintf("%s: %s", words, id))
			files++
		case 1:
			lines = append(lines, fmt.Sprintf("%s: %s: %s", ps[0], words, id))
		case 2:
			lines = append(lines, fmt.Sprintf("%s (and 1 more path): %s: %s", ps[0], words, id))
		default:
			lines = append(lines, fmt.Sprintf("%s (and %d more paths): %s: %s", ps[0], len(ps)-1, words, id))
		}
		files += len(ps)
	}
	sort.Strings(lines)
	return lines, files
}

// refuseWithoutContent names the content a patch needs and can't have, then
// exits 1, before the destination is touched.
func refuseWithoutContent(target *c4m.Manifest, ids []c4.ID, noStore bool) {
	lines, files := contentLines(target, ids, noStore)
	for _, l := range lines {
		fmt.Fprintln(os.Stderr, l)
	}
	fatalf("Error: this description is complete here, but the content of %s is not local. Nothing was changed.", pluralize(files, "file"))
}

// stateOf is the first thing c4 explain says of a c4m: whether every
// listing it needs is local, and how much of the content is. m has every
// local listing read into it, missing are the others, and isLocal answers
// for one file's content.
func stateOf(name string, m *c4m.Manifest, missing []listings.Missing, isLocal func(c4.ID) bool) string {
	files, dirs, away := 0, 0, 0
	local := make(map[c4.ID]bool)
	for _, e := range m.Entries {
		if e.IsDir() {
			dirs++
			continue
		}
		files++
		if e.C4ID.IsNil() {
			continue // what it holds was never recorded, so nothing to look for
		}
		here, asked := local[e.C4ID]
		if !asked {
			here = isLocal(e.C4ID)
			local[e.C4ID] = here
		}
		if !here {
			away++
		}
	}
	if len(missing) > 0 {
		are := "is"
		if len(missing) != 1 {
			are = "are"
		}
		s := fmt.Sprintf("%s is not complete here: %d of %s %s not local. %s listed so far",
			name, len(missing), pluralize(dirs, "folder listing"), are, pluralize(files, "file"))
		switch {
		case files == 0:
			return s + "."
		case away == 0:
			return s + "; all content for them is local."
		}
		return s + fmt.Sprintf("; the content of %d is not local.", away)
	}
	s := fmt.Sprintf("%s is complete here: %s in %s.", name, pluralize(files, "file"), pluralize(dirs, "folder"))
	if away == 0 {
		return s + " All content is local."
	}
	return s + fmt.Sprintf(" The content of %s is not local.", pluralize(away, "file"))
}

package main

import (
	"fmt"
	"os"
	"sort"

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

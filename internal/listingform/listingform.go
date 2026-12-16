// Package listingform says what a folder's stored listing is. A folder
// carried by reference (its line and C4 ID, no children listed) has its
// listing read by that C4 ID; the object read is that listing only when
// Check accepts it. Both readers of a listing, the c4m package's chain
// resolver (readListing) and core's listing expander (internal/listings),
// ask Check, so what one accepts as a listing the other accepts too.
//
// A listing is the canonical one-level text of a folder (SPECIFICATION.md,
// "Computing Directory C4 IDs"): its bytes hash to the folder's C4 ID, and
// every line is an entry at the top level. A fragment, the section after
// a base as `c4 diff A.c4m B/` writes it, opens with a bare C4 ID and is
// never a listing: it describes nothing until its base is constructed.
// Through 1.0.27 the expander took any object that parsed for a listing,
// so a folder whose C4 ID named a stored fragment was built from the
// fragment's own entries, its base never built.
package listingform

import (
	"bytes"
	"errors"
	"fmt"

	"github.com/Avalanche-io/c4"
)

// ErrNotListing is the error of every object Check refuses.
var ErrNotListing = errors.New("not a listing")

// notListing is Check's refusal: its text says why, phrased to follow "the
// folder P (C4 ID X) ".
type notListing struct{ why string }

func (n notListing) Error() string        { return n.why }
func (n notListing) Is(target error) bool { return target == ErrNotListing }

// Check returns nil when data, read for the C4 ID id, is a listing: its
// bytes hash to id, and every non-blank line is an entry at the top level.
// Otherwise it returns an error that is ErrNotListing and says why,
// phrased to follow "the folder P (C4 ID X) ": a fragment "is a patch over
// a base, not a listing". Check reads lines only; the caller decodes the
// entries with the c4m package, and refuses one that does not parse as it
// refuses what Check refuses (NotParsed).
func Check(data []byte, id c4.ID) error {
	if c4.Identify(bytes.NewReader(data)) != id {
		return notListing{"has a stored object that does not hash to that C4 ID"}
	}
	n, entries := 0, false
	for len(data) > 0 {
		var line []byte
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			line, data = data[:i], data[i+1:]
		} else {
			line, data = data, nil
		}
		n++
		trimmed := bytes.TrimSpace(line)
		switch {
		case len(trimmed) == 0:
			continue
		case !bytes.ContainsAny(trimmed, " \t") && !entries:
			// A bare C4 ID before any entry: the base a fragment opens
			// with. No entry line is a single field.
			return notListing{"is a patch over a base, not a listing"}
		case !bytes.ContainsAny(trimmed, " \t"):
			// A checkpoint or an inline ID list after entries.
			return notListing{fmt.Sprintf("is not a one-level listing: line %d of its stored object is not an entry", n)}
		case line[0] == ' ' || line[0] == '\t':
			return notListing{fmt.Sprintf("is not a one-level listing: line %d of its stored object is below the top level", n)}
		}
		entries = true
	}
	return nil
}

// NotParsed is the refusal of an object Check accepted whose entries the
// c4m decoder refused, phrased as Check's are.
func NotParsed(err error) error {
	return notListing{"is not a listing: its stored object does not parse: " + err.Error()}
}

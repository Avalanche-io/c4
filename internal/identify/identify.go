// Package identify computes the C4 ID of what a reader yields, and says when
// the read failed.
//
// c4.Identify, whose signature is fixed on the 1.0 line, returns the nil ID
// on a failed read and no error. Core's own callers that read a file or
// stdin use Reader instead, so an ID is never given for bytes that weren't
// all read.
package identify

import (
	"crypto/sha512"
	"io"

	"github.com/Avalanche-io/c4"
)

// Reader returns the C4 ID of everything r yields, or the nil ID and the
// read's error. On a read that succeeds it is c4.Identify's ID.
func Reader(r io.Reader) (c4.ID, error) {
	h := sha512.New()
	if _, err := io.Copy(h, r); err != nil {
		return c4.ID{}, err
	}
	return c4.Digest(h.Sum(nil)).ID(), nil
}

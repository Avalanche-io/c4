package c4

import (
	"bytes"
	"crypto/sha512"
	"io"
	"sort"
	"strconv"
	"strings"
)

const (
	charset = "123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz"
	base    = 58
)

var (
	lut     [256]byte
	lowbyte = byte('1')
	prefix  = []byte{'c', '4'}
	idlen   = 90

	// Id of empty string
	nilID = Identify(bytes.NewReader([]byte{}))

	// Id with all bytes set to 0.
	voidID ID

	// Id with all bytes set to 255.
	maxID ID
)

type errBadChar int

func (e errBadChar) Error() string {
	return "non c4 id character at position " + strconv.Itoa(int(e))
}

type errBadLength int

func (e errBadLength) Error() string {
	return "c4 ids must be 90 characters long, input length " + strconv.Itoa(int(e))
}

// errBadPrefix is the refusal of a text of the right length whose first
// two bytes are not "c4".
type errBadPrefix string

func (e errBadPrefix) Error() string {
	return "not a c4 id: the prefix must be \"c4\", not " + strconv.Quote(string(e))
}

// errRange is the refusal of 88 valid digits naming a number of 2^512 or
// more: no SHA-512 digest has that value.
type errRange struct{}

func (errRange) Error() string {
	return "not a c4 id: its digits name a number of 2^512 or more, out of range"
}

// largestText is the text of the largest C4 ID, 2^512 - 1 (64 bytes of
// 0xff). Every C4 ID has 88 digits of fixed width, so a text names 2^512
// or more exactly when its digits compare greater than these, digit by
// digit in alphabet order.
const largestText = "c467rpwLCuS5DGA8KGZXKsVQ7dnPb9goRLoKfgGbLfQg9WoLUgNY77E2jT11fem3coV9nAkguBACzrU1iyZM4B8roQ"

type errNil struct{}

func (e errNil) Error() string {
	return "unexpected nil id"
}

type errInvalidTree struct{}

func (e errInvalidTree) Error() string {
	return "invalid tree data"
}

func init() {
	for i := range lut {
		lut[i] = 0xFF
	}
	for i, c := range charset {
		lut[c] = byte(i)
	}
	for i := range maxID[:] {
		maxID[i] = 0xFF
	}
}

// Generate an id from an io.Reader
func Identify(src io.Reader) (id ID) {
	h := sha512.New()
	_, err := io.Copy(h, src)
	if err != nil && err != io.EOF {
		return id
	}
	copy(id[:], h.Sum(nil))
	return id
}

// ID represents a C4 ID.
type ID [64]byte

// Digest represents the raw 64-byte SHA-512 hash (simplified from id subpackage for db compatibility)
type Digest []byte

// ID converts a Digest to an ID
func (d Digest) ID() ID {
	var id ID
	copy(id[:], d)
	return id
}

// Identifiable is an interface that requires an ID() method that returns
// the c4 ID of the object.
type Identifiable interface {
	ID() ID
}

// IsNil reports whether the ID is the zero value (all zero bytes).
func (id ID) IsNil() bool {
	for _, b := range id[:] {
		if b != 0 {
			return false
		}
	}
	return true
}

// digitsInRange reports whether a text of 90 bytes, its digits all in the
// alphabet, names a number below 2^512: its digits compare no greater than
// the largest C4 ID's, digit by digit in alphabet order. The digits have a
// fixed width, so the comparison is exact, and needs no arithmetic.
func digitsInRange(source string) bool {
	for j := 2; j < idlen; j++ {
		if d, top := lut[source[j]], lut[largestText[j]]; d != top {
			return d < top
		}
	}
	return true
}

// Parse parses a C4 ID string into an ID.
//
// A C4 ID is exactly 90 characters: "c4", then 88 base-58 digits, left-
// padded with '1', naming a number below 2^512 (the SMPTE standard's
// 64-byte digest). Anything else is not a C4 ID and is refused, never
// truncated, wrapped or read as some other ID. The text is checked before
// it is decoded, in this order, and the error names the first fault: its
// length, its prefix, the first byte outside the alphabet (by its 0-based
// position), and its range. A refusal returns the zero ID. Through 1.0.27
// only the length and the characters after the first two were checked: a
// text with any prefix parsed, and 88 digits naming 2^512 or more kept
// their 64 high bytes, another C4 ID.
func Parse(source string) (ID, error) {
	var id ID
	if len(source) != idlen {
		return id, errBadLength(len(source))
	}
	if source[0] != prefix[0] || source[1] != prefix[1] {
		return id, errBadPrefix(source[:2])
	}
	for j := 2; j < idlen; j++ {
		if lut[source[j]] == 0xFF {
			return id, errBadChar(j)
		}
	}
	if !digitsInRange(source) {
		return id, errRange{}
	}

	// The 88 digits after the first two characters are one big-endian
	// number, kept as seventeen big-endian 32-bit limbs (544 bits, and
	// 58^88 < 2^516). The digits are read five at a time, since 58^5 is
	// below 2^32: seventeen groups of five, then a last group of three.
	// Each group multiplies the number by 58^k and adds the group's value.
	const base5 = base * base * base * base * base
	var n [17]uint32
	for i := 2; i < idlen; i += 5 {
		k, mul := 5, uint64(base5)
		if idlen-i < 5 {
			k, mul = idlen-i, 1
			for j := 0; j < k; j++ {
				mul *= base
			}
		}
		var carry uint64
		for j := i; j < i+k; j++ {
			carry = carry*base + uint64(lut[source[j]])
		}
		for x := len(n) - 1; x >= 0; x-- {
			cur := uint64(n[x])*mul + carry
			n[x] = uint32(cur)
			carry = cur >> 32
		}
	}

	var data [68]byte
	for x, v := range n {
		data[4*x], data[4*x+1], data[4*x+2], data[4*x+3] = byte(v>>24), byte(v>>16), byte(v>>8), byte(v)
	}
	// The range check above leaves a number below 2^512: 64 bytes, and
	// data[:4] zero.
	if data[3] != 0 {
		return ID{}, errRange{}
	}
	copy(id[:], data[4:])
	return id, nil
}

// Digest returns the C4 Digest of the ID.
func (id ID) Digest() []byte {
	return id[:]
}

// Cmp compares two IDs.
// There are 3 possible return values.
//
// -1 : Calling id is less than argument id.
//
//	0 : Calling id and argument id are identical.
//
// +1 : Calling id is greater than argument id.
//
// Comparison is done on the actual numerical value of the ids.
// Not the string representation.
func (l ID) Cmp(r ID) int {
	return bytes.Compare(l[:], r[:])
}

// String returns the standard string representation of a C4 id.
//
// The 64-byte digest is read as one big-endian number and written as 88
// base58 digits after "c4", most significant first. A digit of zero is
// written '1', so a smaller number is padded with '1' on the left. 88
// digits always suffice, since 58^88 > 2^512.
func (id ID) String() string {
	// The number is kept as sixteen big-endian 32-bit limbs. Each pass
	// divides it by 58^5, which is below 2^32, and the remainder gives the
	// next five digits, least significant first.
	const base5 = base * base * base * base * base
	var n [16]uint32
	for i := range n {
		n[i] = uint32(id[4*i])<<24 | uint32(id[4*i+1])<<16 | uint32(id[4*i+2])<<8 | uint32(id[4*i+3])
	}

	var encoded [90]byte
	encoded[0] = 'c'
	encoded[1] = '4'
	top := 0 // n[:top] are zero
	for pos := 89; pos > 1; {
		for top < len(n) && n[top] == 0 {
			top++
		}
		var rem uint64
		for i := top; i < len(n); i++ {
			cur := rem<<32 | uint64(n[i])
			n[i] = uint32(cur / base5)
			rem = cur % base5
		}
		for k := 0; k < 5 && pos > 1; k++ {
			encoded[pos] = charset[rem%base]
			rem /= base
			pos--
		}
	}
	return string(encoded[:])
}

// Returns true if B less than A in: A.Less(B)
func (id ID) Less(idArg ID) bool {
	return id.Cmp(idArg) < 0
}

func (l ID) Sum(r ID) ID {
	switch bytes.Compare(l[:], r[:]) {
	case -1:
		// Left is smaller, already in order
	case 1:
		// Left is larger, swap to maintain canonical order
		l, r = r, l
	case 0:
		// Identical, no sum needed
		return l
	}

	h := sha512.New()
	h.Write(l[:])
	h.Write(r[:])
	var id ID
	copy(id[:], h.Sum(nil))
	return id
}

func (id *ID) UnmarshalJSON(data []byte) error {
	// Remove JSON quotes only (not ID content)
	s := strings.Trim(string(data), `"`)
	if len(s) == 0 {
		return nil
	}
	i, err := Parse(s)
	if err != nil {
		return err
	}
	copy(id[:], i[:])
	return nil
}

func (id ID) MarshalJSON() ([]byte, error) {
	if id.IsNil() {
		return []byte(`""`), nil
	}
	return []byte(`"` + id.String() + `"`), nil
}

type IDs []ID

func (d IDs) Len() int           { return len(d) }
func (d IDs) Less(i, j int) bool { return bytes.Compare(d[i][:], d[j][:]) < 0 }
func (d IDs) Swap(i, j int)      { d[i], d[j] = d[j], d[i] }

// Provides a computed C4 Tree for the slice of digests
func (d IDs) Tree() Tree {
	if !sort.IsSorted(d) {
		sort.Sort(d)
	}
	// Deduplicate sorted slice in-place
	if len(d) > 1 {
		j := 1
		for i := 1; i < len(d); i++ {
			if d[i] != d[i-1] {
				d[j] = d[i]
				j++
			}
		}
		d = d[:j]
	}
	t := NewTree(d)
	t.compute()
	return t
}

func (d IDs) ID() ID {
	t := d.Tree()
	return t.ID()
}

package c4

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"math/big"
	"math/rand"
	"os"
	"strings"
	"testing"
)

// The largest C4 ID, the text of 2^512 - 1 (64 bytes of 0xff), as the
// shared vector's README gives it.
const largestIDText = "c467rpwLCuS5DGA8KGZXKsVQ7dnPb9goRLoKfgGbLfQg9WoLUgNY77E2jT11fem3coV9nAkguBACzrU1iyZM4B8roQ"

// The largest C4 ID's text is what the encoder writes for 64 bytes of
// 0xff, and it parses back to them: so no copy of the constant carries a
// mistyped digit.
func TestLargestIDText(t *testing.T) {
	var top ID
	for i := range top {
		top[i] = 0xff
	}
	if largestText != largestIDText {
		t.Fatalf("Parse's range constant is\n%s\nwant\n%s", largestText, largestIDText)
	}
	if got := top.String(); got != largestIDText {
		t.Fatalf("the encoder writes 2^512-1 as\n%s\nwant\n%s", got, largestIDText)
	}
	if id, err := Parse(largestIDText); err != nil || id != top {
		t.Fatalf("Parse(largest): %v, %x", err, id[:])
	}
}

// Every case of the shared vector (testdata/id-parse-vector, copied byte
// for byte from the generator's output): an "ok" text parses to its
// digest; a "refuse" text is refused, naming the kind of fault, and gives
// the zero ID. Through 1.0.27 Parse checked only the length and the
// characters after the first two: a wrong prefix parsed, and a value of
// 2^512 or more kept its 64 high bytes.
func TestParseVector(t *testing.T) {
	f, err := os.Open("testdata/id-parse-vector/cases.tsv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	n := 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		n++
		fields := strings.SplitN(line, "\t", 2)
		if len(fields) != 2 {
			t.Fatalf("malformed case: %q", line)
		}
		text, err := hex.DecodeString(fields[0])
		if err != nil {
			t.Fatalf("malformed case: %q", line)
		}
		want := strings.Fields(fields[1])
		id, err := Parse(string(text))
		switch want[0] {
		case "ok":
			digest, derr := hex.DecodeString(want[1])
			if derr != nil || len(digest) != 64 {
				t.Fatalf("malformed case: %q", line)
			}
			if err != nil || !bytes.Equal(id[:], digest) {
				t.Errorf("%q: Parse gives %x, %v; want %s", text, id[:], err, want[1])
			}
		case "refuse":
			if err == nil {
				t.Errorf("%q: parsed to %x; want refused (%s)", text, id[:], fields[1])
				continue
			}
			if !id.IsNil() {
				t.Errorf("%q: refused (%v) but gave %x; want the zero ID", text, err, id[:])
			}
			var name string
			switch want[1] {
			case "length":
				name = "length"
			case "prefix":
				name = "prefix"
			case "character":
				name = "character at position " + want[2]
			case "range":
				name = "range"
			default:
				t.Fatalf("unknown kind in %q", line)
			}
			if !strings.Contains(err.Error(), name) {
				t.Errorf("%q: refused with %q; want it to name %q (%s)", text, err, name, fields[1])
			}
		default:
			t.Fatalf("unknown expectation in %q", line)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if n != 117 {
		t.Fatalf("read %d cases, want the vector's 117", n)
	}
}

// digitsInRange, the range check made on the text, is exact: it agrees
// with arithmetic (math/big, against 2^512) on every case of the vector
// whose digits are all in the alphabet, on the texts either side of the
// largest C4 ID at every digit, and on random texts that begin like it.
func TestDigitsInRangeIsExact(t *testing.T) {
	limit := new(big.Int).Lsh(big.NewInt(1), 512)
	value := func(s string) *big.Int {
		n := new(big.Int)
		for j := 2; j < 90; j++ {
			n.Mul(n, big.NewInt(base))
			n.Add(n, big.NewInt(int64(lut[s[j]])))
		}
		return n
	}
	check := func(s string) {
		t.Helper()
		if got, want := digitsInRange(s), value(s).Cmp(limit) < 0; got != want {
			t.Errorf("digitsInRange(%s) = %v, arithmetic says %v", s, got, want)
		}
	}
	var texts []string
	f, err := os.Open("testdata/id-parse-vector/cases.tsv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		b, _ := hex.DecodeString(strings.SplitN(line, "\t", 2)[0])
		texts = append(texts, string(b))
	}
	for j := 2; j < 90; j++ {
		for _, dir := range []int{-1, 1} {
			b := []byte(largestIDText)
			k := int(lut[b[j]]) + dir
			if k < 0 || k >= base {
				continue
			}
			b[j] = charset[k]
			texts = append(texts, string(b))
		}
	}
	r := rand.New(rand.NewSource(2))
	for i := 0; i < 20000; i++ {
		b := []byte(largestIDText)
		for j := 3 + r.Intn(87); j < 90; j++ {
			b[j] = charset[r.Intn(base)]
		}
		texts = append(texts, string(b))
	}
	n := 0
	for _, s := range texts {
		if len(s) != 90 || s[:2] != "c4" {
			continue
		}
		bad := false
		for j := 2; j < 90; j++ {
			bad = bad || lut[s[j]] == 0xFF
		}
		if bad {
			continue
		}
		check(s)
		n++
	}
	if n < 20000 {
		t.Fatalf("checked %d texts", n)
	}
}

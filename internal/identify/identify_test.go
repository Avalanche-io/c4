package identify

import (
	"errors"
	"strings"
	"testing"

	"github.com/Avalanche-io/c4"
)

// partWay yields 10 bytes, then fails.
//
// It is a reader of its own, not a wrapper that embeds an *os.File. An
// embedded *os.File gives the wrapper a WriteTo method, so io.Copy calls the
// file's own WriteTo and never this Read, and the failure never fires: an
// instrument built that way measured nothing.
type partWay struct{ n int }

func (p *partWay) Read(b []byte) (int, error) {
	if p.n >= 10 {
		return 0, errors.New("read failed part way")
	}
	k := copy(b, strings.Repeat("x", 10-p.n))
	p.n += k
	return k, nil
}

func TestReaderReturnsTheReadError(t *testing.T) {
	id, err := Reader(&partWay{})
	if err == nil || !id.IsNil() {
		t.Fatalf("a read failing part way: id %s, err %v; want the nil ID and the error", id, err)
	}
	if got := c4.Identify(&partWay{}); !got.IsNil() {
		t.Fatalf("c4.Identify changed: %s", got)
	}
}

func TestReaderIsIdentifyOnAGoodRead(t *testing.T) {
	for _, s := range []string{"", "hello\n", strings.Repeat("z", 100000)} {
		got, err := Reader(strings.NewReader(s))
		if err != nil || got != c4.Identify(strings.NewReader(s)) {
			t.Fatalf("%d bytes: %s, %v; want c4.Identify's ID", len(s), got, err)
		}
	}
}

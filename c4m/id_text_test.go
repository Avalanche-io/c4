package c4m

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/Avalanche-io/c4"
)

// Every place the c4m package reads C4 ID text reads it with c4.Parse, so a
// text that is not a C4 ID (here 88 valid digits naming 2^512 or more) is
// refused wherever it stands: an entry's ID field, a bare line (a base or a
// checkpoint), an inline ID list, and a range's stored list. Through 1.0.27
// such a text was read as some other C4 ID, its high bytes kept, rc 0.

// outOfRange is "c4" and 88 "z": the largest text of the right shape,
// 58^88 - 1, well above 2^512 - 1.
var outOfRange = "c4" + strings.Repeat("z", 88)

func TestEveryIDFieldRefusesTextThatIsNotAC4ID(t *testing.T) {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	good := c4.Identify(strings.NewReader("hello"))
	m := NewManifest()
	m.AddEntry(&Entry{Name: "a.txt", Mode: 0o644, Timestamp: at, Size: 5, C4ID: good})
	text := string(marshal(t, m))
	id := good.String()

	wantRange := func(what string, err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), "range") {
			t.Errorf("%s: want a refusal naming the range, got %v", what, err)
		}
	}

	// An entry's C4 ID field.
	_, err := Unmarshal([]byte(strings.Replace(text, id, outOfRange, 1)))
	wantRange("an entry's C4 ID", err)

	// A bare line: a fragment's base, and a checkpoint after a section.
	_, err = Unmarshal([]byte(outOfRange + "\n" + text))
	wantRange("a base line", err)
	_, err = DecodePatchChain(strings.NewReader(outOfRange + "\n" + text))
	wantRange("a base line, read as a chain", err)
	_, err = Unmarshal([]byte(text + outOfRange + "\n" + text))
	wantRange("a checkpoint line", err)

	// An inline ID list after the entries.
	_, err = Unmarshal([]byte(text + id + outOfRange + "\n"))
	wantRange("an inline ID list", err)
	_, err = DecodePatchChain(strings.NewReader(text + id + outOfRange + "\n"))
	wantRange("an inline ID list, read as a chain", err)

	// A range's list, as stored: concatenated, and one per line.
	if IsIDListContent([]byte(id + outOfRange)) {
		t.Error("IsIDListContent takes a concatenated list holding a text that is not a C4 ID")
	}
	if IsIDListContent([]byte(id + "\n" + outOfRange + "\n")) {
		t.Error("IsIDListContent takes a line list holding a text that is not a C4 ID")
	}
	_, err = parseIDList(bytes.NewReader([]byte(id + "\n" + outOfRange + "\n")))
	wantRange("a line list", err)
}

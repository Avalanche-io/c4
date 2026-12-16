package c4m

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Avalanche-io/c4"
)

// errNoRoom is the error partWriter returns once it is full.
var errNoRoom = errors.New("no room left")

// partWriter takes the first room bytes written to it and refuses the
// rest with errNoRoom, as a disk that fills part way through a c4m does.
type partWriter struct {
	room int
	got  []byte
}

func (w *partWriter) Write(p []byte) (int, error) {
	left := w.room - len(w.got)
	if left <= 0 {
		return 0, errNoRoom
	}
	if len(p) > left {
		w.got = append(w.got, p[:left]...)
		return left, errNoRoom
	}
	w.got = append(w.got, p...)
	return len(p), nil
}

func wideManifest(n int) *Manifest {
	m := NewManifest()
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for i := 0; i < n; i++ {
		name := fmt.Sprintf("frame-with-a-long-name.%06d.exr", i)
		m.AddEntry(&Entry{Name: name, Mode: 0644, Timestamp: ts, Size: int64(i), C4ID: c4.Identify(strings.NewReader(name))})
	}
	return m
}

func foldedManifest(t *testing.T) *Manifest {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "range-data-vector", "folded.c4m"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := Unmarshal(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.RangeData) == 0 {
		t.Fatal("the folded vector carries no range data")
	}
	return m
}

// TestEncodeReturnsAPartWayWriteError checks that an Encode whose writer
// fails part way returns that writer's error, whether the failure comes
// at the first byte, inside an entry, inside the range data at the end,
// or past the first 64 KB of a wide c4m; that what reached the writer is
// a prefix of the c4m; and that a writer with room for all of it gets all
// of it, with no error.
func TestEncodeReturnsAPartWayWriteError(t *testing.T) {
	for _, c := range []struct {
		name string
		m    *Manifest
	}{
		{"three entries", wideManifest(3)},
		{"range data", foldedManifest(t)},
		{"wide", wideManifest(20000)},
	} {
		t.Run(c.name, func(t *testing.T) {
			full, err := Marshal(c.m)
			if err != nil {
				t.Fatal(err)
			}
			n := len(full)
			rooms := []int{0, 1, 100, n / 2, n - 10, n - 1}
			if n > 200<<10 {
				rooms = append(rooms, 64<<10-1, 64<<10, 64<<10+1, 200<<10)
			}
			for _, room := range rooms {
				w := &partWriter{room: room}
				err := NewEncoder(w).Encode(c.m)
				if err != errNoRoom {
					t.Errorf("room %d of %d: Encode returned %v, want the writer's error %v", room, n, err, errNoRoom)
				}
				if !bytes.HasPrefix(full, w.got) {
					t.Errorf("room %d of %d: the writer got %d bytes that are not the start of the c4m", room, n, len(w.got))
				}
			}
			for _, room := range []int{n, n + 1} {
				w := &partWriter{room: room}
				if err := NewEncoder(w).Encode(c.m); err != nil {
					t.Errorf("room %d of %d: Encode returned %v, want nil", room, n, err)
				}
				if !bytes.Equal(w.got, full) {
					t.Errorf("room %d of %d: the writer got %d bytes, want the whole c4m", room, n, len(w.got))
				}
			}
		})
	}
}

// TestEncodePatchReturnsAPartWayWriteError does the same for a patch: a
// failure on its first line (the old state's C4 ID) and one in its
// entries both return the writer's error.
func TestEncodePatchReturnsAPartWayWriteError(t *testing.T) {
	old, new := wideManifest(3), wideManifest(5)
	pr := PatchDiff(old, new)
	var buf bytes.Buffer
	if err := NewEncoder(&buf).EncodePatch(pr); err != nil {
		t.Fatal(err)
	}
	full := buf.Bytes()
	for _, room := range []int{0, 10, 91, 100, len(full) - 1} {
		w := &partWriter{room: room}
		if err := NewEncoder(w).EncodePatch(pr); err != errNoRoom {
			t.Errorf("room %d of %d: EncodePatch returned %v, want the writer's error", room, len(full), err)
		}
		if !bytes.HasPrefix(full, w.got) {
			t.Errorf("room %d of %d: the writer got %d bytes that are not the start of the patch", room, len(full), len(w.got))
		}
	}
	w := &partWriter{room: len(full)}
	if err := NewEncoder(w).EncodePatch(pr); err != nil || !bytes.Equal(w.got, full) {
		t.Errorf("room for all of it: EncodePatch returned %v and wrote %d of %d bytes", err, len(w.got), len(full))
	}
}

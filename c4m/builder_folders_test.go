package c4m

import (
	"strings"
	"testing"
	"time"

	"github.com/Avalanche-io/c4"
)

// What the builder writes for a folder: each field stands alone. A size or
// C4 ID the caller stated is kept as stated, null included; one not stated
// is derived from what is listed under the folder, deepest first, the C4
// ID before its parent's size. Through 1.0.27 a folder added without a size
// was written 0 and without a C4 ID was written with none.

func builderID(s string) c4.ID { return c4.Identify(strings.NewReader(s)) }

var builderTime = time.Unix(1_767_225_600, 0).UTC() // 2026-01-01T00:00:00Z

func builderFile(content string, size int64) EntryOption {
	return WithAttrs(builderID(content), size, 0o644, builderTime)
}

func marshalString(t *testing.T, m *Manifest) string {
	t.Helper()
	b, err := Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A folder inside a folder, nothing stated on either: the builder writes
// the text core's normaliser (c4 id FILE.c4m) writes for the same tree,
// byte for byte. Through 1.0.27 both folders were written size 0 with no
// C4 ID.
func TestBuilderFolderInsideFolder(t *testing.T) {
	m := NewBuilder().
		AddFile("root.txt", builderFile("root file", 9)).
		AddDir("src/", WithTimestamp(builderTime)).
		AddFile("a.swift", builderFile("a", 500)).
		AddFile("b.swift", builderFile("b", 300)).
		AddDir("lib/", WithTimestamp(builderTime)).
		AddFile("core.swift", builderFile("core", 3)).
		EndDir().
		End().
		MustBuild()
	want := "-rw-r--r-- 2026-01-01T00:00:00Z 9 root.txt c432e6bR6xzQxuRiXSf5Q1W3GERz4t5st8dZJAybzfJRhgxTs8iPVTgk9ua8iwKh6fMQ9msHfqE2RKWsQTbG9Joanx\n" +
		"drwxr-xr-x 2026-01-01T00:00:00Z 1341 src/ c41srnzSRisLvyfNBvDrfg8fbRUFfmdkVkX8G3wrQUgf3mJVxm19qMCCdYHSDrk99qjDWz3GZiwXzES1rQ676uN3B7\n" +
		"  -rw-r--r-- 2026-01-01T00:00:00Z 500 a.swift c41dF3bGD8iqVcrJJQpS6fEsVgg9iKeNHGCCEhK2C2cGYRm2dx8xeFU1wKbkBsCWdefaz82KeyfbBf8Pfkpm4C56cc\n" +
		"  -rw-r--r-- 2026-01-01T00:00:00Z 300 b.swift c42eZGVoPnaooPQKkZQFrwnTKhsHwi8GZftxNyzKBfx3dZJm5Zzuy6JbTA2eZDLdL8PCPQ51f3SvLLBA7V3fjLZ8Nm\n" +
		"  drwxr-xr-x 2026-01-01T00:00:00Z 139 lib/ c41axaVnK8PGEKP8A4VKRD8d5RibC7otpqwfk5Ts2obnp3bQeW5zYDARc2VKV5LdwCVh4Sz3Y61HYKXAWHKrjoZHRq\n" +
		"    -rw-r--r-- 2026-01-01T00:00:00Z 3 core.swift c45T6BpS92PhkCPKj5ETtKyZyseJ8TGoS6XRBGKKp6oumFdNhhRDTKLWtPwgmA89ghCt629RGEPCXweREs81MQ2rXP\n"
	if got := marshalString(t, m); got != want {
		t.Errorf("builder wrote\n%s\nwant (core's normaliser)\n%s", got, want)
	}
}

// A stated size is kept, null included, and a C4 ID not stated is still
// derived: the shape of a caller that states WithSize(-1) on its folder.
func TestBuilderStatedSizeKeptIDDerived(t *testing.T) {
	f := builderID("f")
	m := NewBuilder().
		AddDir("snapshots/", WithSize(-1)).
		AddFile("000.json", WithSize(8), WithC4ID(f)).
		End().
		AddDir("plain/").
		AddFile("000.json", WithSize(8), WithC4ID(f)).
		End().
		AddDir("stated/", WithSize(7), WithC4ID(f)).
		AddFile("x.txt", WithSize(1), WithC4ID(f)).
		End().
		MustBuild()
	snap, plain, stated := m.GetEntry("snapshots/"), m.GetEntry("plain/"), m.GetEntry("stated/")
	if snap.Size != -1 {
		t.Errorf("snapshots/ size %d, want the stated -1", snap.Size)
	}
	if snap.C4ID.IsNil() || snap.C4ID != plain.C4ID {
		t.Errorf("snapshots/ C4 ID %v, want the derived %v", snap.C4ID, plain.C4ID)
	}
	if plain.Size <= 8 {
		t.Errorf("plain/ size %d, want its derived size", plain.Size)
	}
	if stated.Size != 7 || stated.C4ID != f {
		t.Errorf("stated/ is %d %v, want 7 %v as stated", stated.Size, stated.C4ID, f)
	}
}

// A stated C4 ID, the nil one included, is kept while the size is derived.
func TestBuilderStatedIDKept(t *testing.T) {
	f := builderID("f")
	m := NewBuilder().
		AddDir("nullid/", WithC4ID(c4.ID{})).
		AddFile("x.txt", WithSize(1), WithC4ID(f)).
		End().
		AddDir("named/", WithC4ID(f)).
		AddFile("x.txt", WithSize(1), WithC4ID(f)).
		End().
		MustBuild()
	a, b := m.GetEntry("nullid/"), m.GetEntry("named/")
	if !a.C4ID.IsNil() {
		t.Errorf("nullid/ C4 ID %v, want the stated nil", a.C4ID)
	}
	if b.C4ID != f {
		t.Errorf("named/ C4 ID %v, want the stated %v", b.C4ID, f)
	}
	if a.Size <= 1 || b.Size != a.Size {
		t.Errorf("sizes %d and %d, want one derived size", a.Size, b.Size)
	}
}

// A stated null size under a folder leaves that folder's derived size
// null, and the stated null is not filled.
func TestBuilderStatedNullChildSize(t *testing.T) {
	f := builderID("f")
	m := NewBuilder().
		AddDir("g/").
		AddDir("a/").
		AddDir("b/", WithSize(-1)).
		AddFile("x.txt", WithSize(1), WithC4ID(f)).
		EndDir().
		EndDir().
		End().
		MustBuild()
	for _, p := range []string{"g/a/b/", "g/a/", "g/"} {
		e := m.GetEntry(p)
		if e.Size != -1 {
			t.Errorf("%s size %d, want null", p, e.Size)
		}
		if e.C4ID.IsNil() {
			t.Errorf("%s C4 ID not derived", p)
		}
	}
}

// An empty folder is size 0 with the empty listing's C4 ID; one with
// nothing listed and a stated C4 ID is carried by reference and keeps it,
// size 0 only when that C4 ID is the empty listing's.
func TestBuilderEmptyAndByReference(t *testing.T) {
	elsewhere := builderID("a listing held elsewhere")
	m := NewBuilder().
		AddDir("empty/").End().
		AddDir("byref/", WithC4ID(elsewhere)).End().
		AddDir("emptyref/", WithC4ID(emptyListingID)).End().
		AddDir("nullref/", WithC4ID(c4.ID{})).End().
		MustBuild()
	cases := []struct {
		path string
		size int64
		id   c4.ID
	}{
		{"empty/", 0, emptyListingID},
		{"byref/", -1, elsewhere},
		{"emptyref/", 0, emptyListingID},
		{"nullref/", -1, c4.ID{}},
	}
	for _, c := range cases {
		e := m.GetEntry(c.path)
		if e.Size != c.size || e.C4ID != c.id {
			t.Errorf("%s is %d %v, want %d %v", c.path, e.Size, e.C4ID, c.size, c.id)
		}
	}
}

// A folder whose children hold a null size is null; its C4 ID is that of
// its listing as written.
func TestBuilderNullChild(t *testing.T) {
	m := NewBuilder().
		AddDir("src/", WithTimestamp(builderTime)).
		AddFile("known.swift", builderFile("a", 500)).
		AddFile("unknown.swift", WithSize(-1), WithMode(0o644), WithTimestamp(builderTime)).
		End().
		MustBuild()
	src := m.GetEntry("src/")
	if src.Size != -1 {
		t.Errorf("src/ size %d, want null", src.Size)
	}
	if src.C4ID.IsNil() {
		t.Error("src/ C4 ID not derived")
	}
}

// A message fragment is a patch, not a tree: nothing is derived, and a
// field not stated is null.
func TestBuilderFragmentNotDerived(t *testing.T) {
	base := NewManifest()
	base.Base = builderID("base")
	m := base.Builder().
		AddDir("sub/").
		AddFile("new.txt", WithSize(1), WithC4ID(builderID("n"))).
		End().
		MustBuild()
	var sub *Entry
	for _, e := range m.Entries {
		if e.Name == "sub/" {
			sub = e
		}
	}
	if sub.Size != -1 || !sub.C4ID.IsNil() {
		t.Errorf("sub/ is %d %v, want null and null", sub.Size, sub.C4ID)
	}
}

// Build twice gives the same text.
func TestBuilderBuildTwice(t *testing.T) {
	b := NewBuilder().
		AddDir("a/").
		AddDir("b/").
		AddFile("x.txt", WithSize(1), WithC4ID(builderID("x"))).
		EndDir().
		End()
	first := marshalString(t, b.MustBuild())
	second := marshalString(t, b.MustBuild())
	if first != second {
		t.Errorf("second Build wrote\n%s\nfirst\n%s", second, first)
	}
}

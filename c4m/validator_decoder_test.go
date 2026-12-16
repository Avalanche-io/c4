package c4m

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Avalanche-io/c4"
)

// The Validator reads through the Decoder: a line the decoder refuses is one
// fatal error at the decoder's line, and a line it reads is never parsed
// again. On the entries as written, per section, the Validator adds only
// what the decoder does not check: an entry below depth 0 must follow a
// directory at the depth above it; one path is not listed twice in one
// section; and, with Strict, siblings are in canonical order (files before
// directories, then natural order). Every c4m here is written by the
// library; nothing is hand-written.

var vdTime = time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)

func vdFile(name string, depth int, content string) *Entry {
	return &Entry{Mode: 0644, Timestamp: vdTime, Size: int64(len(content)), Name: name,
		C4ID: c4.Identify(strings.NewReader(content)), Depth: depth}
}

func vdDir(name string, depth int) *Entry {
	return &Entry{Mode: os.ModeDir | 0755, Timestamp: vdTime, Size: -1, Name: name, Depth: depth}
}

func vdMarshal(t *testing.T, entries ...*Entry) []byte {
	t.Helper()
	m := NewManifest()
	m.Entries = entries
	b, err := Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func vdErrors(t *testing.T, strict bool, text []byte) []ValidationError {
	t.Helper()
	v := NewValidator(strict)
	_ = v.ValidateManifest(bytes.NewReader(text))
	return v.GetErrors()
}

// The verdict on every c4m under testdata, in both modes, is the decoder's:
// none of these holds an entry without a parent, a path twice in one
// section or, for Strict, siblings out of order.
func TestValidatorAgreesWithTheDecoderOnEveryVector(t *testing.T) {
	var files []string
	err := filepath.Walk("testdata", func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && strings.HasSuffix(p, ".c4m") {
			files = append(files, p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < 80 {
		t.Fatalf("found %d c4m files under testdata, expected at least 80", len(files))
	}
	for _, p := range files {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		d := NewDecoder(bytes.NewReader(b))
		d.quiet = true
		m, derr := d.Decode()
		for _, strict := range []bool{false, true} {
			verr := NewValidator(strict).ValidateManifest(bytes.NewReader(b))
			// A fragment decodes, as the section after its base, and the
			// Validator says it is one: not a description of a tree.
			if derr == nil && !m.Base.IsNil() {
				if verr == nil || !strings.Contains(verr.Error(), "fragment") || !strings.Contains(verr.Error(), m.Base.String()) {
					t.Errorf("%s (strict=%v): a fragment over %s, Validator %v", p, strict, m.Base, verr)
				}
				continue
			}
			if (derr == nil) != (verr == nil) {
				t.Errorf("%s (strict=%v): decoder %v, Validator %v", p, strict, derr, verr)
			}
		}
	}
}

// The listing FilterByPath("*.exr") returned through 1.0.26: top.exr, and
// a.exr and b.exr kept at depth 2 with shots/ and s010/ dropped. Marshal
// writes them four spaces in under top.exr, a file. The decoder reads them
// at depth 1 under that file; the Validator refuses it, naming the line.
func TestValidatorRefusesAnEntryWithNoParentDirectory(t *testing.T) {
	text := vdMarshal(t, vdFile("top.exr", 0, "t\n"), vdFile("a.exr", 2, "a\n"), vdFile("b.exr", 2, "b\n"))
	if _, err := Unmarshal(text); err != nil {
		t.Fatalf("the decoder refuses the text (a parentless entry is refused on read now?): %v", err)
	}
	for _, strict := range []bool{false, true} {
		errs := vdErrors(t, strict, text)
		if len(errs) != 2 {
			t.Fatalf("strict=%v: %d errors, want 2: %v", strict, len(errs), errs)
		}
		want := ValidationError{Line: 2, Field: "depth", Message: `entry "a.exr" at depth 1 has no parent directory at depth 0`}
		if errs[0] != want {
			t.Errorf("strict=%v: got %#v, want %#v", strict, errs[0], want)
		}
	}
}

// Depths 0, 2, 1 as built; Marshal sorts them to shots/, a.exr two spaces
// in, top.exr four spaces in: a file under a file.
func TestValidatorRefusesAnEntryUnderAFile(t *testing.T) {
	text := vdMarshal(t, vdDir("shots/", 0), vdFile("top.exr", 2, "t\n"), vdFile("a.exr", 1, "a\n"))
	errs := vdErrors(t, false, text)
	want := ValidationError{Line: 3, Field: "depth", Message: `entry "top.exr" at depth 2 has no parent directory at depth 1`}
	if len(errs) != 1 || errs[0] != want {
		t.Fatalf("got %#v, want [%#v]", errs, want)
	}
}

// One path twice in one section. The library writes no such listing (its
// encoder keeps one of two same-named siblings), so the text is two
// listings the library wrote, one after the other: the way a chain is made
// with >>, with no boundary between them, so they are one section.
func TestValidatorRefusesAPathListedTwiceInOneSection(t *testing.T) {
	text := append(vdMarshal(t, vdFile("a.txt", 0, "one\n")), vdMarshal(t, vdFile("a.txt", 0, "two\n"))...)
	want := ValidationError{Line: 2, Field: "duplicate", Message: `duplicate path "a.txt" (first seen at line 1)`}
	for _, strict := range []bool{false, true} {
		errs := vdErrors(t, strict, text)
		if len(errs) != 1 || errs[0] != want {
			t.Errorf("strict=%v: got %#v, want [%#v]", strict, errs, want)
		}
	}
}

// A path restated in a later section is patch semantics, not a duplicate.
func TestValidatorReadsAPathRestatedInALaterSection(t *testing.T) {
	a := NewManifest()
	a.Entries = []*Entry{vdFile("a.txt", 0, "one\n")}
	b := NewManifest()
	b.Entries = []*Entry{vdFile("a.txt", 0, "two\n")}
	var buf bytes.Buffer
	buf.Write(vdMarshal(t, a.Entries...))
	if err := NewEncoder(&buf).EncodePatch(PatchDiff(a, b)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "two") && strings.Count(buf.String(), "a.txt") != 2 {
		t.Fatalf("the chain doesn't restate a.txt:\n%s", buf.Bytes())
	}
	if errs := vdErrors(t, true, buf.Bytes()); len(errs) != 0 {
		t.Fatalf("a chain was refused: %v\n%s", errs, buf.Bytes())
	}
}

// Strict checks canonical order by the spec's rule (files before
// directories, then natural order); without Strict order isn't checked
// ("Parsers MAY: Accept non-sorted entries").
func TestValidatorStrictChecksCanonicalOrder(t *testing.T) {
	for _, tc := range []struct {
		name   string
		first  *Entry
		second *Entry
		bad    string
	}{
		{"natural order", vdFile("b.txt", 0, "b\n"), vdFile("a.txt", 0, "a\n"), "a.txt"},
		{"natural order of numbers", vdFile("f10.txt", 0, "x\n"), vdFile("f9.txt", 0, "y\n"), "f9.txt"},
		{"files before directories", vdDir("d/", 0), vdFile("x.txt", 0, "x\n"), "x.txt"},
	} {
		text := append(vdMarshal(t, tc.first), vdMarshal(t, tc.second)...)
		if errs := vdErrors(t, false, text); len(errs) != 0 {
			t.Errorf("%s: refused without Strict: %v", tc.name, errs)
		}
		errs := vdErrors(t, true, text)
		if len(errs) != 1 || errs[0].Line != 2 || errs[0].Field != "sorting" || !strings.Contains(errs[0].Message, `"`+tc.bad+`" should come before`) {
			t.Errorf("%s: strict got %#v", tc.name, errs)
		}
	}
	// In canonical order, Strict passes: f9 before f10, files before d/.
	text := vdMarshal(t, vdFile("f9.txt", 0, "y\n"), vdFile("f10.txt", 0, "x\n"), vdDir("d/", 0))
	if errs := vdErrors(t, true, text); len(errs) != 0 {
		t.Errorf("canonical order refused: %v", errs)
	}
}

// A line the decoder refuses is one fatal error at the decoder's line.
func TestValidatorReportsTheDecodersRefusal(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "damaged-line-vector", "mode-wrong-letter.c4m"))
	if err != nil {
		t.Fatal(err)
	}
	_, derr := Unmarshal(b)
	if derr == nil {
		t.Fatal("the decoder reads the damaged line")
	}
	for _, strict := range []bool{false, true} {
		errs := vdErrors(t, strict, b)
		want := ValidationError{Line: 1, Field: "decode", Message: derr.Error(), Fatal: true}
		if len(errs) != 1 || errs[0] != want {
			t.Errorf("strict=%v: got %#v, want [%#v]", strict, errs, want)
		}
	}
}

// Decode and Unmarshal are unchanged by the Validator's hook: with neither
// onEntry nor quiet set, every vector decodes as it does with them set, and
// the reorder note goes to stderr only when quiet is unset.
func TestDecoderHookLeavesDecodeUnchanged(t *testing.T) {
	var files []string
	_ = filepath.Walk("testdata", func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && strings.HasSuffix(p, ".c4m") {
			files = append(files, p)
		}
		return nil
	})
	for _, p := range files {
		b, _ := os.ReadFile(p)
		plain, perr := Unmarshal(b)
		d := NewDecoder(bytes.NewReader(b))
		d.quiet = true
		var seen int
		d.onEntry = func(int, int, *Entry) { seen++ }
		hooked, herr := d.Decode()
		if (perr == nil) != (herr == nil) {
			t.Errorf("%s: plain %v, hooked %v", p, perr, herr)
			continue
		}
		if perr != nil {
			continue
		}
		pt, _ := Marshal(plain)
		ht, _ := Marshal(hooked)
		// Marshal writes a fragment's base line too, so equal text is
		// equal base and lines; a fragment has no C4 ID to compare.
		if !bytes.Equal(pt, ht) || plain.Base != hooked.Base || (plain.Base.IsNil() && plain.ComputeC4ID() != hooked.ComputeC4ID()) {
			t.Errorf("%s: the hook changed the decoded manifest", p)
		}
		if seen == 0 && len(plain.Entries) > 0 {
			t.Errorf("%s: onEntry never called", p)
		}
	}

	unsorted := append(vdMarshal(t, vdFile("b.txt", 0, "b\n")), vdMarshal(t, vdFile("a.txt", 0, "a\n"))...)
	note := func(quiet bool) string {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		saved := os.Stderr
		os.Stderr = w
		d := NewDecoder(bytes.NewReader(unsorted))
		d.quiet = quiet
		_, derr := d.Decode()
		os.Stderr = saved
		w.Close()
		out, _ := io.ReadAll(r)
		if derr != nil {
			t.Fatal(derr)
		}
		return string(out)
	}
	if got := note(false); !strings.Contains(got, "entries reordered") {
		t.Errorf("Decode without quiet: stderr %q, want the reorder note", got)
	}
	if got := note(true); got != "" {
		t.Errorf("Decode with quiet: stderr %q, want nothing", got)
	}
}

// Every exported name of the Validator stays.
func TestValidatorExportedAPI(t *testing.T) {
	var v *Validator = NewValidator(true)
	v.Strict, v.MaxErrors = false, 10
	text := vdMarshal(t, vdFile("a.txt", 0, "a\n"), vdDir("d/", 0), vdFile("b.txt", 1, "bb\n"))
	if err := v.ValidateManifest(bytes.NewReader(text)); err != nil {
		t.Fatal(err)
	}
	var errs []ValidationError = v.GetErrors()
	var warns []ValidationError = v.GetWarnings()
	var st ValidationStats = v.GetStats()
	var cur string = v.GetCurrentPath()
	if len(errs) != 0 || len(warns) != 0 {
		t.Errorf("errors %v, warnings %v", errs, warns)
	}
	if st.TotalEntries != 3 || st.Files != 2 || st.Directories != 1 || st.MaxDepth != 1 || st.TotalSize != 5 || st.NullSizes != 1 || st.Chunks != 2 {
		t.Errorf("stats %+v", st)
	}
	if cur != "d/b.txt" {
		t.Errorf("GetCurrentPath() = %q, want d/b.txt", cur)
	}
	e := ValidationError{Line: 3, Column: 2, Field: "f", Message: "m", Fatal: true}
	if e.Error() != "line 3, col 2: m" {
		t.Errorf("Error() = %q", e.Error())
	}
	p := filepath.Join(t.TempDir(), "x.c4m")
	if err := os.WriteFile(p, text, 0644); err != nil {
		t.Fatal(err)
	}
	if err := ValidateFile(p, true); err != nil {
		t.Errorf("ValidateFile: %v", err)
	}
	_ = st.Symlinks + st.SpecialFiles + st.NullTimes + st.NullSizes + st.Chunks
	_ = st.OldestTime.Before(st.NewestTime)
}

// The Validator narrates nothing: its verdict is its errors, and stderr
// stays empty even for input the decoder re-sorts.
func TestValidatorWritesNothingToStderr(t *testing.T) {
	unsorted := append(vdMarshal(t, vdFile("b.txt", 0, "b\n")), vdMarshal(t, vdFile("a.txt", 0, "a\n"))...)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	saved := os.Stderr
	os.Stderr = w
	verr := NewValidator(false).ValidateManifest(bytes.NewReader(unsorted))
	os.Stderr = saved
	w.Close()
	out, _ := io.ReadAll(r)
	if verr != nil {
		t.Fatal(verr)
	}
	if len(out) != 0 {
		t.Errorf("ValidateManifest wrote to stderr: %q", out)
	}
}

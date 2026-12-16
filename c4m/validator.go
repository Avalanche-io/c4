package c4m

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

// ValidationError represents a validation error with context
type ValidationError struct {
	Line    int
	Column  int
	Field   string
	Message string
	Fatal   bool // If true, validation cannot continue
}

func (e ValidationError) Error() string {
	if e.Line > 0 {
		if e.Column > 0 {
			return fmt.Sprintf("line %d, col %d: %s", e.Line, e.Column, e.Message)
		}
		return fmt.Sprintf("line %d: %s", e.Line, e.Message)
	}
	return e.Message
}

// ValidationStats tracks statistics about the validated content
type ValidationStats struct {
	TotalEntries int64
	Files        int64
	Directories  int64
	Symlinks     int64
	SpecialFiles int64 // block/char devices, pipes, sockets
	TotalSize    int64
	OldestTime   time.Time
	NewestTime   time.Time
	NullTimes    int64 // Entries with null timestamps
	NullSizes    int64 // Entries with null sizes
	Chunks       int64 // Entries carrying a C4 ID
	MaxDepth     int   // Maximum directory depth
}

// Validator checks a c4m file. It reads through the Decoder, the one reader
// of the format: a line the decoder refuses is reported as one fatal error
// at the decoder's line, and a line it reads is never parsed again here, so
// the Validator's verdict can't contradict the decoder's. On the entries as
// written, section by section, it adds what the decoder does not check:
//
//   - an entry below depth 0 must follow a directory at the depth above it
//     (SPECIFICATION.md: "Children of a directory appear at depth+1
//     immediately following their parent");
//   - one path listed twice in one section ("Reject duplicate paths within
//     the same scope"); a path restated in a later section is a patch;
//   - with Strict, siblings out of canonical order: files before
//     directories, then natural order ("Natural Sort Algorithm"). Without
//     Strict order is not checked ("Parsers MAY: Accept non-sorted
//     entries").
//
// Through 1.0.26 it parsed lines itself and disagreed with the decoder on
// 42 of the 83 c4m files under testdata: it refused patch chains, inline ID
// lists, link targets holding "/", pretty times, an indent width other than
// 2 and the 1.0.21 padded null form, and it accepted torn C4 IDs, mode
// letters out of place, raw spaces, quotes and tabs in names, and "/"
// inside a name. Its Strict order check compared paths as plain strings.
type Validator struct {
	Strict    bool // Also require canonical order
	MaxErrors int  // Stop after this many errors (0 = unlimited)

	errors      []ValidationError
	warnings    []ValidationError
	stats       ValidationStats
	currentPath string
}

// NewValidator creates a new validator
func NewValidator(strict bool) *Validator {
	return &Validator{Strict: strict, MaxErrors: 100000}
}

// ValidateManifest validates a c4m file read from r: a listing or a patch
// chain, in canonical or ergonomic form.
func (v *Validator) ValidateManifest(r io.Reader) error {
	v.errors, v.warnings = nil, nil
	v.stats = ValidationStats{}
	v.currentPath = ""

	var (
		section = -1
		dirs    []string          // open directory names, by depth
		lineOf  map[string]int    // path -> its line, this section
		lastKid map[string]*Entry // parent path -> the sibling before, this section
		stopped bool
	)
	report := func(line int, field, msg string) {
		if stopped {
			return
		}
		if v.MaxErrors > 0 && len(v.errors) >= v.MaxErrors {
			v.addError(line, field, fmt.Sprintf("stopping after %d errors", v.MaxErrors), true)
			stopped = true
			return
		}
		v.addError(line, field, msg, false)
	}

	d := NewDecoder(r)
	d.quiet = true
	d.onEntry = func(line, sec int, e *Entry) {
		if sec != section {
			section = sec
			dirs = dirs[:0]
			lineOf = make(map[string]int)
			lastKid = make(map[string]*Entry)
		}
		if e.Depth > len(dirs) {
			report(line, "depth", fmt.Sprintf("entry %q at depth %d has no parent directory at depth %d", e.Name, e.Depth, e.Depth-1))
			return
		}
		dirs = dirs[:e.Depth]
		parent := strings.Join(dirs, "")
		path := parent + e.Name
		v.currentPath = path
		v.count(e)
		if first, ok := lineOf[path]; ok {
			report(line, "duplicate", fmt.Sprintf("duplicate path %q (first seen at line %d)", path, first))
		} else {
			lineOf[path] = line
			if prev := lastKid[parent]; v.Strict && prev != nil && !canonicalSiblings(prev, e) {
				report(line, "sorting", fmt.Sprintf("entries not in canonical order: %q should come before %q (files before directories, then natural order)", path, parent+prev.Name))
			}
			kid := *e
			lastKid[parent] = &kid
		}
		if e.IsDir() {
			dirs = append(dirs, e.Name)
		}
	}
	m, err := d.Decode()
	if err != nil {
		v.errors = append(v.errors, ValidationError{Line: d.lineNum, Field: "decode", Message: err.Error(), Fatal: true})
	} else if ferr := fragmentOf(m); ferr != nil {
		// A fragment is not a description of a tree, whatever its lines
		// hold: it is said to be one. Through 1.0.27 it validated clean.
		v.errors = append(v.errors, ValidationError{Line: 1, Field: "base", Message: ferr.Error(), Fatal: true})
	}
	return v.getResult()
}

// canonicalSiblings reports whether a may come before b among siblings in
// canonical order: files before directories, then natural order, the order
// SortEntries gives.
func canonicalSiblings(a, b *Entry) bool {
	if a.IsDir() != b.IsDir() {
		return !a.IsDir()
	}
	return NaturalLess(a.Name, b.Name)
}

// count adds an entry as written to the statistics.
func (v *Validator) count(e *Entry) {
	st := &v.stats
	st.TotalEntries++
	if e.Depth > st.MaxDepth {
		st.MaxDepth = e.Depth
	}
	switch {
	case e.IsDir():
		st.Directories++
	case e.Mode&os.ModeSymlink != 0:
		st.Symlinks++
	case e.Mode&(os.ModeDevice|os.ModeCharDevice|os.ModeNamedPipe|os.ModeSocket) != 0:
		st.SpecialFiles++
	default:
		st.Files++
	}
	if e.Size < 0 {
		st.NullSizes++
	} else {
		st.TotalSize += e.Size
	}
	if e.TimestampIsNull() {
		st.NullTimes++
	} else {
		if st.OldestTime.IsZero() || e.Timestamp.Before(st.OldestTime) {
			st.OldestTime = e.Timestamp
		}
		if st.NewestTime.IsZero() || e.Timestamp.After(st.NewestTime) {
			st.NewestTime = e.Timestamp
		}
	}
	if !e.C4ID.IsNil() {
		st.Chunks++
	}
}

func (v *Validator) addError(line int, field, msg string, fatal bool) {
	v.errors = append(v.errors, ValidationError{Line: line, Field: field, Message: msg, Fatal: fatal})
}

func (v *Validator) getResult() error {
	if len(v.errors) == 0 {
		return nil
	}
	var msgs []string
	for _, e := range v.errors {
		msgs = append(msgs, e.Error())
	}
	summary := fmt.Sprintf("validation failed with %d errors", len(v.errors))
	if len(v.warnings) > 0 {
		summary += fmt.Sprintf(" and %d warnings", len(v.warnings))
	}
	return fmt.Errorf("%s:\n%s", summary, strings.Join(msgs, "\n"))
}

// GetErrors returns all validation errors
func (v *Validator) GetErrors() []ValidationError {
	return v.errors
}

// GetWarnings returns all validation warnings. Since 1.0.27 there are none:
// every fault the decoder or the checks above find is an error.
func (v *Validator) GetWarnings() []ValidationError {
	return v.warnings
}

// GetStats returns validation statistics
func (v *Validator) GetStats() ValidationStats {
	return v.stats
}

// GetCurrentPath returns the full path of the last entry checked
func (v *Validator) GetCurrentPath() string {
	return v.currentPath
}

// ValidateFile validates a C4M manifest file
func ValidateFile(path string, strict bool) error {
	validator := NewValidator(strict)

	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()

	return validator.ValidateManifest(file)
}

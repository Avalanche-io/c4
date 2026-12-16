package c4m

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"strings"

	"github.com/Avalanche-io/c4"
)

// Encoder writes manifests to an output stream.
type Encoder struct {
	w           io.Writer
	pretty      bool
	indentWidth int
}

// NewEncoder creates a new Encoder that writes to w.
func NewEncoder(w io.Writer) *Encoder {
	return &Encoder{
		w:           w,
		pretty:      false,
		indentWidth: 2,
	}
}

// SetPretty enables or disables pretty-printing (human-readable format).
// When enabled, output includes aligned columns, formatted sizes with commas,
// and timestamps in local time. When disabled (default), output is in canonical form.
func (e *Encoder) SetPretty(pretty bool) *Encoder {
	e.pretty = pretty
	return e
}

// SetIndent sets the indentation width for nested entries.
// Default is 2 spaces.
func (e *Encoder) SetIndent(width int) *Encoder {
	e.indentWidth = width
	return e
}

// Encode writes the manifest to the encoder's output stream.
// Output is entry-only: no header, no directives. A fragment (Base set)
// is written with its base as its first line, as it was read.
// The manifest is not modified; a sorted copy is used for output.
//
// The c4m is written through a buffer of 64 KB that is flushed before
// Encode returns, on every path, so the stream holds everything written
// when it returns, and the first error the stream gave is returned.
func (e *Encoder) Encode(m *Manifest) (err error) {
	if err := refusePathNames(m); err != nil {
		return err
	}
	// Sort a copy to avoid mutating the caller's manifest.
	m = m.Copy()
	m.SortEntries()

	// Calculate formatting parameters if pretty-printing
	var maxSize int64
	var c4IDColumn int
	if e.pretty {
		for _, entry := range m.Entries {
			if entry.Size > maxSize {
				maxSize = entry.Size
			}
		}
		c4IDColumn = e.calculateC4IDColumn(m)
	}

	bw := bufio.NewWriterSize(e.w, 64<<10)
	defer func() {
		if ferr := bw.Flush(); err == nil {
			err = ferr
		}
	}()

	// A fragment's first line is its base: written first, so the fragment
	// reads back as a fragment. Through 1.0.27 the base line was dropped,
	// and the section read back as a whole c4m.
	if !m.Base.IsNil() {
		if _, err := bw.WriteString(m.Base.String() + "\n"); err != nil {
			return err
		}
	}

	// Write entries
	for _, entry := range m.Entries {
		var line string
		if e.pretty {
			line = e.formatEntryPretty(entry, maxSize, c4IDColumn)
		} else {
			line = entry.Format(e.indentWidth, false)
		}
		if _, err := bw.WriteString(line); err != nil {
			return err
		}
		if err := bw.WriteByte('\n'); err != nil {
			return err
		}
	}

	// Write inline range data lines (bare-concatenated ID lists).
	// These trail after entries and are not part of the manifest identity.
	return writeRangeData(bw, m.RangeData)
}

// calculateC4IDColumn determines the appropriate column for C4 ID alignment
func (e *Encoder) calculateC4IDColumn(m *Manifest) int {
	// First find the maximum size to determine padding width
	maxSize := int64(0)
	for _, entry := range m.Entries {
		if entry.Size > maxSize {
			maxSize = entry.Size
		}
	}
	maxSizeWidth := len(formatSizeWithCommas(maxSize))

	maxLen := 0
	for _, entry := range m.Entries {
		// Calculate line length without C4 ID
		indent := strings.Repeat(" ", entry.Depth*e.indentWidth)
		modeStr := formatMode(entry.Mode)
		timeStr := formatTimestampPretty(entry.Timestamp)
		nameStr := formatName(entry.Name, entry.IsSequence)

		lineLen := len(indent) + len(modeStr) + 1 + len(timeStr) + 1 + maxSizeWidth + 1 + len(nameStr)
		if entry.Target != "" {
			lineLen += 4 + len(entry.Target) // " -> " + target
		} else if entry.FlowDirection != FlowNone {
			lineLen += 1 + len(entry.FlowOperator()) + 1 + len(entry.FlowTarget)
		}

		if lineLen > maxLen {
			maxLen = lineLen
		}
	}

	// Start at column 80, shift by 10 if needed
	// Use minimum 10 spaces between content and C4 ID
	minSpacing := 10
	column := 80
	for maxLen+minSpacing > column {
		column += 10
	}
	return column
}

// formatEntryPretty formats an entry with ergonomic pretty-printing
func (e *Encoder) formatEntryPretty(entry *Entry, maxSize int64, c4IDColumn int) string {
	// Build indentation
	indent := strings.Repeat(" ", entry.Depth*e.indentWidth)

	// Format mode — pretty-print uses ten dashes for null (column alignment).
	var modeStr string
	if entry.Mode == 0 {
		modeStr = "----------" // Null mode in pretty form
	} else {
		modeStr = formatMode(entry.Mode)
	}

	// Format timestamp (handle null value)
	var timeStr string
	if entry.TimestampIsNull() {
		timeStr = "-                        " // Null timestamp (padded to match typical timestamp width)
	} else {
		timeStr = formatTimestampPretty(entry.Timestamp)
	}

	// Format size with padding and commas (handle null value)
	var sizeStr string
	if entry.Size < 0 {
		// Calculate padding for null size
		maxSizeStr := formatSizeWithCommas(maxSize)
		padding := len(maxSizeStr) - 1
		sizeStr = strings.Repeat(" ", padding) + "-"
	} else {
		sizeStr = formatSizePretty(entry.Size, maxSize)
	}

	// Format name (with quotes if needed)
	nameStr := formatName(entry.Name, entry.IsSequence)

	// Build base line
	parts := []string{indent + modeStr, timeStr, sizeStr, nameStr}

	// Add symlink target, hard link marker, or flow link
	if entry.Target != "" {
		parts = append(parts, "->", formatTarget(entry.Target))
	} else if entry.HardLink != 0 {
		if entry.HardLink < 0 {
			parts = append(parts, "->")
		} else {
			parts = append(parts, fmt.Sprintf("->%d", entry.HardLink))
		}
	} else if entry.FlowDirection != FlowNone {
		parts = append(parts, entry.FlowOperator(), entry.FlowTarget)
	}

	baseLine := strings.Join(parts, " ")

	// C4 ID or "-" is always the last field
	padding := c4IDColumn - len(baseLine)
	if padding < 10 {
		padding = 10
	}
	if !entry.C4ID.IsNil() {
		return baseLine + strings.Repeat(" ", padding) + entry.C4ID.String()
	}
	return baseLine + strings.Repeat(" ", padding) + "-"
}

// EncodePatch writes a patch-format c4m: the old manifest's C4 ID on a bare
// line followed by the patch entries. The result is a valid c4m stream that,
// when decoded, produces the patched manifest.
func (e *Encoder) EncodePatch(pr *PatchResult) error {
	if err := refusePathNames(pr.Patch); err != nil {
		return err
	}
	// Write the base C4 ID as a bare line.
	if _, err := fmt.Fprintf(e.w, "%s\n", pr.OldID); err != nil {
		return err
	}
	// Write patch entries. The base line is OldID, written above; a base
	// the patch manifest names itself is not written twice.
	patch := pr.Patch
	if !patch.Base.IsNil() {
		cp := *patch
		cp.Base = c4.ID{}
		patch = &cp
	}
	return e.Encode(patch)
}

// ----------------------------------------------------------------------------
// Convenience Functions
// ----------------------------------------------------------------------------

// Marshal returns the canonical C4M encoding of m.
func Marshal(m *Manifest) ([]byte, error) {
	var buf bytes.Buffer
	enc := NewEncoder(&buf)
	if err := enc.Encode(m); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// MarshalPretty returns the pretty-printed C4M encoding of m.
// Pretty format includes aligned columns, formatted sizes with commas,
// and timestamps in local time.
func MarshalPretty(m *Manifest) ([]byte, error) {
	var buf bytes.Buffer
	enc := NewEncoder(&buf).SetPretty(true)
	if err := enc.Encode(m); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Unmarshal parses the C4M-encoded data and returns a Manifest.
func Unmarshal(data []byte) (*Manifest, error) {
	dec := NewDecoder(bytes.NewReader(data))
	return dec.Decode()
}

// Format parses and re-formats src in canonical C4M style.
// It returns the formatted result or an error if src is not valid C4M.
func Format(src []byte) ([]byte, error) {
	m, err := Unmarshal(src)
	if err != nil {
		return nil, err
	}
	return Marshal(m)
}

// FormatPretty parses and re-formats src in pretty-printed C4M style.
// It returns the formatted result or an error if src is not valid C4M.
func FormatPretty(src []byte) ([]byte, error) {
	m, err := Unmarshal(src)
	if err != nil {
		return nil, err
	}
	return MarshalPretty(m)
}

// refusePathNames refuses a manifest holding a name the format forbids: a
// name holding "/" other than a directory's trailing one, or ".", "..",
// "./", "../", "/" or the empty name (SPECIFICATION.md "Invalid names").
// Every decoder refuses such a line, so writing one would be writing a c4m
// no reader accepts; through 1.0.26 the encoder wrote it raw and the
// decoder cut it at its first "/" (name-rule vector). It is checked before
// anything is written.
func refusePathNames(m *Manifest) error {
	if m == nil {
		return nil
	}
	for _, entry := range m.Entries {
		if isPathName(entry.Name) {
			return fmt.Errorf("%w: name %q is a path, not an entry name (only a directory's trailing / is allowed)", ErrPathTraversal, entry.Name)
		}
	}
	return nil
}

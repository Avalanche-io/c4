package c4m

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/store"
)

var (
	// sequencePattern matches sequence notation: [0001-0100], [01-50,75-100], [001,005,010], etc.
	sequencePattern = regexp.MustCompile(`\[([0-9,\-:]+)\]`)
)

// unescapeSequenceNotation resolves all backslash escapes defined for
// unquoted sequence patterns: \ →space, \[→[, \]→], \\→\, \"→", \,→,, \-→-.
func unescapeSequenceNotation(s string) string {
	if !strings.ContainsRune(s, '\\') {
		return s
	}
	var buf strings.Builder
	buf.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			switch s[i+1] {
			case ' ', '[', ']', '\\', '"', ',', '-':
				buf.WriteByte(s[i+1])
				i++
				continue
			}
		}
		buf.WriteByte(s[i])
	}
	return buf.String()
}

// escapeSequenceNotation escapes characters in a sequence prefix or suffix
// that require backslash escaping per the spec: space, brackets, backslash, quote.
// Commas and hyphens are not escaped outside range notation (they are unambiguous).
// escapeSequenceNotation escapes c4m-specific syntax characters in the
// prefix/suffix parts of a sequence name. Backslash escapes from SafeName
// are preserved as-is; only space, quote, and bracket literals need c4m
// escaping.
func escapeSequenceNotation(s string) string {
	safe := SafeName(s)
	var buf strings.Builder
	buf.Grow(len(safe))
	for i := 0; i < len(safe); i++ {
		switch safe[i] {
		case ' ':
			buf.WriteString(`\ `)
		case '"':
			buf.WriteString(`\"`)
		case '[':
			buf.WriteString(`\[`)
		case ']':
			buf.WriteString(`\]`)
		default:
			buf.WriteByte(safe[i])
		}
	}
	return buf.String()
}

// ----------------------------------------------------------------------------
// Sequence Types
// ----------------------------------------------------------------------------

// Sequence represents a file sequence pattern like "frame.[0001-0100].exr"
type Sequence struct {
	Prefix  string
	Suffix  string
	Ranges  []Range
	Padding int // Number of digits for padding
}

// Range represents a numeric range in a sequence
type Range struct {
	Start int
	End   int
	Step  int
}

// SequenceExpansionMode defines how sequences should be expanded
type SequenceExpansionMode int

const (
	// SequenceEmbedded expands sequences as layers within the same manifest
	SequenceEmbedded SequenceExpansionMode = iota
	// SequenceStandalone expands sequences into a separate manifest file
	SequenceStandalone
)

// SequenceExpander handles expansion of sequence notation into individual entries.
//
// A range's frames are named by its ID list, which is content addressed by
// the range's own C4 ID (SPECIFICATION.md, "Inline Range Data"). The
// expander finds the list where content is found: inline in the manifest,
// or in the source given with SetSource. A range whose list is in neither
// is not expanded: it stays one folded entry, the way a directory whose
// listing is unavailable stays one line. Ruled 2026-11-13 by the
// maintainer: "You can't expand a sequence if you don't have a description
// of it's contents, this is the same for any content. However, it is an
// error to drop the frame IDs in any context."
type SequenceExpander struct {
	mode SequenceExpansionMode
	src  store.Source
}

// SequenceDetector identifies and collapses file sequences
type SequenceDetector struct {
	minSequenceLength int
}

// fileGroup represents a group of files that might form a sequence
type fileGroup struct {
	prefix  string
	suffix  string
	entries map[int]*Entry // frame number -> entry
	padding int            // number of digits in frame numbers
}

// sequenceRange represents a continuous range of frame numbers
type sequenceRange struct {
	start int
	end   int
	count int
}

// ----------------------------------------------------------------------------
// Constructors
// ----------------------------------------------------------------------------

// NewSequenceExpander creates a new sequence expander with the given mode
func NewSequenceExpander(mode SequenceExpansionMode) *SequenceExpander {
	return &SequenceExpander{mode: mode}
}

// SetSource gives the expander a content source for the ID lists of ranges
// whose list the manifest does not carry inline. A list read from it must
// hash to the range's C4 ID; one that does not is not available.
func (se *SequenceExpander) SetSource(src store.Source) *SequenceExpander {
	se.src = src
	return se
}

// NewSequenceDetector creates a detector with minimum sequence length
func NewSequenceDetector(minLength int) *SequenceDetector {
	if minLength < 2 {
		minLength = 2
	}
	return &SequenceDetector{minSequenceLength: minLength}
}

// ----------------------------------------------------------------------------
// Sequence Parsing
// ----------------------------------------------------------------------------

// ParseSequence parses a sequence pattern like "frame.[0001-0100].exr"
func ParseSequence(pattern string) (*Sequence, error) {
	matches := sequencePattern.FindStringSubmatchIndex(pattern)
	if matches == nil {
		return nil, fmt.Errorf("no sequence pattern found")
	}

	seq := &Sequence{
		Prefix: unescapeSequenceNotation(pattern[:matches[0]]),
		Suffix: unescapeSequenceNotation(pattern[matches[1]:]),
		Ranges: make([]Range, 0),
	}

	// Extract the range specification
	rangeSpec := pattern[matches[2]:matches[3]]

	// Split by comma for multiple ranges
	parts := strings.Split(rangeSpec, ",")

	for _, part := range parts {
		part = strings.TrimSpace(part)

		// Check for step notation (e.g., "0001-0100:2")
		step := 1
		if idx := strings.Index(part, ":"); idx > 0 {
			stepStr := part[idx+1:]
			part = part[:idx]
			s, err := strconv.Atoi(stepStr)
			if err != nil {
				return nil, fmt.Errorf("invalid step value: %s", stepStr)
			}
			step = s
		}

		// Check for range (e.g., "0001-0100")
		if idx := strings.Index(part, "-"); idx > 0 {
			startStr := part[:idx]
			endStr := part[idx+1:]

			// Detect padding from the start value
			if seq.Padding == 0 {
				seq.Padding = len(startStr)
			}

			start, err := strconv.Atoi(startStr)
			if err != nil {
				return nil, fmt.Errorf("invalid start value: %s", startStr)
			}

			end, err := strconv.Atoi(endStr)
			if err != nil {
				return nil, fmt.Errorf("invalid end value: %s", endStr)
			}

			if start > end {
				return nil, fmt.Errorf("start %d > end %d", start, end)
			}

			seq.Ranges = append(seq.Ranges, Range{
				Start: start,
				End:   end,
				Step:  step,
			})
		} else {
			// Single frame
			if seq.Padding == 0 {
				seq.Padding = len(part)
			}

			frame, err := strconv.Atoi(part)
			if err != nil {
				return nil, fmt.Errorf("invalid frame number: %s", part)
			}

			seq.Ranges = append(seq.Ranges, Range{
				Start: frame,
				End:   frame,
				Step:  1,
			})
		}
	}

	seq.normalizeRanges()
	return seq, nil
}

// normalizeRanges reduces an arbitrary set of ranges to canonical form.
// Any combination of ranges, stepped ranges, and individual frames is expanded
// to frame numbers, then re-derived as:
//  1. Maximal contiguous (step=1) runs — always preferred
//  2. Stepped arithmetic progressions of 3+ remaining frames
//  3. Individual frames for anything left
//
// The result is deterministic, sorted by start value, and minimal.
func (s *Sequence) normalizeRanges() {
	if len(s.Ranges) <= 1 {
		return
	}

	// Fast path: all step-1 ranges can be merged without expansion.
	allStep1 := true
	for _, r := range s.Ranges {
		if r.Step != 1 {
			allStep1 = false
			break
		}
	}
	if allStep1 {
		s.mergeContiguousRanges()
		s.collapseSingles()
		return
	}

	// General case: expand to frame numbers and re-derive.
	frames := s.frames()
	s.Ranges = framesToRanges(frames)
}

// mergeContiguousRanges is the fast path for all-step-1 ranges:
// sort by start, merge overlapping or adjacent.
func (s *Sequence) mergeContiguousRanges() {
	sort.Slice(s.Ranges, func(i, j int) bool {
		return s.Ranges[i].Start < s.Ranges[j].Start
	})
	merged := s.Ranges[:1]
	for _, next := range s.Ranges[1:] {
		cur := &merged[len(merged)-1]
		if next.Start <= cur.End+1 {
			if next.End > cur.End {
				cur.End = next.End
			}
		} else {
			merged = append(merged, next)
		}
	}
	s.Ranges = merged
}

// collapseSingles finds stepped arithmetic progressions among single-frame
// ranges left over after contiguous merging. Requires at least 3 frames to
// form a stepped range.
func (s *Sequence) collapseSingles() {
	if len(s.Ranges) < 3 {
		return
	}

	var fixed []Range
	var singles []int
	for _, r := range s.Ranges {
		if r.Start == r.End {
			singles = append(singles, r.Start)
		} else {
			fixed = append(fixed, r)
		}
	}
	if len(singles) < 3 {
		return
	}

	// Greedy left-to-right stepped detection among sorted singles.
	var detected []Range
	i := 0
	for i < len(singles) {
		if i+2 < len(singles) {
			step := singles[i+1] - singles[i]
			j := i + 2
			for j < len(singles) && singles[j] == singles[j-1]+step {
				j++
			}
			if j-i >= 3 {
				detected = append(detected, Range{Start: singles[i], End: singles[j-1], Step: step})
				i = j
				continue
			}
		}
		detected = append(detected, Range{Start: singles[i], End: singles[i], Step: 1})
		i++
	}

	result := append(fixed, detected...)
	sort.Slice(result, func(a, b int) bool {
		return result[a].Start < result[b].Start
	})
	s.Ranges = result
}

// frames expands all ranges to a sorted, deduplicated slice of frame numbers.
func (s *Sequence) frames() []int {
	var out []int
	for _, r := range s.Ranges {
		step := r.Step
		if step < 1 {
			step = 1
		}
		for i := r.Start; i <= r.End; i += step {
			out = append(out, i)
		}
	}
	sort.Ints(out)
	// Deduplicate in-place.
	if len(out) > 1 {
		j := 1
		for i := 1; i < len(out); i++ {
			if out[i] != out[i-1] {
				out[j] = out[i]
				j++
			}
		}
		out = out[:j]
	}
	return out
}

// framesToRanges converts a sorted, deduplicated slice of frame numbers to
// canonical Range form.
func framesToRanges(frames []int) []Range {
	if len(frames) == 0 {
		return nil
	}

	// Phase 1: extract maximal contiguous (step=1) runs.
	var result []Range
	var singles []int

	i := 0
	for i < len(frames) {
		j := i + 1
		for j < len(frames) && frames[j] == frames[j-1]+1 {
			j++
		}
		if j-i >= 2 {
			result = append(result, Range{Start: frames[i], End: frames[j-1], Step: 1})
		} else {
			singles = append(singles, frames[i])
		}
		i = j
	}

	// Phase 2: among remaining singletons, find stepped progressions.
	// Greedy left-to-right: the step is implied by the first two elements.
	// A stepped range must have at least 3 frames to be worth encoding.
	i = 0
	for i < len(singles) {
		if i+2 < len(singles) {
			step := singles[i+1] - singles[i]
			j := i + 2
			for j < len(singles) && singles[j] == singles[j-1]+step {
				j++
			}
			if j-i >= 3 {
				result = append(result, Range{Start: singles[i], End: singles[j-1], Step: step})
				i = j
				continue
			}
		}
		result = append(result, Range{Start: singles[i], End: singles[i], Step: 1})
		i++
	}

	sort.Slice(result, func(a, b int) bool {
		return result[a].Start < result[b].Start
	})
	return result
}

// IsSequence checks if a filename pattern contains sequence notation
func IsSequence(pattern string) bool {
	return sequencePattern.MatchString(pattern)
}

// ExpandSequencePattern is a convenience function to expand a pattern
func ExpandSequencePattern(pattern string) ([]string, error) {
	seq, err := ParseSequence(pattern)
	if err != nil {
		return nil, err
	}
	return seq.Expand(), nil
}

// ----------------------------------------------------------------------------
// Sequence Methods
// ----------------------------------------------------------------------------

// Expand returns all filenames in the sequence
func (s *Sequence) Expand() []string {
	var files []string

	for _, r := range s.Ranges {
		for i := r.Start; i <= r.End; i += r.Step {
			numStr := fmt.Sprintf("%0*d", s.Padding, i)
			filename := s.Prefix + numStr + s.Suffix
			files = append(files, filename)
		}
	}

	return files
}

// Count returns the total number of files in the sequence
func (s *Sequence) Count() int {
	count := 0
	for _, r := range s.Ranges {
		count += (r.End-r.Start)/r.Step + 1
	}
	return count
}

// Contains checks if a frame number is in the sequence
func (s *Sequence) Contains(frame int) bool {
	for _, r := range s.Ranges {
		if frame >= r.Start && frame <= r.End {
			if (frame-r.Start)%r.Step == 0 {
				return true
			}
		}
	}
	return false
}

// ----------------------------------------------------------------------------
// Sequence Expansion
// ----------------------------------------------------------------------------

// ExpandManifest processes a manifest and expands all sequence entries.
// A range is expanded from its ID list, found inline or in the source
// given with SetSource; each frame takes its own C4 ID from the list. A
// range whose list is not available stays one folded entry, with no frames:
// no frame is given a null C4 ID or the range's own ID. The output carries
// the list of every range it keeps.
func (se *SequenceExpander) ExpandManifest(manifest *Manifest) (*Manifest, *Manifest, error) {
	if err := fragmentOf(manifest); err != nil {
		return nil, nil, err
	}
	expanded := NewManifest()
	expansions := NewManifest()
	found := make(map[c4.ID]string)

	for _, entry := range manifest.Entries {
		// Check if entry name contains sequence notation
		if !sequencePattern.MatchString(entry.Name) {
			// Regular entry, copy as-is
			expanded.AddEntry(entry)
			continue
		}
		// Add the sequence notation entry to the main manifest
		expanded.AddEntry(entry)

		list, ok := se.idList(manifest, entry)
		if !ok {
			continue // not available: the range stays folded
		}
		found[entry.C4ID] = list.Canonical()
		expandedEntries, err := expandSequenceEntry(entry, list)
		if err != nil {
			// Not a valid sequence, keep as-is without expansion
			continue
		}

		for _, expandedEntry := range expandedEntries {
			if se.mode == SequenceEmbedded {
				expanded.AddEntry(expandedEntry)
			} else {
				expansions.AddEntry(expandedEntry)
			}
		}
	}
	keepRangeData(expanded, manifest.RangeData, found)

	if se.mode == SequenceEmbedded {
		return expanded, nil, nil
	}
	return expanded, expansions, nil
}

// ExpandRange expands one folded range of m into its frames, each with its
// own C4 ID from the range's ID list (inline in m, or from the source given
// with SetSource). When the list is not available, the result is the one
// any unavailable content gives: an error satisfying
// errors.Is(err, os.ErrNotExist), naming the list's C4 ID, as a store's Open
// does.
func (se *SequenceExpander) ExpandRange(m *Manifest, entry *Entry) ([]*Entry, error) {
	if err := fragmentOf(m); err != nil {
		return nil, err
	}
	if !sequencePattern.MatchString(entry.Name) {
		return nil, fmt.Errorf("%s is not a folded range", entry.Name)
	}
	list, ok := se.idList(m, entry)
	if !ok {
		return nil, &os.PathError{Op: "open", Path: entry.C4ID.String(), Err: os.ErrNotExist}
	}
	return expandSequenceEntry(entry, list)
}

// idList finds entry's ID list: inline in m, else from the expander's
// source, verified against the range's C4 ID. A range with no C4 ID has
// no list to find.
func (se *SequenceExpander) idList(m *Manifest, entry *Entry) (*idList, bool) {
	if entry.C4ID.IsNil() {
		return nil, false
	}
	if data, ok := m.RangeData[entry.C4ID]; ok {
		list, err := parseIDListFromString(data)
		return list, err == nil
	}
	if se.src == nil {
		return nil, false
	}
	rc, err := se.src.Open(entry.C4ID)
	if err != nil {
		return nil, false
	}
	data, err := io.ReadAll(rc)
	rc.Close()
	if err != nil || c4.Identify(bytes.NewReader(data)) != entry.C4ID || !isInlineIDList(string(data)) {
		return nil, false
	}
	list, err := parseIDListFromString(string(data))
	return list, err == nil
}

// expandSequenceEntry expands a single sequence entry into individual file
// entries, each taking its C4 ID from idList in order. There is no fallback:
// a range is never expanded without its list (through 2026-11-13 every
// frame was given the range's own C4 ID, which names the list, not a frame).
func expandSequenceEntry(entry *Entry, idList *idList) ([]*Entry, error) {
	if idList == nil {
		return nil, fmt.Errorf("%s: no ID list", entry.Name)
	}
	seq, err := ParseSequence(entry.Name)
	if err != nil {
		return nil, fmt.Errorf("failed to parse sequence: %w", err)
	}

	var entries []*Entry
	expandedFiles := seq.Expand()

	if idList.Count() != len(expandedFiles) {
		return nil, fmt.Errorf("ID list count (%d) doesn't match expanded file count (%d)",
			idList.Count(), len(expandedFiles))
	}

	for i, filename := range expandedFiles {
		// Create a new entry for each expanded file
		// Note: Size is unknown for individual files (use -1 for null)
		expandedEntry := &Entry{
			Name:      filename,
			Size:      -1,              // Individual size unknown from range
			Timestamp: entry.Timestamp, // Shared timestamp
			Mode:      entry.Mode,      // Shared mode
			C4ID:      idList.Get(i),
			Depth:     entry.Depth,
		}
		entries = append(entries, expandedEntry)
	}

	return entries, nil
}

// ----------------------------------------------------------------------------
// Sequence Detection
// ----------------------------------------------------------------------------

// DetectSequences finds and collapses sequences in a manifest.
//
// The result keeps the input's entry order: a folded range takes the
// place of its first frame and the other frames disappear, so a tree in
// canonical order stays in canonical order, with every directory still
// before its children. (Through 1.0.19 the folded entries, then the
// directories, were appended in map order, so a nested sequence came
// out before its parent directory and `c4 -S` stored none of its
// frames: the path was built from a directory stack that was empty.)
//
// It panics with an error wrapping ErrUnresolvedBase, naming the base, on a
// fragment (Base set): a fold reads the tree.
func (sd *SequenceDetector) DetectSequences(manifest *Manifest) *Manifest {
	mustBeWhole(manifest)
	result := NewManifest()
	result.Version = manifest.Version

	// Pattern to match frame numbers in filenames
	framePattern := regexp.MustCompile(`^(.*?)(\d+)(.*)$`)

	// Group numbered files by directory, prefix, suffix, padding and kind.
	type membership struct {
		key   string
		frame int
	}
	groups := make(map[string]*fileGroup)
	member := make(map[int]membership) // entry index -> its group and frame

	// Frames fold only among the files of one folder. In a nested c4m every
	// name is one component, so path.Dir below is "" for every entry and
	// can't tell folders apart; the folder is the stack of directories
	// enclosing the entry. Through 1.0.26 the key held path.Dir alone, so
	// frames with one prefix, suffix and padding were pooled across every
	// folder of the tree: a run split over part1/ and part2/ became one
	// range in part1/ and nothing in part2/, and sibling shots numbered
	// alike both took the second shot's frames.
	var enclosing []string
	for i, entry := range manifest.Entries {
		for len(enclosing) > entry.Depth {
			enclosing = enclosing[:len(enclosing)-1]
		}
		if entry.IsDir() {
			enclosing = append(enclosing, entry.Name)
			continue
		}
		basename := path.Base(entry.Name)
		matches := framePattern.FindStringSubmatch(basename)
		if matches == nil {
			continue
		}
		prefix := matches[1]
		frameStr := matches[2]
		suffix := matches[3]
		frameNum, err := strconv.Atoi(frameStr)
		if err != nil {
			continue
		}
		dir := path.Dir(entry.Name)
		if dir == "." {
			dir = ""
		} else {
			dir = dir + "/"
		}
		isSymlink := entry.Mode&os.ModeSymlink != 0
		// Every string field is quoted, so no two field tuples share a key.
		// Through 1.0.26 prefix and suffix were joined bare, and "f|" + "x"
		// and "f" + "|x" made one group.
		groupKey := fmt.Sprintf("%q|%q|%q|%q|%d|%v", strings.Join(enclosing, ""), dir, prefix, suffix, len(frameStr), isSymlink)
		group, exists := groups[groupKey]
		if !exists {
			group = &fileGroup{
				prefix:  dir + prefix,
				suffix:  suffix,
				entries: make(map[int]*Entry),
				padding: len(frameStr),
			}
			groups[groupKey] = group
		}
		group.entries[frameNum] = entry
		member[i] = membership{groupKey, frameNum}
	}

	// For each group, decide which frames fold. folded[key][start] is the
	// entry that replaces the range starting at that frame; consumed[key]
	// holds every frame inside a folded range.
	folded := make(map[string]map[int]*Entry)
	consumed := make(map[string]map[int]bool)
	for key, group := range groups {
		if len(group.entries) < sd.minSequenceLength {
			continue
		}
		frames := make([]int, 0, len(group.entries))
		for frame := range group.entries {
			frames = append(frames, frame)
		}
		sort.Ints(frames)

		for _, r := range sd.findRanges(frames) {
			if r.count < sd.minSequenceLength {
				continue
			}
			var pattern string
			if r.start == r.end {
				pattern = fmt.Sprintf("%s%0*d%s", group.prefix, group.padding, r.start, group.suffix)
			} else {
				pattern = fmt.Sprintf("%s[%0*d-%0*d]%s",
					group.prefix, group.padding, r.start,
					group.padding, r.end, group.suffix)
			}

			// Aggregate metadata from all entries in range
			var totalSize int64
			nullSize := false
			var latestTime time.Time
			var mostRestrictiveMode os.FileMode = 0777 // Start with most permissive
			var depth int
			idList := newIDList()
			hasNilID := false
			for i := r.start; i <= r.end; i++ {
				entry, ok := group.entries[i]
				if !ok {
					continue
				}
				// A frame whose size is unknown makes the total unknown, as a
				// null child does a directory's size. Through 2026-11-13 its -1
				// was added in, so the range claimed a known, wrong size
				// (ruled 2026-11-13 by the maintainer: "One cannot use size
				// as an expectation if there are nulls present, so we must
				// say nothing").
				if entry.Size < 0 {
					nullSize = true
				} else {
					totalSize += entry.Size
				}
				if entry.Timestamp.After(latestTime) {
					latestTime = entry.Timestamp
				}
				entryPerms := entry.Mode.Perm()
				if entryPerms < mostRestrictiveMode.Perm() {
					mostRestrictiveMode = entryPerms
				}
				if entry.C4ID.IsNil() && entry.Mode&os.ModeSymlink == 0 {
					hasNilID = true
				}
				idList.Add(entry.C4ID)
				if i == r.start {
					depth = entry.Depth
				}
			}

			// A range cannot be folded if any frame has a nil C4 ID.
			// The range's identity IS the ordered list of frame identities.
			if hasNilID {
				continue
			}

			firstEntry := group.entries[r.start]
			finalMode := (firstEntry.Mode & os.ModeType) | mostRestrictiveMode

			// Sequence C4 ID = hash of bare C4 IDs concatenated in range order.
			// No metadata (timestamps, sizes, modes) affects the sequence identity.
			// Only the content identity of each frame matters.
			seqC4ID := idList.ComputeC4ID()
			// A range's size is the size of every frame and of its ID
			// list, the list's bare concatenation of member C4 IDs (90
			// bytes each, no separator), as a directory's size counts its
			// listing (ruled 2026-11-13 by the maintainer: "The size is
			// the size of every frame and the frame id list."). The list's
			// share follows from the count alone, so the frames' total is
			// the size less count × 90. A null frame size still makes the
			// whole size null.
			if nullSize {
				totalSize = -1
			} else {
				totalSize += int64(len(idList.Canonical()))
			}

			seqEntry := &Entry{
				Name:       pattern,
				Mode:       finalMode,
				Timestamp:  latestTime,
				Size:       totalSize,
				C4ID:       seqC4ID,
				Depth:      depth,
				IsSequence: true,
				Pattern:    pattern,
			}
			if firstEntry.Mode&os.ModeSymlink != 0 {
				seqEntry.Target = foldSymlinkTargets(group, r, group.padding)
			}

			if folded[key] == nil {
				folded[key] = make(map[int]*Entry)
				consumed[key] = make(map[int]bool)
			}
			folded[key][r.start] = seqEntry
			for i := r.start; i <= r.end; i++ {
				consumed[key][i] = true
			}

			// Store the ID list as inline range data
			if result.RangeData == nil {
				result.RangeData = make(map[c4.ID]string)
			}
			result.RangeData[seqC4ID] = idList.Canonical()
		}
	}

	// Emit in the input's order: directories and unnumbered files as they
	// are, a folded range in place of its first frame, nothing for the
	// frames it absorbed. Every entry passed through is a copy: the result
	// shares nothing with the input, so normalising or editing a fold
	// leaves the caller's manifest as it was. Through 2026-11-13 these were
	// the input's own entries, and normalising a fold rewrote the input's
	// directory sizes and C4 IDs.
	//
	// Every directory above a range this fold makes lists the range, not
	// its frames, so it is a different directory (ruled 2026-11-13 by the
	// maintainer: "A folded sequence is a different thing then the original
	// listing"): its size and C4 ID are derived from the folded listing,
	// and its time stays its own, as a scan with sequence detection reads
	// it. A directory with no range made under it keeps its line. Through
	// 1.0.26 every directory kept the unfolded input's size and C4 ID, so a
	// fold of a c4m with a range below its root had a description ID that
	// c4 id -S never gives; the scanner was right only because it had
	// derived its directories from folded listings before calling this.
	var open []*Entry // directories enclosing the next entry, outermost first
	var above []*Entry
	marked := make(map[*Entry]bool)
	for i, entry := range manifest.Entries {
		for len(open) > entry.Depth {
			open = open[:len(open)-1]
		}
		m, ok := member[i]
		if !ok {
			cp := *entry
			result.AddEntry(&cp)
			if cp.IsDir() {
				open = append(open, &cp)
			}
			continue
		}
		if seq, ok := folded[m.key][m.frame]; ok {
			result.AddEntry(seq)
			for _, dir := range open {
				if !marked[dir] {
					marked[dir] = true
					above = append(above, dir)
				}
			}
			continue
		}
		if consumed[m.key][m.frame] {
			continue
		}
		cp := *entry
		result.AddEntry(&cp)
	}

	result.deriveDirs(above, func(dir *Entry) c4.ID { return dir.C4ID }, nil)

	// The lists of the ranges this fold made, and of the ranges the input
	// already held, which pass through unchanged.
	keepRangeData(result, result.RangeData, manifest.RangeData)
	return result
}

// findRanges identifies continuous ranges in sorted frame numbers
func (sd *SequenceDetector) findRanges(frames []int) []sequenceRange {
	if len(frames) == 0 {
		return nil
	}

	var ranges []sequenceRange
	start := frames[0]
	end := frames[0]
	count := 1

	for i := 1; i < len(frames); i++ {
		if frames[i] == end+1 {
			// Continuous sequence
			end = frames[i]
			count++
		} else {
			// Gap in sequence, save current range
			ranges = append(ranges, sequenceRange{
				start: start,
				end:   end,
				count: count,
			})
			// Start new range
			start = frames[i]
			end = frames[i]
			count = 1
		}
	}

	// Add final range
	ranges = append(ranges, sequenceRange{
		start: start,
		end:   end,
		count: count,
	})

	return ranges
}

// foldSymlinkTargets determines the folded target string for a symlink sequence.
// If all targets follow the same numbering pattern, returns range notation (e.g. "source[001-003].exr").
// If targets differ in structure, returns "...".
func foldSymlinkTargets(group *fileGroup, r sequenceRange, padding int) string {
	framePattern := regexp.MustCompile(`^(.*?)(\d+)(.*)$`)

	var prefix, suffix string
	uniform := true

	for i := r.start; i <= r.end; i++ {
		entry, ok := group.entries[i]
		if !ok || entry.Target == "" {
			return "..."
		}
		matches := framePattern.FindStringSubmatch(entry.Target)
		if matches == nil {
			return "..."
		}
		if i == r.start {
			prefix = matches[1]
			suffix = matches[3]
		} else if matches[1] != prefix || matches[3] != suffix {
			uniform = false
			break
		}
	}

	if !uniform {
		return "..."
	}

	// Extract target frame numbers for range notation
	firstTarget := group.entries[r.start].Target
	lastTarget := group.entries[r.end].Target
	firstMatches := framePattern.FindStringSubmatch(firstTarget)
	lastMatches := framePattern.FindStringSubmatch(lastTarget)
	targetPadding := len(firstMatches[2])

	firstNum, _ := strconv.Atoi(firstMatches[2])
	lastNum, _ := strconv.Atoi(lastMatches[2])

	return fmt.Sprintf("%s[%0*d-%0*d]%s", prefix, targetPadding, firstNum, targetPadding, lastNum, suffix)
}

// DetectSequences is a convenience function using default minimum sequence length of 3
func DetectSequences(manifest *Manifest) *Manifest {
	return NewSequenceDetector(3).DetectSequences(manifest)
}

// ----------------------------------------------------------------------------
// ID Lists
// ----------------------------------------------------------------------------

// c4IDPattern matches a valid C4 ID (c4 followed by 88 base58 characters = 90 total)
var c4IDPattern = regexp.MustCompile(`^c4[1-9A-HJ-NP-Za-km-z]{88}$`)

// idList represents an ordered list of C4 IDs, typically used for range/sequence files.
// The canonical form is one C4 ID per line with trailing newlines.
type idList struct {
	ids []c4.ID
}

// newIDList creates a new empty ID list
func newIDList() *idList {
	return &idList{
		ids: make([]c4.ID, 0),
	}
}

// Add appends a C4 ID to the list
func (l *idList) Add(id c4.ID) {
	l.ids = append(l.ids, id)
}

// Count returns the number of IDs in the list
func (l *idList) Count() int {
	return len(l.ids)
}

// Get returns the ID at the given index, or nil ID if out of bounds
func (l *idList) Get(index int) c4.ID {
	if index < 0 || index >= len(l.ids) {
		return c4.ID{}
	}
	return l.ids[index]
}

// Canonical returns the canonical form of the ID list as a string.
// Bare C4 IDs concatenated with no delimiters, newlines, or separators.
// Each C4 ID is exactly 90 characters, so the result is self-framing.
func (l *idList) Canonical() string {
	var buf strings.Builder
	buf.Grow(len(l.ids) * 90)
	for _, id := range l.ids {
		buf.WriteString(id.String())
	}
	return buf.String()
}

// Bytes returns the canonical form as bytes
func (l *idList) Bytes() []byte {
	return []byte(l.Canonical())
}

// ComputeC4ID computes the C4 ID of the canonical form of this ID list
func (l *idList) ComputeC4ID() c4.ID {
	return c4.Identify(strings.NewReader(l.Canonical()))
}

// parseIDList parses an ID list from a reader.
// Supports both bare concatenation (90-char chunks, no separators) and
// newline-separated formats.
func parseIDList(r io.Reader) (*idList, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("failed to read ID list: %w", err)
	}

	content := string(data)

	// Try bare concatenation first: length must be a positive multiple of 90,
	// and every 90-char chunk must be a valid C4 ID.
	trimmed := strings.TrimSpace(content)
	if len(trimmed) > 0 && len(trimmed)%90 == 0 && !strings.ContainsAny(trimmed, " \t\n") {
		list := newIDList()
		for i := 0; i < len(trimmed); i += 90 {
			chunk := trimmed[i : i+90]
			id, err := c4.Parse(chunk)
			if err != nil {
				// Not bare concatenation, fall through to line-based
				break
			}
			list.Add(id)
		}
		if list.Count() == len(trimmed)/90 {
			return list, nil
		}
	}

	// Fall back to line-based parsing
	list := newIDList()
	scanner := bufio.NewScanner(strings.NewReader(content))
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		line := strings.TrimSpace(scanner.Text())

		// Skip blank lines (tolerance)
		if line == "" {
			continue
		}

		// Validate C4 ID format
		if !c4IDPattern.MatchString(line) {
			return nil, fmt.Errorf("line %d: invalid C4 ID format: %q", lineNum, line)
		}

		// Parse the ID
		id, err := c4.Parse(line)
		if err != nil {
			return nil, fmt.Errorf("line %d: failed to parse C4 ID: %w", lineNum, err)
		}

		list.Add(id)
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("error reading ID list: %w", err)
	}

	return list, nil
}

// parseIDListFromString parses an ID list from a string
func parseIDListFromString(s string) (*idList, error) {
	return parseIDList(strings.NewReader(s))
}

// IDListBytes returns the canonical ID-list object for the given member
// IDs, in the folded range's order. A folded entry's own C4 ID is the ID
// of exactly these bytes, so a caller that stores a folded entry must
// store this object too — otherwise the entry names content that is not
// in the store and the description cannot resolve.
//
// The canonical form is the members' bare 90-character IDs concatenated
// with no delimiter; it is self-framing.
func IDListBytes(ids []c4.ID) []byte {
	l := newIDList()
	for _, id := range ids {
		l.Add(id)
	}
	return l.Bytes()
}

// IsIDListContent checks if content appears to be a plain C4 ID list.
// Returns true if every non-empty line matches the C4 ID pattern.
func IsIDListContent(content []byte) bool {
	s := strings.TrimSpace(string(content))
	if len(s) == 0 {
		return false
	}

	// Check bare concatenation: multiple of 90 chars, no whitespace
	if len(s)%90 == 0 && !strings.ContainsAny(s, " \t\n") {
		for i := 0; i < len(s); i += 90 {
			if !c4IDPattern.MatchString(s[i : i+90]) {
				return false
			}
		}
		return true
	}

	// Check line-based format
	scanner := bufio.NewScanner(strings.NewReader(s))
	hasContent := false
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		hasContent = true
		if !c4IDPattern.MatchString(line) {
			return false
		}
	}
	return hasContent
}

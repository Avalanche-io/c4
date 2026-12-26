package c4m

import (
	"bytes"
	"crypto/sha512"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/Avalanche-io/c4"
)

// TimestampFormat is the canonical C4M timestamp format (RFC3339 UTC).
const TimestampFormat = "2006-01-02T15:04:05Z"

// nullTimestamp is the internal sentinel for null/unspecified timestamps.
var nullTimestamp = time.Unix(0, 0).UTC()

// NullTimestamp returns the sentinel value for null/unspecified timestamps (Unix epoch).
func NullTimestamp() time.Time { return nullTimestamp }

// Manifest represents a complete C4M manifest
type Manifest struct {
	Version   string
	Base      c4.ID            // External base manifest (from first-line bare C4 ID)
	Entries   []*Entry
	RangeData map[c4.ID]string // Inline ID lists keyed by sequence C4 ID (bare concatenation)
	index     *treeIndex       // Lazily-built tree index for O(1) navigation
}

// NewManifest creates a new empty manifest
func NewManifest() *Manifest {
	return &Manifest{
		Version: "1.0",
		Entries: make([]*Entry, 0),
	}
}

// AddEntry adds an entry to the manifest.
func (m *Manifest) AddEntry(e *Entry) {
	m.Entries = append(m.Entries, e)
	m.invalidateIndex()
}

// isPathName returns true if name contains any path semantics.
// A valid c4m entry name is a bare filename optionally followed by a
// trailing "/" to mark directories. The base name (without trailing slash)
// must not be empty, must not be "." or "..", and must not contain "/" or
// null bytes. Only "/" separates paths in c4m: a backslash is a literal
// character in a name, written "\\" by SafeName (a platform that cannot
// hold it maps or refuses it when it materialises the tree). Refusing it
// here rejected names real filesystems hold, such as "trail\" (2026-11-11).
func isPathName(name string) bool {
	if name == "" {
		return true
	}
	// Strip trailing "/" (directory marker) to get the base name.
	base := strings.TrimSuffix(name, "/")
	if base == "" {
		return true // name was just "/"
	}
	if base == "." || base == ".." {
		return true
	}
	if strings.ContainsAny(base, "/\x00") {
		return true
	}
	return false
}

// RemoveEntry removes an entry, found by pointer identity, and everything
// under it. A folder left with nothing in it is stated as an empty folder.
// The size and C4 ID of any other folder above it are as they were: derive
// them again before using them. An entry that is not in m is ignored.
//
// Through 1.0.28 it removed a folder's line alone, so what the folder held
// was read as another folder's; and a folder it emptied kept its C4 ID, which
// with nothing listed is how a c4m gives a whole folder as one line.
func (m *Manifest) RemoveEntry(e *Entry) {
	at := m.indexOf(e)
	if at < 0 {
		return
	}
	parent := m.Parent(e)
	m.takeBlock(at)
	m.stateIfEmptied(parent)
}

// indexOf is where e is in m.Entries, or -1.
func (m *Manifest) indexOf(e *Entry) int {
	for i, x := range m.Entries {
		if x == e {
			return i
		}
	}
	return -1
}

// takeBlock removes the entry at m.Entries[at] and everything under it, and
// returns them in order.
func (m *Manifest) takeBlock(at int) []*Entry {
	end := at + 1
	for end < len(m.Entries) && m.Entries[end].Depth > m.Entries[at].Depth {
		end++
	}
	block := append([]*Entry(nil), m.Entries[at:end]...)
	m.Entries = append(m.Entries[:at:at], m.Entries[end:]...)
	m.invalidateIndex()
	return block
}

// stateIfEmptied gives dir, a folder of m something was taken out of, an
// empty folder's size and C4 ID when nothing is left in it. One whose C4 ID
// is null keeps its line: it stated nothing to begin with. So does one in a
// patch over a base, which lists only what it changes.
func (m *Manifest) stateIfEmptied(dir *Entry) {
	if dir == nil || !m.Base.IsNil() || dir.C4ID.IsNil() || len(m.Children(dir)) > 0 {
		return
	}
	dir.Size, dir.C4ID = 0, emptyListingID
}

// InvalidateIndex forces the tree index to be rebuilt on next access.
func (m *Manifest) InvalidateIndex() {
	m.invalidateIndex()
}

// SortEntries sorts all entries in the manifest to ensure correct C4M ordering:
// files before directories at the same depth level, maintaining parent-child hierarchy.
func (m *Manifest) SortEntries() {
	m.sortSiblingsHierarchically()
}

// Canonical returns the canonical form for C4 ID computation.
// For large manifests prefer WriteCanonical to avoid materializing the
// full canonical text in memory.
//
// A manifest holding a name the format forbids (a name holding "/" other
// than a directory's trailing one, or ".", "..", "./", "../", "/") has no
// canonical text: no conforming c4m spells it, and every decoder refuses
// such a line. Canonical returns "" for it, never text a reader would
// refuse; Validate names the entry.
//
// On a fragment (Base set) it panics with the error WriteCanonical returns
// for it, wrapping ErrUnresolvedBase and naming the base.
func (m *Manifest) Canonical() string {
	mustBeWhole(m)
	var buf bytes.Buffer
	if err := m.WriteCanonical(&buf); err != nil {
		return ""
	}
	return buf.String()
}

// WriteCanonical streams the canonical form of the manifest to w, one
// entry per line. The bytes written are byte-identical to Canonical().
// This lets very large manifests be hashed (or otherwise consumed)
// without allocating the full canonical text as a single string.
//
// A manifest holding a name the format forbids has no canonical form:
// WriteCanonical writes nothing and returns an error wrapping
// ErrPathTraversal that names the entry.
func (m *Manifest) WriteCanonical(w io.Writer) error {
	// A fragment has no canonical form of its own: it describes no tree
	// until its base is constructed.
	if err := fragmentOf(m); err != nil {
		return err
	}
	if err := refusePathNames(m); err != nil {
		return err
	}
	// Find the minimum depth — only entries at that depth render at the
	// top level of this manifest's canonical form.
	minDepth := -1
	for _, entry := range m.Entries {
		// Nested directory entries don't appear at the top level.
		if strings.HasSuffix(entry.Name, "/") && entry.Depth > 0 {
			continue
		}
		if minDepth == -1 || entry.Depth < minDepth {
			minDepth = entry.Depth
		}
	}
	if minDepth == -1 {
		return nil
	}

	topLevel := make([]*Entry, 0)
	for _, entry := range m.Entries {
		if entry.Depth == minDepth {
			topLevel = append(topLevel, entry)
		}
	}

	sort.Slice(topLevel, func(i, j int) bool {
		iIsDir := strings.HasSuffix(topLevel[i].Name, "/")
		jIsDir := strings.HasSuffix(topLevel[j].Name, "/")
		if iIsDir != jIsDir {
			return !iIsDir // files first
		}
		return NaturalLess(topLevel[i].Name, topLevel[j].Name)
	})

	// Coalesce line + newline into a single Write per entry — for an
	// io.Pipe consumer each Write is a channel hop, so halving them
	// matters at scale.
	var lineBuf []byte
	for _, entry := range topLevel {
		line := entry.Canonical()
		need := len(line) + 1
		if cap(lineBuf) < need {
			lineBuf = make([]byte, 0, need)
		}
		lineBuf = append(lineBuf[:0], line...)
		lineBuf = append(lineBuf, '\n')
		if _, err := w.Write(lineBuf); err != nil {
			return err
		}
	}
	return nil
}

// ComputeC4ID computes the C4 ID for the manifest.
// IMPORTANT: This automatically canonicalizes the manifest before computing the ID
// so the result is deterministic even if the manifest was created with null values.
//
// The canonical bytes are streamed through an io.Pipe into c4.Identify
// rather than materialized as a single string — for manifests with
// millions of entries this avoids a multi-hundred-MB allocation.
//
// A manifest holding a name the format forbids, at any depth, has no C4 ID:
// no conforming c4m text exists to hash. ComputeC4ID returns the nil ID,
// the format's "unavailable", and Validate names the entry.
//
// A fragment (a manifest whose Base is set) has no C4 ID either: it
// describes no tree. ComputeC4ID panics with the error WriteCanonical and
// Validate return for it, wrapping ErrUnresolvedBase and naming the base.
func (m *Manifest) ComputeC4ID() c4.ID {
	// A fragment has no C4 ID: it describes no tree until its base is
	// constructed. Through 1.0.27 its section was hashed as if it were one.
	mustBeWhole(m)
	if refusePathNames(m) != nil {
		return c4.ID{}
	}
	// Canonicalize only resolves null directory sizes; with none it changes
	// nothing, and the listing is written from m itself (WriteCanonical
	// reads the entries and modifies nothing). Otherwise it works on a copy,
	// so m is never modified. The copy was every call's cost through 1.0.27,
	// which a chain pays at each of its checkpoints.
	canonical := m
	if hasNullDirSize(m.Entries) {
		canonical = m.Copy()
		canonical.Canonicalize()
	}

	// The canonical text goes straight into the hash: the same bytes
	// c4.Identify would read, and the same ID (SHA-512 of them). Through
	// the 1.0.27 work this went through a goroutine and an io.Pipe that
	// c4.Identify read with a fresh 32 KB copy buffer, per call; with one
	// call per derived folder that was most of a large merge's time and
	// memory. A hash never fails a write, and refusePathNames is checked
	// above, so the error branch only guards.
	h := sha512.New()
	if err := canonical.WriteCanonical(h); err != nil {
		return c4.ID{}
	}
	var id c4.ID
	copy(id[:], h.Sum(nil))
	return id
}

// hasNullDirSize reports whether any directory entry has a null size, the
// only thing Canonicalize changes.
func hasNullDirSize(entries []*Entry) bool {
	for _, e := range entries {
		if e.IsDir() && e.Size < 0 {
			return true
		}
	}
	return false
}

// Canonicalize resolves each null directory size its listed children
// determine, modifying the receiver in place. This makes the manifest ready
// for C4 ID computation. Use Copy() first if you need to preserve the
// original. A directory's timestamp is never touched: it is its own.
func (m *Manifest) Canonicalize() {
	// Derive directory sizes from children (see PropagateMetadata).
	PropagateMetadata(m.Entries)

	// Null values stay null — they render as "-" in canonical form.
	// No default substitution: unknown mode/size/timestamp remain as-is.
}

// Copy creates a deep copy of the manifest
func (m *Manifest) Copy() *Manifest {
	cp := &Manifest{
		Version: m.Version,
		Base:    m.Base,
		Entries: make([]*Entry, len(m.Entries)),
	}

	for i, e := range m.Entries {
		entryCopy := *e
		cp.Entries[i] = &entryCopy
	}

	if len(m.RangeData) > 0 {
		cp.RangeData = make(map[c4.ID]string, len(m.RangeData))
		for k, v := range m.RangeData {
			cp.RangeData[k] = v
		}
	}

	return cp
}

// HasNullValues checks if any entries have null values
func (m *Manifest) HasNullValues() bool {
	for _, entry := range m.Entries {
		if entry.HasNullValues() {
			return true
		}
	}
	return false
}

// GetEntry returns an entry by its full path (O(1) after index build).
// The path is reconstructed from the parent chain — for example, a file
// "main.go" inside directory "src/" has the full path "src/main.go".
// Root-level entries are keyed by their bare name (e.g., "readme.txt").
//
// GetEntry panics with an error wrapping ErrUnresolvedBase, naming the
// base, on a fragment: a path of the tree is not answerable from the
// section after a base.
func (m *Manifest) GetEntry(path string) *Entry {
	mustBeWhole(m)
	idx := m.ensureIndex()
	return idx.byPath[path]
}

// GetEntryByName returns an entry by its bare Name field (O(1) after index build).
// Unlike GetEntry, this does NOT use the full path — it matches against the
// entry's Name directly. If multiple entries share the same bare name (e.g.,
// "main.go" under different directories), the last one indexed wins.
// Use GetEntry with full paths for unambiguous lookup.
func (m *Manifest) GetEntryByName(name string) *Entry {
	idx := m.ensureIndex()
	return idx.byName[name]
}

// EntryPath returns the full path of an entry within the manifest (O(1)
// after index build). For root-level entries this is just the entry's Name.
// For nested entries it is the concatenation of ancestor names from root to
// the entry itself (e.g., "src/internal/helper.go" or "src/internal/").
// Returns "" if the entry is nil or not found in the index.
func (m *Manifest) EntryPath(e *Entry) string {
	if e == nil {
		return ""
	}
	idx := m.ensureIndex()
	return idx.pathOf[e]
}

// GetEntriesAtDepth returns all entries at a specific depth
func (m *Manifest) GetEntriesAtDepth(depth int) []*Entry {
	var entries []*Entry
	for _, e := range m.Entries {
		if e.Depth == depth {
			entries = append(entries, e)
		}
	}
	return entries
}

// formatSizePretty formats size with padding and thousand separators
func formatSizePretty(size, maxSize int64) string {
	// Format with commas
	sizeWithCommas := formatSizeWithCommas(size)
	
	// Calculate padding based on max size with commas
	maxSizeStr := formatSizeWithCommas(maxSize)
	padding := len(maxSizeStr) - len(sizeWithCommas)
	
	return strings.Repeat(" ", padding) + sizeWithCommas
}

// formatTimestampPretty formats timestamp in human-readable format with timezone
// Format: "Jan  2 15:04:05 2006 MST" (similar to ls -lT)
func formatTimestampPretty(t time.Time) string {
	// Convert to local time
	local := t.Local()
	// Use a format similar to ls -lT with full precision
	// Fixed width: 3 chars month + 3 chars day + 9 chars time + 5 chars year + 4 chars tz = 24 chars
	return local.Format("Jan _2 15:04:05 2006 MST")
}

// formatSizeWithCommas adds thousand separators to a number
func formatSizeWithCommas(size int64) string {
	if size == 0 {
		return "0"
	}
	
	sign := ""
	if size < 0 {
		sign = "-"
		size = -size
	}
	
	s := fmt.Sprintf("%d", size)
	
	// Add commas every 3 digits from the right
	var result []byte
	for i := len(s) - 1; i >= 0; i-- {
		if len(result) > 0 && (len(s)-i-1)%3 == 0 {
			result = append([]byte{','}, result...)
		}
		result = append([]byte{s[i]}, result...)
	}
	
	return sign + string(result)
}

// Validate performs validation on the manifest
//
// A fragment (Base set) is reported as one: an error wrapping
// ErrUnresolvedBase that names the base, whatever its lines hold.
func (m *Manifest) Validate() error {
	if err := fragmentOf(m); err != nil {
		return err
	}
	// Check version
	if m.Version == "" {
		return fmt.Errorf("missing version")
	}
	
	// Check for duplicate paths by computing full paths from the tree.
	seen := make(map[string]bool)
	var dirStack []string
	for _, e := range m.Entries {
		// Validate entry — name must be a bare filename, never a path
		if e.Name == "" {
			return fmt.Errorf("%w: empty name", ErrInvalidEntry)
		}
		if isPathName(e.Name) {
			return fmt.Errorf("%w: %s", ErrPathTraversal, e.Name)
		}

		// Build full path from parent context
		if e.Depth < len(dirStack) {
			dirStack = dirStack[:e.Depth]
		}
		var fullPath string
		if len(dirStack) > 0 {
			fullPath = strings.Join(dirStack, "") + e.Name
		} else {
			fullPath = e.Name
		}
		if seen[fullPath] {
			return fmt.Errorf("%w: %s", ErrDuplicatePath, fullPath)
		}
		seen[fullPath] = true

		if e.IsDir() {
			for len(dirStack) <= e.Depth {
				dirStack = append(dirStack, "")
			}
			dirStack[e.Depth] = e.Name
		}
	}

	return nil
}

// ----------------------------------------------------------------------------
// Sorting
// ----------------------------------------------------------------------------

// sortSiblingsHierarchically sorts manifest entries to maintain proper C4M format:
// - Preserves hierarchical depth-first traversal
// - Files before directories at same level
// - Natural sort for names within siblings
//
// Algorithm: a single linear pass builds a children-by-parent index by
// walking entries left-to-right with a depth-stack — each entry's parent
// is the directory currently open at depth-1. A second pass sorts each
// parent's child list (files-before-dirs, NaturalLess on names) and emits
// the tree in depth-first order. Total work is O(N log N) dominated by
// the sort; the previous recursive `processLevel` rescanned the tail per
// directory, which degenerates to O(N^2) on a pathologically nested chain.
func (m *Manifest) sortSiblingsHierarchically() {
	if len(m.Entries) == 0 {
		return
	}

	// rootParent is the sentinel parent index for depth-0 entries.
	const rootParent = -1

	// children maps parent index -> ordered list of child indices in
	// original walk order. Orphans (entries whose expected parent is
	// missing on the depth-stack) are collected separately so they
	// preserve their original relative order at the tail of the output.
	children := make(map[int][]int, len(m.Entries)/4+1)
	var orphans []int

	// dirStack[d] = index of the most-recent directory open at depth d.
	// Truncated as we move through the tree so a later sibling subtree
	// never inherits a stale ancestor.
	dirStack := make([]int, 0, 32)

	for i, e := range m.Entries {
		// Truncate the stack to this entry's depth — anything deeper
		// belonged to a prior subtree we've now left.
		if len(dirStack) > e.Depth {
			dirStack = dirStack[:e.Depth]
		}

		parent := rootParent
		switch {
		case e.Depth == 0:
			// Root entry.
		case e.Depth <= len(dirStack):
			parent = dirStack[e.Depth-1]
		default:
			// No directory open at depth-1 — orphan.
			orphans = append(orphans, i)
			continue
		}
		children[parent] = append(children[parent], i)

		if e.IsDir() {
			// Push this directory at its own depth. The stack length
			// is exactly e.Depth here (post-truncation), so append.
			dirStack = append(dirStack, i)
		}
	}

	// Sort each parent's children: files before directories, then
	// NaturalLess on Name. Dedup by Name within siblings, keeping the
	// last occurrence (matches the prior contract: most recent wins).
	for parent, kids := range children {
		seen := make(map[string]int, len(kids))
		deduped := kids[:0]
		for _, idx := range kids {
			name := m.Entries[idx].Name
			if pos, ok := seen[name]; ok {
				deduped[pos] = idx
				continue
			}
			seen[name] = len(deduped)
			deduped = append(deduped, idx)
		}
		sort.Slice(deduped, func(a, b int) bool {
			ea, eb := m.Entries[deduped[a]], m.Entries[deduped[b]]
			if ea.IsDir() != eb.IsDir() {
				return !ea.IsDir() // files first
			}
			return NaturalLess(ea.Name, eb.Name)
		})
		children[parent] = deduped
	}

	// Emit in depth-first order using an explicit cursor stack to avoid
	// recursion (cheap insurance against extreme tree depths).
	result := make([]*Entry, 0, len(m.Entries))
	type frame struct {
		kids []int // sorted child indices of some parent
		pos  int   // next index to visit in kids
	}
	stack := []frame{{kids: children[rootParent]}}
	for len(stack) > 0 {
		top := &stack[len(stack)-1]
		if top.pos >= len(top.kids) {
			stack = stack[:len(stack)-1]
			continue
		}
		idx := top.kids[top.pos]
		top.pos++
		e := m.Entries[idx]
		result = append(result, e)
		if e.IsDir() {
			if grandkids, ok := children[idx]; ok && len(grandkids) > 0 {
				stack = append(stack, frame{kids: grandkids})
			}
		}
	}

	// Append orphans last, in their original order — same contract as
	// the previous implementation. This is rare and only happens with
	// incomplete continuation chunks.
	for _, idx := range orphans {
		result = append(result, m.Entries[idx])
	}

	m.Entries = result
}

// ----------------------------------------------------------------------------
// Metadata Propagation
// ----------------------------------------------------------------------------

// emptyListingID is the C4 ID of an empty listing: the ID of zero bytes.
// A directory with no listed children and this ID is known to be empty.
var emptyListingID = c4.Identify(bytes.NewReader(nil))

// PropagateMetadata resolves each null directory Size from the directory's
// descendants in a single pass. This is the canonical, spec-compliant
// implementation — the scan package and any other producer of c4m.Manifest
// should call this rather than maintain their own copy.
//
// Semantics (per SPECIFICATION.md):
//   - Directory Size sums all descendant file sizes plus the byte length of
//     each subdirectory's canonical c4m text (the one-level listing). This
//     matches design/directory-size-includes-c4m.md.
//   - Size is nil-infectious: if any descendant has a null Size (-1), the
//     parent (and recursively the root) inherits null.
//   - A directory with no listed children gets Size 0 when its C4 ID is the
//     empty listing's; otherwise a null Size stays null.
//   - A stated Size is never overwritten.
//   - A directory's Timestamp is never touched. It is the directory's own
//     modification time, never derived from its contents, so a null
//     Timestamp stays null (ruled by the maintainer, 2026-11-24). Through
//     1.0.26 a null directory Timestamp was filled with the most recent
//     time among its descendants.
//
// Complexity: O(N) work, O(max-depth) memory.
//
// Precondition: entries must be in filesystem-walk order — a directory's
// descendants appear contiguously after the directory entry, and sibling
// subtrees do not interleave. Manifest.SortEntries produces this order;
// scan.GenerateFromPath emits it directly.
func PropagateMetadata(entries []*Entry) {
	if len(entries) == 0 {
		return
	}

	// Cheap early-out: if no directory has a null Size there is nothing to
	// resolve. This is the common case for Canonicalize invoked from
	// ComputeC4ID after a scan has already propagated, so re-hashing the
	// same manifest stays sub-millisecond instead of re-doing the full
	// accumulation pass.
	if !hasNullDirSize(entries) {
		return
	}

	// One frame per open directory. We accumulate child contributions into
	// the deepest open frame; on close, the frame's directory entry is
	// resolved and propagated up to its parent frame.
	type frame struct {
		idx         int   // index of the directory entry in `entries`
		depth       int   // depth of that directory
		size        int64 // sum of resolved child sizes
		c4mBytes    int64 // sum of len(child.Canonical())+1
		nullSize    bool  // any child had null size
		hadChildren bool  // distinguish empty dir from "all children resolved"
	}
	stack := make([]frame, 0, 16)

	closeTop := func() {
		top := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		d := entries[top.idx]

		// Resolve Size if null. Nil-infectious; a directory with no listed
		// children is empty (size 0) only when its ID says so: an empty
		// listing hashes to the empty-content ID. A childless directory
		// with no ID is one nobody read (a hand-written line, or another
		// tool's output; this line's CLI stops at an unreadable directory):
		// its size stays null, because 0 beside no ID would assert an
		// emptiness nobody saw. A childless directory with any other ID is
		// collapsed: its listing lives under that ID, not here, so nothing
		// here can derive its size and a null stays null. Through 1.0.26
		// every childless directory gave 0, an invented value ComputeC4ID
		// then hashed (childless-dir vector). A metadata scan gives an
		// observed empty directory the empty listing's ID, so it stays 0.
		if d.Size < 0 {
			switch {
			case !top.hadChildren && d.C4ID == emptyListingID:
				d.Size = 0
			case !top.hadChildren:
				d.Size = -1
			case top.nullSize:
				d.Size = -1
			default:
				d.Size = top.size + top.c4mBytes
			}
		}

		// Propagate this directory's contribution into its parent frame.
		if len(stack) == 0 {
			return
		}
		p := &stack[len(stack)-1]
		p.hadChildren = true
		if d.Size < 0 {
			p.nullSize = true
		} else {
			p.size += d.Size
		}
		// Use the *resolved* canonical form so the c4m byte count
		// reflects the final Size on this subdirectory entry.
		p.c4mBytes += int64(len(d.Canonical())) + 1
	}

	for i, e := range entries {
		// We've left every frame whose depth is >= e.Depth.
		for len(stack) > 0 && stack[len(stack)-1].depth >= e.Depth {
			closeTop()
		}
		if e.IsDir() {
			stack = append(stack, frame{idx: i, depth: e.Depth})
			continue
		}
		// Non-directory: accumulate into the immediate parent frame, if any.
		if len(stack) == 0 {
			continue
		}
		p := &stack[len(stack)-1]
		p.hadChildren = true
		if e.Size < 0 {
			p.nullSize = true
		} else {
			p.size += e.Size
		}
		p.c4mBytes += int64(len(e.Canonical())) + 1
	}
	for len(stack) > 0 {
		closeTop()
	}
}

// ----------------------------------------------------------------------------
// Tree Index and Navigation
// ----------------------------------------------------------------------------

// treeIndex provides O(1) navigation through manifest hierarchy
type treeIndex struct {
	byPath   map[string]*Entry   // full path -> entry (e.g., "src/main.go", "src/internal/")
	byName   map[string]*Entry   // bare name -> entry (e.g., "main.go", "internal/")
	pathOf   map[*Entry]string   // entry -> full path
	children map[*Entry][]*Entry // parent -> direct children
	parent   map[*Entry]*Entry   // child -> parent
	root     []*Entry            // depth-0 entries
}

// invalidateIndex marks the tree index as stale
func (m *Manifest) invalidateIndex() {
	m.index = nil
}

// ensureIndex builds the tree index if needed
func (m *Manifest) ensureIndex() *treeIndex {
	if m.index != nil {
		return m.index
	}

	idx := &treeIndex{
		byPath:   make(map[string]*Entry),
		byName:   make(map[string]*Entry),
		pathOf:   make(map[*Entry]string),
		children: make(map[*Entry][]*Entry),
		parent:   make(map[*Entry]*Entry),
		root:     make([]*Entry, 0),
	}

	// First pass: collect root entries and build bare-name index
	for _, e := range m.Entries {
		idx.byName[e.Name] = e
		if e.Depth == 0 {
			idx.root = append(idx.root, e)
		}
	}

	// Second pass: build parent-child relationships. An entry's parent is
	// the nearest directory before it one level up, unless an entry
	// shallower than that comes between. open[d] is the latest directory at
	// depth d with nothing shallower than d after it, so the parent is
	// open[depth-1]. Through 1.0.26 each entry searched backwards for its
	// parent, past every earlier sibling's subtree, which made this pass
	// quadratic in a wide folder (about 80 s to fold a 1.15M-entry tree).
	// A negative depth, which no decoder produces, has no parent and cuts
	// every open folder off (the old search could give an entry at -1 a
	// parent at -2).
	var open []*Entry
	for _, e := range m.Entries {
		if e.Depth < 0 {
			open = open[:0]
			continue
		}
		if len(open) > e.Depth+1 {
			open = open[:e.Depth+1]
		}
		if e.Depth > 0 && e.Depth-1 < len(open) && open[e.Depth-1] != nil {
			parent := open[e.Depth-1]
			idx.parent[e] = parent
			idx.children[parent] = append(idx.children[parent], e)
		}
		if e.IsDir() {
			for len(open) <= e.Depth {
				open = append(open, nil)
			}
			open[e.Depth] = e
		}
	}

	// Third pass: compute full paths from parent chain
	for _, e := range m.Entries {
		var parts []string
		current := e
		for current != nil {
			parts = append(parts, current.Name)
			current = idx.parent[current]
		}
		// Reverse parts to get root-first order
		for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
			parts[i], parts[j] = parts[j], parts[i]
		}
		// Directory names already include trailing "/", so join directly.
		fullPath := strings.Join(parts, "")
		idx.byPath[fullPath] = e
		idx.pathOf[e] = fullPath
	}

	m.index = idx
	return idx
}

// Children returns the direct children of an entry
func (m *Manifest) Children(e *Entry) []*Entry {
	if e == nil || !e.IsDir() {
		return nil
	}
	idx := m.ensureIndex()
	return idx.children[e]
}

// Parent returns the parent directory of an entry
func (m *Manifest) Parent(e *Entry) *Entry {
	if e == nil || e.Depth == 0 {
		return nil
	}
	idx := m.ensureIndex()
	return idx.parent[e]
}

// Siblings returns entries at the same depth with the same parent
func (m *Manifest) Siblings(e *Entry) []*Entry {
	if e == nil {
		return nil
	}

	idx := m.ensureIndex()
	parent := idx.parent[e]

	var siblings []*Entry
	if parent == nil {
		// Root level - siblings are other root entries
		for _, r := range idx.root {
			if r != e {
				siblings = append(siblings, r)
			}
		}
	} else {
		// Non-root - siblings are other children of same parent
		for _, c := range idx.children[parent] {
			if c != e {
				siblings = append(siblings, c)
			}
		}
	}

	return siblings
}

// Ancestors returns all parent entries from immediate parent to root.
// The ordering is inner-to-outer: [parent, grandparent, great-grandparent, ...].
// For example, for entry "deep.txt" at path "a/b/c/deep.txt", Ancestors returns
// [c/, b/, a/]. To reconstruct the full path, reverse the slice and join names —
// or more conveniently, use EntryPath(e) which does this for you.
func (m *Manifest) Ancestors(e *Entry) []*Entry {
	if e == nil || e.Depth == 0 {
		return nil
	}

	idx := m.ensureIndex()
	var ancestors []*Entry

	current := idx.parent[e]
	for current != nil {
		ancestors = append(ancestors, current)
		current = idx.parent[current]
	}

	return ancestors
}

// Descendants returns all entries nested under this entry
func (m *Manifest) Descendants(e *Entry) []*Entry {
	if e == nil || !e.IsDir() {
		return nil
	}

	idx := m.ensureIndex()
	var descendants []*Entry

	var collect func(*Entry)
	collect = func(parent *Entry) {
		for _, child := range idx.children[parent] {
			descendants = append(descendants, child)
			if child.IsDir() {
				collect(child)
			}
		}
	}

	collect(e)
	return descendants
}

// Root returns all depth-0 entries
func (m *Manifest) Root() []*Entry {
	idx := m.ensureIndex()
	return idx.root
}

// MoveEntry moves an entry, and everything under it, to a new parent with a
// new name. If newParent is nil the entry is moved to the root level (depth
// 0). A folder left with nothing in it is stated as an empty folder. The
// size and C4 ID of every other folder it leaves or enters, and of those
// above them, are as they were: derive them again before using them.
//
// For directory entries, newName should include the trailing "/" — this is
// NOT added automatically so callers retain full control.
//
// It panics, with an error wrapping ErrUnresolvedBase that names the folder,
// when newParent is carried by reference (its line, no children listed): with
// this entry alone under it, it would read as holding nothing else. (In a
// patch over a base that is how a change in the folder is written, and it
// goes ahead.) It panics when newParent is the entry or is under it, and when
// newParent already holds something else by that name, a file or a folder:
// remove that first to replace it. An entry or a newParent that is not in m
// leaves m as it was.
//
// Through 1.0.28 it changed the entry's depth and left it where it was in
// the manifest, so an entry moved from one folder to another stayed in the
// first, or went into whichever folder came before it.
func (m *Manifest) MoveEntry(e *Entry, newParent *Entry, newName string) {
	at := m.indexOf(e)
	if at < 0 || newParent != nil && m.indexOf(newParent) < 0 {
		return
	}
	depth := 0
	if newParent != nil {
		depth = newParent.Depth + 1
		if m.Base.IsNil() && carriedByRef(m, newParent) {
			panic(fmt.Errorf("%w: the folder %s is carried by reference (C4 ID %s): what it holds is needed to add to it; describe it in full first (c4 cat -r)",
				ErrUnresolvedBase, m.EntryPath(newParent), newParent.C4ID))
		}
		for p := newParent; p != nil; p = m.Parent(p) {
			if p == e {
				panic(fmt.Errorf("c4m: %s can't be moved into itself", m.EntryPath(e)))
			}
		}
	}
	oldParent := m.Parent(e)
	for _, x := range m.Entries {
		if x != e && x.Depth == depth && m.Parent(x) == newParent && strings.TrimSuffix(x.Name, "/") == strings.TrimSuffix(newName, "/") {
			panic(fmt.Errorf("c4m: %s can't be moved to %s: that name is taken; remove what is there first", m.EntryPath(e), m.EntryPath(x)))
		}
	}
	block := m.takeBlock(at)
	delta := depth - e.Depth
	for _, x := range block {
		x.Depth += delta
	}
	e.Name = newName

	// Directly under its new parent's line; the sort puts it in order.
	to := 0
	if newParent != nil {
		to = m.indexOf(newParent) + 1
	}
	entries := make([]*Entry, 0, len(m.Entries)+len(block))
	entries = append(entries, m.Entries[:to]...)
	entries = append(entries, block...)
	m.Entries = append(entries, m.Entries[to:]...)
	m.invalidateIndex()
	m.SortEntries()
	m.stateIfEmptied(oldParent)
}

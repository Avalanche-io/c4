package c4m

import (
	"math"
	"os"
	"strings"
	"time"

	"github.com/Avalanche-io/c4"
)

// ManifestBuilder provides a fluent API for building manifests with correct hierarchy
type ManifestBuilder struct {
	manifest *Manifest
	errs     []error  // Accumulated validation errors
	warnings []string // Non-fatal warnings
	folders  []builtFolder
}

// builtFolder is a folder added through the builder, with which of its
// fields the caller stated.
type builtFolder struct {
	entry *Entry
	kept  keptFields
}

// A folder's size and C4 ID before its options run: an option that sets
// either replaces it, so what is still here after them was not stated.
const sizeNotStated = math.MinInt64

var idNotStated = c4.Identify(strings.NewReader("c4m builder: a folder's C4 ID, derived at Build"))

// newFolder makes a folder entry, runs the options on it and records which
// fields they stated.
func (b *ManifestBuilder) newFolder(name string, depth int, opts []EntryOption) *Entry {
	if !strings.HasSuffix(name, "/") {
		name += "/"
	}
	entry := &Entry{
		Name:  name,
		Depth: depth,
		Mode:  os.ModeDir | 0755,
		Size:  sizeNotStated,
		C4ID:  idNotStated,
	}
	for _, opt := range opts {
		opt(entry)
	}
	kept := keptFields{size: entry.Size != sizeNotStated, id: entry.C4ID != idNotStated}
	if !kept.size {
		entry.Size = -1
	}
	if !kept.id {
		entry.C4ID = c4.ID{}
	}
	b.folders = append(b.folders, builtFolder{entry, kept})
	b.manifest.AddEntry(entry)
	return entry
}

// NewBuilder creates a new ManifestBuilder for constructing manifests
func NewBuilder() *ManifestBuilder {
	return &ManifestBuilder{
		manifest: NewManifest(),
	}
}

// Builder returns a ManifestBuilder for an existing manifest
func (m *Manifest) Builder() *ManifestBuilder {
	return &ManifestBuilder{
		manifest: m,
	}
}

// AddFile adds a file entry at the root level (depth 0)
func (b *ManifestBuilder) AddFile(name string, opts ...EntryOption) *ManifestBuilder {
	entry := &Entry{
		Name:  name,
		Depth: 0,
	}
	for _, opt := range opts {
		opt(entry)
	}
	b.manifest.AddEntry(entry)
	return b
}

// AddDir adds a directory at the root level and returns a DirBuilder for adding children
func (b *ManifestBuilder) AddDir(name string, opts ...EntryOption) *DirBuilder {
	return &DirBuilder{
		root:   b,
		parent: nil,
		entry:  b.newFolder(name, 0, opts),
	}
}

// Build constructs the manifest and returns any validation errors
// The manifest is always returned, even if there are errors
//
// Each field of a folder added through the builder stands alone. A size or
// C4 ID the caller stated (WithSize, WithC4ID, WithAttrs) is kept as
// stated, null included. One not stated is derived here from what is listed
// under the folder, as the normaliser derives it: the C4 ID is that of the
// folder's one-level listing, the size its descendants' sizes plus the
// bytes of its listing and of every listing beneath it, deepest first, so
// each C4 ID is known before its parent's size counts it. A size is null
// when something under the folder has a null size; an empty folder is size
// 0 with the empty listing's C4 ID. A folder with nothing listed and a
// stated C4 ID is carried by reference: the C4 ID is kept, and its size,
// unless stated, is 0 only when that C4 ID is the empty listing's,
// otherwise null.
//
// A message fragment (a manifest whose Base is set) is a patch, not a
// tree: nothing is derived, and a field not stated is null.
//
// Through 1.0.27 a folder added without a size was written 0, whatever it
// held, and without a C4 ID was written with none.
func (b *ManifestBuilder) Build() (*Manifest, error) {
	if b.manifest.Base.IsNil() && len(b.folders) > 0 {
		dirs := make([]*Entry, 0, len(b.folders))
		keep := make(map[*Entry]keptFields, len(b.folders))
		for _, f := range b.folders {
			keep[f.entry] = f.kept
			if !f.kept.size || !f.kept.id {
				dirs = append(dirs, f.entry)
			}
		}
		b.manifest.deriveDirsKeeping(dirs, func(dir *Entry) c4.ID { return dir.C4ID }, nil, keep)
		b.manifest.InvalidateIndex()
	}
	if len(b.errs) > 0 {
		return b.manifest, b.errs[0]
	}
	return b.manifest, nil
}

// MustBuild is like Build but panics on error
func (b *ManifestBuilder) MustBuild() *Manifest {
	m, err := b.Build()
	if err != nil {
		panic(err)
	}
	return m
}

// Warnings returns any non-fatal warnings accumulated during building
func (b *ManifestBuilder) Warnings() []string {
	return b.warnings
}

// DirBuilder provides a fluent API for adding entries to a directory
type DirBuilder struct {
	root   *ManifestBuilder
	parent *DirBuilder // nil for root-level dirs
	entry  *Entry
}

// AddFile adds a file entry as a child of this directory
func (d *DirBuilder) AddFile(name string, opts ...EntryOption) *DirBuilder {
	entry := &Entry{
		Name:  name,
		Depth: d.entry.Depth + 1,
	}
	for _, opt := range opts {
		opt(entry)
	}
	d.root.manifest.AddEntry(entry)
	return d
}

// AddDir adds a subdirectory and returns a DirBuilder for adding children to it
func (d *DirBuilder) AddDir(name string, opts ...EntryOption) *DirBuilder {
	return &DirBuilder{
		root:   d.root,
		parent: d,
		entry:  d.root.newFolder(name, d.entry.Depth+1, opts),
	}
}

// End returns to the ManifestBuilder (use after finishing a root-level directory)
func (d *DirBuilder) End() *ManifestBuilder {
	return d.root
}

// EndDir returns to the parent DirBuilder (use after finishing a subdirectory)
func (d *DirBuilder) EndDir() *DirBuilder {
	if d.parent != nil {
		return d.parent
	}
	// If no parent, create a temporary DirBuilder that still allows End()
	return d
}

// EntryOption is a functional option for configuring entries
type EntryOption func(*Entry)

// WithC4ID sets the C4 ID of an entry
func WithC4ID(id c4.ID) EntryOption {
	return func(e *Entry) {
		e.C4ID = id
	}
}

// WithSize sets the size of an entry
func WithSize(size int64) EntryOption {
	return func(e *Entry) {
		e.Size = size
	}
}

// WithMode sets the file mode of an entry
func WithMode(mode os.FileMode) EntryOption {
	return func(e *Entry) {
		e.Mode = mode
	}
}

// WithTimestamp sets the timestamp of an entry
func WithTimestamp(t time.Time) EntryOption {
	return func(e *Entry) {
		e.Timestamp = t
	}
}

// WithTarget sets the symlink target of an entry
func WithTarget(target string) EntryOption {
	return func(e *Entry) {
		e.Target = target
		e.Mode |= os.ModeSymlink
	}
}

// WithFlowOutbound sets outbound flow to a location.
func WithFlowOutbound(target string) EntryOption {
	return func(e *Entry) {
		e.FlowDirection = FlowOutbound
		e.FlowTarget = target
	}
}

// WithFlowInbound sets inbound flow from a location.
func WithFlowInbound(target string) EntryOption {
	return func(e *Entry) {
		e.FlowDirection = FlowInbound
		e.FlowTarget = target
	}
}

// WithFlowSync sets bidirectional flow with a location.
func WithFlowSync(target string) EntryOption {
	return func(e *Entry) {
		e.FlowDirection = FlowBidirectional
		e.FlowTarget = target
	}
}

// WithAttrs sets multiple attributes at once
func WithAttrs(c4id c4.ID, size int64, mode os.FileMode, timestamp time.Time) EntryOption {
	return func(e *Entry) {
		e.C4ID = c4id
		e.Size = size
		e.Mode = mode
		e.Timestamp = timestamp
	}
}

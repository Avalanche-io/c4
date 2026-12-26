# Architectural Catalog

Quick reference for the c4 codebase. Consult before adding types, interfaces,
or packages to avoid duplicating what already exists.

## Package Layout

```
github.com/Avalanche-io/c4
  c4/              Root package: ID, Tree, Identify(), Parse()
  c4m/             c4m format: Entry, Manifest, Encoder, Decoder, patch chains
  scan/            Directory scanner: Generator, ScanMode, guided scans
  store/           Content-addressed storage: Store interface + implementations
  reconcile/       Filesystem reconciliation: Plan, Apply, Distribute
  cmd/c4/          CLI binary (10 commands)
    internal/scan/ Progressive CLI scanner (platform-specific)
  internal/racy/   Racy-timestamp rule shared by scan and `c4 id <file>`
  internal/listings/ The one listing expander, and the one folder derivation
  internal/identify/ The one identify that returns a failed read's error (c4.Identify gives the nil ID)
  internal/opclock/  The clock an operation reads for the time of folders it changes; Hold gives a many-step command one time
```

## Root Package (`c4`)

The core identity primitives. Zero dependencies outside stdlib.

| Type            | Description                                                                            |
| --------------- | -------------------------------------------------------------------------------------- |
| `ID [64]byte`   | 64-byte SHA-512 digest. Formats as 90-char base58 string with `c4` prefix.             |
| `IDs []ID`      | Sortable slice. `IDs.Tree()` computes a merkle tree; `IDs.ID()` returns the tree root. |
| `Tree []byte`   | Byte-packed merkle tree. Sorted-input guarantee per SMPTE ST 2114.                     |
| `Digest []byte` | Raw digest slice (DB compat). `.ID()` converts to `ID`.                                |
| `Identifiable`  | Interface: `ID() ID`.                                                                  |

Key functions:
- `Identify(io.Reader) ID` — hash content to a C4 ID
- `Parse(string) (ID, error)` — decode a 90-char C4 ID string
- `ID.Sum(ID) ID` — pairwise hash (canonical order enforced)
- `ID.Cmp(ID) int` — compare two IDs numerically

## c4m Package

Implements the C4 Manifest Format specification. Depends only on root `c4` and `store`.

### Core types

| Type           | Description                                                                                                                          |
| -------------- | ------------------------------------------------------------------------------------------------------------------------------------ |
| `Manifest`     | Collection of entries with optional patch chain base ID and range data.                                                              |
| `Entry`        | Single filesystem entry: Mode, Timestamp, Size, Name, C4ID, Depth, flow/hard links.                                                  |
| `Encoder`      | Writes manifests to `io.Writer`. Supports canonical and pretty-print modes.                                                          |
| `Decoder`      | Reads manifests from `io.Reader`. Auto-sorts to canonical order. Verifies each checkpoint.                                           |
| `PatchSection` | One section of a patch chain (base or delta), with the inline ID lists written in it (`RangeData`).                                  |
| `Validator`    | Reads through the `Decoder` (one reader of the format); adds the parent rule, one path per section, and with Strict canonical order. |

### Operations (c4m/operations.go)

| Type                             | Description                                                                                                                                                                                                                                                                                                                                                          |
| -------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `Source`                         | Interface: `ToManifest() (*Manifest, error)`.                                                                                                                                                                                                                                                                                                                        |
| `ManifestSource`                 | Wraps a `*Manifest` as a `Source`.                                                                                                                                                                                                                                                                                                                                   |
| `DiffResult`                     | Added/removed/modified entries between two manifests. `Diff` matches entries by full path (never bare name), so same-named files in different directories cannot collide. A part is a set of differences, not a c4m to write (`PatchDiff` gives one).                                                                                                                |
| `FilterByPath`, `FilterByPrefix` | The c4m of the filesystem holding exactly the selected entries and every directory above one (`keepWithAncestors`: c4 intersect's rule written a second time, held equal to it and to `internal/listings`' derivation by tests; its folder derivation, `deriveDirs`, is the one `Merge` uses). `FilterByPath` matches the bare name, `FilterByPrefix` the full path. |
| `PatchResult`                    | Result of applying a patch to a manifest.                                                                                                                                                                                                                                                                                                                            |
| `Resolver`                       | Resolves patch chains via content store.                                                                                                                                                                                                                                                                                                                             |
| `ManifestCache`                  | Caches resolved manifests by C4 ID.                                                                                                                                                                                                                                                                                                                                  |

`ApplyPatch` clobbers by name, grafts additions, and treats a restated
entry as a removal — **unless that entry carries children in the same
section**, which makes it a deepening. Breadth-first discovery learns a
directory's children before it learns anything about the directory
itself, so its patches restate the parent line unchanged; without the
narrowing, the most natural progressive-scan emission silently deleted
the subtree it was declaring.

A directory the patch lists children under is applied to the base
directory's whole listing. Where the base carries it by reference (its line
and C4 ID, no children listed), `applyPatchTree` reads its listing first
(`readListing`): by its C4 ID, from the source its line was read from
(`Entry.listings`, unexported, set by `resolveBlock` on every folder of a
description read from a source by C4 ID), checked against the ID, one
level, its folders keeping the source so a deeper patch reads theirs in
turn. A folder no patch reaches stays one line. No source, a listing the
source lacks (the error also wraps `fs.ErrNotExist`), one it can't read or
one that doesn't hash to its ID refuses with `ErrUnresolvedBase`, naming the
folder and its C4 ID. Through 1.0.27 the patch's children were taken for
the folder's whole content. A directory line the patch adds or changes,
with children under it, must state the size and C4 ID of what it holds
after the patch (`checkRestated`: its one-level listing's C4 ID, and
PropagateMetadata's size); a line they don't match is refused
(`ErrInvalidEntry`), never derived, so a patch written from a one-level
description (which reads a by-reference folder as empty) is refused
rather than resolved to a tree nobody described. A line restated byte for
byte with children keeps its stated values (the deepen vector). A directory restated
by another C4 ID with nothing under it, over a directory the base lists
children of, is refused (`ErrInvalidEntry`); over one carried by reference
the line replaces the reference.

Inline ID lists (`RangeData`) are handled as subdirectory listings are
(ruled 2026-11-13): one helper, `rangeDataFor` / `keepRangeData`
(`c4m/rangedata.go`), sets every operation's output lists to those of the
ranges it holds, from the inputs, inventing none; `PatchDiff` gives a
patch the lists of the ranges it adds or changes. Merge, the patch and
chain resolvers, the base resolver, the filters, the subtree operations
and the sequence detector call it; the scanner's `-S` fold keeps its
lists. `writeRangeData` is the encoder's one list writer. In the CLI,
`storeManifestSelf` stores each list (`storeRangeLists`)
(`design/range-data-through-operations.md`, 2026-11-13), and a one-level
record for every directory, deepest first (`storeDirectoryRecords`), so a
description stored with `c4 id -s FILE.c4m` resolves from the store alone.

### External base references (c4m/base.go)

A first-line bare C4 ID names a block outside the file — the prior block
this one refines. `Decoder.Decode` records it as `Manifest.Base` and
defers checkpoint verification; it does not fetch. With two or more
sections after the base, Decode refuses, naming the base: a `Manifest` can't
hold sections that apply only onto a base it doesn't have.
`DecodeResolved` and `ResolveBaseID` resolve such a chain from its text, the
base first and then each section over the state before it, as `c4 patch`
resolves it.

| Function                 | Description                                                                                                                                                                         |
| ------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `ResolveBase(m, src)`    | Folds `m` (one section, as Decode gives it) onto its base, followed transitively, with cycle detection. A manifest with no base is returned unchanged and `src` is never consulted. |
| `ResolveBaseID(id, src)` | Resolves one block by ID, following its own base chain — the entry point for a consumer holding only the newest block's ID.                                                         |
| `DecodeResolved(r, src)` | Decodes and resolves in one step: a chain of any number of sections over a base resolves to the base plus each section in turn.                                                     |

An unreadable base is `ErrUnresolvedBase`, never a manifest silently
missing its base, and so is the listing of a base's folder a section
changes something under (see `ApplyPatch` above); a repeated ID is `ErrBaseCycle`. Nulls express partial
knowledge *within* a description — an unresolvable base is ignorance
*about* the description, so it is an error.

`c4 patch` backfills from the configured store; `loadManifest` passes a
nil source so `id` stays store-free and fails loudly instead.

`ResolvePatchChain` builds the base tree **once** and applies every
section into it, flattening and sorting once. Folding through
`ApplyPatch` per section rebuilds a node and a map for every entry in
the whole base on each fold, making resolution O(K·N) — a one-entry
patch cost what a full restatement cost. Measured at 40k entries /
128 sections: 33.7 ms vs 4.01 s, 47.7 MB vs 6.07 GB.
`BenchmarkResolvePatchChain_SectionScaling` guards the shape; see
`design/chain-resolution.md`.

### Other c4m types

| Type               | Description                                                                                                                                                                                                                                                                    |
| ------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `ManifestBuilder`  | Fluent API for constructing manifests programmatically.                                                                                                                                                                                                                        |
| `DirBuilder`       | Helper for building directory subtrees in a manifest.                                                                                                                                                                                                                          |
| `Sequence`         | Represents a media file sequence (`frame.[0001-0100].exr`).                                                                                                                                                                                                                    |
| `SequenceDetector` | Groups the files of one folder into sequences by pattern (never across folders); every directory above a range it folds is derived from the folded listing (`deriveDirs`, keeping the directory's own time, as `c4 id -S` reads it), and every other directory keeps its line. |
| `SequenceExpander` | Expands sequence entries into individual file entries, only from each range's ID list (inline, or from `SetSource`, verified); with no list the range stays folded, and `ExpandRange` returns `os.ErrNotExist`.                                                                |
| `Conflict`         | Reports conflicting entries during merge.                                                                                                                                                                                                                                      |

### Key manifest methods

- `AddEntry`, `RemoveEntry`, `SortEntries`
- `ExtractSubtree(path)` — extract a directory and its children
- `EntryPaths(entries)` — reconstruct full paths from depth-based entries
- `Merge(base, local, remote)` — three-way merge (nil base: local is the base), report conflicts; every folder it changes is derived from what the result holds (`deriveDirs`, the filters' derivation) and takes the merge's time, and an unchanged or by-reference folder keeps its line
- `ApplyPatch(base, patch)`, `ResolvePatchChain(sections, n)` — apply
  patches; an entry whose depth skips past its parent, or a directory
  restated by another C4 ID alone over listed children, panics with an
  error wrapping `ErrInvalidEntry`, and a by-reference directory whose
  listing can't be read with one wrapping `ErrUnresolvedBase` (the
  `Decoder` returns them as errors; the CLI recovers them in
  `fatalOnInvalidEntry` and exits 1).
- `ComputeC4ID(manifest)` — canonical identification (streams canonical
  bytes through `io.Pipe` into `c4.Identify`, no full-string allocation)
- `Canonicalize(manifest)` — normalize to canonical form before identification
- `Canonical() string` — returns the canonical text (uses `WriteCanonical` internally)
- `WriteCanonical(io.Writer) error` — stream canonical bytes, one entry per
  line, for hashing large manifests without materializing the full string

### Metadata propagation

`c4m.PropagateMetadata([]*Entry)` is the **One True Implementation** for
resolving null directory `Size` from descendants. It never touches a
directory's `Timestamp`: that is the directory's own, never derived from its
contents, and a null one stays null (ruled 2026-11-24; through 1.0.26 a null
directory time was filled with the newest descendant's). Producers
of `*c4m.Manifest` — including `scan` and `cmd/c4/internal/scan` — call it
directly rather than maintaining parallel copies (the duplicates were
removed in v1.0.13 along with the underlying O(D × N) algorithm).

Properties:

- Single-pass depth-stack accumulator: O(N) work, O(max-depth) memory.
- Nil-infectious per `c4m/SPECIFICATION.md` for a directory whose own Size
  is null: a null descendant size leaves it null, recursively to root; a
  stated size is never overwritten.
- A directory with no listed children resolves to Size 0 only when its C4 ID
  is the empty listing's; otherwise a null Size stays null.
- Whole-manifest early-out: returns immediately if no directory has a null
  Size (fast path for repeated `Canonicalize`).
- **Precondition**: entries must be in filesystem-walk order. `SortEntries`
  produces this; `scan.GenerateFromPath` emits it directly.

## scan Package

Directory scanner. Depends on `c4` and `c4m`.

| Type         | Description                                             |
| ------------ | ------------------------------------------------------- |
| `Generator`  | Configurable scanner: mode, excludes, guide, sequences. |
| `ScanMode`   | `ModeStructure` / `ModeMetadata` / `ModeFull`           |
| `FileSource` | Wraps a path + generator as a `c4m.Source`.             |

Convenience: `scan.Dir(path, ...Option)` for simple scans.

Options:

| Option                           | Purpose                                                                                                                                                                                                              |
| -------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `WithMode`                       | structure / metadata / full                                                                                                                                                                                          |
| `WithSymlinks`                   | follow symlinks                                                                                                                                                                                                      |
| `WithHidden`                     | include dotfiles                                                                                                                                                                                                     |
| `WithSequenceDetection`          | collapse `file.[0001-0100].exr` patterns                                                                                                                                                                             |
| `WithExclude`, `WithExcludeFile` | glob exclusions                                                                                                                                                                                                      |
| `WithGuide`                      | restrict the scan to paths present in a reference manifest (a root-relative path FILTER — it does not reuse the guide's IDs; ID reuse on size+mtime match is `reconcile.WithTrustedMetadata`, a different mechanism) |
| `WithProgress(cb)`               | periodic `ScanStats` callbacks; zero overhead when unset                                                                                                                                                             |
| `WithMaxConcurrency(n)`          | cap worker pool (0 = auto, 1 = sequential, n > 1 = explicit)                                                                                                                                                         |
| `WithContext(ctx)`               | cancellation observed at directory + entry boundaries                                                                                                                                                                |
| `WithEntryStream(cb)`            | per-entry callback; non-nil error halts scan with partial manifest                                                                                                                                                   |

Parallel walk: subdirectories run on a bounded worker pool (default
`min(GOMAXPROCS, 16)`) via a shared semaphore inherited by all `clone()`d
sub-scans, so the cap is global. Each parent stitches its children back in
source order before the final `SortEntries` pass — **output is
byte-identical regardless of concurrency level**. `WithMaxConcurrency(1)`
forces purely sequential.

Directory identity (ModeFull): computed **bottom-up** during the walk —
each directory's C4 ID is the hash of the canonical one-level listing of
its already-scanned direct children (spec: files before dirs, natural
sort, one canonical line each; empty dir hashes the empty string), and its
null Size is resolved via `c4m.PropagateMetadata` over
`[self, direct children]`. Directories are therefore never re-scanned
(O(N) total, previously O(2^depth)) and guided scans stay root-anchored
(guide paths are only matched against the single main walk). The private
`Generator.dirIdentity` function field is the seam for alternate
directory canonicalizations (e.g. a future content mode); the default is
`canonicalDirID`. `clone()` is used only for symlink-target sub-scans and
deliberately does not copy the guide (guide paths are root-relative).
Directory entries stream post-order via `WithEntryStream` — fully
resolved at emit time.

Racy files (git's "racy git" rule, applied at the source): c4m
timestamps have one-second precision and downstream trust
(`reconcile.WithTrustedMetadata`, `guidedScan`) skips hashing on a
size+mtime-second match, so a same-size rewrite inside the recorded
second would be kept stale. `GenerateFromPath` records the second the
scan began; a regular file whose mtime second is at or after it (and no
more than `racy.Horizon` past now) is racy. After the walk,
`internal/racy.Settle` waits until the clock is past the latest racy
mtime second and re-observes each (stat, hash, stat), up to
`racy.Rounds` rounds; a file still changing gets a null timestamp. In
ModeFull the directories above a re-observed file are re-resolved with
the walk's own `resolveDir`. Trees not modified during the scan are
untouched (no wait, byte-identical output). `c4 id <file>` applies the
same rule via `identifyFile`. Seams for tests: `racy.Now`, `racy.Sleep`,
`racy.Recheck`. Entries streamed via `WithEntryStream` are the walk's
first observation; the returned manifest carries the settled one.

Streaming + cancellation: when `WithContext` or `WithEntryStream` is set,
`Dir` / `GenerateFromPath` return the *partial* manifest alongside any
error (cancellation or callback failure) rather than `nil`. Existing
callers that pass neither option keep the historical nil-on-error
contract. The entry-stream callback is serialized via an internal mutex so
it stays single-threaded from the callee's perspective even under parallel
walk; order is discovery order (non-deterministic) unless paired with
`WithMaxConcurrency(1)`.

Type aliases re-export `c4m.Entry`, `c4m.Manifest`, `c4m.NewManifest`,
`c4m.NewDecoder`, `c4m.NewEncoder` for backward compatibility.

## store Package

Content-addressed storage. Depends only on root `c4`.

### Interfaces

| Interface | Methods                                                                                                                                                 |
| --------- | ------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `Source`  | `Open(ID) (io.ReadCloser, error)`                                                                                                                       |
| `Sink`    | `Create(ID) (io.WriteCloser, error)`                                                                                                                    |
| `Store`   | `Source` + `Sink` + `Has(ID) bool` + `Put(io.Reader) (ID, error)` + `Remove(ID) error`                                                                  |
| `Syncer`  | Optional: `Sync() error` — batch durability barrier: makes every object written so far durable. Implemented by `TreeStore` and `MultiStore` (forwards). |

### Implementations

| Type            | Description                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| --------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `Folder`        | Flat directory: one file per ID.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| `ShardedFolder` | Two-level directory using ID chars 3-4 as shard key.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| `TreeStore`     | Adaptive trie sharding: splits leaf dirs at threshold (default 4096; O(1) amortized split accounting via cached per-leaf counts). `SetSyncMode` selects the write-durability policy (`SyncEach` default / `SyncBatch` / `SyncNone`); `Sync` is the batch barrier. `Put` is safe for concurrent use. `Walk` enumerates every stored object (verification/tests; the seam a future journal-rooted collector needs). A lookup that misses looks for the object at every level on the way down (`foldFind`), so a split in another process, or one a crash cut short, never hides an object; an object is a regular file, so a directory, pipe or link to a directory at its name is not held and is never opened; a stat that fails other than not-exist on the way (an I/O or permission error) is carried, and `Open` returns it when no copy is found, so not-found means absent and `Has` (bool) answers false there; `Settle` reports objects above their level and moves them down for older readers (`hack/storesettle`; `design/store-split-race.md`). Every name a writer relies on, published or skipped because present, is synced before an ID can be printed (`holdName`; `design/skip-durable-name.md`). |
| `S3Store`       | S3-compatible object store. SigV4 signing with stdlib only.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| `MultiStore`    | Writes to first, reads from all in order (each store's `Open`, not `Has`). An object none of them holds is `fs.ErrNotExist`; one that a store holds but can't serve is that store's error.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `RAM`           | In-memory store (testing).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `Validating`    | Wrapper that verifies content hashes on read/write.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| `Logger`        | Wrapper that logs all operations.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| `DurableWriter` | Atomic write-to-temp-then-rename; Close flushes per its `SyncMode`. `NewDurableWriter` flushes to stable storage on Close (`SyncEach`); `NewAtomicWriter` skips the flush (`SyncNone` — atomic but not crash-durable, for scratch writes re-materializable from a store); `TreeStore.Create` hands out writers following the store's mode. `ReadFrom` delegates to the temp file so io.Copy gets OS copy acceleration (copy_file_range on Linux). `Abort` discards the temp file without touching the final path (content that failed verification).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |

Local-path access: `Folder`, `ShardedFolder`, `TreeStore`, and
`MultiStore` implement `ContentPath(id) (string, bool)`, returning the
local filesystem path for existing content. This satisfies
`reconcile.LocalSource`, enabling file-to-file copy fast paths.

### Configuration

- `OpenStore()` — opens from `C4_STORE` env var or `~/.c4/config`
- `DefaultStorePath()` — returns `~/.c4/store`

## reconcile Package

Filesystem reconciliation. Depends on `c4`, `c4m`, `store`, `scan` and `internal/listings`.

| Type                       | Description                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| -------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `Reconciler`               | Stateful reconciler with content sources and saver.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| `ContentSource`            | Interface: `Has(ID)` + `Open(ID)`. Must tolerate concurrent `Open` when Apply concurrency > 1. `Open`'s error for an object the source lacks wraps `fs.ErrNotExist`; any other error means it couldn't be read. `Plan` asks `Has`, then one `Open` where no source has it: absent is `Missing`, a read failure refuses the plan naming the C4 ID and the error.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `LocalSource`              | Optional interface: `ContentPath(ID) (string, bool)`. Apply prefers local paths for file-to-file copies (CoW clone hook point — see design/reconcile-performance.md).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| `DirSource`                | Wraps a directory + manifest as a `ContentSource` (also a `LocalSource`).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| `Saver`                    | Interface: `Put(io.Reader) (ID, error)` + `Has(ID) bool`.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| `Plan`                     | Ordered operation list with missing-content check; a target that still names an external base (`Manifest.Base`, as `c4m.Decode` leaves a patch over one) is refused before anything is planned, wrapping `c4m.ErrUnresolvedBase` and naming the base; a destination folder its walk can't list refuses the plan, naming it (a folder it can list but not write is opened and worked in); a target naming a file and a folder of one name in one folder (x and x/) refuses the plan; Apply never sets one kind's mode or time on a path of the other; a name changing kind between a regular file and a folder is cleared (moves out, removes, rmdir) before anything is made at its path, with staging kept outside the cleared folder, and a pipe, socket or device under a target folder refuses the plan; `Ranges` lists folded ranges it cannot write. A folder carried by reference is built from its listing through `internal/listings.Expand` (the destination's folder when it derives to that C4 ID, else a source, else its listing's C4 ID is in `Missing` and nothing is planned); `destIn` scans the destination folder for it, every file hashed. It also records, unexported, each destination file's C4 ID as read, for `Apply`'s staging. |
| `ExpandRanges`             | A target with every folded range replaced by its frames: the ID list inline or from a source by the range's C4 ID, each frame named by the range expression with the range's mode and time. `Plan` calls it; `RangeProblem` names a range it cannot write (no list, a list that does not name its frames, a range of links). design/folded-range-round-trip.md                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           |
| `Operation`                | Single filesystem operation (mkdir, create, move, remove, chmod, chtimes).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| `Result`                   | Outcome counts and errors from `Apply`.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  |
| (fold probe, `collide.go`) | Whether a destination folder takes two sibling names for one is measured, never predicted: a real `Plan` makes the names as empty files in a throwaway `.c4-fold-probe-*` folder there and compares identities. It probes a folder unless every name the target gives it is already listed there under exactly that spelling (`namesSomethingNew`); no list of ways of folding is kept anywhere. A probed folder is given its time back. A dry run probes nothing.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| (staging, `stage.go`)      | Before `Apply` overwrites, moves away or removes a file whose bytes a create in the plan still reads, it keeps them: a hard link (or a verified copy where the filesystem has no links) in a hidden `.c4-stage-*` folder beside the file. Creates read staged bytes first. Each is removed once its bytes are in place; one still needed is kept and named in `Result.Errors`. No operation destroys the last copy of bytes the target needs.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |

Options:

| Option                | Purpose                                                                                                                                                                                                |
| --------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `WithSource`          | add a content source                                                                                                                                                                                   |
| `WithDryRun`          | plan-only Apply                                                                                                                                                                                        |
| `WithStoreRemovals`   | store content before removal                                                                                                                                                                           |
| `WithSyncMode`        | created-file durability, mirroring `store.SyncMode`: `SyncEach` default (durable per file); `SyncBatch` = atomic writes + one device barrier at end of Apply (the CLI's mode); `SyncNone` scratch only |
| `WithMaxConcurrency`  | Apply create workers: 0 = auto (min(GOMAXPROCS, 16)), 1 = sequential                                                                                                                                   |
| `WithTrustedMetadata` | default false; true lets Plan reuse target IDs on size+mtime match (guided-scan contract) instead of hashing                                                                                           |

Apply runs consecutive create operations on a bounded worker pool,
merging counters and errors in operation order (deterministic output).
Creates prefer a `LocalSource` path — file-to-file copy with OS
acceleration, falling back to streaming `Open` on any failure.
Every source copy (store, `DirSource`, cross-device move) hashes the
bytes as they stream (`copyVerified`) and publishes the temp file only
if they match the requested ID; a mismatch aborts the temp file, leaves
the destination untouched, and fails that operation. Same-device moves
are a rename and are not re-hashed (the plan's ID is trusted).

Distribution (multi-target): `Distribute` takes its tree from `scan.Dir` (the defaults, so the manifest is `c4 id`'s) and only fans content out; it has no walker of its own. A source the scan couldn't take whole is refused before any target is touched; a file that changed after the scan is kept by no target (`design/distribute-one-walker.md`).

| Type               | Description                            |
| ------------------ | -------------------------------------- |
| `Target`           | Interface: `Kind() string`.            |
| `DirTarget`        | Writes files to a directory.           |
| `StoreTarget`      | Stores content by C4 ID.               |
| `DistributeResult` | Per-target outcomes from `Distribute`. |

## internal/listings Package

Inside the module only; nothing outside it can call it.

| Name                          | Description                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| ----------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `Expand`                      | A c4m with every folder it carries by reference (its line and C4 ID, no children listed; not the empty listing's ID) built from its listing, at any depth. Sources, in order: the destination (`Dest` observes what is under the folder; `Expand` derives its C4 ID and uses it only when it is the line's), then the source (a store; the bytes must hash to the C4 ID, else an error naming it, before anything is parsed), else `Missing{Path, ID, Why}`. Range ID lists the input holds inline stay; one carried by reference is read from the source; with neither the range stays folded. Callers: `reconcile.Plan`, `c4 cat -r`, `c4 patch -r`, `c4 patch FILE DIR`, and `c4 log`'s counts (`layerStats`: both sides of a folder a layer reached under a by-reference line, built out alike). |
| `Rederive`, `Spans`, `Record` | Core's one derivation of a folder's size and C4 ID from its listed children (PropagateMetadata over its subtree, `Record` for the ID; its time is never touched), deepest first by `Spans`. `Expand`'s destination match, c4's store pass (`rederiveAbove`), its normaliser and `intersection` (`intersect.go`, both intersect verbs) call it; `intersection` states each folder's C4 ID from its listing first (in its result no folder is carried by reference), so a folder it leaves with nothing is size 0.                                                                                                                                                         |

## cmd/c4 (CLI)

Ten commands dispatched from `main.go`:

| File                  | Command                                      | Category                                                                                                                                                                                                                                                                                                                                               |
| --------------------- | -------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `id.go`               | `c4 id`                                      | Observer                                                                                                                                                                                                                                                                                                                                               |
| `id_normalize.go`     | `c4 id FILE.c4m`                             | Observer: the tree walk (`normaliseManifest`), stderr narration of each stated value replaced                                                                                                                                                                                                                                                          |
| `cat.go`              | `c4 cat`                                     | Observer                                                                                                                                                                                                                                                                                                                                               |
| `diff.go`             | `c4 diff`                                    | Observer                                                                                                                                                                                                                                                                                                                                               |
| `log.go`              | `c4 log`                                     | Observer                                                                                                                                                                                                                                                                                                                                               |
| `explain.go`          | `c4 explain`                                 | Observer                                                                                                                                                                                                                                                                                                                                               |
| `paths.go`            | `c4 paths`                                   | Observer                                                                                                                                                                                                                                                                                                                                               |
| `intersect.go`        | `c4 intersect`                               | Observer                                                                                                                                                                                                                                                                                                                                               |
| `patch.go`            | `c4 patch`                                   | Actor                                                                                                                                                                                                                                                                                                                                                  |
| `merge.go`            | `c4 merge`                                   | Actor                                                                                                                                                                                                                                                                                                                                                  |
| `split.go`            | `c4 split`                                   | Actor                                                                                                                                                                                                                                                                                                                                                  |
| `onefile.go`          | shared by `c4 split` and `c4 patch FILE OUT` | `refuseOneFile`: any two of the paths a command reads and writes being one file (`os.SameFile` where both exist; where neither does, the folder resolved through links plus the name; two new names in one folder measured by creating the first, since which names a volume folds is measured, never predicted) is refused before anything is written |
| `configured_store.go` | shared by every command that opens the store | `openConfiguredStore`: none configured (nil, nil), a store, or a configured store that couldn't be opened (`storeOpenError`); `fatalStoreOpen` is the one message; `storeOrUnopened` gives a store that reports the open error only when used (`--no-store`, a base backfill, `cat FILE -e/-r`)                                                        |
Safety defaults (`design/safety-defaults.md`):

- **Self-capturing snapshots** — every ingest path stores the manifest's
  canonical text (`storeManifestSelf` in `id.go`, ID = the manifest's own
  C4 ID) and the root's one-level record (ID = `ComputeC4ID`, the root
  directory ID), then reports `stored: <manifest-id>` on stderr after the
  durability barrier (`reportStored`). `storeDirectoryC4m` returns the
  record's ID (empty-content ID for empty directories, matching scan).
- **Patch pre-state capture** — reconcile forms (`c4m×dir`, `dir×dir`,
  `-r`) call `capturePreState` (`patch.go`) before Apply: vanishing
  content (removed or overwritten), directory records (computed
  deepest-first when the guided scan left IDs nil), root record, and
  manifest text, then the batch barrier — durable before destruction.
  `--no-store` opts out (`reconcileStore` avoids prompting then). After a
  successful Apply, `reportPreState` prints the verbatim revert command.
  The changeset on stdout is printed once, by `printChangeset`, after
  Apply in all three forms, and only when the destination now equals the
  target (for `--dry-run`, only for a plan that would pass); any other
  outcome prints nothing on stdout and says why on stderr.
  `dir×dir` scans SRC without storing, then stores it (not in a dry
  run, whose plan reads SRC directly); a file the scan
  or the store pass couldn't take (`untakenFiles`, shared with `c4 id`'s
  `reportPartial`) ends the run with exit 2 before DEST is scanned or
  changed (`refuseUntakenSource`). The commands that only describe a
  folder (`c4 id DIR`, `c4 patch DIR`, `c4 patch DIR OUT.c4m`) scan and
  store through `describeDirectory`: a file left with nulls is written
  as such, named on stderr, and the run exits 2. `scanDirectory` stores
  nothing itself, so no caller drops the store pass's report.
  `c4 patch -r` accepts a changeset file or a stored manifest ID
  (`manifestFromStore`); one-level records expand through stored
  directory records (`expandIfRecord` in `cat.go`, through
  `internal/listings`) and incomplete expansions are refused
  (`validateRevertTarget`).
- **Folders carried by reference** — `c4 cat -r`, `c4 patch -r` and the
  forward `c4 patch FILE DIR` (`expandFolders`, with `destBy` observing
  the destination from patch's own, possibly `-c`-guided, scan) expand
  through `expandListings` (`cat.go`), a thin call of
  `internal/listings.Expand`.
- **Verified record reads** — every store object decoded as c4m
  (`manifestFromStore`, `diff -r`) is read
  through `readVerified` (`helpers.go`, a `store.Validating` read): bytes
  that do not hash to the requested ID are refused before decoding. A
  listing read by `internal/listings` is checked the same way
  (`c4.Identify` over its bytes) before it is parsed.

Supporting files: `flags.go` (custom flag parser), `helpers.go` (shared utilities),
`version.go`, `main.go` (dispatch + bare shortcuts), `external.go` (`c4 <name>` runs `c4-<name>` from PATH when no such path exists; `c4 help` lists the tools).

`cmd/c4/internal/scan/` contains the progressive CLI scanner with platform-specific
implementations (darwin, linux, windows).

## Dependency Graph

```
cmd/c4 --> scan, c4m, store, reconcile, internal/listings, c4
reconcile --> c4m, store, scan, internal/listings, c4
internal/listings --> c4m, store, c4
scan --> c4m, c4, internal/racy
c4m --> store, c4
store --> c4
c4 --> (stdlib only)
```

## Design Patterns

- **Content addressing**: all storage and identity flows through `c4.ID`
- **Interface-based storage**: `store.Store` interface with decorator wrappers (Validating, Logger, Multi)
- **Depth-based tree encoding**: c4m entries use `Depth int` + `Name string` (bare filename), not full paths
- **Guided scanning**: reuse IDs from a reference manifest for unchanged files (size + mtime match)
- **Canonical ordering**: entries sorted by natural sort; decoder auto-sorts on read
- **Patch chains**: append-only versioning via bare C4 ID separators in c4m files
- **Distribution over a scan**: `reconcile.Distribute` fans out what `scan.Dir` found, verifying each copy's hash against the scan's C4 ID; one walker for every capture
- **Atomic writes**: `store.DurableWriter` writes to temp file then renames
- **Batch durability barrier**: CLI ingest lands objects with cheap per-object fsyncs and issues one `F_FULLFSYNC` (`store.Syncer.Sync`) at completion — durable-at-completion instead of durable-per-object (`design/store-ingest-performance.md`)
- **Safety defaults**: snapshots store their own description (manifest text + root record, `stored:` on stderr); patch reconcile forms capture the destination's prior state before applying and print a verbatim revert command (`design/safety-defaults.md`)

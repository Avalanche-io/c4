# C4 CLI Reference

## Command Philosophy

C4 commands divide into two categories:

**Observer commands** — read-only by default, no side effects unless you opt in:

| Command        | Purpose                                             |
| -------------- | --------------------------------------------------- |
| `c4 id`        | Identify files, directories, or c4m files           |
| `c4 diff`      | Compare two trees, produce a patch                  |
| `c4 log`       | List patches in a chain                             |
| `c4 cat`       | Retrieve content by C4 ID from store                |
| `c4 explain`   | Human-readable narration of what a command would do |
| `c4 paths`     | Convert between c4m format and plain path lists     |
| `c4 intersect` | Find common entries between two c4m files           |

**Actor commands** — modify the filesystem or produce transformed output:

| Command    | Purpose                                         |
| ---------- | ----------------------------------------------- |
| `c4 patch` | Apply target state (reconcile, resolve, revert) |
| `c4 merge` | Combine 2+ trees into one c4m                   |
| `c4 split` | Split a patch chain for branching               |

`c4 version` prints version info.

The CLI has zero external dependencies. It requires Go 1.16+.

## Synopsis

```
c4 id [flags] <path>...         Identify files, directories, or c4m files
c4 cat [-e] [-r] <c4id|path>    Retrieve/display content (c4m-aware)
c4 diff <old> <new>             Produce c4m diff/patch (directories or c4m files)
c4 patch [flags] <target> [<dest>]
                                Apply target state (reconcile, resolve, revert)
c4 merge <tree> <tree>...       Combine filesystem trees (c4m files or directories)
c4 log <file.c4m>...            List patches in a chain
c4 split <file> <N> <before> <after>
                                Split chain at patch N
c4 explain <command> [args]     Human-readable command narration
c4 paths [<file.c4m> | -]      Convert between c4m and path lists
c4 intersect <id|path> <a> <b>  Find common entries between c4m files
c4 version                      Print version

c4 <path>                       Identify + store (shortcut for c4 id -s)
c4 <path> -x                    Identify only, skip store
echo "data" | c4                Identify + store from stdin (store if configured)
echo "data" | c4 -x             Identify only from stdin
```

## `c4 id` — Identify

The core observer command. Reads paths and outputs their C4 representation.
No side effects by default — content is never stored unless you pass `-s`.

```bash
# Single file → c4m entry (permissions, timestamp, size, name, C4 ID)
c4 id photo.jpg

# Directory → full recursive c4m
c4 id myproject/

# Multiple files → combined c4m
c4 id *.exr

# c4m file → canonical form, each folder re-derived from its listed
# children (see "Normalising a c4m file" below)
c4 id project.c4m

# Ergonomic form (aligned columns, formatted sizes)
c4 id -e myproject/

# Stdin → bare C4 ID (no metadata available)
echo "hello" | c4 id

# Store content while identifying (opt-in, zero extra I/O)
c4 id -s myproject/ > project.c4m

# The tree's description ID (the root's one-level listing, as c4 diff
# and c4 log name it)
c4 id . | grep -v '^ ' | c4 -x
```

### Self-capturing snapshots

`c4 id -s` stores the snapshot's own description alongside the
content: the manifest's canonical text (under the manifest's own C4
ID) and the root directory's one-level record. Once storage is
durable, stderr reports:

```
stored: <manifest-id>
```

Lose the tree *and* the `.c4m` file, and the snapshot still recovers
from the store alone:

```bash
c4 cat <manifest-id> > recovered.c4m   # byte-identical manifest
c4 patch recovered.c4m ./restored/     # materialize from the store
```

With `-q` the stored line is the only output.

### Normalising a c4m file

Given a `.c4m` file, `c4 id` prints it in canonical form after re-deriving
each folder whose children it lists, deepest first:

- a folder's size and C4 ID are re-derived from its listed children, as the
  specification states them (`c4m/SPECIFICATION.md`, "Directory Sizes" and
  "Computing Directory C4 IDs"): a null value they determine is filled, a
  stale one is corrected, and a stated size they can't support (a child's
  size is null) becomes null;
- a folder's time is left as written, null included ("Directory
  Timestamps");
- a folder listed without its children keeps its stated values;
- a folder over a child with a null C4 ID keeps its stated C4 ID.

Each stated value it replaces is named on stderr (`normalized: FILE: PATH:
size OLD -> NEW`); stdout is the c4m. The file itself is never rewritten.
To check a file, or see what would change, compare it with that output:

```bash
c4 id project.c4m | cmp -s - project.c4m   # exit 0: already normalised
c4 id project.c4m | diff project.c4m -     # what would change
```

The output is the canonical form, so a file written in the pretty (`-e`)
form differs from it.

### More than one path

Files can be given together (`c4 id *.exr`): they are listed in one c4m, by
name. A folder or a c4m file is described on its own. Given with any other
path, or with two files of one name, `c4 id` says so and exits 1, with
nothing read or stored.

### Flags

| Flag | Long             | Description                                    |
| ---- | ---------------- | ---------------------------------------------- |
| `-s` | `--store`        | Store content in the configured store (opt-in) |
| `-q` | `--quiet`        | Suppress output (useful with `-s`)             |
| `-e` | `--ergonomic`    | Output ergonomic form c4m                      |
| `-S` | `--sequence`     | Detect and fold file sequences                 |
| `-m` | `--mode`         | Scan mode: `s`/`m`/`f` (see Scan Modes)        |
| `-c` | `--continue`     | Continue from existing c4m (use as guide)      |
|      | `--exclude`      | Glob pattern to exclude (repeatable)           |
|      | `--exclude-file` | File of exclude patterns (one per line)        |

With `-S`, numbered files in one folder fold into a range line, and the
first run of digits in a name is taken as the frame number:
`shot.0001.exr` to `shot.0003.exr` fold as `shot.[0001-0003].exr`, while
`sh001_comp.1001.exr` has frame `001`, so frames named after their shot
don't fold. Frames never fold across folders.

`c4 id -S FILE.c4m` folds the c4m, and prints what `c4 id -S` prints for the
folder it describes. A folder it gives as one line is read from the store,
and listed; if its listing isn't there, the command names it and exits 1.
Files named one by one are listed as given, and a line on stderr says so.

### Excluding Files

C4 scans everything by default — unlike git, nothing is ignored implicitly.
Three mechanisms for exclusion:

```bash
# Inline patterns (repeatable)
c4 id --exclude node_modules --exclude "*.tmp" ./project/

# Explicit exclude file
c4 id --exclude-file my-excludes.txt ./project/

# Env var: auto-load a named file from scanned directories
C4_EXCLUDE_FILE=.c4ignore c4 id ./project/
```

The `C4_EXCLUDE_FILE` env var names a file to look for in each scanned
directory. C4 itself never assumes any exclude file exists — you choose
the name, you set the convention.

Exclude patterns are simple globs matched against both the filename and
the relative path from the scan root.

## `c4 cat` — Retrieve Content

Retrieves content by C4 ID from the configured content store.

```bash
c4 cat c43zYcLni5LF... > output.exr
```

## `c4 diff` — Produce Patch

Compares two filesystem trees and outputs a c4m patch. Arguments can be
c4m files, directories, or any combination. The patch format starts with
the C4 ID of the base state, followed by the changed entries. It does
not end with an ID: the next appended patch's first line names the state
before it. This output can be appended to the original c4m file for
versioning. On its own it is a fragment: the section after the base its
first line names. It is read whole only with that base, from the store or
from the file it is appended to; every command reading it alone either
constructs the base from the store or refuses, naming it.

```bash
# Produce a patch (c4m files)
c4 diff before.c4m after.c4m > changes.c4m

# Diff two directories directly
c4 diff ./old-project/ ./new-project/

# Mix: c4m file vs live directory
c4 diff project.c4m ./project/

# Append a patch for versioning
c4 diff project.c4m <(c4 id ./project/) >> project.c4m
```

Empty diff produces no output.

### Flags

| Flag | Long          | Description                                                                                               |
| ---- | ------------- | --------------------------------------------------------------------------------------------------------- |
| `-r` | `--reverse`   | With a changeset: diff against the pre-patch state from store. With two manifests/dirs: swap old and new. |
| `-s` | `--store`     | Store content from directory arguments (refused with no store configured, as for `c4 id -s`)              |
| `-q` | `--quiet`     | Suppress output (useful with `-s`)                                                                        |
| `-e` | `--ergonomic` | Output ergonomic form                                                                                     |
| `-m` | `--mode`      | Scan mode for directory arguments: `s`/`m`/`f`                                                            |

### Reverse diff with a changeset

When `-r` is used with a changeset as the first argument, `c4 diff`
loads the pre-patch c4m file from the content store and diffs the
current directory against it. This lets you preview what a revert
would look like before running `c4 patch -r`:

```bash
# Preview what reverting would change
c4 diff -r changeset.c4m ./project/

# The prior state manifest must be in the store — c4 patch stores it
# by default, except under --no-store, with no store configured, or
# onto an empty destination
```

## `c4 patch` — Apply Target State

The primary actor command. Applies a target state by resolving diffs,
reconciling filesystems, or reverting to a stored prior state. Outputs
the computed diff (changeset) to stdout when reconciling a directory,
once the directory equals the target.

### Argument Patterns

`c4 patch` dispatches based on what its arguments are:

| Target        | Dest       | What it does                                                                           |
| ------------- | ---------- | -------------------------------------------------------------------------------------- |
| `file.c4m`    | *(none)*   | Resolve patch chain, output final c4m to stdout                                        |
| `dir/`        | *(none)*   | Scan directory, store content (with a store configured), output c4m to stdout          |
| `file.c4m`    | `file.c4m` | Resolve the target chain and write it over the dest c4m (dest's old contents are lost) |
| `file.c4m`    | `dir/`     | Reconcile directory to match c4m target state                                          |
| `dir/`        | `file.c4m` | Scan directory, store content (with a store configured), write c4m                     |
| `dir/`        | `dir/`     | Reconcile dest directory to match source directory                                     |
| `file.c4m...` | *(none)*   | Multi-file chain resolution (3+ args)                                                  |

When reconciling a directory (`c4m×dir`, `dir×dir`), the computed diff
is written to stdout as a changeset once the directory equals the
target. This changeset can be redirected to a file and used later for
reversal with `-r`. A refused run, or one that fails part way or
refuses some names, prints nothing on stdout and says why on stderr;
undo it with the revert line it prints when the prior state was captured
(`c4 patch -r <id> <dir>`; there is none under `--no-store`, with no
store configured, or onto an empty destination). `--dry-run` prints the
changeset for a plan that would pass. An entry with an unknown (null)
C4 ID is left as it is and named on stderr (`skipped: …`); a run that
otherwise reaches the target still names it in the changeset.

### Prior state is stored by default

Before a reconcile form touches the destination, `c4 patch` captures
its prior state into the content store: content that would be removed
or overwritten, the directory records, and the pre-state manifest —
durable before the first destructive operation. After applying,
stderr reports the way back:

```
prior state stored: <id> (revert: c4 patch -r <id> <dir>)
```

That revert command works verbatim, even if stdout was discarded.
`--no-store` opts out. `--dry-run` changes and captures nothing. If no
store is configured, `c4 patch` offers to create the default store. A
run that would remove or write over a file whose bytes the target holds
nowhere, or a file it can't read, and can't keep them (no terminal, or
the offer declined), changes nothing and exits 1, naming the files,
unless `--no-store` is given. A run that only renames, copies, swaps or
renumbers loses no bytes and needs no store: the bytes it moves are
kept meanwhile in a hidden `.c4-stage-*` folder beside each file, which
is where they are if the run is stopped part way. The capture rides the
same durability barrier as every other write: the prior state is on
stable storage before the first destructive operation.

### Flags

| Flag | Long          | Description                                                                                          |
| ---- | ------------- | ---------------------------------------------------------------------------------------------------- |
| `-s` | `--store`     | Also store content at removal time during apply (redundant belt; prior state is captured by default; refused with no store configured, as for `c4 id -s`) |
| `-r` | `--reverse`   | Revert a directory to a stored prior state (changeset file or manifest ID)                           |
| `-q` | `--quiet`     | Suppress changeset output to stdout                                                                  |
| `-e` | `--ergonomic` | Output ergonomic form                                                                                |
| `-n` | `--number`    | Resolve to row N of `c4 log` (1-based; row 1 is the base, so `-n 1` is the base alone)               |
| `-m` | `--mode`      | Scan mode for directory arguments: `s`/`m`/`f`                                                       |
| `-c` | `--continue`  | Trust unchanged size+mtime from this guide c4m (default: every file in dest is hashed)               |
|      | `--dry-run`   | Show planned operations without making changes                                                       |
|      | `--no-store`  | Skip prior-state capture and content storage                                                         |
|      | `--source`    | Additional content source path (repeatable)                                                          |

### Examples

```bash
# Resolve a patch chain to final state
c4 patch project.c4m

# Resolve to specific patch number
c4 patch -n 3 project.c4m

# Resolve across files (branching): concatenate them, then resolve.
# (Given two c4m files, c4 patch writes the first's state over the second.)
cat common.c4m release.c4m > release-full.c4m && c4 patch release-full.c4m

# Reconcile a directory to match a c4m, capture changeset
# (the prior state is stored by default; stderr prints the revert)
c4 patch target.c4m ./project/ > changeset.c4m

# Revert using the manifest ID printed by the forward patch
c4 patch -r <manifest-id> ./project/

# Or revert using the saved changeset
c4 patch -r changeset.c4m ./project/

# Preview reconciliation without making changes
c4 patch --dry-run target.c4m ./project/

# Reconcile with content from an additional source directory
c4 patch --source /mnt/backup/ target.c4m ./project/

# Sync one directory to match another
c4 patch ./source/ ./dest/

# Scan a directory, store content (with a store configured), write c4m
c4 patch ./project/ output.c4m
```

`c4 patch DIR`, `c4 patch DIR OUT.c4m` and `c4 patch SRC/ DEST/` store the
scanned content when a store is configured. With none, each says so once on
stderr, as `echo data | c4` does ("c4: not stored: no content store is
configured; set C4_STORE or run c4 id -s in a terminal"); what it prints
and writes, and its exit code, are as with a store. For `SRC/ DEST/` it
takes the place of the "prior state not stored" warning. A refused run
(one that would leave a file's bytes nowhere, say) does not write it.
`--no-store` says nothing. A typed `-s` with no store is refused, exit 1,
as `c4 id -s` refuses it; on a terminal the store question is asked first.

### Reconciliation

When patching a directory, `c4 patch` computes the diff between the
directory's current state and the target, then applies operations
(create, move, remove, chmod, chtimes) to make the directory match.

If content the target needs isn't local, the command names each file and its
C4 ID (`sub/b: content not local: c4…`), exits 1, and changes nothing. If a
folder's listing isn't local, it says that instead (`sub/: listing not
local: c4…`): the description itself isn't complete here yet. Use `--source` to provide additional
directories where content can be found, or ensure the content store has
the needed files.

Reversal (`-r`) reconciles the directory back to a stored prior
state. The first argument is either the manifest ID printed by the
forward patch or a changeset file — the changeset's leading bare C4 ID
names the prior state's root record, which expands through the stored
directory records. If any needed directory record is missing from the
store, the revert is refused rather than reconciling toward a
truncated tree.

## `c4 merge` — Combine Trees

Combines two or more filesystem trees into one. Inputs can be c4m files,
directories, or any combination. Requires at least 2 arguments. Outputs
a merged c4m to stdout.

```bash
# Merge two c4m files
c4 merge base.c4m overlay.c4m

# Merge a c4m file with a live directory
c4 merge base.c4m ./additional-files/

# Merge multiple directories
c4 merge ./assets/ ./overrides/ ./extras/
```

### Flags

| Flag | Long          | Description                                    |
| ---- | ------------- | ---------------------------------------------- |
| `-e` | `--ergonomic` | Output ergonomic form                          |
| `-m` | `--mode`      | Scan mode for directory arguments: `s`/`m`/`f` |

Conflicts (same path, different content in both inputs; for a file whose
content wasn't read, a null C4 ID, any difference in a stated field) are
reported to stderr and cause a non-zero exit. Two identical lines with a
null C4 ID are taken as the same.

A folder the merge changes states the size and C4 ID of what the merged
tree holds under it, and the time of the merge. A folder that holds
exactly what one input's does keeps that input's time.

An input can hold a folder as one line, its C4 ID with nothing listed under
it, as `c4 cat ID` prints a stored description. Where the inputs' folders
differ, its listing is read from the store; no file's content is needed. A
listing that isn't in the store stops the merge, exit 1: `sub/: listing not
local: c4…`. That happens when a c4m has arrived from elsewhere before its
listings; a description stored here has them all. A folder both inputs have
by one C4 ID stays as it is.

## `c4 log` — List Patches

Enumerates the patches in a c4m chain with summary statistics.

```bash
$ c4 log project.c4m
1  c4abc...  (base)  1234 files, 45 dirs
2  c4def...  +12 -3 ~5
3  c4ghi...  +2 -0 ~1
```

## `c4 split` — Split Chain

Extracts a range from a patch chain into two files, enabling branching.
The before file is a whole c4m. The after file (`remainder.c4m` below)
holds the sections after the split, opening with the C4 ID of the state
they apply to: it is a fragment, read whole only with that state.

```bash
# Split at patch 3
c4 split project.c4m 3 common.c4m remainder.c4m

# Branch from common point: each branch file starts as a copy of
# common.c4m, then grows by appended patches
cp common.c4m release.c4m
c4 diff common.c4m <(c4 id ./release/) >> release.c4m
cp common.c4m dev.c4m
c4 diff common.c4m <(c4 id ./dev/) >> dev.c4m
```

## `c4 explain` — Human-readable Narration

A read-only command that describes what another command would do, in plain
language. Never modifies any files.

For a c4m file, the first line says whether it is complete here: whether the
store has every folder listing it needs, and how much of the files' content.
A c4m made here is complete. One that came from elsewhere may be waiting for
its listings, its content, or both.

### Subcommands

| Subcommand                           | What it describes                                                              |
| ------------------------------------ | ------------------------------------------------------------------------------ |
| `c4 explain id <path>`               | What a directory or c4m file contains (file count, size, suggested next steps) |
| `c4 explain diff <old> <new>`        | What changed between two states (added, modified, removed counts with sizes)   |
| `c4 explain patch <target> [<dest>]` | What reconciliation would do (creates, updates, removes, store availability)   |

### Flags

| Flag | Long       | Description                                                  |
| ---- | ---------- | ------------------------------------------------------------ |
| `-m` | `--mode`   | Scan mode for directory arguments: `s`/`m`/`f`               |
|      | `--source` | `explain patch`: additional content source path (repeatable) |

### Examples

```bash
# What does this directory contain?
c4 explain id ./project/

# What changed since the last snapshot?
c4 explain diff snapshot.c4m ./project/

# What would patching do?
c4 explain patch target.c4m ./project/

# Describe a c4m file without a destination
c4 explain patch delivery.c4m
```

## `c4 paths` — Convert Between c4m and Path Lists

Bidirectional converter between c4m format and plain path lists. Detects
the input format automatically:

- **c4m input** — extracts full paths (one per line), sorted alphabetically
- **Path list input** — builds a c4m with null metadata for each path

Reads from a file argument or stdin.

A line of a path list is a name exactly: reading removes only the line
ending (`\n`, or `\r\n`), and skips a blank line; `c4 paths` refuses to
write a name holding a newline (or ending in `\r`), naming each, rc 1,
with nothing on stdout.

```bash
# c4m → paths
c4 paths project.c4m

# paths → c4m (paths relative to the tree, without a leading ./)
find . -type f | sed 's|^\./||' | c4 paths

# Pipe from another c4 command
c4 id -m s ./project/ | c4 paths
```

## `c4 intersect` — Find Common Entries

Finds entries that appear in both of two c4m files (or directories).
Output is the c4m of the new filesystem: the one holding exactly the
matched entries, as the second argument has them. A scan of a real folder
holding those files gives the same c4m. Each folder has the second
argument's mode, and a size and C4 ID derived from what the output holds.
A folder the operation makes or changes has the time of the run, one
instant for the whole output; a folder left unchanged keeps its time.

- For `path`, the first argument names each file, link or range it lists,
  and each folder it lists with nothing under it. A folder named that way
  is kept as an empty folder; to take a folder's contents, name their
  paths (`c4 paths` turns a path list into a names-only c4m).
- A folded range is matched by its own name, and kept with its ID list.
- A name the second argument lacks is not in the output; matching nothing
  gives the empty c4m.
- A folder given as one line (its C4 ID, with nothing listed under it, as
  `c4 cat ID` prints a stored description) has its listing read from the
  store where it is needed. A listing that isn't local stops the command,
  exit 1, naming it. No file's content is needed.

### Subcommands

| Subcommand                  | Match criterion                                   |
| --------------------------- | ------------------------------------------------- |
| `c4 intersect id <a> <b>`   | Content identity (same C4 ID, regardless of path) |
| `c4 intersect path <a> <b>` | Full path (same location in the tree)             |

### Flags

| Flag | Long     | Description                                    |
| ---- | -------- | ---------------------------------------------- |
| `-m` | `--mode` | Scan mode for directory arguments: `s`/`m`/`f` |

### Examples

```bash
# Find files with identical content in two directories
c4 intersect id ./dir-a/ ./dir-b/

# Find files at the same paths in two c4m snapshots
c4 intersect path monday.c4m friday.c4m

# Pipe to paths for a plain file list
c4 intersect id old.c4m new.c4m | c4 paths

# The part of a tree a path list names, as its own c4m
c4 paths FULL.c4m | grep '^shots/s010/' | c4 paths | c4 intersect path - FULL.c4m
```

## `c4 version`

```bash
$ c4 version
c4 <version> (<os>/<arch>, <go version>)
```

## Content Store

The content store holds file content addressed by C4 ID. Configure via:

1. `C4_STORE` environment variable — a path, `s3://` URI, or comma-separated list
2. `~/.c4/config` file — one or more `store = ...` lines

In both, a leading `~/` (or `~` alone) is the home folder (`~user/…` is
not expanded). In `C4_STORE`
any other relative path is relative to where the command runs. A config
file has no current folder, so each `store` line there is an absolute
path, a path under `~/`, or an `s3://` address; any other value is
refused, naming the file and the value.

Multiple stores can be configured. Writes go to the first store. Reads
check all stores in order, returning the first hit:

```bash
# Single store
C4_STORE=/data/store

# Multiple stores — local SSD for writes, S3 and NAS for reads
C4_STORE=/fast/ssd,s3://bucket/c4?region=us-west-2,/mnt/archive
```

On first use of `-s` without a configured store, the CLI offers to
create `~/.c4/store`. Where the offer can't be answered (stdin not a
terminal, as under cron), `c4 id -s` creates nothing and exits 1; set
`C4_STORE`. The same holds for data on stdin with a typed `-s`
(`echo data | c4 -s`, `echo data | c4 id -s`).

### Durability

Durability is one default behavior, not a flag. Storing content and
writing trees are crash-consistent and fast: each file or object lands
atomically (complete or absent) and one device flush at command
completion makes the whole batch durable. A power failure mid-command
may lose recently written data — but the command has not reported
success at that point, nothing it printed refers to unsynced state,
and the source still exists; re-run to heal. There is no flag to skip
or strengthen this: an ID or revert command printed by `c4` always
refers to durable state.

## Stdin Shortcut

Piping content to bare `c4` (no subcommand) outputs the C4 ID:

```bash
echo "hello" | c4
tar cf - ./dir | c4
```

With a store configured, the content is stored too. With none, the ID is
printed as always and one line on stderr says it wasn't stored
(`c4: not stored: no content store is configured; …`), exit 0. A typed
`-s` makes storing a requirement: `echo "hello" | c4 -s` with no store
refuses, exit 1, as `c4 id -s` does. `-x` identifies only, silently.

## Scan Modes

The `-m` flag controls how much work `c4 id` does:

| Flag             | Mode      | What it does                     | Cost                        |
| ---------------- | --------- | -------------------------------- | --------------------------- |
| `-m s` or `-m 1` | Structure | Names and hierarchy only         | Fast (readdir only)         |
| `-m m` or `-m 2` | Metadata  | + permissions, timestamps, sizes | Fast (stat)                 |
| `-m f` or `-m 3` | Full      | + C4 IDs                         | Expensive (read every byte) |

Default is full (`-m f`). Lower modes are useful for previewing what
a scan will cover before committing to the expensive hashing phase.

## Continue from Existing c4m

The `-c` flag takes an existing c4m file as a guide. Only entries present
in the guide are processed — everything else is skipped. This enables a
powerful scan-filter-continue workflow:

```bash
# 1. Structure scan (no hashing) — see what's there
c4 id -m s ./project/ > project.c4m

# 2. Edit the c4m — remove what you don't want
#    To remove a directory, delete the directory line AND all indented
#    lines immediately below it (its children). In c4m, depth is
#    structural — children are indented deeper than their parent.
vi project.c4m

# 3. Continue — upgrade to full IDs, only for what survived the edit
c4 id -m f -c project.c4m ./project/
```

This avoids hashing anything you filtered out. The I/O cost of step 3
is proportional to what you kept, not what exists on disk.

### Upgrading modes

Continue works across mode transitions:

```bash
# Structure → metadata (add sizes without hashing)
c4 id -m m -c structure.c4m ./project/ > metadata.c4m

# Metadata → full (add C4 IDs)
c4 id -m f -c metadata.c4m ./project/ > full.c4m
```

## Working with c4m as Text

See [c4m Unix Recipes](./c4m-unix-recipes.md) for the full cookbook —
duplicate detection, subtree extraction, size analysis, verification, and more.

A c4m file is plain text with predictable fields. After stripping leading
spaces (which encode depth), each line has:

```
<mode> <timestamp> <size> <name> [<flow> <target>] <c4id>
```

- **Mode** (field 1): `d` prefix = directory, `-` = file, `l` = symlink
- **Timestamp** (field 2): ISO 8601 UTC
- **Size** (field 3): byte count, or `-` for null
- **Name** (field 4): filename; directories always end with `/`. A name
  with a space is written with the space escaped (`my\ file.txt`), so awk
  splits it across fields: field 4 is the whole name only for names
  without spaces.
- **C4 ID** (last field): 90-char ID starting with `c4`, or `-` for null

Depth is the count of leading spaces (each level indented by 2).

### Finding entries

```bash
# Find a file by name
grep 'utils.go' project.c4m

# Find all directories (mode starts with d)
grep '^[[:space:]]*d' project.c4m

# Find all EXR files
grep '\.exr ' project.c4m

# Find files larger than 1MB (size is the 3rd whitespace-separated field)
awk '{s=$0; gsub(/^ +/,"",s); split(s,f," "); if(f[3]+0 > 1000000 && f[4] !~ /\/$/) print}' project.c4m
```

### Listing directories with full paths

List all directories with their line numbers and reconstructed full paths.
Useful for finding where a directory lives, then using the line number
to extract or remove its subtree:

```bash
awk '{
  d=0; s=$0; while(substr(s,1,1)==" "){d++;s=substr(s,2)}
  split(s,f," "); name=f[4]
  for(i in stk) if(i+0>=d) delete stk[i]
  if(name~/\/$/) {
    stk[d]=name
    path=""; for(i=0;i<d;i++) path=path stk[i]
    print NR, path name
  }
}' project.c4m
```

Output:
```
3 src/
7 src/lib/
15 assets/
22 assets/textures/
```

Pipe through grep to find a specific directory:

```bash
# Find the line number of the textures directory
... | grep textures
# 22 assets/textures/
```

### Reconstructing full paths for all entries

The name on each line is just the basename. To get full paths for every
entry (files and directories), track the directory stack using depth:

```bash
awk '{
  d=0; s=$0; while(substr(s,1,1)==" "){d++;s=substr(s,2)}
  split(s,f," "); name=f[4]
  for(i in stk) if(i+0>=d) delete stk[i]
  if(name~/\/$/) stk[d]=name
  path=""; for(i=0;i<d;i++) path=path stk[i]
  print path name
}' project.c4m
```

### Finding a directory and all its children

A directory entry is followed by its children at deeper indentation.
To extract a subtree, find the directory line and capture everything
indented deeper until you reach the same or shallower depth:

```bash
# Extract the src/ subtree (directory + all contents)
awk '{
  d=0; for(i=1;i<=length($0);i++){if(substr($0,i,1)==" ")d++;else break}
  if(!skip && $0 ~ /src\//) {skip=1; sd=d; print; next}
  if(skip) {if(d>sd){print;next}; skip=0}
}' project.c4m

# Remove the node_modules/ subtree
awk '{
  d=0; for(i=1;i<=length($0);i++){if(substr($0,i,1)==" ")d++;else break}
  if(!skip && $0 ~ /node_modules\//) {skip=1; sd=d; next}
  if(skip && d>sd) next
  skip=0; print
}' project.c4m > filtered.c4m
```

### Removing entries

Simple grep works for **individual files** by name pattern:

```bash
# Remove all .tmp files (leaf entries, no children)
grep -v '\.tmp ' project.c4m > clean.c4m
```

Any `.tmp` file inside a folder leaves that folder, and each above it,
with its old size and C4 ID. `c4 id clean.c4m > fixed.c4m` re-derives them.

**Removing directories** requires removing the directory line AND all its
children — the subsequent lines at deeper indentation, until you reach a
line at the same or shallower depth. c4m uses indentation to show nesting
(leading spaces are trimmed when computing the C4 ID, so indentation is
structural, not cosmetic).

In an editor, this is straightforward — select the directory line and all
indented lines below it, delete the block:

```bash
# Structure scan — indentation shows the tree
c4 id -m s ./project/ > project.c4m

# In your editor, the tree structure is visible:
#   file.txt
#   node_modules/
#     express/
#       index.js
#       ...
#     .package-lock.json
#   src/
#     main.go
#
# Delete the node_modules/ line and everything indented under it.
vi project.c4m

# Continue — only hash what's left
c4 id -c project.c4m ./project/
```

For scripted directory removal, count leading spaces to track depth:

```bash
# Remove node_modules/ and everything inside it
awk 'BEGIN{skip=0; sd=-1}
  /node_modules\// {skip=1; sd=0; for(i=1;i<=length($0);i++){if(substr($0,i,1)==" ")sd++;else break}; next}
  skip {d=0; for(i=1;i<=length($0);i++){if(substr($0,i,1)==" ")d++;else break}; if(d>sd){next}; skip=0}
  {print}' project.c4m > filtered.c4m
```

Cutting out an entry below the top level leaves each folder above it with
its old size and C4 ID. `c4 id filtered.c4m > fixed.c4m` re-derives them.

Or use `--exclude` at scan time, which is simpler for known patterns:

```bash
c4 id --exclude node_modules ./project/
```

### Comparing with diff

```bash
# Text diff between two c4m snapshots (line-level changes)
diff project-v1.c4m project-v2.c4m

# Semantic diff (understands c4m structure, produces a patch)
c4 diff project-v1.c4m project-v2.c4m
```

### When to exclude at scan time vs filter after

**Exclude at scan time** (`--exclude`, or scan-filter-continue) when:
- The excluded content is large (node_modules, build artifacts) — skipping
  avoids hashing gigabytes of unwanted data
- You want the c4m to never contain certain entries

**Filter after scanning** when:
- You want the full c4m as a record of everything, then derive subsets
- You're doing ad-hoc exploration ("what EXR files are in this project?")
- You're building different views from the same scan

The c4m file is the truth. Filtering it is cheap. Scanning is where the
I/O cost lives — exclude there when it matters for performance.

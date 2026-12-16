# C4 — Universal Content Identification

*Everything in Unix is a file, except for the filesystem itself. Until now.*

[![CI](https://github.com/Avalanche-io/c4/actions/workflows/ci.yml/badge.svg)](https://github.com/Avalanche-io/c4/actions/workflows/ci.yml)
[![Go Report Card](https://goreportcard.com/badge/github.com/Avalanche-io/c4)](https://goreportcard.com/report/github.com/Avalanche-io/c4)
[![Go Reference](https://pkg.go.dev/badge/github.com/Avalanche-io/c4.svg)](https://pkg.go.dev/github.com/Avalanche-io/c4)
[![Apache 2.0](https://img.shields.io/badge/license-Apache%202.0-blue.svg)](./LICENSE)

C4 is a file management system designed to simplify distributed
systems. It decouples file storage and transport from organization
and metadata by providing a standardized content-derived identifier,
and using these identifiers in place of file content in a simple,
readable, text-based filesystem format.

```bash
$ echo "hello" | c4
c45dkQrAqUiR8WzPGgn6fAGji3VAVeAE7cKVG4G53ou9dTk4Nzb9vFYEwzy9jq5ZKQKM64DMpPpVbYe2bMsZP2yYKi
```

With no content store configured, it also prints one line on stderr,
`c4: not stored: …`, saying the content wasn't stored; the ID is the same.

That 90-character string is a [SMPTE ST 2114:2017](https://ieeexplore.ieee.org/document/7971777)
identifier — an international standard built on SHA-512. Run it on
any machine, in any language, ten years from now. Same input, same ID.
Unlike a UUID, which is assigned arbitrarily and requires coordination
to be meaningful, a C4 ID is discovered from the data itself. If two
people have a file with the same ID, they have identical copies of the
same file.

C4 extends this idea to entire filesystems. `c4 id` produces a c4m
file — a plain-text description that captures the identity of every
file and directory in a tree:

```bash
$ c4 id ./project/
-rw-r--r-- 2026-03-18T22:22:57Z 13 README.md c44iCq6un9W47x7ydjJSWp4arMJ...
drwxr-xr-x 2026-03-18T22:22:57Z 200 src/ c44nbgL6nkBWsEBDCUCr4LufsjVhJt...
  -rw-r--r-- 2026-03-18T22:22:57Z 66 main.go c43Q4j81SxGkV9FhbeW23YrMTj6...
```

A c4m file is just text. Pipe it, grep it, diff it, email it. Each
line looks like `ls -l` with a content ID at the end. The format is
designed to compose with `awk`, `sort`, `grep`, and the rest of the
Unix toolkit — no special tools required, though C4 provides some
that are useful.

## Install

### Homebrew (recommended: c4, c4sh, c4git, and the farm tools)

```bash
brew install mrjoshuak/tap/c4
```


### Binary downloads

Pre-built archives for macOS, Linux, and Windows:
[c4toolkit releases](https://github.com/Avalanche-io/c4toolkit/releases)

### From source

```bash
go install github.com/Avalanche-io/c4/cmd/c4@latest
go install github.com/Avalanche-io/c4sh@latest
```

### Other languages

```bash
pip install c4py                    # Python
npm install @avalanche-io/c4        # TypeScript / JavaScript
```

See [c4toolkit](https://github.com/Avalanche-io/c4toolkit) for the
full suite and version matrix.

## Farms

The install brings `c4-farm` (and `c4-agent` on macOS and Linux), and
`c4 farm ...` runs it. Join a studio's farm from any machine with only
c4 installed, with no Docker, kubectl or cluster credentials:

```bash
c4 farm login https://farm.studio.example   # sign in once
c4 farm submit render shot010.c4m           # plan, estimate, submit
c4 farm ls                                  # the queue, in run order
c4 farm watch JOB                           # progress, deadline, slack
c4 farm get JOB ./out/                      # the output, every ID checked
```

Or make a farm on this machine, which is the one command that needs
Docker:

```bash
c4 farm up
```

`c4 <name>` runs any `c4-<name>` on PATH when no file or directory of
that name exists, the way git finds its plugins; `c4 help` lists the
tools installed. The farm itself is
[c4-operator](https://github.com/Avalanche-io/c4-operator) and its
console is c4-hud; their
READMEs take it from here.

## What can you do with it?

**Know what changed.** Snapshot a directory, come back later, compare:

```bash
c4 id ./deliverables/ > monday.c4m
# ... work happens ...
c4 diff monday.c4m ./deliverables/
```

**Build history.** Append diffs to a c4m file to create a version chain:

```bash
c4 id ./project/ > project.c4m                                  # snapshot
c4 diff project.c4m ./project/ >> project.c4m                    # append changes

c4 log project.c4m          # see what changed
c4 patch -n 1 project.c4m   # recover the original state
```

A chain grown with `c4 diff … >> FILE.c4m` on 1.0.26 or earlier ends with
a bare C4 ID, and where two or more patches were appended, one patch's
trailing ID stands on the line before the next one's opening ID. `c4 id`,
`diff`, `merge`, `paths`, `intersect` and `explain` refuse such a chain
("empty patch section"), in 1.0.26 and 1.0.27 alike; `log`, `patch`,
`split` and `cat` read it. This removes a bare C4 ID that ends the file and
the first of two on consecutive lines, and nothing else:

```bash
awk 'function bare(s) { return length(s) == 90 && s ~ /^c4[1-9A-HJ-NP-Za-km-z]+$/ }
     NR > 1 { if (!(bare(prev) && bare($0))) print prev }
     { prev = $0 }
     END { if (NR > 0 && !bare(prev)) print prev }' FILE.c4m > FILE.c4m.tmp && mv FILE.c4m.tmp FILE.c4m
```

Or run `c4 patch FILE.c4m > fixed.c4m` for one plain c4m of the final
state, without the history.

**Make a directory match a description.** Declarative — you say what
the result should be, C4 figures out how to get there:

```bash
c4 patch target.c4m ./dir/
```

Creates, moves, and removes files as needed. Nothing starts until all
required content is confirmed available. Safe to re-run after
interruption. A file it removes or overwrites is kept in the content
store first. With no store configured, a run that would leave a file's
bytes nowhere in the result changes nothing and says so, unless you
pass `--no-store`; renames, copies, swaps and renumbers lose no bytes
and go on.

**Store and retrieve content by ID:**

```bash
c4 id -s ./final/ > delivery.c4m     # identify + store
c4 cat c44iCq6un9W47...              # retrieve by ID
```

The store can be a local directory, an S3-compatible object store, or
both. Content goes in once, comes out by ID. Set `C4_STORE` to choose one
(`C4_STORE=/path/to/store`), or run `c4 id -s` once in a terminal and it
offers to create `~/.c4/store`; with neither, `-s` refuses.

**Undo what you just did:**

```bash
c4 patch -s new_state.c4m ./dir/ > changeset.c4m    # apply + preserve
c4 patch -r changeset.c4m ./dir/                     # revert
```

**Work with Unix tools.** One entry per line, fields in predictable
positions:

```bash
awk '{print $NF}' project.c4m | sort | uniq -d       # find duplicates
grep '\.exr ' project.c4m | wc -l                    # count EXR files
```

**Merge two trees.** Combine branches, deliveries, or any two c4m
files into one:

```bash
c4 merge branch-a.c4m branch-b.c4m > merged.c4m
```

On a conflict (same path, different content; for a file whose content
wasn't read, a null C4 ID, any difference in a stated field) c4 merge names
each conflicting path, exits 1 and writes nothing. Non-overlapping entries
are combined.

**Scan fast, hash later.** Structure-only scans skip content hashing.
Edit the manifest, then hash only what survived:

```bash
c4 id -m s ./project/ > scan.c4m     # names only
vi scan.c4m                           # remove what you don't want
c4 id -c scan.c4m ./project/          # hash the rest
```

## Commands

| Command | What it does |
|---------|-------------|
| `c4 id` | Identify files, directories, or c4m files |
| `c4 cat` | Retrieve/display content by C4 ID or c4m file path |
| `c4 diff` | Compare two states (c4m files or directories) |
| `c4 patch` | Apply a target state: reconcile directories, resolve chains |
| `c4 merge` | Combine two or more trees |
| `c4 log` | Show patch history |
| `c4 split` | Split a patch chain |
| `c4 explain` | Human-readable narration of what a command would do |
| `c4 paths` | Convert between c4m format and plain path lists |
| `c4 intersect` | Find common entries between two c4m files |

`c4 id`, `diff`, `patch`, `merge` and `intersect` take a directory
wherever they take a c4m file; `log`, `split`, `paths` and `cat` read
c4m files. `c4 <path>` is a shortcut for `c4 id -s` (identify and store).
`echo "data" | c4` produces a bare ID from stdin and stores it when a
store is configured; with none, it says so on stderr and stores nothing.

## The c4m format

A c4m file is a complete filesystem description in plain text. Each
line has permissions, timestamp, size, name, and C4 ID. Readable,
editable, diffable, composable.

A 10,000-entry c4m file is about 1.4 MB. It describes the identity
of every file in the tree regardless of how large those files are.
The description is the lightweight handle; the content is the heavy
thing it refers to.

- [User Guide](./c4m/README.md)
- [Specification](./c4m/SPECIFICATION.md)
- [Unix Recipes](./docs/c4m-unix-recipes.md)

## Go library

```go
import "github.com/Avalanche-io/c4"

id := c4.Identify(strings.NewReader("hello"))
fmt.Println(id)
// c447Fm3BJZQ62765jMZJH4m28hrDM7Szbj9CUmj4F4gnvyDYXYz4WfnK2nYRhFvRgYEectEXYBYWLDpLo6XGNAfKdt
```

C4 IDs are 90-character base58 strings — SHA-512 with a `c4` prefix.
URL-safe, filename-safe, double-click selectable.

Zero external dependencies. Go 1.16+.

## Links

- [C4 Framework Universal Asset ID](https://youtu.be/ZHQY0WYmGYU) (video)
- [C4 ID Whitepaper](./docs/c4id-whitepaper.md)
- [CLI Reference](./docs/cli-reference.md)
- [Getting Started](./docs/getting-started.md)
- [What a folder's time and size mean](./docs/folder-time-and-size.md)
- [FAQ](./docs/faq.md) — design decisions (SHA-512 permanence, c4m format, store scaling)

## The C4 toolkit

C4 is part of a cross-language ecosystem. Every tool reads and writes
the same c4m format and produces identical C4 IDs:

| Tool | Language | What it does |
|------|----------|-------------|
| **[c4](https://github.com/Avalanche-io/c4)** | Go | CLI — identify, diff, patch, merge |
| **[c4sh](https://github.com/Avalanche-io/c4sh)** | Go | Shell — cd into c4m files, browse, copy |
| **[c4py](https://github.com/Avalanche-io/c4py)** | Python | Library — scan, diff, verify, store |
| **[c4git](https://github.com/Avalanche-io/c4git)** | Go | Git filter — version large files |
| **[c4ts](https://github.com/Avalanche-io/c4ts)** | TypeScript | Browser + Node.js — zero dependencies |
| **[c4-swift](https://github.com/Avalanche-io/c4-swift)** | Swift | Apple platforms — Sendable, Codable |
| **[libc4](https://github.com/Avalanche-io/libc4)** | C | Embed in any application |

See [c4toolkit](https://github.com/Avalanche-io/c4toolkit) for the
full suite, install options, and version matrix.

## License

Apache 2.0

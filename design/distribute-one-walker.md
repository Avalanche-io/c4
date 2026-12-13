# One walker: Distribute takes its tree from the scanner

Status: approved and implemented in `reconcile/distribute.go`
(2026-12-13). The measurement below is what decided it.

## The question

`reconcile.Distribute` walks a source folder with its own walker
(`filepath.Walk`, one goroutine). It hashes each file, writes it to every
target, and builds a manifest. `scan.Dir` is the walker everything else
uses: `c4 id`, `c4 patch SRC/ DEST/`, and c4sh's single-destination
capture. The two walkers disagree about what a tree holds:

| Entry | `scan.Dir` (full mode) | `Distribute` |
| --- | --- | --- |
| a link | recorded: mode, target, C4 ID | dropped |
| a named pipe, socket or device | null entry, reported ("partial: … (unreadable)") | dropped |
| an unreadable file | null entry, reported | dropped |
| an unlistable folder | the scan fails, naming it | dropped, with its own line |
| a file changed during the walk | re-observed after the walk (`internal/racy`) | the first read is final |
| `C4_EXCLUDE_FILE` | honoured | ignored |
| folder size and C4 ID | derived | size -1, C4 ID null; the one caller re-derives them |

Making Distribute report what it skips would still leave it not carrying
those entries. Giving it "the link rules the scanner uses" would write a
second copy of one idea.

**So the first question is subtraction:** can Distribute take its tree
from the scanner (the same walk, links, nulls and refusals, so its c4m
equals `c4 id`'s by construction) and only fan content out to targets?

## The cost that might justify a second walk

Distribute reads each file once, hashing and copying in one pass.
Scan-then-copy reads each file twice: the scan reads and hashes it, and
the copy reads it again. The measurement:
- **A:** `Distribute(src, ToDir(dst))`.
- **B:** `scan.Dir(src, ModeFull)`, then each file copied with
  `store.NewDurableWriter`, the writer Distribute uses, which syncs each file.

Each run starts from a freshly written tree that isn't in the page cache:
files are written with `F_NOCACHE` and synced, so the first read of each
goes to the disk. The order was A, B, B, A, in rounds.

Machine: 16 cores, 128 GiB, APFS on SSD, with a load of 5 to 9 from other
test runs going on at the same time.

**2.0 GiB in 4096 files of 0.25 to 0.75 MiB, two rounds:**

| Run | A, one walk | B, two walks (of which the scan) |
| --- | --- | --- |
| 1 | 75.5 s | 33.3 s (1.2 s) |
| 2 | | 88.6 s (1.5 s) |
| 3 | 73.2 s | |
| 4 | 47.6 s | 50.9 s (0.7 s) |
| 5 | | 40.5 s (4.9 s) |
| 6 | 39.1 s | |

Both are dominated by the per-file full sync (4096 syncs). The spread
within each method (39 to 76 s; 33 to 89 s) is larger than any difference
between them.

**2.1 GiB in 64 files of 16 to 48 MiB, three rounds** (sync matters little;
reading dominates, the worst case for two reads):

| | A, one walk | B, two walks |
| --- | --- | --- |
| runs | 23.5, 54.5, 3.2, 3.0, 20.0, 5.4 s | 3.1, 10.0, 2.3, 2.2, 2.2, 2.1 s |
| median | 12.7 s | 2.25 s |
| best | 3.0 s | 2.1 s |

Reading the same tree once: uncached 1.2 s (1.8 GB/s), warm 0.77 s.

**What the numbers say:**
- **The second read comes from the page cache.** The scan has just read
  the file, so B's copy reads memory unless the tree exceeds free RAM.
  Measured, a warm read of 2 GiB is 0.77 s.
- **The scan is fast because it is parallel.** It hashes 2 GiB from an
  uncached disk in 0.5 to 0.9 s. Distribute reads and hashes one file at
  a time.
- **So the second walk costs nothing measurable:** B is never slower than
  A by more than the noise, and with large files it is faster. For a tree
  larger than memory, the second read would come from disk, at about
  1.2 s per 2 GiB here: still small next to writing and syncing the copies.

The measurement doesn't justify a second walker.

## Proposal: delete Distribute's walk

Distribute becomes a fan-out over a scan:

1. **The tree** comes from `scan.Dir(src, scan.WithMode(scan.ModeFull),
   …)`, with the caller's scan options passed through. Links, nulls,
   refusals, racy re-observation, exclusions and folder values are the
   scanner's, so the result's manifest equals `c4 id SRC`'s.
2. **The content:** for each file the scan recorded with a C4 ID, the
   bytes go to every target, hashed as they are read. If they don't hash
   to the scan's C4 ID (the file changed after the scan), that file is an
   error in every target, under the same rule `c4 patch SRC/ DEST/` applies
   ("couldn't be stored as scanned"). Nothing is written under a C4 ID it
   doesn't have.
3. **A link** is made in each folder target as the scan recorded it, and
   a link to a file gives store targets the bytes it opens to, as
   `c4 id -s` stores them.
4. **A refusal** returns before any target is touched, since the scan
   finishes before the fan-out starts: a folder the scan couldn't list,
   and any entry it recorded with a null C4 ID because it couldn't read
   it (an unreadable file, a named pipe). This is the rule
   `c4 patch SRC/ DEST/` follows.

**What is deleted:**
- Distribute's `filepath.Walk`, its own entry building and its manifest.
  (Corrected 2026-12-13: an earlier version of this note said that was
  "most of `reconcile/distribute.go`'s 288 lines". Built, the file is 336
  lines. The second walker and the second manifest builder are gone, but
  carrying links, checking each copy's hash and refusing what the scan
  couldn't take, with their comments, add more lines than the walk took
  away. What is removed is a concept, not lines.)
- c4sh's re-derivation of Distribute's folder values (`rederiveDirs` in
  `cpMultiDest`), since the scan's are already right;
- the disagreement table above.

**What stays:**
- the fan-out (one read feeding several writers, and the store targets);
- the folder mode and time post-pass on folder targets.

**What the change itself adds:**
- a check of each copied file's hash against the scan's C4 ID;
- link creation in folder targets.

## If the second read had cost a lot

The alternative would keep one walker and give the scanner a per-file
content hook: an option through which the scanner hands each file's bytes,
as it hashes them, to a writer the caller supplies. Today the scanner
hashes with `identify.Reader(file)` (`scan/generator.go`), and
`WithEntryStream` fires after hashing with no bytes. A hook would mean:
- a new option, and so a new concept;
- writers called from the scanner's parallel workers;
- a racy file's re-observation reading it again anyway.

The measurement says it isn't needed. It is recorded here so the choice
can be revisited if a caller with trees larger than memory appears.

## Callers and compatibility

- **Non-test callers:** c4sh's `cpMultiDest` is the only one in the suite.
  Core calls Distribute from `reconcile/*_test.go` only. The operator,
  c4git and the ports don't call it.
- **The signature can stay:** `Distribute(src, targets...)
  (*DistributeResult, error)`.
- **The result's manifest changes:** it gains links, null entries and real
  folder values, exactly what the scan gives. That is the point. c4sh's
  multi-destination c4m then equals its single-destination c4m and
  `c4 id`'s.
- **c4sh needs a pin move** to get it; that is the maintainer's.

## Decided

1. **No scan options.** Distribute scans with the defaults, so
   `C4_EXCLUDE_FILE` is honoured as `c4 id` honours it. Folding (`-S`) is
   a user's choice that no capture makes for them.
2. **A link whose target is outside the tree** is made as recorded, as
   `c4 patch` makes it.
3. **No re-measure.** The conclusion rests on the page cache and the
   scanner's parallelism.

# `c4 id FILE.c4m` does the tree walk (release line, rebuilt 2026-12-11)

## What was asked

The maintainer, 2026-11-03: "Isn't there a way to use the cli to get a hand
edited c4m file to be canonical? Like a gofmt inspired tool?", then "Yes
unless [a reviewer] comes up with an issue we should have the normalizer do
the tree walk fixes as well."

## What the line did (measured on 06f5f8f and 9b11f40)

`c4 id FILE.c4m` decoded and re-encoded, so it fixed form only. A folder
with a null size or C4 ID, or a stale size or C4 ID, built through the c4m
package from a real scan, came out exactly as it went in.

## The rule

The specification on this line, as amended on 2026-11-24 (no folder time
from contents), states it; this note doesn't restate it:
`c4m/SPECIFICATION.md`, "Computing Directory C4 IDs", "Directory Sizes"
(with "Nil-Infectious Propagation") and "Directory Timestamps".

## The change

- **One derivation.** `rederiveDirectory` (`cmd/c4/derive.go`) re-derives a
  folder from its listed children: PropagateMetadata over its subtree for
  the size, and `directoryRecord` for the C4 ID of its one-level listing.
  It is the store pass's existing derivation, moved out of `rederiveAbove`,
  which now calls it. It never touches a folder's time: since the library
  stopped filling a null folder time from its contents (9b11f40),
  PropagateMetadata touches sizes only. Nothing new is exported from the
  c4m package.
  *Moved 2026-12-11, unchanged:* `rederiveDirectory`, `directorySpans` and
  `directoryRecord` are now `Rederive`, `Spans` and `Record` in
  `internal/listings`, so that the listing expander's destination match uses
  the same derivation (#231). The store pass and the normaliser call them
  there; `cmd/c4/derive.go` is gone.
- **The tree walk** (`normaliseManifest`, `cmd/c4/id_normalize.go`) runs it
  on every folder whose children are listed, deepest first:
  - a null size or C4 ID the children determine is filled;
  - a stale size or C4 ID is corrected;
  - a stated size the children can't support (a child's size is null) is
    re-derived to null;
  - a folder's time is left as written, a stated one kept and a null one
    null;
  - a folder listed without children keeps its stated values.
- **Each stated value replaced is named on stderr** (`normalized: FILE: PATH:
  field OLD -> NEW`). Stdout stays the c4m. Filled nulls aren't narrated.
- **Checking a file is a pipe,** not a flag: `c4 id F.c4m | cmp -s - F.c4m`
  exits 0 when the file is already normalised, and
  `c4 id F.c4m | diff F.c4m -` shows what would change. The output is the
  canonical form, so a file written in the pretty (`-e`) form differs.

## The rulings it follows

Each was a question-dialog answer, and each time the maintainer picked the
option the asker had marked "(Recommended)":
- 2026-11-03: a stated size whose listed children have null sizes is
  re-derived to null and reported ("Re-derive to null (Recommended)"); in
  the same dialog, "No -w (Recommended)", so the normaliser never rewrites
  a file.
- 2026-11-04: a stated folder time is the folder's own ("A: own mtime
  (Recommended)").

And in his own words, 2026-11-24: "the mod time should NEVER be based on
contents, that has bad side effects."

## The one edge still open

A folder over a child with a null C4 ID keeps its stated C4 ID, as
`c4 id FILE.c4m` always has; the derivation would compute the ID of the
listing as written. Its size still follows "Directory Sizes". The
maintainer was asked on 2026-11-16 whether such a folder should have an ID
or a null; until he answers, this stays as 9b11f40 has it, pinned by a test.

## What the rebuild removed

The first build (06f5f8f) ran before the library stopped filling a null
folder time. It restored each null folder time inside the walk, through a
`folderTimes` parameter, and kept a second size computation over the
restored listing; the store pass kept the released fill, pinned by a test.
On 9b11f40 there is no fill to undo. The parameter, the restore and the
second size computation are gone, and the store-pass test now pins that a
null folder time stays null.

Two more things came out before it landed:
- **`-l` and `-d`.** `-d` diffed with a table the size of both files' line
  counts multiplied: measured at 46 MB of peak memory for a 2,001-line
  c4m, 143 MB at 4,001 and 524 MB at 8,001, four times per doubling, so
  tens of gigabytes for a c4m of ordinary size. It also re-made `diff`.
  The pipes above do both jobs with the tools people already have.
  Whether `-l` alone is wanted is a question for the maintainer.
- **The timestamp line of the stderr report.** Nothing in the walk can
  change a folder's time (PropagateMetadata no longer touches one), so it
  reported something that cannot happen.

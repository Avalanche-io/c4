# Changelog

## v1.0.29

### ⚠ `c4 id` left out paths given with a folder

In every release through 1.0.28, `c4 id notes.txt project/` printed
`project/` alone, exit 0, with nothing said about `notes.txt`; so did
`c4 id *` where one of the names was a folder or a c4m file, and
`c4 id a/ b/`. With `-s`, a path named after the folder wasn't stored. It now
names the folder or c4m file and exits 1, with nothing read or stored:
describe it on its own.

Files can still be given together (`c4 id *.exr`). Two with one name
(`c4 id a/x b/x`) are refused too; one of them used to be left out.

### A refused patch names the same folder on every run

A patch with more than one wrong folder line was refused naming any one of
them, a different one from run to run (1.0.28, the first release to refuse
it). It now names the first in the tree.

### `c4 id -S FILE.c4m` folds sequences

Through 1.0.28 it took `-S`, ignored it and printed every frame, exit 0. It
now prints what `c4 id -S` prints for the folder the c4m describes. A folder
the c4m gives as one line is read from the store; if its listing isn't
local, the command says so and exits 1.

Files named one by one (`c4 id -S f.*.exr`) are still listed as given. A line
on stderr now says so; the output and exit code are as before.

### ⚠ `c4 intersect` missed the files of a folder given as one line

**Local work needs nothing new.** `c4 id -s` stores every folder's listing,
and these commands now read the ones they need and say nothing. The exception
is a store filled by 1.0.9 or earlier: run `c4 id -s` on the folder again,
and use the c4m it prints. Before 1.0.9 a store kept no listings, and 1.0.10
changed how a folder's size is counted, and so its C4 ID.

A c4m can hold a folder as one line, with its C4 ID and nothing listed under
it, as `c4 cat ID` prints a stored description. In every release through
1.0.28, exit 0 and with nothing said:

- `c4 intersect id` matched none of the files in such a folder;
- `c4 intersect path` didn't find a file named inside one, and gave one in
  its first argument as an empty folder;
- `c4 explain diff` of two trees that differed only inside such a folder
  said "No differences.";
- `c4 explain` and `c4 log` left its files out of their counts, so
  `c4 explain patch` could say 1 file where `c4 patch` made 5.

Each now gives what it gives for the whole description. `c4 explain patch`
also names the store in use; it always printed `~/.c4/store`. `c4 explain
diff` lists files by path; their order used to change from run to run.

### ⚠ `FilterByPath` and `FilterByPrefix` answered for a folder they couldn't see into

If you call these from Go with a c4m that holds a folder as one line:
through 1.0.28 `FilterByPrefix("sub/")` gave `sub/` as an empty folder, and a
match inside such a folder was left out, with nothing said. Now a one-line
folder that is wholly selected keeps its line, and one that may hold a match
makes the call panic with an error wrapping `ErrUnresolvedBase` that names
the folder. `FilterByPath` matches bare names, which can be in any folder, so
it refuses any c4m with a one-line folder. Make the c4m whole first:
`c4 cat -r ID`. No `c4` command uses these functions.

### `MoveEntry` didn't move an entry from one folder to another

If you call these from Go (no `c4` command does):

- **`Manifest.MoveEntry`** changed an entry's depth and left it where it was
  in the c4m. An entry moved from one folder to another stayed in the first,
  or went into whichever folder came before it, with nothing said. It now
  goes where it is sent, with everything under it. Moved onto a name the
  folder already has, it used to vanish; that now panics and changes nothing.
  To replace what is there, remove it first, then move.
- **`Manifest.RemoveEntry`** of a folder removed its line alone, and what it
  held was read as another folder's. It now removes that too.
- **A folder either one empties** is stated as an empty folder. It kept its
  C4 ID with nothing listed, which reads as the whole folder on one line.
- **A folder given as one line** can't be added to or read from: `MoveEntry`
  into one panics, and `ExtractSubtree` of one returns an error, both wrapping
  `ErrUnresolvedBase` and naming it.

All of it through 1.0.28. The sizes and C4 IDs of folders these functions
change are still yours to derive again, as the docs now say.

### `c4m.Merge` with a base left an emptied folder looking full

If you call `c4m.Merge` with a base: where the two sides between them removed
everything in a folder, the result had the folder's old size and C4 ID with
nothing listed under it. That is how a c4m gives a folder as one line, so the
files both sides had removed were in it again. It is now an empty folder.
Through 1.0.28; `c4 merge` uses no base and never did this.

### What isn't local yet is said in the same words everywhere

A c4m that came from elsewhere can arrive ahead of what it names, in two
ways that used to read alike. If a folder's **listing** isn't here, the
description is not complete here. If only file **content** isn't here, the
description is complete, and only making the files needs the bytes: `c4 id`,
`diff`, `merge` and `intersect` never do. A store that can't be read is a
third thing, an error. `c4 explain` of a c4m now begins by saying which:

```
tree.c4m is complete here: 5 files in 2 folders. All content is local.
tree.c4m is complete here: 5 files in 2 folders. The content of 5 files is not local.
tree.c4m is not complete here: 1 of 2 folder listings is not local. 4 files listed so far; the content of 3 is not local.
```

**If a script matches these messages, change it.** They are on stderr, and
exit codes are as they were.

| Command                      | 1.0.28                                                                         | now                                             |
| ---------------------------- | ------------------------------------------------------------------------------ | ----------------------------------------------- |
| `c4 patch`, a listing        | `Missing content for 1 entries:` and `the listing of sub/ (c4…): not in store` | `sub/: listing not local: c4…`                  |
| `c4 patch`, content          | `Missing content for 1 entries:` and `c4…`                                     | `sub/b: content not local: c4…`                 |
| `c4 patch`, a range's frames | `Missing content for 1 entries:` and `the ID list of f.[1-3].exr (c4…)`        | `f.[1-3].exr: listing not local: c4…`           |
| `c4 cat ID`                  | `Error: content not found for c4…`                                             | `Error: not local: c4…`                         |
| `c4 cat -r`                  | `partial: sub/ listing c4… not in store`                                       | `partial: sub/: listing not local: c4…`         |
| `c4 patch -r`, `c4 diff -r`  | `Error: … manifest c4… not found in store`                                     | `Error: … is not local: c4…`                    |
| `c4 explain patch` (stdout)  | `Store: … (all content available)`, `Missing: 1 file …`                        | the first line above, and `Not local: 1 file …` |

"Not local" is said only of something the store reports it doesn't have.

### ⚠ `c4 merge` left out the files of a folder given as one line

**Local work needs nothing new.** `c4 id -s` stores every folder's listing,
and `c4 merge` now reads the ones it needs and says nothing. A store filled
by 1.0.9 or earlier is the exception, as said under `c4 intersect` above.

A c4m can hold a folder as one line, with its C4 ID and nothing listed under
it. `c4 cat ID` prints a stored description that way, one object at a time.
In every release through 1.0.28, `c4 merge` took such a folder for an empty
one: every file in it was missing from the merged c4m, exit 0, with nothing
said, and `c4 patch` of the result onto a folder removed those files. **If
you have merged a c4m that `c4 cat ID` printed, check the result.** A
description from `c4 id`, or from `c4 cat` of the ID that `c4 id -s` reports
as `stored:`, lists every folder and was merged correctly.

Now the listing is read from the store wherever the two sides' folders
differ. A folder both sides have by one C4 ID stays as it is. No file's
content is needed.

A c4m that came from elsewhere may be ahead of its listings. `c4 merge` then
stops, exit 1, with nothing on stdout, and says which are not here yet.
`c4 diff`, which already stopped there, says it in the same words:

|                            | 1.0.28 (`c4 diff`)                                                                                                   | now (`c4 diff`, `c4 merge`)                                                                                                                                    |
| -------------------------- | -------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| not in the store           | `c4 diff: the folder sub/ (C4 ID c4…) is carried by reference and its listing is needed to compare it: not in store` | `sub/: listing not local: c4…`                                                                                                                                 |
| no store                   | `…: no store configured`                                                                                             | `sub/: listing not local (no store configured): c4…`                                                                                                           |
| a store that can't be read | `…: can't read it from the store: …`                                                                                 | `sub/: can't read its listing from the store: c4…: …`                                                                                                          |
| last line                  | `Error: 1 folder listing(s) needed for the diff couldn't be read; …`                                                 | `Error: a description given is not complete here: 1 folder listing is not local. Nothing was done.`, or `Error: the store couldn't be read. Nothing was done.` |

With an older `c4`, merge what `c4 cat -r ID` prints in place of what
`c4 cat ID` prints: it lists everything in the folder. It does so from 1.0.9
for a folder's C4 ID, and from 1.0.14 for the C4 ID of the whole stored tree.

If you call `c4m.Merge`: it reads no store, so where its answer depends on
what such a folder holds it returns an error wrapping `ErrUnresolvedBase`,
naming the folder, where it used to return a result without those files.

### Copying an empty folder makes the folder

Through 1.0.28, `c4 patch EMPTY/ new/` and `c4 patch empty.c4m new/` printed
"Reconciled new/:", exit 0, and made no `new/`. The destination was made only
as the parent of something written into it. `reconcile.Apply` and
`reconcile.Distribute` did the same, and so did `c4sh cp EMPTY/ x.c4m: new/`,
which calls Distribute.

Now the destination folder exists after the run, with any missing parents,
whatever the description holds. It is made as it always was for a folder with
contents: at the platform's default mode, with the time of the run, since a
c4m describes what is in a folder and not the folder itself. A destination
that already exists is left as it is, and a dry run makes nothing.

If you call `reconcile.Distribute`: a folder target that can't be made now
carries that one error in its `TargetResult.Errors`, and nothing is copied
to it. It used to carry the same failure once for every file and folder in
the source. Your other targets are copied as before.

### `c4 merge` keeps the time of a folder unchanged from any input

A folder that comes through a merge exactly as one input has it is
unchanged, and keeps that input's time. Through 1.0.28 that held only for
the first input. Where both inputs had a folder and the second held more in
it, the result was the second's folder with the time of the merge in place
of its own, so `c4 merge A B` and `c4 merge B A` gave two C4 IDs, and so did
the same merge run twice. No file was affected. Now, when B holds everything
A does, `c4 merge A B` and `c4 merge B A` both give B's description. A folder
that matches neither input still takes the time of the merge.

### `c4 merge` of three or more inputs gives every changed folder one time

A folder a merge changes takes the time of the merge. Through 1.0.28,
`c4 merge A B C` read the clock once for A with B and again for C, so its
result could hold two times a second apart. It now reads the clock once for
the run.

## v1.0.28

### ⚠ `c4 diff -s` and `c4 patch -s` with no store refuse; `c4 patch` says when nothing was stored

**If you type `-s` and no store is configured, the command now stops,
exit 1, where 1.0.27 exited 0 having stored nothing.** `c4 diff -s D/ E/`,
`c4 patch -s D/`, `c4 patch -s D/ OUT.c4m` and `c4 patch -s SRC/ DEST/`
refuse as `c4 id -s` always has, with its line ("Error: -s needs a content
store and none is configured: …"), nothing on stdout and nothing written or
changed. Measured on v1.0.27 with a fresh home and stdin at `/dev/null`:
each printed only "Create …/.c4/store? [Y/n]", which nobody could answer
there, and exited 0 with nothing stored; `c4 patch -s D/ OUT.c4m` wrote
OUT.c4m, and `c4 patch -s SRC/ DEST/` removed a file DEST held and SRC
lacked, its bytes kept nowhere. On a terminal the three commands ask the
question `c4 id -s` asks: Enter creates the store and the run stores into
it; `n` refuses.

The forms that store by default (`c4 patch D/`, `c4 patch D/ OUT.c4m`,
`c4 patch SRC/ DEST/`) keep their output and exit code with no store, and
now say once, when they have done their work, "c4: not stored: no content
store is configured; set C4_STORE or run c4 id -s in a terminal", the line
bare `echo data | c4` writes. On v1.0.27 the first two said nothing about
it; for `SRC/ DEST/` the line takes the place of "Warning: no content store
configured — prior state not stored". A run that is refused writes no such
line: `c4 patch SRC/ DEST/` that would leave a file's bytes nowhere is
refused before anything changes, naming the files, and says only that.
`--no-store` says nothing. With a store configured nothing changes.

### `c4 id`, `diff`, `merge`, `intersect` and `explain` read a fragment whole

A fragment (a c4m that opens with a bare C4 ID, as `c4 diff A.c4m B/`
writes it) is now read by these five commands as `c4 patch`, `log`,
`split` and `cat` read it: its base from the configured store, resolved
with every section, and then every folder the result carries by reference
from its listing, so each command answers for the tree the fragment
describes. Measured with A holding `one.txt`, `sub/s.txt`, `sub/deep/d.txt`
and `other/x.txt`, B changing `one.txt` and adding `sub/new.txt`, d1
`c4 diff A.c4m B/` and A stored: `c4 id d1.c4m`, `c4 diff d1.c4m B/`,
`c4 diff A.c4m d1.c4m`, `c4 merge d1.c4m C.c4m`, `c4 intersect path P.c4m
d1.c4m` and `c4 explain id d1.c4m` each print exactly what the same
command prints for B's own full description. On v1.0.27 each refused
("unresolved external base …"), stored or not. A base, or a folder's
listing, the store lacks or can't read is refused, naming its C4 ID (and
the folder), exit 1, nothing on stdout; with no store configured, "no
content source to read it from". A c4m that names no base is read as
before, and opens no store.

### ⚠ A C4 ID is parsed strictly: anything else is refused

Parsing is strict, by the maintainer's ruling of 2026-12-16: a C4 ID is
exactly 90 characters, `c4`, then 88 base-58 digits, left-padded with
`1`, naming a number below 2^512 (the 64-byte digest); anything else is
not a C4 ID. SMPTE ST 2114 gives the range from 2^512 up no meaning, so
a text in it is refused, never read as some other ID and never ignored.
`c4.Parse` now
checks the text in that order (its length, its prefix, the first byte
outside the alphabet, by its 0-based position, then its range, by comparing
its digits with the largest C4 ID's) before decoding it, refuses anything
else with an error naming the fault, and returns the zero ID.

Measured on v1.0.27 with the shared parse vector (`testdata/id-parse-vector`,
117 cases, the same file in core and every port): of its 74 texts that are
not C4 IDs, `Parse` took 19 as C4 IDs. Any first two characters were
accepted (`C4…`, `c5…`, `xx…` parsed to the C4 ID with `c4` in their
place), and 88 digits naming 2^512 or more kept their 64 high bytes, another
C4 ID: `c4` followed by 88 `z` read as `c41E9A4dFV…`. So `c4 id F.c4m`,
with that text as an entry's C4 ID, exited 0 writing the other C4 ID, and
`c4 cat` and `c4 patch -r` looked the other C4 ID up. Each is now refused:
in an entry's C4 ID field, a bare line (a base or a checkpoint), an inline
ID list, a range's stored list, `c4 cat ID` and `c4 patch -r ID`, naming the
range. Every place core reads C4 ID text now reads it with `c4.Parse`; the
pattern matches that stood in for it (for an inline ID list, a range's
stored list, a range's list in `c4 id -s`, and `c4 diff`'s test for a
patch file's first line) are gone.

### ⚠ `c4 diff` with a one-level description reads each folder it compares

A one-level description (what `c4 cat ID` prints for a stored description:
every folder carried by reference, its line and C4 ID with nothing listed
under it) given to `c4 diff` had each such folder taken for empty. Measured
on v1.0.27, with A holding `one.txt`, `sub/s.txt`, `sub/deep/d.txt` and
`other/x.txt`, B changing `one.txt` and adding `sub/new.txt`, and A1 and B1
their one-level descriptions: `c4 diff A1.c4m B/`, `A1.c4m B.c4m`,
`A.c4m B1.c4m` and `A1.c4m B1.c4m` each exited 0 with a patch other than
`c4 diff A.c4m B.c4m`'s (9, 9, 7 and 3 lines against its 4), naming every
file of the other side's `sub/`, and even `other/`, which did not change,
as added or removed. Applying such a patch is refused since the fix to
patches over a stored base, but the patch itself was wrong.

Now, where both sides hold a folder with two C4 IDs and one side carries
it by reference, `c4 diff` reads its listing from the store by its C4 ID,
checked against it, and then the same for the folders in it as deep as the
sides differ; each of the four commands above prints exactly
`c4 diff A.c4m B.c4m`'s patch. A folder both sides carry with one C4 ID is
the same folder, and nothing is read for it. A listing the store lacks or
can't read, or with no store configured, refuses the diff, naming each
folder and its C4 ID, exit 1, nothing on stdout. In the library,
`c4m.PatchDiff` and `c4m.Diff` compare such a folder by its C4 ID the same
way and refuse two C4 IDs with an error wrapping `c4m.ErrUnresolvedBase`
that names the folder (`PatchDiff` panics with it, as it has no error to
return).

### ⚠ A c4m with a base is a fragment: made whole, or refused

A c4m that opens with a bare C4 ID is a fragment: the section after the
base that ID names, as `c4 diff A.c4m B/` writes it. By the maintainer's
ruling of 2026-12-16, now in the specification ("First-Line Bare C4 ID
(External Base Reference)"), a fragment describes no tree by itself: it
is made whole, its base chain constructed in full, before anything applies
it or reads it as a tree, and one whose base chain can't be constructed is
refused, naming what is missing. Every `c4` command and every
library function that reads a c4m as a tree now constructs a fragment's
base (from the store, as `c4 patch`, `log`, `split` and `cat -e`/`-r`
already did) or refuses it, naming the base. Measured on v1.0.27, with A
holding `one.txt`, `two.txt` and `sub/s.txt`, B changing `one.txt` and
adding `sub/new.txt`, and d1 the output of `c4 diff A.c4m B/`:
- **A folder whose C4 ID named a stored fragment was built from the
  fragment's own entries.** A description holding `keep.txt` and a folder
  `odd/` carried by reference with d1's byte ID: `c4 patch desc.c4m OUT/`
  exited 0, "5 created", `odd/` holding `one.txt` and `sub/new.txt`, its
  base never built; `c4 cat -r` listed them as `odd/`'s contents, rc 0;
  `reconcile.Plan` and Apply built them. A listing is now checked by one
  definition for the listing expander and the chain resolver alike: its
  bytes hash to the folder's C4 ID and every line is an entry at the top
  level. A fragment is refused before anything is planned or printed:
  "the folder odd/ (C4 ID …) is a patch over a base, not a listing";
  `c4 patch`, `patch --dry-run` and `cat -r` exit 1 with it, the
  destination untouched.
- **`c4 paths d1.c4m` (and from stdin) printed the section's three names**
  (`one.txt`, `sub/`, `sub/new.txt`), rc 0; B has five. It now constructs
  the base from the store and prints the whole tree's paths, or refuses,
  naming the base, with nothing on stdout. A c4m with CR line endings,
  fragment or whole, which `c4 paths` alone read (its lines leniently,
  as a path list's), is now refused as every reader refuses it: "line 1:
  CR (0x0D) not allowed — c4m requires LF-only line endings". A CRLF path
  list still reads as its LF form.
- **The library took a fragment for a tree.** `c4m.Marshal`, `Encode`,
  `MarshalPretty`, `Format` and `FormatPretty` dropped the base line, so
  the section read back as a whole c4m; they now write it first, and a
  fragment round-trips. `ComputeC4ID` gave the section's C4 ID;
  `Validate`, `Validator.ValidateManifest` and `ValidateFile` passed it;
  `Diff`, `PatchDiff`, `Merge`, the filters, `DetectSequences`, the
  subtree and sequence functions, `ResolvePatchChain` of its sections,
  `ManifestCache.Get` and `Resolver.Resolve` answered for the section as
  the tree; `ApplyPatch(X, d1)` applied it to any X; and a scan of a real
  folder at state A guided by d1 (`scan.Dir(DIR, scan.WithGuide(d1))`)
  left out `two.txt` and `sub/s.txt` silently. Each now refuses a
  fragment with an error wrapping `c4m.ErrUnresolvedBase` naming the base;
  the validators say it is a fragment; `ApplyPatch` applies one only to
  the state its base names, refusing any other with `ErrPatchIDMismatch`.
  The decoder, the encoder, `Manifest.Base`, the functions that construct
  the base (`DecodeResolved`, `ResolveBase`, `ResolveBaseID`) and those
  that navigate or edit the section's own lines take one as before.

**Your code:** where a signature has no error to return, the function
panics on a fragment with that same error, as `ApplyPatch` already panics
on a malformed manifest: `ComputeC4ID`, `Canonical`, `GetEntry`,
`PathList`, `FilterByPath`, `FilterByPrefix`, `PatchDiff`, `ApplyPatch`,
`ResolvePatchChain`, `DetectSequences` (function and method),
`reconcile.ExpandRanges` and `reconcile.NewDirSource`. Resolve a fragment
with `c4m.DecodeResolved` before handing it to any of them. A changeset
decoded and encoded now keeps its first line (the shared changeset
vector's README says so). The `c4` CLI turns any such panic into exit 1
with the message.

**Added after the release (2026-12-17), a case these notes missed:
`c4m.ApplyPatch` on a one-level base panics where 1.0.27 dropped a
folder's other children.** Given a base whose folders are carried by
reference (each its line and C4 ID with nothing listed under it, as
`c4 cat ID` prints a stored description) and a patch that changes
something under one of them, `ApplyPatch` through 1.0.27 took the patch's
entries for the folder's whole content: with `sub/` holding `s.txt` and a
patch adding `sub/new.txt`, it returned `sub/` holding only `new.txt`,
`s.txt` silently gone. From 1.0.28 it has no listing to read, so it
panics with an error wrapping `c4m.ErrUnresolvedBase` that names the
folder and its C4 ID. **Your code:** resolve the base with its listings
from a store before applying (`c4m.DecodeResolved`, `c4m.ResolveBase`),
or build it from a description that lists every folder's children.
(Measured with a program calling the library on v1.0.27 and v1.0.28.)

### ⚠ A store path in the config file: `~/` is the home folder, and a relative path is refused

Measured on v1.0.27, with a fresh home and the command run in another
folder: `store = ~/x` in `~/.c4/config` made a folder literally named `~`
(holding `x`) in the folder the command ran in, and stored there, exit 0;
`store = ~` made a store named `~` there; and `store = rel/s` made `rel/s`
there. Each run in another folder used another store. `C4_STORE='~/y'`
(quoted, so the shell did not expand it) did the same.

Now, in the config file and in `C4_STORE`, a leading `~/` (or `~` alone)
is the home folder; `~user/…` is not expanded in either. A config file has
no current folder, so any other value there that is neither an absolute
path nor an `s3://` address is refused, naming the file and the value: "a
store in the config file is an absolute path, a path under ~/, or an s3://
address". Every command that uses the store exits 1 with it, having made
and stored nothing. In `C4_STORE` any other relative path is still
relative to where the command runs.

### ⚠ `reconcile.Plan` refuses a target that still names its base

A fragment (a c4m that opens with a bare C4 ID: a patch over a base, as
`c4 diff A.c4m B/` writes it), read with `c4m.Decode`, keeps that ID as
`Manifest.Base` and holds only the section after it. Measured on v1.0.27's
library, with A holding `one.txt`, `two.txt` and `sub/s.txt` and the patch
changing `one.txt` and adding `sub/new.txt`: `reconcile.Plan` took the
section for the whole tree, and Apply left the folder holding `one.txt`
and `sub/new.txt`, `two.txt` and `sub/s.txt` removed, with no error. A
caller that decodes with `Decode` and hands the result to the reconciler
(c4sh's `cp` did, through 1.0.26; since 1.0.27 c4sh refuses a fragment
before it reaches the reconciler) met it. Now Plan refuses such a target
before anything is planned or touched, with an error wrapping
`c4m.ErrUnresolvedBase` that names the base; a target resolved with
`c4m.DecodeResolved` or `c4m.ResolveBase` is planned as before. Every `c4
patch` form resolves its target first and is unchanged, as c4py's and
c4ts's reconcilers already refuse a base.

### ⚠ A patch over a stored base no longer removes what it never named

`c4 diff A.c4m B/` writes a patch whose first line is A's C4 ID, an
external base read from the store. The store holds A as `c4 id -s` stored
it: the root's one-level listing, each folder in it carried by reference
(its line and C4 ID; its own listing a separate object). A section that
changed something under such a folder was applied to the folder's line
alone, so the section's children were taken for the folder's whole
content. Measured on v1.0.27, with A holding `one.txt`, `two.txt` and
`sub/s.txt`, and B changing `one.txt` and adding `sub/new.txt`:
- `c4 patch d1.c4m D/`, D at exactly state A: rc 0, "2 created 1
  removed", and `sub/s.txt` was gone; onto an empty folder, `sub/` had
  only `new.txt`. Neither scanned as B;
- with B removing `sub/r.txt` beside `sub/s.txt` instead: rc 0, "1
  removed", and `sub/` had `r.txt`, the file the patch removed, and not
  `s.txt`;
- `c4 patch d1.c4m`, `c4 split`, `c4 cat -e` and `-r`, and the library's
  `DecodeResolved` wrote `sub/` with B's size and C4 ID and one child
  listed; `c4 log` counted one file added where two are; `reconcile.Plan`
  given such a description built it the same way.
The same patch appended after A's own full description resolved right.

Now, wherever a chain is resolved over a base read from a store, a folder
the base carries by reference has its listing read from the store by its
C4 ID, checked against that ID, before a section changes anything under
it, and so on down as far as the section reaches; a folder no section
reaches stays one line, as before. Every reader above gives B: `c4 patch`
of the patch onto A or onto an empty folder scans as B; the flattened
form, `c4 split`'s before file and `c4 cat -r` list every child of every
folder a section changed (here they are B's scan); `c4 log` counts what
the section changed, building out both sides of such a folder from the
store. A listing the store lacks, can't read, or holds under the wrong C4
ID refuses the resolve before anything is printed or changed, rc 1, naming
the folder and its C4 ID: "c4m: unresolved external base: the folder sub/
(C4 ID …) is carried by reference and a patch section changes something
under it, but its listing is not in the source". A folder carried by
reference in a chain's own text, with no store to read from, is refused
the same way where a section changes something under it.

Two refusals come with it, each where a silent false claim stood:
- a folder line a section adds or changes, with children under it, whose
  stated size or C4 ID its contents don't give once the section is
  applied, is refused, naming the folder, the stated values and the ones
  its contents give: a stated C4 ID is checked, never trusted, and never
  filled in. Through 1.0.27 the line stood as stated. `c4 diff` 1.0.27
  wrote such a line when either side was a one-level description (`c4 cat`
  of a stored C4 ID, every folder carried by reference), because it read
  such a folder as empty (fixed in this release: see "`c4 diff` with a
  one-level description reads each folder it compares"). Measured on
  v1.0.27 with A and B above, A1 and B1 their one-level descriptions, each
  applied with `c4 patch` onto an empty folder: `c4 diff A.c4m B1.c4m`
  left `sub/` holding only `s.txt`; the same after A's full description,
  and `c4 diff A1.c4m B/` over the stored base, gave B, only because the
  resolver read the base's folder as empty too; `c4 diff A1.c4m B/` after
  A's full description left `sub/` holding only `new.txt`; all rc 0. Each
  of these is now refused, the folder left as it was. A line restated byte
  for byte with children under it (breadth-first deepening) still stands
  as stated, as the shared deepen vector requires;
- a section that restates a folder by another C4 ID with nothing under it,
  where the state lists that folder's children, is refused, naming the
  folder: kept, the children would sit under a line naming others. Over a
  folder carried by reference the line replaces the reference, as before.
  `c4 diff` 1.0.27 wrote this line from two one-level descriptions; after
  a full description it is refused, and over the stored base it resolves.

### ⚠ A patch made for one state and put after another is refused

A patch section opens with a bare C4 ID naming the state it was made for.
`c4 diff a.c4m b.c4m` writes a's C4 ID first. That ID is a checkpoint: it
must name the state the lines above it resolve to. Since 1.0.10 the tools
recorded it and never compared it, so `cat y.c4m d.c4m`, a patch made
for `a` put after `y`, was applied to `y`. Measured on v1.0.27, with y
holding `f` and `j` and the patch removing `f` and adding `k`:
- every reader took the file as `{j, k}`, rc 0, nothing on stderr. That
  covers `c4 id`, `patch`, `patch -n`, `log`, `diff`, `merge`, `paths`,
  `intersect`, `explain`, `cat -e`, `cat -r` and `split`;
- `c4 patch bad.c4m D/`, D holding y's files, left D holding `j k`, rc 0;
- under `--no-store`, `f` was removed with its bytes kept nowhere.

Now a checkpoint naming any other state is refused wherever a chain is
resolved, with no override:
- every reader exits 1, nothing on stdout: "c4m: patch ID does not match
  prior content: it names <the C4 ID on that line>; the sections before
  it make <the state they make>", with the line (`id`, `diff`, `merge`,
  `paths`, `intersect`, `explain`, `cat -e`, `cat -r`) or the section
  (`patch`, `patch -n`);
- `c4 patch` into a folder refuses before anything changes, with or
  without `--no-store`;
- `c4 log` lists the sections before the bad one, then exits 1 naming it:
  "Error: section 2: c4m: patch ID does not match prior content: …";
- `c4 split F N BEFORE AFTER` still cuts at any row before the bad
  section; at the bad section or after it, it refuses as the others do.

The repair uses verbs that exist: `c4 log` to find the section, `c4
split` at the row before it to keep the good part, and `c4 diff` again
from the state the patch was meant for.

**Your scripts:** a script that applied such a patch, knowingly or not,
now gets rc 1 and nothing on stdout. Chains grown with
`c4 diff old new >> chain.c4m` resolve exactly as before, byte for byte.

The other ways a checkpoint can be written are covered too:
- the first line of a chain over an external base is a reference. It is
  checked by reading the base by that C4 ID, which may be the byte ID of
  a stored description, and every checkpoint after it is compared;
- two bare C4 IDs in a row, a closing line as 1.0.26's `c4 diff` wrote
  it followed by the next diff's opening line, must name one state.

In the library, `Decode`, `Unmarshal`, `DecodeResolved`,
`DecodePatchChain` and the unexported chain resolver return the declared
`ErrPatchIDMismatch`. `ResolvePatchChain` panics with it, as it panics
with `ErrInvalidEntry`.

**The cost.** Each checkpoint hashes the state's top-level listing,
after passes over its entries for null sizes and the top level. It no
longer pays for a copy: `ComputeC4ID` now copies the manifest only when a
folder size is null, and its output is unchanged. Measured when the check
was added, that change against v1.0.27, on chains built with `c4 diff >>`,
the two builds alternating, mean of 3 to 5 runs, two sessions:

| chain                     | `c4 id chain.c4m` | `c4 patch chain.c4m` |
| ------------------------- | ----------------- | -------------------- |
| 20,000 files, 40 patches  | +3% to +4%        | +7%                  |
| 50,000 files, 100 patches | +6% to +7%        | +6% to +7%           |

Both builds resolve both chains to the same bytes. The cost grows with
the number of checkpoints times the size of the tree, as resolving does.

### ⚠ Some chains written by c4 1.0.26 or earlier are refused, though 1.0.27 read them

A chain whose patches were written by `c4 diff` 1.0.26 or earlier can
hold a checkpoint that this check refuses, though 1.0.27 read the chain
without complaint. The shape measured is a folder at the top of the tree
whose time is null, with no null time anywhere beneath it: for example
one dated file, directly in the folder or in null-time subfolders under
it. Chains over states whose times are all null, and every chain
written by 1.0.27, resolve.

The cause: through 1.0.26, computing a state's C4 ID gave a top-level
folder with a null time the time of its newest entry, when nothing
beneath it stayed null, and 1.0.27 stopped filling folder times from
their contents, so a checkpoint those versions wrote over such a state
names a C4 ID that 1.0.27 and later don't compute for it.

Such a chain is refused like any other mismatch, with no override:
`c4 id chain.c4m` exits 1, nothing on stdout, "line N: c4m: patch ID
does not match prior content: it names …; the sections before it make
…".

**The repair.** Flatten the chain with a 1.0.27 `c4` (the v1.0.27
release binaries), which still reads it, then grow the chain again from
the flat file:

```bash
c4 patch chain.c4m > flat.c4m      # c4 1.0.27; exit 0
c4 id flat.c4m                     # this version; exit 0
c4 diff flat.c4m DIR/ >> flat.c4m  # the next change; exit 0
c4 id flat.c4m                     # this version; exit 0
```

`c4 log flat.c4m` and `c4 patch flat.c4m` read the grown file, exit 0,
and the patch prints the scan of DIR/ byte for byte. Each version's
`c4 diff` appends the same bytes. Or scan the tree again,
`c4 id DIR/ > flat.c4m`, and grow the chain from that.

### ⚠ With no store to keep them, `c4 patch` loses a file's bytes only under `--no-store`

`c4 patch TARGET DIR/` and `c4 patch SRC/ DEST/` keep a file's bytes in
the content store before removing it or writing other bytes over it. In
1.0.27, with no store configured and no terminal (or `n` typed at the
offer to create one), the run went on anyway, rc 0. It printed "Warning:
no content store configured — prior state not stored", and the bytes the
target held nowhere were lost. Measured on v1.0.27: D held `a`, `b`
(`old-b`) and `extra`, and the target was `a` with `b` as `new-b`. D ended
holding `a b`, `b` holding `new-b`, with `old-b` and `extra` in no file
and no store.

Now a run that would leave some file's bytes in the result nowhere
changes nothing. Those files are the ones it would remove or write over
whose C4 ID is among none of the target's files, or which it can't read.
The run exits 1 with nothing on stdout, naming only those files:
"Error: D/: the bytes of 2 files would be lost (b, extra): removed or
written over, with no copy left in the result, and no content store is
configured to keep them; nothing was changed. Set C4_STORE to keep them,
or pass --no-store to go on without keeping them." `--dry-run` refuses
the same way, so a dry run says whether the real run would go through.

- **Moving bytes between names loses none, and goes on as before:** a
  rename, a copy, a swap of two names, a rotation, a renumber of frames.
  The bytes being moved are kept meanwhile in a hidden `.c4-stage-*`
  folder beside the file. If the run is stopped part way, that folder is
  where they are.
- A renumber that also drops a frame is refused, naming only that frame.
- A swap where one side can't be read is refused, naming it: with no
  C4 ID, nothing says where else its bytes are.
- `--no-store` is the stated way to go on without keeping the bytes, as
  before.
- With a store, the run is unchanged: the bytes are captured first.
- `c4 patch DIR OUT.c4m` and `c4 split` still write over a file the
  command line names, as before.

**Your scripts:** a script that relied on a no-store `c4 patch` removing
or overwriting files whose bytes the target doesn't hold now gets rc 1,
with nothing changed. Add `--no-store` where losing those bytes is meant,
or set `C4_STORE` to keep them.

In the library, `reconcile.WithStoreRemovals` now stores a file's bytes
before writing other bytes or a link over it, as it did before removing
one. Through 1.0.27 an overwritten file's bytes were kept nowhere, even
with it set.

### ⚠ `reconcile.Apply` loses a file's bytes only when the caller says so

`Reconciler.Apply` now refuses, before changing anything, a plan that
would remove a file, or write other bytes or a link over it, when its
bytes would be in the result nowhere: the same test `c4 patch` makes with
no store (its C4 ID among none of the target's files, or a file that
can't be read). There are two ways to go on: keep the bytes with
`WithStoreRemovals`, or pass the new option `WithoutKeeping()`. Bytes the
target still holds at another path are not lost and need neither (Apply
keeps them meanwhile in a hidden `.c4-stage-*` folder beside the file).
Through 1.0.27 Apply removed and overwrote without keeping whenever
`WithStoreRemovals` was not given.

`c4 patch` settles what is kept itself, by its capture, its no-store
refusal or `--no-store`, and passes `WithoutKeeping()`. Its behaviour
doesn't change with this. A program that calls `Apply` directly and means
to lose such bytes adds `WithoutKeeping()`.

### ⚠ `c4m.NewBuilder()` writes a folder's size and C4 ID from what is listed under it

Through 1.0.27 a folder added through the builder without a size was
written 0, and without a C4 ID was written with none, whatever it held.
Measured on v1.0.27: `src/` holding two files and `lib/core.swift` was
written `0 src/ -` with `0 lib/ -` inside it, where `c4 id` of that file
corrects them to 1341 and 139; a folder holding a file of unknown size
was written 0, not null.

Now each field of a folder stands alone. A size or C4 ID the caller
states (`WithSize`, `WithC4ID`, `WithAttrs`) is kept as stated, null
included. One not stated is derived at `Build` from what is listed under
the folder, deepest first, so each C4 ID is known before its parent's
size counts it, through the same derivation the filters, `Merge` and the
fold use: the C4 ID of the folder's one-level listing, and the size of
its contents and listings, null when something under it has a null
size. An empty folder is size 0 with the empty listing's C4 ID. A folder
with nothing listed and a stated C4 ID is carried by reference: its C4 ID
is kept, and its size, unless stated, is 0 only when that C4 ID is the
empty listing's. Built again, the trees above give the text `c4 id` gives,
byte for byte. A message fragment (a manifest whose `Base`
is set) is a patch, not a tree: nothing is derived, and a field not
stated is null.

**Your code:** a caller that states a folder's size and no C4 ID now gets
the derived C4 ID on that folder's line where it was written `-`. The
operator's telemetry bundle is one: its `snapshots/` line, stated
`WithSize(-1)`, was `dr-xr-xr-x - 246 snapshots/ -` and is now written
with its C4 ID, every other line of the bundle's c4m unchanged, so a new
bundle's C4 ID differs from one 1.0.27 wrote. To keep a folder's C4 ID
null, state it: `WithC4ID(c4.ID{})`.

### `c4 paths` keeps every name

A path list is one name per line, and a line is now a name exactly.

In 1.0.27, reading a list trimmed every line, so ` front.txt` read as
`front.txt` and `trail.txt ` as `trail.txt`; and writing a list wrote a
name holding a newline as two lines. A c4m turned into a list and back,
or a list fed to `c4 intersect path`, lost those files, rc 0 at every
step.

Now reading a list removes only the line ending (`\n`, and one `\r`
immediately before it, so a CRLF list still reads), and skips a blank
line; a line of spaces is a name. Writing a list refuses, before writing
anything, every name a line can't carry (one holding a newline, or ending
in `\r`): rc 1, nothing on stdout, each named on stderr, quoted. Every
other name is written as before.

⚠ A hand-made list with stray spaces around its names now names those
spaces: ` a.txt ` is the file with a space on each side. And a c4m holding
a name with a newline is refused rather than written as two lines.

### ⚠ `reconcile.Distribute` writes over no file whose bytes would be lost

`Distribute` copies a folder to several folder and store targets. A
folder target that already had, where the source has a file, a file of
other bytes had it written over with no copy kept (measured on v1.0.27:
a target's `b` holding `old-b`, written over with the source's `new-b`,
`old-b` in no file and no store). Now every folder target is read before
any target is written. If one holds such a file, and its bytes are in no
file of the source (or it can't be read), the copy is refused, naming
each such path, with no target written: "reconcile: the bytes of 1 file a
target holds would be written over with no copy left (the source holds
them nowhere), so no target was written: …". A file holding bytes the
source also holds loses nothing and is written over as before. A caller
that wants such files replaced keeps their bytes and clears those paths
first; `c4sh cp SRC/ X.c4m: D/ E/` does that with its store.

### A chain over the empty base no longer needs the empty object in the store

`c4 diff E/ T/`, with E an empty folder, writes a patch whose first line
is the empty content's C4 ID
(`c459dsjfscH38cYeXXYogktxf4Cd9ibshE3BHUo6a58hBXmRQdZrAkZzsWcbWtDg5oQstpDuni4Hirj75GEmTc1sFT`).
That ID is also the empty tree's, since the empty tree's listing is no
text at all, so the base is known without reading it from anywhere.

In 1.0.27, with no store configured, `c4 log`, `id`, `diff`, `patch`
(flattening, and into a folder), `merge`, `intersect`, `split` and
`cat -e` each exited 1 on such a file: "unresolved external base
c459dsjf…: no content source to read it from". Only `paths` and plain
`cat` read it. With the empty object stored, `log`, `patch` and `split`
resolved it, and `id`, `diff`, `merge` and `intersect` still refused.

Now every reader resolves it with no store and creates none. `c4 id` and
`c4 patch` print the scan of T, byte for byte. `c4 patch --source STORE
d.c4m D/` makes D/ equal to T/. The flattened output's description ID
equals the scan's; the file itself is a fragment and has none of its own.

Every other base is still resolved in full from the store, or refused
naming it. A patch over T's state, with T's description in no store,
still exits 1 with "unresolved external base", the same message as
before.

In the library, `ResolveBaseID`, `DecodeResolved` and `ResolveBase` all
resolve the empty base with a nil source. The same holds where a stored
block is itself a patch over the empty base.

### Wide trees take less time; the output is unchanged

On a tree of 192,002 folders, `c4 merge`, both forms of `c4 intersect`
and `c4 id FILE.c4m` take about two thirds less time than in 1.0.27 (65
to 70 percent less), and 10 to 25 percent less than in 1.0.26. `c4 id -S`
took less time than both in every round; its rounds varied too much to
give a figure. The gain comes from the three entries below: writing and
reading C4 IDs as text without big-number arithmetic, and writing a c4m
through a buffer.

Two things are new in this release rather than faster: `c4 id` of a
40-section chain over a stored base answers in about 0.4 s with the whole
tree's 20,200 lines, where 1.0.27 refuses and 1.0.26 printed 80 lines as
if they were the tree; and `c4 diff` of two one-level descriptions takes
about 0.04 s and writes the same 81 lines as the whole descriptions do,
where both older versions answered in 0.01 s with a wrong patch of 41 or
42 lines.

Measured on one Mac (16 cores) against v1.0.26 and v1.0.27 built from
their tags, two rounds with the builds alternating, every run exit 0.
`c4 merge`, both intersects and `c4 id FILE.c4m` wrote the same number of
lines in all three versions; `c4 id -S` writes as many as 1.0.27 and more
than 1.0.26, whose `-S` wrote no frame lists. The output is the same as
1.0.27's on those trees: `c4 id -S`, `c4 id FILE.c4m` and
`c4 intersect path` byte for byte; `c4 merge` and `c4 intersect id` too,
but for the time of the operation they give each folder they change, and
the C4 IDs of those folders' lines. macOS's own indexing ran during the
rounds; the single-threaded commands' two rounds agree within 7 percent,
and `c4 id -S`, which uses more cores, varied by half between rounds.

### Writing a C4 ID as text is about nine times faster; every C4 ID is unchanged

`ID.String`, which writes the 64-byte digest as the 90-character C4 ID,
used `math/big`, dividing the whole number by 58 once per digit. It now
holds the number as sixteen 32-bit words and divides by 58^5 per pass,
five digits at a time, with no big-number arithmetic: about 310 ns per
C4 ID against 2,900 ns, and one allocation instead of four.

The output is byte for byte what it was. A new test compares the two
encoders on a million digests, and pins the strings for the all-zero
digest, the all-ones digest and every single-bit digest, written with
the old encoder, so a zero digit before the number is still written `1`. Every
C4 ID in the shared test vectors reads back through `Parse` and
`String` unchanged.

`Parse` changed separately; see the next entry. What the commands gain
is under "Wide trees take less time".

### Reading a C4 ID from text is about five times faster; every C4 ID reads to the same digest

`Parse`, which reads a 90-character C4 ID back into its 64-byte digest,
used `math/big`, multiplying the whole number by 58 once per digit. It
now holds the number as seventeen 32-bit words and reads the 88 digits
five at a time, multiplying by 58^5 per group, with no big-number
arithmetic and no allocation: about 290 ns per C4 ID against 1,590 ns,
and no allocations instead of four (measured on the final 1.0.28 code,
which also makes the strict checks of "A C4 ID is parsed strictly"; they
cost about 10 percent of that).

Every C4 ID reads to the same digest as before. A test compares the
decoder with the old one on a million C4 IDs, and pins the bytes for the
all-zero, all-ones and every single-bit C4 ID. What `Parse` refuses
changed in this release, separately: see "A C4 ID is parsed strictly".

What the commands gain is under "Wide trees take less time".

### Writing a c4m goes through a buffer; the output is unchanged

The c4m encoder (`Encoder.Encode`, and so `Marshal`, `EncodePatch` and
every command that prints or writes a c4m) wrote each line with its own
call to the destination, one write to the operating system per line on
standard output or a file. It now writes through a 64 KB buffer, flushed
before `Encode` returns on every path, errors included, so the
destination holds everything written when it returns. The bytes are the
same. What the commands gain is under "Wide trees take less time".

A write that fails is still an error, the same one: `Encode` returns the
error the destination gave, whether it fails at the first byte, part way
through, or when the buffer is flushed at the end (a new test checks
each), and the commands still exit 1 with "Error writing output" when
standard output or a file can't take the c4m. What reaches a destination
that fails part way is still a prefix of the c4m.

### The store question is asked only on a terminal

With no store configured, a command that needs one (`c4 id -s`,
`c4 diff -s`, the bare `c4 DIR/`, `c4 patch`) asks "No content store
configured. Create ~/.c4/store? [Y/n]" when someone can answer. In 1.0.27
the test for that took any character device for a terminal, so with stdin
at /dev/null (cron, launchd, an agent) the question was printed, then an
empty line, right above the command's own refusal or result. Now the
terminal's settings are read (macOS, Linux, FreeBSD, Windows), /dev/null
is not a terminal, and the question is not printed there; the rest of
stderr, the output and the exit code are what they were, and nothing is
created. On a terminal the question is asked as before.

### `c4 id -q`'s notice names the description ID

`c4 id -q` prints nothing on 1.0.x and says so on stderr. In 1.0.27 the
notice said the ID was "the stored: line of c4 id -s". That line is the
byte ID of the nested c4m, which for any tree with a subfolder is not the
description ID that `c4 diff` and `c4 log` show. The notice now names the
description ID (the C4 ID of the root's one-level listing) and the
command that prints it, `c4 id PATH | grep -v '^ ' | c4 -x`, and says the
stored: line is another ID. Only the wording changed.

## v1.0.27

### Merge, intersect, the filters and the `-S` fold no longer slow quadratically on wide trees

On this line `c4 merge`, `c4 intersect`, `FilterByPath`, `FilterByPrefix`
and `c4m.DetectSequences` derive every folder they change from what it
holds. Each derivation read the library's tree index, which found every
entry's parent by searching backwards past every earlier sibling's
subtree, so building it was quadratic in a wide folder. The index now
finds every parent in one pass, the same parent and the same children in
the same order; and identifying each derived folder's listing no longer
starts a goroutine with a pipe and a copy buffer, nor looks the folder up
from the start of the tree. Every command that derives folders (merge,
intersect, the normaliser, `-S`) now grows in proportion to the tree. They are still slower than 1.0.26 on
very large trees, because 1.0.26 copied an input's folder line instead
of deriving it (see the merge and intersect entries): at 192,002 folders
(1,152,002 entries), a `c4 merge` that adds a file to every folder takes
36 s against 1.0.26's 17 s, of which building and hashing one listing
per folder, the work 1.0.26 skipped, is 4.5 s; the rest is known and
scheduled after 1.0.27. `c4 id` without `-S` costs what it did, and
`c4 patch --dry-run` plans faster than 1.0.26 did (92 s against 470 s
there). (Corrected 2026-12-13: this entry first gave 112 s and 25 s for
`c4 merge` at 96,002 folders; those runs were of two inputs changing the
same files, which the merge reports as conflicts, exiting 1 with nothing
written.)

### ⚠ `c4 id -S` took frames whose names differ only in where a `|` falls for one sequence

Frames are grouped for folding by their prefix, their suffix and their
folder. The group key joined prefix and suffix with a bare `|`, so files
named `f|0001x` and `f0001|x` (prefix `f|`, suffix `x`; and prefix `f`,
suffix `|x`) fell into one group. Measured on the installed 1.0.26 and on
v1.0.0:
- A folder holding `f|0001x`…`f|0003x` and `f0001|x`…`f0003|x` scanned with
  `c4 id -S` as one range, `f[0001-0003]|x`, rc 0. Three of the six files
  were gone from the description, and the range's ID list named one file of
  each frame number from either name.
- `f|0001x`, `f|0002x` and `f0003|x` folded into `f[0001-0003]|x`, a range
  naming two files that don't exist.
- `c4 id -S -s` of the first folder exited 0; 1.0.26 printed a "rebuilt ID
  list" warning and 1.0.0 printed nothing. `c4 patch` of the result into an
  empty folder wrote nothing, rc 1.

Now every string field of the key is quoted, so no two prefix and suffix
pairs share a group. The first folder scans as two ranges, `f|[0001-0003]x`
and `f[0001-0003]|x`, each naming its own three files. The second doesn't
fold. `c4 id -S -s` and `c4 patch` round-trip both. Only names holding a `|`
next to the frame number change: a corpus of 52 trees (the range-roundtrip
trees, both sides of every merge-vector case, every folder of `c4m/testdata`
and `cmd/c4/testdata`, a Python source tree and a synthetic shot tree) scans
byte-identically, with `-S` and without. **C4 IDs change only for `-S` scans of such names.**

**What to check:** any folder whose frame names hold a `|` next to the
frame number (`f|0001x`, `f0001|x`), scanned with `-S` by any released
version. Scan that folder again with 1.0.27, or without `-S`, and compare.

### ⚠ `c4 id -S` lost frames from shots that reuse frame numbers, or recorded them under another shot's range

A `-S` scan of shots that reuse frame numbers described them wrongly, rc
0, with nothing on stderr, in every version from 1.0.0 through 1.0.26
(measured on each tagged version). The commonest shape is shot numbers
ahead of the frame number: with `sh001/sh001_comp.1001.exr`,
`sh002/sh002_comp.1001.exr` and `sh003/sh003_comp.1001.exr`, 1.0.26 wrote
`sh[001-003]_comp.1001.exr` in `sh001/`, holding every shot's frame, and
listed `sh002/` and `sh003/` empty (with three frames per shot, three such
ranges, all in `sh001/`). 1.0.27 lists each frame in its own shot's
folder; it leaves them unfolded, because the first run of digits in a
name, here the shot number, is taken as the frame number. For two shots side by side, through
1.0.19 one shot's frames went missing from the description (one range
line under one folder, the other folder listed empty); from 1.0.20
through 1.0.26 each shot had a range, but carrying the other shot's C4
ID, so the description recorded one shot's frames under another's range.
Deeper layouts lost frames in every version (below). Released versions couldn't materialise a
folded description at all (1.0.26's `c4 patch` refuses every one,
"Missing content", naming the range's list); this line can, since a
range's list is expanded from where its C4 ID is found, so before this
fix it wrote the wrong pictures: `s010/f.0001.exr` came out byte for byte
`s020/f.0001.exr`, rc 0.

After this fix, the `-S` scan of any real shot tree with one frame name
in more than one folder WILL change: that is the fix, not a regression.
A description made with `-S` by an affected version must be made again
before it is submitted to a farm or materialised anywhere: a farm expands
a range from the list its C4 ID names and checks only the frame count, so
it would mount another shot's frames under this shot's names, with
nothing to notice.

Sequence detection grouped frames by name alone, whichever folder they
were in. Measured on the Homebrew 1.0.26:
- two shots, `s010/f.0001-0003.exr` and `s020/f.0001-0003.exr`, each
  with its own pictures: the shape was right, but both range lines
  carried `s020/`'s range C4 ID;
- a render split over `part1/f.0001-0003` and `part2/f.0004-0006`:
  `part1/` held `f.[0001-0006].exr` and `part2/` listed nothing (a
  continuation in `seq/sub/` the same);
- `frame.0001-0004.exr` in `shots/{s010,s020}/{comp,plates/bg}/`: both
  `comp/` folders listed nothing and `s020/plates/bg/` held three range
  lines of one name.

On this line before the fix, `c4 id -S -s` of the two shots recorded
every frame with nulls ("changed since the scan"), rc 2, where `c4 id -S`
exited 0; now both write the same c4m, rc 0. `c4m.DetectSequences` did
the same to a c4m. Now frames fold only among the files of one folder. A
tree with no frame name in two folders scans byte for byte as before;
that says nothing about shot trees, which do have them.

To check a description you hold: scan the tree without `-S`, or scan each
folder of frames alone, and compare. A folder scanned alone was described
rightly by an affected version when no folder below it reuses its frame
names; compare its range's C4 ID with the whole-tree description's line
for that folder. Without the tree, a description is certainly affected if
a folder holds two range lines of one name or a folder that held frames
is listed with no children, and may be affected wherever one range name
appears in two folders.

### ⚠ `c4m.DetectSequences` left the folders above a range as unfolded

Folding frames into a range makes a different listing of every folder
above it, so a different folder (its size and C4 ID). Through 1.0.26
`c4m.DetectSequences`, given a c4m scanned without sequence detection,
wrote the range line and kept every folder above it as the unfolded c4m
stated it: with three frames in `shot/` (the range-roundtrip vector's
`down1`), `shot/` stayed at 441 and its unfolded C4 ID, where `c4 id -S`
of the same tree gives 445 (measured on the v1.0.26 library), so the
fold's description ID matched no scan. `c4 id -S` gave such a tree's
folders their right lines, since the scanner derives its folders from
folded listings first (where no frame name is in two folders; see the
entry above). Now every folder
above a range the fold makes has the size and C4 ID derived from the
folded listing, the derivation `c4m.Merge` and the filters use, and keeps
its own time, as a scan with sequence detection reads it; every other
folder keeps its line. The library fold of a c4m scanned without `-S`
now equals the `-S` scan of the same tree, byte for byte, for every case
of the range-roundtrip vector. This is a library change: no `c4` command
folds an existing c4m (`c4 id -S FILE.c4m` doesn't fold one), so the
only command it touches is the `-S` scan, whose output it leaves as it
was.

### ⚠ `c4 merge` left a merged folder with one input's size and C4 ID

Through 1.0.26 a folder the merge changed kept one input's line: with
`L/sub/a.txt` and `R/sub/b.txt`, `c4 merge L.c4m R.c4m` wrote `sub/` with
L's size (133) and C4 ID, which describe a folder holding `a.txt` alone,
where its listed children make 266 (measured on the Homebrew 1.0.26; `c4
id` of the result on this line says "sub/: size 133 -> 266"). `c4 patch`
still built the right files, but the c4m's description ID matched no
scan of its own tree, and `c4 diff` carried the stale line. Now every
folder the merge changes has the size and C4 ID derived from what the
result holds under it, the derivation `FilterByPath` and
`FilterByPrefix` use, and the time of the merge; a folder it doesn't
change, and a folder carried by reference (no children listed), keep
their lines as stated. `c4m.Merge` gives the same.

### ⚠ `c4 merge` took any two null C4 IDs for the same content

`c4m.Merge` compared files by C4 ID alone, so two files with a null C4 ID
(a scan that couldn't read them, say) always compared equal, whatever
their size, mode or time. Through 1.0.26, `c4 merge L R` with `a.txt` at
20 bytes in L and 30 bytes in R, both with null C4 IDs, exited 0 with no
conflict and wrote L's line: R's change was gone (measured on 1.0.26 with
two scans of unreadable files). `c4 merge R L` wrote R's line instead, so
the order of the arguments decided, silently. In the library, with a base,
it was worse:
- with a base of 25 bytes, a side's change to 20 was dropped and the
  base's line kept;
- two different changes, 20 and 30, kept the base's 25 with no conflict;
- two sides agreeing on 20 kept 25 as well.

Now two null-ID files are the same only when their stated fields are the
same (the whole line: size, mode, time, and any hard-link or flow marker):
- a change by one side is taken;
- two different changes are a conflict ("conflict: a.txt", exit 1,
  nothing on stdout);
- two agreeing changes converge.

Two byte-identical null lines are taken as the same: nothing tells them
apart, and the merged file holds that line whichever is kept. A null C4
ID against a known one is a conflict, as before, and files with C4 IDs
compare as before. The README and `docs/cli-reference.md` state the
rule.

### ⚠ `reconcile.Distribute` takes its tree from the scanner: links are carried, and nothing is left out silently

Through 1.0.26, `reconcile.Distribute` walked the source with a walker of
its own and left out, without a word, every link, named pipe, socket and
device, every file it couldn't open, and every folder it couldn't list,
with its own line. Its manifest left folder sizes and C4 IDs underived.
Measured on 1.0.26 with a tree holding a file, an unreadable file, an
unlistable folder, a link to a file, a link to a folder and a named pipe:
err nil, every target's `Errors` empty, and only the readable file and an
ordinary subfolder carried.

Now Distribute takes its tree from `scan.Dir` with the scanner's defaults,
so its manifest is the c4m `c4 id` gives for the source, and it only fans
the content out:
- **Links** are made in each folder target as recorded, so a copy scans
  back to the source.
- **Refused before any target is touched:** a source the scan couldn't
  take whole, meaning a folder it couldn't list, or an entry it couldn't
  read (an unreadable file, a named pipe): "SRC: 1 entry couldn't be
  read: u.txt; no target was touched". This is the rule
  `c4 patch SRC/ DEST/` follows.
- **A file that changed after the scan** is written to no target and is
  an error in every target ("couldn't be stored as scanned").

Distribute's own walker is gone (`design/distribute-one-walker.md`). Its
one caller in the suite is c4sh's multi-destination `cp`.

### ⚠ `c4 split` wrote over its input when two of its paths were one file

`c4 split F N BEFORE AFTER` reads F and writes BEFORE in full, then AFTER.
Through 1.0.26, when any two of the three were one file, it wrote over
what it still needed. Measured on 1.0.26 with a two-section chain F:
`split F 1 F F` left F holding only the after section, exit 0; `split F 1
F A`, and a BEFORE that is a hard link to F, cut F to the before section
(and `split F 1 F nodir/A` did so and then exited 1, the after section in
no file); an AFTER that is a link to F replaced F with the after section;
`split F 1 B B`, and `B.c4m b.c4m` on a volume that folds case, kept only
the after section. Now any two of the three being one file (by name,
through a link, or measured by the volume) is refused before anything is
written: exit 1, both paths named. `c4 patch FILE OUT` with OUT the same
file as FILE, which replaced a chain with its flattened state, exit 0, is
refused the same way. Use different files.

### ⚠ `c4 patch` changed a folder with no capture when the configured store couldn't be opened

Through 1.0.26, `c4 patch SRC/ DEST/` and `c4 patch FILE.c4m DEST/`,
with a store configured that couldn't be opened (`C4_STORE` naming a
file, or a folder that can't be created), printed "Warning: store error:
…", then "Warning: no content store configured — prior state not stored",
and changed DEST, exit 0: the prior state the default capture keeps for
`c4 patch -r` was nowhere, and the second warning said no store was
configured when one was. Measured on 1.0.26: "Reconciled dest/: 3
updated", exit 0, nothing stored. Now a store that is configured and
can't be opened stops the patch before DEST is touched: exit 1, "Error:
the configured content store couldn't be opened: store "…": …". With no
store configured, patch still warns and proceeds, as before.

### ⚠ A configured store that couldn't be opened was taken for none, and the command reported success

Through 1.0.26, with a store configured that couldn't be opened, `c4
patch DIR OUT.c4m` wrote OUT.c4m and data on stdin (`echo data | c4`)
printed its C4 ID, each after "Warning: store error", exit 0, nothing
stored; `c4 explain patch` narrated a plan with no store, exit 0. Each
now exits 1 with the same error, before anything is written. Under
`--no-store` the store is only a source of content the user didn't ask
to capture into, so it is opened only if the plan needs content it would
serve; then the refusal names it.

### A configured store that couldn't be opened is named as the reason

Through 1.0.26 the commands that refused gave another reason: `c4 id -s`
and `c4 FILE` printed "Warning: store error: …" and then "-s needs a
content store and none is configured"; `c4 patch -r` said "no content
store configured"; `c4 diff -r` said the pre-patch description was "not
found in store"; a description over a base (`c4 patch`, `c4 split`) said
"no content source to read it from"; `c4 cat` said "Error opening store".
Each now says "the configured content store couldn't be opened", with the
store and the cause.

### ⚠ `c4 merge` of a file and a folder of one name is a conflict

Through 1.0.26, merging a tree that holds the file `name` with one that
holds the folder `name/` exited 0 with no conflict and wrote a c4m naming
both, which no folder can hold: `c4 patch` on this line refuses it, and
1.0.26's wrote the folder and not the file, exit 2. Measured on 1.0.26:
`c4 merge A.c4m B.c4m`, A holding a file `name` and B a folder `name/`
with one file, printed both lines, exit 0. Now it is a conflict, as two
different files of one name already were: "conflict: name" on stderr,
exit 1, nothing on stdout. In the library, `c4m.Merge` reports it as a
conflict on `name` and keeps both entries as they are, neither renamed, so
the merged manifest still names both until the caller resolves the
conflict. One side replacing the file with a folder while the other edits
the file is one conflict, naming both sides. One side replacing the file
with a folder while the other leaves the file alone is still a plain
change, not a conflict. Names are compared exactly.

### ⚠ Data on stdin with no store configured: a typed `-s` refuses, the bare form says it didn't store

Through 1.0.26, with no store configured, `echo data | c4` (the help's
"Identify + store from stdin"), `echo data | c4 -s` and `echo data | c4 id
-s` each printed the C4 ID, stored nothing and exited 0, with nothing on
stderr. Measured on 1.0.26 with `C4_STORE` unset and a fresh home: each
printed the ID, exit 0, and no `~/.c4` was made. Since 1.0.24, `c4 id -s
PATH` and `c4 PATH` refuse in that case ("`c4 id -s` refuses without a
content store"), but stdin took another path.

Now, with no store configured:
- **`echo data | c4 -s` and `echo data | c4 id -s`**, where storing was
  asked for, refuse before reading stdin: exit 1, nothing on stdout, and
  the message `c4 id -s PATH` gives (now one function).
- **The bare `echo data | c4`** prints the ID and exits 0 as before, and
  writes one line on stderr: "c4: not stored: no content store is
  configured; set C4_STORE or run c4 id -s in a terminal". It makes no
  `~/.c4` and asks nothing. Whether the bare form should refuse too is
  held for the maintainer.

Unchanged:
- with a store configured, every form stores, with no note;
- a configured store that can't be opened is an error, as for every
  storing command;
- `-x` and `c4 id` without `-s` identify only, silently.

The README, the help, `docs/cli-reference.md` and `docs/getting-started.md`
say "stores it when a store is configured".

### ⚠ `c4 paths` wrote names a c4m can't hold, and then wrote nothing at all

Through 1.0.26, a path list holding an absolute path, a `../` or `./`
path, or an empty component (`a//b`) was written as a c4m with a name the
format forbids ("", `.` or `..`), exit 0. A c4m reader on this line refuses
such a name. On the 1.0.27 line before this change the encoder refused the
whole c4m and the error went unseen: one such line made the run write
nothing, the good lines included, exit 0, with nothing on stderr. Now
`c4 paths` refuses before writing anything: exit 1, nothing on stdout, and
each such line named on stderr (the first five, then how many more), with
a hint that paths are relative to the tree with no leading `./`.

### ⚠ A c4m cut short by a failed write was reported as written

Through 1.0.26, when writing a c4m failed (a full disk, or a file that may
not grow), `c4 id`, `c4 diff`, `c4 intersect`, `c4 paths`, the changeset
`c4 patch` prints, and the second file `c4 split` writes ignored the
failure: the c4m was empty or cut short (for `c4 diff`, the old state's C4
ID and the patch cut off mid-line) and the command exited 0. Measured
on 1.0.26 with `ulimit -f`: `c4 id DIR > out.c4m` wrote 0 bytes, exit 0;
`c4 split` wrote 1024 bytes of a 6.4 KB second file, exit 0; a removal-only
`c4 patch` made its change and wrote an empty changeset, exit 0. Now each
says "Error writing …" and exits 1. `c4 patch` names the destination,
which was changed before the changeset was printed.

### ⚠ `c4 patch -r CHANGESET DIR` warned of drift on every revert by a changeset file

Through 1.0.26, reverting with the changeset a forward `c4 patch` printed
(`c4 patch -r changeset.c4m DIR/`) always warned "directory has changed
since this patch was applied", whether or not the folder had changed.
Measured on 1.0.26: right after `c4 patch T.c4m d/ > changeset.c4m`, with
d scanning equal to T, `c4 patch -r --dry-run changeset.c4m d/` printed the
warning, and printed it the same after a file was added to d. The check
read the changeset alone, as if its patch were the whole tree; a changeset
is a patch over the prior state its first line names. Now the revert
applies the changeset to that prior state, which it already loads from the
store by the same C4 ID, and warns only when the folder differs from the
result. A changeset written by 1.0.26 (ending in a bare C4 ID) reads the
same, a c4m with no base line is still its own prior state, and a prior
state not in the store is refused as before, before any check. The revert
itself was always right; the exit codes are unchanged.

### ⚠ `c4 patch --dry-run SRC/ DEST/` wrote SRC into the store

The docs say `--dry-run` changes and captures nothing, but a dry run of
the folder-to-folder form ran SRC's store pass before planning (measured
on 1.0.26: an empty store gained 5 objects, SRC's bytes, listings and
description, and stderr said `stored: …`). DEST was never changed. Now a
dry run stores nothing. Its plan reads SRC directly, so it is the same
as before, byte for byte, apart from the `stored:` line, and the same
with SRC stored or not. `c4 patch --dry-run TARGET.c4m DIR/` already
stored nothing.

### ⚠ `c4 patch DIR` and `c4 patch DIR OUT.c4m` exited 0 without a file they couldn't read

Both describe a folder, as `c4 id DIR` does, and on a folder holding a
file they couldn't read they wrote it as a null entry, as `c4 id` does,
but exited 0 and named nothing (measured on 1.0.26). `c4 id` names the
file and exits 2, so a script can tell a partial description from a
complete one. Now both do the same: the description is written as
before, the file is named on stderr (`partial: b recorded with nulls
(unreadable)`), and the run exits 2. A file the store pass gives up
(gone, changed or unreadable since the scan) is reported the same way,
with why. On a folder they read completely, the output is byte for byte
what it was.

### ⚠ `c4 patch SRC/ DEST/` went ahead without a source file it couldn't read

Through 1.0.26, a file in SRC that couldn't be read was skipped as an
entry with no C4 ID, and the rest of DEST was made to match SRC, exit 0.
Measured on 1.0.26: SRC holding `a` and an unreadable `b`, DEST holding
`keep`; DEST ended holding `a` alone, with `keep` removed and `b` never
written, and nothing on stderr named `b`. `c4 id SRC` exits 2 for the
same tree.

Now the run refuses having changed nothing, as it does for missing
content: exit 2, `Error: SRC/: 1 file couldn't be read: b; DEST/ is
untouched`, nothing on stdout and nothing stored, in every form
(`--no-store` and `--dry-run` too). A file the store pass gives up
(gone, changed or unreadable since the scan) is refused the same way,
`… couldn't be stored as scanned …`, DEST untouched, except that by then
the store pass has stored what it could take, with that file as a null
entry, and says so (`stored: <ID>`). A folder in SRC it can't list
already stopped the scan, exit 1, DEST untouched; that is unchanged.

### ⚠ `c4 patch` printed a changeset for changes it did not make

`c4 patch TARGET DIR` (and `c4 patch SRC/ DIR/` and `c4 patch -r`)
printed its changeset on stdout before planning, so a plan it then
refused, a run that failed part way and a run whose names the folder
folds each left a changeset naming changes that weren't made. Measured
on 1.0.26:
- a plan refused for missing content or an unreadable store printed one,
  rc 1, the destination unchanged;
- a run whose create of `new` failed printed a changeset adding `a`,
  `new` and `z`, rc 1, with `new` not written;
- a run that refused `README.md` because the folder takes it for
  `readme.md` printed a changeset naming both, rc 2.

A refusal from its own scan (a destination folder it can't list) printed
nothing, so one command answered both ways.

Now `c4 patch` prints a changeset on stdout only when the destination
now equals the target (and, for `--dry-run`, only for a plan that would
pass). Anything else prints nothing on stdout, with the reason on stderr:
`no changeset: DIR/ is not the target: 2 changes made, 1 failed` (or `…,
1 entry refused`), followed by the existing result and revert lines. The
revert by C4 ID (`c4 patch -r ID DIR`) is how to undo a run that failed
part way; it is printed whenever the prior state was captured, which is
not under `--no-store`, with no store configured, or onto an empty
destination. On success the changeset is byte for byte what it was, so
`c4 patch T DIR > changeset.c4m` and `c4 patch -r changeset.c4m DIR` work
as before. An entry with an unknown (null) C4 ID is left as it is and
named on stderr (`skipped: …`), and a run that otherwise reaches the
target still names it in the changeset, exit 0, as before; what such an
entry should do is a separate question this change doesn't answer. Exit
codes and every other stderr line are unchanged.

### ⚠ A file replaced by a folder of its name, or a folder by a file, failed part way

Through 1.0.26 `c4 patch` couldn't write a name that changes kind, though
`c4 diff` writes such patches. A file `x` replaced by a folder `x/`:
exit 1, "mkdir D/x: not a directory", x left a file (and given the
folder's mode, the entry below). A folder `x/` replaced by a file `x`:
exit 1, "rename … D/x: file exists", the folder's files removed, the
folder left empty, the file not made (measured on 1.0.26, with and
without `--no-store`). The planner took `x` and `x/` for one name, so it
never planned the old entry's removal: the folder's mkdir met the file,
or the file's create met the folder.

Now the old entry is cleared before anything is made at its path: the
moves out of it, then the removes at and under it, then its folder's
removal, ahead of every new folder. Both ways are written, and a scan
afterwards is the description, under the default and `--no-store`; the
prior state the default captures is restored exactly by the printed
revert. A kind change crossed with a rename (x moved to y while x becomes
a folder, or x/y moved to x while x/ becomes a file) is written too, its
bytes kept by staging while the old entry is cleared. On a folder that
folds names, a file `X` under a description's folder `x/`, or a folder
`X/` under its file `x`, is written exactly, in the description's
spelling. A description that names both the `X` there and an `x/` of the
other kind leaves the `X` as it is: the fold probe refuses one of the
two, and the other can't be made over it, which the run reports. Through
1.0.26 the probe's winner was respelled onto the `X` of the other kind,
renaming the file `X` to `x`.

Only a regular file is cleared for a folder. A named pipe, socket or
device where the description wants a folder is refused before anything
changes, and nothing opens it: "can't make a folder at D/x (a named
pipe): only a regular file is replaced by a folder, and nothing was
changed". A symbolic link there is replaced, as before. A plan with no
kind change is unchanged, operation for operation. Exit codes, exported
names and C4 IDs are unchanged.

### ⚠ A failed run set a folder's mode on a file of its name

When a description put a folder `x/` where the destination held a file
`x`, the folder's mkdir met the file, was counted as skipped, and the
folder's mode and time were then set on the file: in a run that failed
with "mkdir D/x: not a directory", `D/x` went from `-rw-r--r--` to
`-rwxr-xr-x` (measured on 1.0.26, through `c4 patch` with and without
`--no-store`). It happened both for a description that replaces the
file with the folder and for one that names the file `x` and the folder
`x/` side by side, which a patch made for another state can produce.

Now nothing of one kind is set on a path of the other: a folder's mode
and time are never set on a file, nor a file's on a folder, and the
apply names the path instead ("can't make the folder D/x: a file is
there, and nothing of the folder's was set on it"). A description that
names a file and a folder of one name in one folder is refused before
anything changes, since a folder can't hold both: "can't write D: the
description names both the file x and the folder x/ there". A file
replaced by a folder of its name, or a folder by a file, is now written
(see "A file replaced by a folder of its name, or a folder by a file,
failed part way" above). Exit codes, exported names and C4 IDs are
unchanged.

### ⚠ The c4m `Validator` reads through the decoder

`c4m.Validator` (`NewValidator`, `ValidateManifest`, `ValidateFile`) parsed
lines itself, and through 1.0.26 its verdict and the decoder's differed on
many files: for one, a file with a backslash in a name, which the decoder
reads and the Validator refused ("backslash is not allowed in c4m names",
`c4m/testdata/backslash-name-vector/canonical.c4m`, measured with the
v1.0.26 tag's library). No `c4` command calls the Validator, so this
reaches library users only. It now decodes with `c4m.Decoder`: a line the
decoder refuses is one fatal error at the decoder's line, and a line it
reads is not parsed again, so on every file under `c4m/testdata` its
verdict is the decoder's. Measured against the v1.0.26 tag:

- **Refused through 1.0.26, read now:** patch chains
  and `c4 diff` patches (`changeset-vector/chain.c4m`), inline ID lists
  and folded ranges (`range-data-vector/folded.c4m`), symlink targets
  holding `/` (`link-target-vector/canonical.c4m`), pretty times
  (`link-target-vector/pretty.c4m`), an indent width other than 2
  (`name-escape-vector/ok-indent-3.c4m`), the 1.0.21 padded null form
  (`legacy/ten-dash-null-1.0.21.c4m`) and backslash names
  (`backslash-name-vector/canonical.c4m`).
- **Read through 1.0.26, refused now:** a mode letter out of place
  (`damaged-line-vector/mode-wrong-letter.c4m`), a raw space, `"` or tab
  in a name (`name-escape-vector/file-raw-quote.c4m`), `/` inside a name
  (`name-rule-vector/dir-nested.c4m`), and, without `Strict`, a torn C4 ID
  of 89 or 91 characters (`damaged-line-vector/id-89.c4m`).
- **With `Strict`, refused through 1.0.26, read now:** files in
  canonical order. The order check compared paths as plain strings and
  ignored "files before directories", so it refused `c4 id`'s own output
  (`changeset-vector/base.c4m`: "'sub/' should come before 'top.txt'").
  It now checks the spec's order: files before directories, then natural
  order.

What the Validator adds to the decoder, on the entries as written, section
by section: an entry below depth 0 must follow a directory at the depth
above it (a listing that dropped its folders, as `FilterByPath` wrote one
through 1.0.26, is refused: "entry "a.exr" at depth 1 has no parent
directory at depth 0", which the decoder still reads); one path listed twice in one
section is refused; and with `Strict`, siblings out of canonical order.
Without `Strict`, order is not checked ("Parsers MAY accept non-sorted
entries"). Gone, with no basis in the specification: the non-strict "files
must come before directories" error, "indentation must be multiples of 2
spaces", the flow-target path rules (no leading `/`, no `..` after the
location label; nothing relied on the Validator for them, and the decoder
reads such a target), and the two warnings, so `GetWarnings` returns
none. `GetStats().MaxDepth` is the decoder's depth. The exported API is
unchanged.

### ⚠ `FilterByPath` and `FilterByPrefix` give the c4m of what they select

The c4m library's filters (no `c4` command calls them) kept only the
matching entries, each at its depth, with none of the directories above
it. A filtered c4m written with `Marshal` therefore read back at other
paths, and materialised there: applied with `c4 patch`, the c4m
`FilterByPath("*.exr")` gave for a scan holding `shots/s010/a.exr` and
`shots/s010/b.exr` wrote `a.exr` and `b.exr` at the root of the
destination folder, exit 0. Measured with the v1.0.26 tag's library, on
a scan of `top.exr`, `docs/readme.txt` and `shots/s010/{a,b}.exr`,
`shots/s020/c.exr`:
- `FilterByPath("*.exr")` gave `top.exr` at depth 0 and the three frames at
  depth 2, written four spaces in; read back, they are children of the
  file `top.exr`;
- `FilterByPrefix("s0")` gave `s010/` and `s020/` at depth 1 under no
  directory;
- `FilterByPrefix("shots/")` matched the bare name, not the path, so it
  gave the folder line alone.

Now both give the c4m of the filesystem holding exactly the selected
entries and every directory above one, as `c4 intersect` does. Each entry
is the source's line. A directory has the source's mode; its size and C4 ID
are derived from what the result holds. An unchanged directory keeps its
stated time, a changed one takes the time of the call, and one left with
nothing is size 0 with the empty listing's C4 ID. `FilterByPath` still
matches the bare name (`path.Match`, whose `*` doesn't cross `/`, so a
pattern selects a directory only if it ends in `/`). `FilterByPrefix` now
matches the full path, as its documentation said: `FilterByPrefix("shots/")`
keeps `shots/` and everything under it. `DiffResult`'s parts are documented
as sets of differences, not c4m files to write; use `PatchDiff` for a c4m
of a change.

### ⚠ `c4 id -s` and `c4 patch` went on after their store's write barrier failed

`c4 id -s` stores in a batch and makes it durable with one write barrier
before it prints the C4 ID. Through 1.0.26 a barrier that failed only
warned ("Warning: store sync: …"), and the run went on: `stored: <ID>`,
the C4 ID of stdin, or the c4m, with exit 0, while the store held none
of it, so `c4 cat` of the claimed ID said "content not found" (measured
on 1.0.26 with a store whose shard folder refuses the barrier's rename:
`c4 id -s` of a file, a c4m, a folder and stdin, and the scanning forms
`c4 patch DIR OUT.c4m`, which wrote OUT.c4m, and `c4 patch SRC DEST`,
which went on to build DEST). Now a barrier that fails ends the run
before anything is claimed: exit 1, nothing on stdout, no c4m written,
and for `c4 patch SRC DEST` before DEST is touched, with "Error: the
store's write barrier failed; nothing claimed: <error>". The objects the
barrier couldn't publish stay in the store's temporary files, as before.

`c4 patch` also runs a barrier after it has changed the destination, for
what it stored during the run (with `-s`, each file's bytes before its
removal). Through 1.0.26 a failure there was a warning printed before the
result (measured on 1.0.26: exit 0, "Reconciled d/: 1 created 1 removed",
the removed file's bytes left only in a temporary file). Now the result
and the prior-state line are printed first, both true, since the
capture's own barrier ran before the apply, and then the run ends with
exit 1: "Error: d/ was changed; the store's write barrier failed after it:
<error>; nothing stored during the run is claimed (files reported kept
above are still in d/)", or, when the apply changed nothing, "the store's
write barrier failed after an apply that changed nothing in d/". Once a
barrier has failed, its objects stay queued and every later barrier in
the run fails on them too, so the files removed after it are kept as
well. A file whose bytes couldn't be stored is kept
and reported as such (see "A removal could delete a file whose bytes were
never stored" below). Nothing is undone.

### ⚠ A destination folder the planner couldn't list was planned as if it were empty

`reconcile.Plan` walks the destination to compare it with the
description, and through 1.0.26 it skipped any folder it couldn't list.
So nothing under such a folder was known: every file the description
lists there was planned as a create, and no file the description doesn't
name was planned for removal. A caller that plans and applies directly,
as c4sh and the operator do, was then told the folder was reconciled
while it still held files the description doesn't name (measured with a
folder made mode 000 holding one such file: three operations planned,
then "0 created, 0 removed", no error, the file still there). With
released c4sh 1.0.26, `c4sh cp x.c4m: DIR/` onto a folder holding such
an unreadable subfolder exits 0, prints one "permission denied" line for
a file it tried to create under that folder, and leaves the files the
description doesn't name. `c4 patch` never met this: its own scan of the
destination refuses such a folder first.

Now the plan is refused before anything changes, naming each folder:
"can't read the folder PATH: open PATH: permission denied". A folder
whose names can be read but whose entries can't be examined is refused
the same way. An entry that vanishes while the planner walks (a file
renamed away between its folder's listing and its own examination) is
absent, not unreadable, and refuses nothing, as before. A folder the planner can list but not write (0555) is
planned and worked in as before. A listed file whose content can't be
read is unchanged: it is planned as a create from the description, which
`c4 patch`'s default refuses before writing ("not stored: …:
unreadable"), and which `--no-store` carries out, making the file equal
the description, as for any file that differs. Exit codes, exported names
and C4 IDs are unchanged.

### ⚠ `c4 patch` reported a store it couldn't read as lacking the content

Through 1.0.26, `c4 patch` asked each content source only whether it held
an object, and a store that couldn't be read answers no. So content a
store held but couldn't serve was reported as "Missing content for N
entries", the same words as content no store holds (measured on 1.0.26
with the store's folder mode 000). And where the store said it held an
object and then refused the read (the object file itself mode 000), the
create failed with "file does not exist". Nothing was lost: both runs
exit 1, the first having changed nothing.

Now "Missing content" is said only when every source reports the object
absent. Content a source couldn't read refuses the run before anything
changes, naming each C4 ID and the source's own error ("Error planning
reconciliation: can't read the content of 1 entry: <C4 ID>: open …:
permission denied"), and a create that fails names the error the source
gave. An object a source says it holds and then refuses still fails in
the apply, as before, leaving the files before it written; the error now
says why. Exit codes are unchanged. This relies on an S3 store's 404 and
a multi-store's "in no store" reading as absent, which they do on this
line.

### With several stores, one that couldn't read an object was reported as not holding it

With several stores configured (`C4_STORE=A,B`), an object held only in a
store that couldn't read it was reported as "content not found", the same
words as for an object no store holds. Measured through 1.0.26 and on this
line: with B's folder for the object unreadable, `c4 cat <ID>` printed
"Error: content not found for <ID>". The lookup asked each store whether it
held the object, and a store that couldn't tell answered no.

Now each store is asked to open the object. The first that opens it serves
it; if none does, the first error other than "not found" is printed ("Error:
can't read <ID> from the store: …"), and "content not found" means every
store reported the object absent. Exit codes are unchanged.

### `c4 patch --dry-run` listed the same plan in a different order from run to run

`reconcile.Plan` listed most kinds of operation in Go map order, so two
plans of one input could list them differently, and `c4 patch --dry-run`
printed the same operations in a different order on every run; the
"Missing content" list of a refused run did the same. Now each kind is
listed in one order (by depth where the order matters, then by path), and
so is the missing content. The order between kinds, and what Apply does
with each, are unchanged; the printed changeset and the prior state were
already the same from run to run. **No C4 ID changes.**

### `c4 patch` names the entries it leaves for unknown content

An entry with a null C4 ID is content the c4m doesn't know. `c4 patch
FILE DIR` leaves it as it is (it creates nothing for it and never
overwrites an existing file), and through 1.0.26 nothing named it: a
metadata scan patched into an empty folder created the folders, none of
the files, and said only "Reconciled". Now one stderr line names them,
with the count and the first five paths, in the form of the normaliser's
`normalized:` lines: `skipped: DIR/: 3 entries with a null C4 ID, left as
they are: sub/x.txt, sub/y.txt, top.txt`. rc, stdout and what is
written are unchanged. **No C4 ID changes.**

### ⚠ A folder to remove that couldn't be examined was counted as skipped, with no error

`reconcile.Apply` removes a folder the target doesn't name only when it is
empty. When it couldn't read the folder (a folder above it had become a
file after the plan, or the folder couldn't be read), it counted it as
skipped and reported nothing, so a caller saw success with the folder
still there. Now the folder is kept and the error names it, as a file
removal has since #233. A folder that isn't empty is still kept and
skipped, by design, and one already gone is still skipped. `c4 patch`
refuses an unreadable destination folder at its scan, before planning;
this reaches callers that plan and apply directly. **No C4 ID changes.**

### ⚠ Planning changed folder times, and a refused run left the destination changed

A real `reconcile.Plan` (every `c4 patch FILE DIR`, `c4sh cp x.c4m: DIR`)
measures whether a destination folder takes two sibling names for one
(README.md and readme.md, the two Unicode spellings of é, ß and ss) by
making and removing a throwaway folder inside it. Through 1.0.26 it did
that in every folder whose target listed two or more children, and left
each at the time of planning. So re-planning a tree already in its
described state was not empty (a settled tree of 1000 folders planned 1000
`chtimes` after 1001 probes), and a run refused for missing content exited
1 with the destination's folder times changed, so a rescan no longer
matched it. Now a folder is probed only where the target gives it a name
it doesn't already list under exactly that spelling (nothing is predicted
about how any file system folds; wherever a new name is placed, the folder
is measured as before), and a probed folder is given its time back. A
settled re-plan probes nothing and plans nothing, and a refused run leaves
the destination as a scan saw it. A probed folder's access time becomes
its modification time and its change time moves; neither is recorded by
c4. **No C4 ID changes.**

### ⚠ `c4 diff` wrote a null C4 ID for a file it couldn't read, without a word

`c4 diff GUIDE DIR` (and `c4 diff DIR GUIDE`, and the directory of
`c4 diff -r`) recorded a file on a directory side that couldn't be opened
or read with a null C4 ID, and wrote it into the patch as a change, with
exit 0 and no message. A patch someone applies could then carry it. Now
such a file is named on stderr ("partial: b.txt recorded with nulls
(unreadable)") and the run exits 2, as `c4 id DIR` already does. The patch
is still written. **No C4 ID changes.**

### A scanned file whose re-read failed kept its first read's C4 ID

A scan re-reads a file whose time is within the second it started, until
the file holds still. When that re-read couldn't open or read the file,
its time was recorded null but the C4 ID from the first read was kept,
though the bytes may have changed in between. Now the ID is recorded null
too, as for a first read that fails. **C4 IDs change only for such a
file:** its ID is null where it was the first read's.

### A store that couldn't be read was reported as lacking the content

`c4 cat`, `c4 patch -r` and `c4 diff -r` said the object was "not found"
for any store failure, and a listing the store couldn't read was reported
as "not in store", so a refused run blamed missing content. Since the store
carries its read errors (#235), the difference is known: measured with a
store whose folder for the object can't be read, `c4 cat <ID>` printed
"Error: content not found for <ID>".

Now "not found" (and "not in store") is said only when the store reports
the object absent (`fs.ErrNotExist`). Any other failure is printed as the
store gave it: "Error: can't read <ID> from the store: open …: permission
denied", and for a listing "can't read it from the store: …". `c4 patch -r`
and `c4 diff -r` read the stored state instead of asking `Has`, which
answers false for a store it can't read. A store made of several stores
now reports an object none of them holds as `fs.ErrNotExist` too, and an
S3 store reports a missing object (HTTP 404) the same way; any other S3
refusal is printed as an error. Exit codes are unchanged.

### ⚠ `reconcile`'s planner built a folder carried by reference empty

`reconcile.Plan`, which every materialiser calls (among them `c4sh cp
x.c4m: DIR`), left a folder carried by reference (its line with its C4 ID,
no children listed) as it found it. Into a new destination such a folder
was built empty, and an existing one kept whatever it held, with the apply
reporting success. `c4sh cp` of `c4 cat <folder ID>` output wrote only the
top-level files, exit 0, whether or not the store held the listings. The
fix for `c4 patch FILE DIR` (below) was in the CLI alone. Now `Plan` builds
such a folder through the same expansion `c4 patch`, `c4 patch -r` and
`c4 cat -r` use, the only one in core. It tries, in order: the
destination's own folder, when the C4 ID derived from what is under it is
the line's (it needs no change); the store, whose object must hash to that
C4 ID; otherwise the listing is missing content, its C4 ID is in
`Plan.Missing`, and nothing is planned. A listing the store holds but
couldn't read is not missing: `Plan` refuses with the store's error,
naming the listing's C4 ID ("can't read the content of 1 entry"), as it
does for unreadable content (corrected before release: it was first
reported in `Plan.Missing`, so a direct caller took an unreadable store
for an absent listing). To match the destination, `Plan`
scans the folder there, hashing every file under it. A stored listing
whose bytes are not its C4 ID is now an error before it is parsed. Nothing
new is exported, and `c4sh` needs no change. **No C4 ID changes.**

### ⚠ Renumbering a frame sequence could lose frames' contents, and the printed revert could not restore them

Renumbering a sequence with `c4 patch` (100 frames `shot.0001`–`0100`
patched to `shot.0002`–`0101`, the same contents) exited 1 and left about
a third of the frames' contents in no file and not in the store, while it
printed "prior state stored"; the revert it printed failed for them. It
happened at the default settings, renumbering by one in either direction
or by more. The same loss hit any patch that gives a file's bytes to
another name while that name's old bytes go to a third: a swap or a
rotation of names lost them with one worker (`GOMAXPROCS=1`, or one CPU),
and with more such files than workers (rotating 64 names on 16 CPUs lost
18 to 22 of them); and a move onto a name whose old bytes another file
needed lost them every time, with the store or without. `c4sh cp x.c4m:
DIR` lost them through the same code. A copy read its source after
another write had already replaced it.

Now no operation destroys a file whose bytes a copy in the plan still
reads: before anything is overwritten, moved away or removed, those bytes
are kept as a hard link (or, where the filesystem has none, a verified
copy) in a hidden folder beside the file, read from there, and removed
once they are in place. Should a copy still fail, they stay there and the
error names them. A removed file whose bytes two names need is now moved
to one and copied to the other; it was moved twice, and the second move
failed. And the prior state a patch captures now also stores a file's
bytes when its name is overwritten and no name keeps them in place, so the
printed revert always has them; a rename or an ordinary edit stores what
it did before. **No C4 ID changes.**

With a store, that capture has a cost: an in-place renumber first copies
each overwritten frame's bytes into the store. Renumbering 100 frames by
one took the store from 0 objects to 100. `--no-store` skips the capture,
and is safe here because the staging keeps every needed byte until it is
in place: the same renumber left the store at 0 objects and every frame's
contents at its new name.

### ⚠ A removal could delete a file whose bytes were never stored

`c4 patch` stores the destination's prior state before changing it, and
with `-s` it also stores each file's bytes as the file is removed. Both
could delete a file whose bytes never reached the store, and then print
"prior state stored" and exit 0. This applied to all three reconcile
forms (`c4 patch FILE DIR`, `c4 patch DIR DIR` and `c4 patch -r`), with
or without `-s`:
- **A store that refused the object** (a read-only shard, say): the
  capture's write barrier failed with only a warning. The store counted
  the unpublished object as held, so the file was removed, and its bytes
  were left in a temporary file inside the store that no C4 ID reaches.
- **A folder at the object's path in the store:** the store counted it
  as the object. Nothing was stored and there was no warning.
- **A file the destination scan couldn't read:** the capture skipped it
  as having nothing to store, and the reconcile removed it.

Now, before anything in the destination changes, the bytes of every
file the reconcile will remove or overwrite are in the store: the
barrier has succeeded, and each is then read back from the store and
checked against its C4 ID. Otherwise the run stops having changed
nothing and exits 1 with "Error: prior state not stored, nothing
changed: …", naming each file ("not stored: PATH: unreadable", "…: the
store's write barrier failed", "…: not readable back from the store (C4
ID): …").

With `-s --no-store` there is no capture, and the removal's own store
step decided. A failed store was reported and the file removed anyway,
and a file that couldn't be opened was removed silently. Under
`reconcile.WithStoreRemovals`, a file is now removed only once its bytes
are in the store: the bytes on disk are hashed at removal time and
stored unless the store holds them, a store that batches writes is
synced first, and anything that prevents that keeps the file. The error
names it ("kept PATH: its bytes could not be stored before removal: …"),
the folders above it stay, and `c4 patch` exits 1. `Apply`'s signature
and its error are unchanged: a kept file is an entry in `Result.Errors`,
it is not counted in `Removed`, and a folder kept because it still holds
such a file is counted in `Skipped`. The store-before-removing option
has carried this since 1.0.0. A folder at the object's path no longer
defeats it (next entry).
**No C4 ID changes.**

### ⚠ A directory at an object's name in the store read as the object

A tree store took anything at an object's path for the object. With a
directory there, `Has` said the object was held, `Put` stored nothing and
reported success, and `Open` opened the directory. So through 1.0.26
`c4 patch`, whose prior-state capture asks `Has` first, skipped storing the
only copy of a file it then removed, and printed "prior state stored", exit
0; the printed revert failed ("is a directory"). On this line the capture
reads each object back (previous entry), so those runs now stop, but
`c4 patch -s --no-store` still asked only `Has` before removing: measured
before this change, with a directory at `<store>/<ID>`, all three reconcile
forms removed the only copy and exited 0.

Now an object is a regular file. A directory, a link to a directory or a
named pipe at an object's path, exact case or under a case-folded shard,
holds none of its bytes:
- `Has` and the store's lookups say not held;
- `Open` says not found, and never opens it (opening a named pipe would
  block);
- `Put` tries to store the object and reports when it can't.

A real copy elsewhere is still found. `c4 patch -s --no-store` now keeps
such a file, names it and exits 1.

### ⚠ A store reported an object it held as absent

A tree store answered "no such file or directory", and `Has` false, for an
object it held, when the stat of a shard directory, or of the object file
itself, failed with an I/O or permission error. Measured on this line: a
store at split threshold 2 holding 40 objects, with the top shard
directory's stat failing with EIO, gave `Open` "no such file or directory"
(`fs.ErrNotExist` true, `EIO` false). The lookup stopped its descent at
such a directory as if it didn't exist, and the search for the object
skipped it. This contradicted `Open`'s own contract: not found only when
the search finds no copy, and any other failure returned as it is.

Now a stat that fails other than not-exist is carried. When no copy is
found, `TreeStore.Open` returns the first such error, so
`errors.Is(err, fs.ErrNotExist)` is true only when the object is absent,
and a caller can tell absent from unknown.

`Has` keeps its signature. It can't say "unknown", so it still answers
false in that case, and its documentation now points to `Open` for the
three-way answer.

A copy found anywhere is still found, case-collided shard directories
included, and an ID the store doesn't hold is still not found.

### ⚠ A tree holding a symbolic link didn't round-trip: a link's own time is now set

`c4 patch FILE DIR` (and so `c4sh cp x.c4m: DIR`, which materialises
through the same code) created each symbolic link and never set the
link's own time, which a c4m records like any entry's. So no tree holding
a link read back as its description: the rescan carried each link at the
time it was written, with exit 0 and "Reconciled … created". Now a link
takes its recorded time, set on the link itself without following it, so
the target's time is left as it is. On darwin this uses `O_SYMLINK` with
`futimes`, on linux `utimensat` with `AT_SYMLINK_NOFOLLOW`, and on Windows
`CreateFile` with `FILE_FLAG_OPEN_REPARSE_POINT` and `SetFileTime`, all
through the standard library, with no new dependency. As for a file, a link
created from a null time takes the epoch, which scans back as null, and an
existing link keeps its time where the description's is null. On a
platform outside the release targets, where the standard library offers no
such call, the link is written and the apply names it as an error instead
of reporting success. A link's mode is left as before: it is recorded as
read, and not set. The maintainer asked on 2026-07-29 that this be resolved
with priority, and chose on 2026-10-03 to keep a link's time and set it.
**No C4 ID changes.**

### ⚠ `c4 patch FILE DIR` built a folder carried by reference empty, and reported success

A c4m may carry a folder by reference: its line with its C4 ID, and no
children listed under it. `c4 cat <folder ID>` writes this form, and so
does `c4sh cp` from that output. `c4 patch FILE DIR` built such a folder
empty and exited 0. The changeset it printed still stated the folder full,
and a rescan of what it built gave a different description. Into an
existing folder it reported success and left that folder's contents as
they were. It did this whether or not the store held the folder's
listing, and at any depth. Now the listing is found where its C4 ID is. A
folder the destination already holds, by the C4 ID derived from what the
destination scan lists under it, needs no change. Any other folder is
built from its listing in the store, fetched as `c4 patch -r` and
`c4 cat -r` fetch it, nested folders included. A listing found in neither
place is missing content: `c4 patch` exits 1 before writing anything, with
"Missing content for N entries:" and "the listing of PATH (C4 ID)", as for
a file's missing content (ruled 2026-11-13: "You can't expand a sequence
if you don't have a description of its contents, this is the same for any
content."). **No C4 ID changes.**

### ⚠ `c4 cat -r` and `c4 patch -r` dropped folded ranges' ID lists

The expansion `c4 cat -r`, `c4 patch -r` and `c4 patch FILE DIR` share
rebuilt the description without the inline ID lists of its folded ranges.
`c4 cat -r` of an `-S` scan wrote each range without its list, and where
no store held the list, its frame IDs were lost (ruled 2026-11-13: "it is
an error to drop the frame IDs in any context"). Now a list the input holds
inline stays with its range. A folder's stored listing holds its ranges by
reference, with each list stored apart under the range's C4 ID; expanding
the folder now inlines that list from the store, as the folder's own
listing is inlined (ruled the same day: "Everything that you would expect
of the creation and retention of that subdirectory c4m file you would also
expect of the frame id list"). The input's list comes first, then the
store. A list in neither place leaves the range one folded line, with
nothing refused. So `c4 cat -r` and `c4 patch -r` output gains a list line
per folded range whose list is held. `c4 cat -r <root>` of a stored `-S`
scan is now the scan's own text. **No C4 ID changes**: a list line is not
part of a description's identity (measured: the same description ID with
and without the lines).

### ⚠ A folder's time is never filled from its contents

A folder's (directory's) timestamp is its own, and a null one now stays
null. Through 1.0.26 a null folder time was filled with the newest time
among the files and folders under it (`c4m.PropagateMetadata`), and that
fill reached the scanner, `c4 id -s`'s store pass, `Manifest.ComputeC4ID`
and `reconcile.Distribute`. Ruled by the maintainer, 2026-11-24: "do not
fill null with content times. I suppose we simply have to leave it null,
but it shouldn't really come up like that." Sizes are still derived from
children and still nil-infectious; C4 IDs are still derived from listings.

**C4 IDs change** for any tree where a folder's time reads null and has
children listed under it. Measured on this line before and after:
- **A scanned folder whose own mtime is inside the epoch second** (for
  example after `TZ=UTC touch -t 197001010000 dir`): `c4 id` and `c4 id -m m`
  used to write it with its newest file's time; now they write `-`. Its own
  C4 ID is unchanged. Its parent's size drops by 19 bytes, the difference
  between a written time and `-` in its listing line, and the parent's C4 ID
  changes, and so on up to the description ID.
- **A c4m with a null folder time over listed children**, made with the
  c4m API or by another tool: its description ID used to be computed as if
  the folder carried its newest child's time, so it equalled the ID of a
  different c4m that states that time, and `c4 id -s FILE.c4m` stored
  that other listing under it. Now the ID is the listing as written.
- **`reconcile.Distribute`** wrote the filled time onto every copy of such
  a folder; now the copy takes its source folder's own time, the epoch.

**Unchanged:** a scan of a tree whose folders have ordinary times gives
byte-identical output, in every mode and with `-S`, because no fill
happened there. A structure scan (`-m s`) is unchanged.

The round trip now holds for a null folder time: `c4 patch FILE DIR` of a
c4m with a null folder time creates the folder at the epoch, as it already
did, and a rescan now reads it back as `-`, so the text and the C4 ID match
the c4m it came from. Before, the rescan wrote the newest file's time.

A folded range's timestamp ("most recent modification time among all
members") is not a folder's and is unchanged.

### ⚠ `c4 id -s` to an S3 store claimed content it never stored

The S3 store's HTTP client followed redirects. A store, proxy or
endpoint that answered a PUT with 302 turned it into a body-less GET,
whose 200 was taken as the upload. A 307 sent the bytes to whatever host
the Location named. Either way `Put` returned nil, and `c4 id -s`
printed `stored: <ID>` and exited 0 while the store held nothing; `c4
cat` of that ID then said "content not found". A HEAD, GET or DELETE
answered with a redirect was followed too: `Has` and `Open` could answer
from another host, and `Remove` could report a delete that didn't happen.
Now the client follows no redirect. A 3xx is the store's answer, and
every operation that checks the status refuses it with an error naming
it, so nothing is claimed.

With no endpoint, a request now goes only to its bucket's own AWS host,
`BUCKET.s3.REGION.amazonaws.com`, or isn't sent. Before, a region such as
`x@HOST:PORT/`, or a bucket given to `NewS3Store` such as `evil.example/`
or `evil@bkt`, could move the request to another host or to another
bucket, signed for it. Stores with their own endpoint (`endpoint=` or
`C4_S3_ENDPOINT`) are untouched. **No C4 ID changes.**

### ⚠ `c4 intersect` gives the c4m of the new filesystem

Both `c4 intersect id` and `c4 intersect path` made up every folder above
a match with a null mode, size and time, and `path` matched files only, so
a folder named alone selected nothing. Now the output is the c4m of the
filesystem holding exactly the matched entries, as the second argument has
them (ruled 2026-11-24: "you want a new filesystem that represents the
intersection"): every folder above a match is present, with the second
argument's mode, and its size and C4 ID derived from what the output holds.
A folder named alone is kept as an empty folder (size 0, the empty
listing's C4 ID); name a folder's paths to take its contents. A folder the
operation makes or changes has the operation's time, one instant per run
(ruled 2026-11-24: "now is the mod time of a c4m being created now unless
the specific item in question has a known other value"), so the same
intersect run at two times gives two C4 IDs. An entry carried over keeps
its stated time, a null one included. A folder identical to the same
folder in either input (its derived C4 ID equals that input's for it) is
unchanged and keeps that input's stated time, null included, the second
argument's first. No folder time is derived from contents. Unchanged:
naming some frames of a folded range selects nothing of it, and matching
nothing gives the empty c4m. **Every intersect output with a folder in it
changes.**

### `c4 id FILE.c4m` re-derives folder values ⚠

`c4 id FILE.c4m` fixed form only: a null or stale folder size or C4 ID
passed through as written. It now does the tree walk (asked for
2026-11-03: "we should have the normalizer do the tree walk fixes as
well"). Every folder whose children are listed is re-derived, deepest
first, by the derivation the store pass already used, as the
specification's "Directory Sizes" and "Computing Directory C4 IDs" state
it. A null size or C4 ID the children determine is filled. A stale one is
corrected, and each stated value replaced is named on stderr
(`normalized: FILE: PATH: size OLD -> NEW`), stdout staying the c4m. A
stated size over a child with a null size is re-derived to null and
reported (ruled 2026-11-03). A folder's time is left as written ("Directory
Timestamps"). A folder listed without children keeps its stated values. A
folder over a child with a null C4 ID keeps its stated C4 ID, as before:
that case is still open. A file is never rewritten (ruled the same day:
no `-w`); to check one, compare: `c4 id F.c4m | cmp -s - F.c4m`. Every
description this line's own commands write comes back byte for byte.
**C4 IDs change only for descriptions that held a stale or null folder
value.**

### ⚠ A chain of two or more sections over a base: resolved in full, or refused

A c4m whose first line names a base (the prior block it refines) and that
holds two or more sections was neither resolved nor refused, against the
entry below ("A c4m whose first line names a base is resolved from the
store, or refused"). The decoder dropped the base as soon as it applied a
second section. So `c4m.ResolveBaseID`, `c4m.DecodeResolved`, `c4 id`,
`c4 diff`, `c4 merge`, `c4 intersect`, `c4 explain`, `c4 log`, `c4 split`
and `c4 cat -e`/`-r` all took the file's sections alone, without the base,
for the whole tree, and exited 0. Only `c4 patch` was right. Measured on this
line: three scanned states t1..t3 over a stored t0, each chain the
concatenation of `c4 diff` outputs, and `c4 id` of the two-section chain
printed t2 without t0's file.

Now the base and each section in turn are applied, the way `c4 patch`
resolves a chain:
- **The library** resolves the base from the source, then applies every
  section onto the state the ones before it made, by the same C4 ID as
  `c4 patch`. This covers `ResolveBaseID` and `DecodeResolved`.
  `Decode` alone refuses two or more sections after a
  base, naming the base, rather than return them without it.
  Before, folding the sections into one patch would also have turned a
  section that puts back an earlier change into a removal.
- **`c4 log`** lists the base as layer 0 and each section as a state over
  it. The numbers stay the file's own, as `patch -n` and `split` count them.
- **`c4 split`** writes "before" as the base plus sections 1..N, the same
  state as `c4 patch -n N`.
- **`c4 cat -e`/`-r`** show the resolved tree.
- **A stored prior state** read back by `c4 patch -r` or `c4 diff -r`
  resolves from the store.
- **Refusals.** `c4 id`, `diff`, `merge`, `intersect` and `explain`, which
  never read the store, refuse the file, naming the base, as they already
  refused one section. So does a description read from stdin. Every reader
  refuses, naming the base, when the store doesn't hold it.

Interior boundary IDs are still read as boundaries and not checked. A file
with no base, or with one section after its base, resolves as before.

### `c4 patch` writes folded ranges as their frames ⚠

A description scanned with `-S` holds folded ranges, and `c4 patch` of it
into a folder exited 1 with "Missing content for N entries", naming each
range's own C4 ID, even when the store held the range's ID list and
every frame (measured on this line). Nothing was written. Now a range is
written as its frames: its ID list is read from the description when
inline, or from the store by the range's C4 ID, as a subdirectory's
listing is; each frame is named by the range expression and written with
the range line's mode and timestamp. So `c4 id -S -s tree/`, `c4 patch`
into an empty folder, `c4 id -S` again gives the same description ID
(ruled 2026-11-20: "We do however NEED to have proper round trip for
folded ranges"). It holds for null-dated ranges too, with the change
below. A range with no list anywhere is still refused, exit 1, nothing
written, and the message now names what is missing: "the ID list of
NAME (ID)". A folded range of symbolic links is refused: a folded line
records the members' targets as one range expression (or `...` when they
differ), not one target per member, and this version does not write links
from it. **No C4 ID changes.**
New shared vector `c4m/testdata/range-roundtrip-vector/`, written by the
library on this line (`design/folded-range-round-trip.md`).

### ⚠ A folder recorded read-only is patched with its contents

A folder recorded read-only (`r-xr-xr-x`) was created empty: `c4 patch`
could not write its contents. Every folder recorded without owner write
fails this way, 0555, 0500 and 0000, in every release from 1.0.0 through
1.0.26: the code is unchanged since 1.0.0 (6a6e6cf), and it was measured
on 1.0.26 and on this line before the change. Patching into a target
folder that did not exist yet was worse: the target itself was made
read-only first, and nothing at all was written. The cause was the order of
the work and one call: a folder was made with its recorded mode before its
contents were written, and `MkdirAll` gave every missing parent, the target
included, that same mode. A folder that already existed read-only also
refused files written into it or removed from it.

Now a folder is made writable and searchable by its owner while it is
filled, missing parents get the default mode, and an existing folder that
lacks owner write is opened for the work inside it. The destination itself
is never opened: it is not in the description, and a read-only destination
is the user's own statement, as it is to cp, rsync and tar, so a patch
that must write into one fails before anything is written, naming it.
Every folder's recorded mode (or, for one the description leaves alone,
its own mode) is set after its contents, deepest first, and its recorded
time last, as before. If a run fails partway, a folder may be left
owner-writable, the safe direction, and the error names each folder whose
mode was not set back; a folder the same run removes is not set back and
not named. `reconcile.Distribute` made the same read-only copy
of a read-only source folder, and copies its contents first too. No C4 ID
changes. (#220)

### ⚠ Behaviour change: `c4 patch` creates a file or folder from a null timestamp at the epoch

A description can leave a timestamp null (`-`): `c4 id` writes one for a
file or folder dated at the Unix epoch, and a metadata or structure scan
(`-m s`) writes them throughout. When `c4 patch` (or `c4 patch -r`)
created a file or folder from such an entry, it left the time of the
moment it wrote it, so the folder scanned back as a different
description and the materialisation did not round-trip. **Now a file or
folder that the patch creates from a null timestamp is set to the epoch,**
which scans back as `-`, so the folder reads back as the description it
was made from. A path that already exists keeps its own time: a null
never overwrites. A stated timestamp is set as before.

**What changes for you:** files and folders that `c4 patch` creates from
null-dated entries now carry 1970-01-01T00:00:00Z instead of the time of
the patch, including every file created from a `c4 id -m s` description. If you relied on such files carrying the time they were
written, set the time yourself afterwards (`touch`). This is the rule for
materialising a null timestamp. `TestPatchCreatesNullTimestampsAtTheEpoch`
fails without it.

### SafeName's printable test is pinned to Unicode 17.0.0 ⚠

SafeName wrote a code point as itself when `unicode.IsPrint` said it was
printable, and that followed the Unicode tables of whichever Go built the
binary. Measured on this line: Go 1.16 (Unicode 13.0.0) escapes 15,933
code points that 17.0.0 calls printable, U+0870 for one, and Go 1.21
(15.0.0) escapes 10,615; no code point goes the other way. The test is now
a table pinned to Unicode 17.0.0
(`c4m/testdata/safename-vector/printable-17.0.0.txt`, 741 ranges,
generated by `c4m/gen_printable.go`), which every implementation embeds
rather than asking its runtime. **Who is affected:** a `c4` built with a
Go release whose Unicode tables predate 17.0.0 escaped names the current
Unicode calls printable, so one tree had two C4 IDs depending on the Go that built the
binary. In such a binary a name holding one of those code points is now
written as itself where it was escaped, so its C4 ID, and the IDs of the
directories above it, change. The released 1.0.26
archive and Homebrew binaries, built with Go 1.27 (Unicode 17.0.0),
already wrote names this way, so for them nothing changes. The 1.0.26
container images were built with Go 1.24 (Unicode 15.0.0) and escaped
those code points, so there a name holding one gets a new C4 ID, and so
do the directories above it. From 1.0.27 the Go version a binary is
built with no longer changes how a name is written. Non-ASCII spaces (U+00A0, U+202F, U+3000 and every other space
separator but U+0020) and code points unassigned in 17.0.0, such as
U+0378, were escaped and stay escaped. With the ports' matching changes,
every implementation writes a name as Go does. The shared vector is
`c4m/testdata/safename-vector/`. Decided 2026-11-16; reversible.

### ⚠ `c4 id -s` never names content the store doesn't hold

`c4 id -s` could print and store a description naming a C4 ID the store did
not hold, and exit 0. A later `c4 cat` of that ID failed. Measured
2026-11-16 on this line:
- a file removed between the scan and the store pass was skipped silently;
- a file rewritten in that window was nulled, but the directories above it kept IDs derived from its old bytes;
- an empty directory's listing (the empty content) was not stored unless an empty file happened to store it;
- every failure to write to the store printed a warning and the run went on.

Now:
- **A file the store pass can't take** (gone, unreadable, or no longer the bytes the scan hashed) is recorded as a scan that could not read it records it. Its C4 ID is null, and the directories above it are re-derived (their size by `PropagateMetadata`, their ID from their listing). stderr says `partial: PATH recorded with nulls (WHY)`, and the run exits 2.
- **A folded range** with such a member is unfolded, that member null, as a scan would record it. Its other frame IDs are kept.
- **A store that can't take an object ends the run**, exit 1, with nothing reported.
- **Empty listings are stored:** the empty-content object is stored whenever a description names it.

**Exit codes change** for those runs: 2 where a file was given up, 1 where the store failed; before, both were 0. Tests drive the window between the scan and the store pass through a hook built only into test binaries (`-tags c4testhooks`). A release binary has none.

### With no store configured, end of input declines the store prompt ⚠

`c4 id -s` with no store configured and stdin at /dev/null (cron,
launchd) read end of input as yes to its "Create ~/.c4/store?" prompt, and
created `~/.c4/store` and `~/.c4/config` without anyone answering
(measured with c4 1.0.26: exit 0, both made). End of input with nothing
read now declines: nothing is created, and the run exits 1 naming
`C4_STORE`. In a terminal the prompt is unchanged. If your store is
configured elsewhere, `ls -d ~/.c4/store ~/.c4/config` shows whether an
earlier run made one. (c4 #187)

### A printed ID never rests on a name that isn't on disk ⚠

**Data loss fixed.** When a snapshot stored nothing new, because every
object was already in the store, its barrier did nothing. If another
process had just stored an object and hadn't made its name durable (it
stores without syncing, or it died before its barrier), `c4 id -s` skipped
that object and printed the ID, while the object's name could still
vanish in a power cut. A `SyncEach` store's own Puts made their bytes
durable but not their names. Now every name a writer relies on, published
or skipped, is synced before the ID can be printed. The barrier syncs each
such directory once per batch, `SyncEach` syncs before `Put` or `Create`'s
`Close` returns, and `SyncNone` stays atomic and not durable, by choice.
`TestSkippedObjectSurvivesAPowerCut` fails without the change. (c4 #203)

### The batch barrier makes the names it publishes durable ⚠

**Data loss fixed.** `c4 id -s` stores in a batch, runs the barrier, then
prints the snapshot's ID. On this line the barrier flushed the device,
renamed each object to its C4 ID, and returned without syncing a single
directory. A name is a directory entry, so every object the batch had just
published could vanish in a power cut after the ID was printed. Now every
directory the barrier renamed into, the shard directories it made, and
their ancestors up to the store root get a plain fsync after the renames,
then one more device flush. The ancestor walk is bounded by the store
root, which is cleaned on open, so no spelling of the root can make the
barrier open directories above the store.
`TestBatchPublishSurvivesAPowerCut` models the cut: every entry not
synced since it appeared is lost, and `c4 cat` of each object must still
find it. It fails with the old barrier.

### Repairing a chain an older `c4 diff >>` grew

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
state, without the history. The repair deletes nothing else: a decoder
reads a line of exactly 90 characters as a bare C4 ID and a longer one as a
range's ID list, and the shortest list, two members, is 180 characters.
`TestTrailingIDRepair` runs this text over the 1.0.24 chain and a chain
1.0.26 grew with two appends (both in `c4m/testdata/legacy/`), and four
healthy files, and checks that `c4 patch` flattens each chain unrepaired.

### ⚠ A time inside the epoch second is null: one description ID again

**c4's scan was not a fixed point of its own normaliser.** For a file
timed inside the epoch second (an mtime of 0.5 s, say), `c4 id dir/`
wrote `1970-01-01T00:00:00Z`, and `c4 id` of that output rewrote the line
as `-`. A parent directory kept the size and C4 ID derived from the
literal line (measured: `sub/` 135 and c44pHX… where its listing as read
gives 116 and c42p6g…), so a directory's description ID differed from the
ID of the c4m that describes it. Every null test compared the unfloored in-memory time with the
epoch, so the entry was not null, and its line was written
`1970-01-01T00:00:00Z`, which reads back as null. The new
`Entry.TimestampIsNull` floors to the second before comparing, and all 16
null-time tests use it. **C4 IDs change** only for trees
holding a time in (0, 1) s after the epoch. New shared vector
`c4m/testdata/epoch-second-vector/`.

### A store shared by several processes no longer loses objects to a split ⚠

**Data loss and correctness fix.** A local store (`~/.c4/store`, c4git's
`.c4/store`) splits a directory when it passes 4,096 objects, moving the
files one level down one at a time. A lookup went straight to the deepest
level that existed. So while one process split, every other process saw
objects that were present as absent: `Has` false and `Open` "no such
file". A process that was storing an object at that moment could put it
one level too high, where no lookup looked again. `Put` had returned its ID,
and no store could find it. Measured on the code before this change, with
two or more processes on one store:
- during one split, thousands of 12,288 lookups of present objects missed;
- with splits made frequent, about 30% of rounds of 8 concurrent writers
  left objects no store could find.

Now a lookup that misses looks for the object at every level on the way
down. Objects only ever move deeper and the store's directories are never
removed, so it finds every object that exists, during a split, after a
racing write, and after a split cut short by a crash.

The exposure: a store makes its first two splits once, back to back, at
about 4,097 objects (some 120 to 250 snapshots of one repo), and its next at
about 1.16 million. A store used by one process at a time was never
affected. S3 stores don't use this layout.

**What affected users must do: nothing, to read correctly with this
release.** It finds misplaced objects where they are; on 300 damaged
stores it missed none of the 180 objects the old code missed. Older
readers sharing the store (c4 1.0.26 and earlier, and tools built on
that library) still miss them. To fix the layout for them, run
`go run ./hack/storesettle DIR` to list misplaced objects (exit 2 when any
are found), and add `-move` to move them down. `TreeStore.Settle` is the
library call. `Remove` deletes every copy of an object on its path, since
a write racing a split can still leave a second copy with the same bytes.
`Open` searches again when the file it found is moved down before it opens
it. A split now moves only objects: before, it filed every other non-dot
file under a two-character directory, such as `~/.c4/config` in a store
rooted at `~/.c4`, or a file a user left in the store. Decided 2026-11-16;
reversible (`design/store-split-race.md`). `Open`'s search again is bounded at 90 passes, one per
character of a C4 ID, and ends as not found.

**A config the split displaced is read where it lies.** A store rooted at
`~/.c4` itself, named by a hand-written `store = ~/.c4` line in
`~/.c4/config` with `C4_STORE` unset, had that config moved to
`~/.c4/co/config` by the root split. From then on no store was
configured: `c4 cat` said "no content store configured", and `c4 id -s`
in a terminal offered to create `~/.c4/store`, a second store (measured
with c4 1.0.26). Now, when `~/.c4/config` does not exist, `~/.c4/co/config`
is read. It is never written, moved back or removed. When both exist the
root's is read. Decided 2026-11-16.

### On Windows, storing content another process was storing failed ⚠

**Correctness fix.** When two processes stored the same content in one
store at the same moment, the second writer's rename met the first's
object and Windows refused it ("Access is denied"). `Put`, a batch `Sync`
or `Create`'s writer then returned an error for an object that was
stored, and `c4 id -s` reported a store failure. Measured on the code
before this change: about 3% of concurrent Puts of the same content
across eight stores on one directory failed, on every Windows Go version
tested (1.16, 1.21, 1.27), and none on Linux or macOS. The store is
content-addressed, so a name that is already there holds the same bytes:
such a publish now succeeds and leaves no temp file. A failed rename with
nothing at the name is still an error. (c4 #184)

Corrected before release: that change looked for the other writer's
object once, and a refusal can come while the other writer's rename is
still landing, before its object is visible. Measured on Windows with
that change: 1 of 1,920,000 concurrent same-ID Puts still failed. Now a
refused publish looks again after waits of 1, 2, 4 ... 64 ms (127 ms in
all), and `Put` and a batch `Sync` also retry the rename after each wait;
`Create`'s writer outside batch mode only looks again, since its temp file
is already gone. Measured on Windows with this change: 0 of 1,920,000.
A refusal with nothing at the name after the bound is still an error,
the rename's own (a read-only store folder still fails with "permission
denied"), up to 127 ms later than before.

### A shared changeset vector pins every patch writer to `c4 diff`'s bytes

New conformance fixture `c4m/testdata/changeset-vector/`: two states of a nested tree, the changeset between them as
`c4 diff` writes it, and the chain `c4 diff >>` makes. Its MUST rule:
every patch writer, given `base.c4m` and `v2.c4m`, writes `changeset.c4m`
byte for byte (the old state's ID, the patch in canonical order, and no
bare C4 ID after it), and every chain reader resolves `chain.c4m` to
`v2.c4m`. On this line the library derives a directory's C4 ID only by
scanning, so `scan`'s `TestChangesetVectorStates` writes the two states
from trees on disk, and `c4m`'s `TestChangesetVector` writes the
changeset and chain from them. `TestChangesetVectorCLI` runs `c4 diff`
and `c4 patch`. This line's behaviour does not change. Measured with the
same files on the suite's 1.0.27 lines, three port faults: libc4's
`EncodePatch` ended with the new state's ID, libc4's `Manifest::Parse`
concatenated a chain's sections, and c4py's `patch_diff` wrote a
directory before its sibling files.

### `c4 id -s FILE.c4m` stores every subdirectory's listing ⚠

**Data loss fixed.** `c4 id -s FILE.c4m` stored the file's text and its
root record, and none of the nested subdirectories' one-level listings.
So `c4 cat` could not return any directory below the root by its C4 ID,
and the tree could not be resolved from the store alone. Measured on this
line: storing a description of `a/b/c/`, `d/` and `seq/` left every one of
those listings missing, and only the root record and the range lists were
there. `c4 id -s DIR` was not affected: a scan stores every listing. Now
`c4 id -s FILE.c4m` stores a one-level record for every directory,
deepest first, as a scan does, and the description itself is unchanged.
The maintainer: "it would be an error to create a c4m tree and drop the
subdirectories". No C4 ID changes. **A store filled by `c4 id -s FILE.c4m`
before 1.0.27 lacks those listings: store the same file again with
`c4 id -s FILE.c4m` on 1.0.27 to add them.** Records already present are
skipped.

### `DetectSequences` shares nothing with its input ⚠

**Correctness fix.** `SequenceDetector.DetectSequences` returned the
input's own entries for everything it did not fold, so deriving or
editing anything on a fold rewrote the caller's manifest. A directory
holding a range took the folded listing's size and C4 ID in the input too
(measured on this line: `sub/` 441 became 446). Every entry it passes
through is now a copy, so the input and its encoded bytes are unchanged
by anything done to the result. **No C4 ID changes for a caller that kept
its input and its fold apart. A caller that relied on the sharing, and
read a fold's re-derived sizes or C4 IDs back from its input, now gets
the input's own values.** Ports that fold sequences should copy rather
than share. (c4 #169)

### A folded range's size counts its ID list; `-S` sizes directories from the folded listing ⚠

A folded range's size is now the size of its frames plus its ID list:
count × 90 bytes, the bare concatenation of member C4 IDs. So three
11-byte frames make 303, not 33. A null frame size still makes it null.
The frames' data size is the range's size less count × 90. A `c4 id -S`
scan now sizes each directory holding a range from its folded listing,
the one its C4 ID already hashed. Through this release it sized the
directory from the unfolded children (441 where the folded listing gives
446). On the 1.0.27 line before this change was complete, never released,
a `-S` scan of a tree holding an empty directory printed, for the
directory above it, a C4 ID that was not its own listing's, so `c4 cat`
of it failed; every directory's C4 ID is its own one-level listing's,
with `-S` and without (`TestEmptyDirectoryParentIDIsItsListing`).
**A folded range's own C4 ID, its list's ID, does not change; its
size does, and so do the C4 IDs of the listings and directories above
it, up to the root.** Trees without folded ranges are unchanged, and so
`c4 id` output without `-S` stays byte-identical to 1.0.26's. Ruled
2026-11-13 by the maintainer: "The size is the size of every frame and
the frame id list. Note that the frame id list has a
compleately deducable size based on the item count alone since c4 id's
have a fixed length." SPECIFICATION.md and C4M-STANDARD.md state it as
errata (`design/sequence-size-includes-list.md`). The shared
`sequence-size-vector/` is new, and `range-data-vector/` and
`sequence-null-size-vector/` are regenerated. (c4 #168)

### No list, no expansion: a folded range expands only from its ID list ⚠

`SequenceExpander` expands a range from its ID list, found inline or in a
source given with the new `SetSource`, verified against the range's C4
ID, as a directory is descended into only from its listing. A range
whose list is not available now stays one folded entry, with no frames;
through 2026-11-13 every frame was given the range's own C4 ID, which
names the list and no frame. **Expansion output changes** for any range
without its list. The new `ExpandRange` expands one range and, with no
list, returns the error any unavailable content gives
(`errors.Is(err, os.ErrNotExist)`). The expansion carries the lists of
the ranges it keeps. Ruled 2026-11-13 by the maintainer: "You can't
expand a sequence if you don't have a description of it's contents, this
is the same for any content." The shared `range-data-vector` gains
`expanded.c4m` and `folded-no-lists.c4m`. Measured on
release/1.0.27 before the change: `folded-no-lists.c4m` expanded to seven
frames, each carrying its range's own C4 ID. (c4 #166)

### A folded range's ID list is kept as a subdirectory listing is ⚠

**Data loss fixed.** A folded range's C4 ID names its ID list, the frames'
C4 IDs. `c4 merge`, `c4 diff`, `c4 patch`, `c4 split`, the chain
readers, and the library's merge, diff, patch, subtree, filter and
sequence-detector operations dropped a c4m's inline ID lists, and
`c4 id -S DIR` wrote them nowhere without `-s`, so the frames' IDs were
lost. Patch application and the base resolver also kept the list of a
range the patch had removed. Each operation now keeps exactly the lists
of the ranges its output holds, from its inputs, and invents none. A
patch carries the lists of the ranges it adds or changes, after its
entries. `c4 id -S DIR` writes the lists inline. `c4 id -s FILE.c4m`
stores each one under its own C4 ID, as `c4 id -S -s DIR` already did.
**The bytes, and so the byte IDs, of c4m files these verbs write change
wherever a folded range is present.** Description IDs do not change: no
list is part of one. Ruled 2026-11-13 by the maintainer: "A frame id list
is a part of the c4m format, and is the same thing as a subdirectory
being referenced by it's ID on a parents directory line. Everything that
you would expect of the creation and retention of that subdirectory c4m
file you would also expect of the frame id list." The list format does
not change. A range line whose list is not inline stays valid, as a
directory line in one-level form is. The ports test it with the shared
`c4m/testdata/range-data-vector/`
(`design/range-data-through-operations.md`). (c4 #165)

### A folded sequence's size is null when a frame's size is ⚠

A folded sequence (`c4 -S`, `SequenceDetector`) states the sum of its
frames' sizes. A frame whose size is unknown had its -1 added in, so four
6-byte frames with one unknown folded to size 17, a known and wrong value.
Now any frame with a null size (`-`) makes the sequence's size null, as a
null child does a directory's. **A folded range's own C4 ID, its list's
ID, does not change; its size does, and so do the C4 IDs of the listings
and directories above it.** A scan never writes one, because a
frame it cannot read has no C4 ID and is not folded. Ruled 2026-11-13 by
the maintainer: "One cannot use size as an expectation if there are nulls
present, so we must say nothing." SPECIFICATION.md and C4M-STANDARD.md
state it as a one-line erratum (`design/sequence-null-size.md`). The ports
test it with the shared `c4m/testdata/sequence-null-size-vector/`.
On this line a frame's `0` size is a known
zero (the zero-versus-null rule is held off 1.0.x), so the vector's
`frames-zero-spelled.c4m` folds to a known size here. (c4 #164)

### `c4 diff` no longer ends its output with a bare C4 ID

`c4 diff`, and the changeset that `c4 patch` prints when it applies or
reverts, ended with the new state's bare C4 ID. A c4m file never ends with
a bare C4 ID (a format error, ruled 2026-11-08), and this line's decoder
refuses one ("empty patch section"), so a chain grown with
`c4 diff FILE.c4m DIR >> FILE.c4m` could not be read back by the same
release. The output now ends on its last entry; the new state's ID is what
the chain resolves to. Scripts that read the last line of `c4 diff` as
the new ID should identify the new side instead.

### A c4m whose first line names a base is resolved from the store, or refused

A bare C4 ID on a c4m's first line names an external base: the prior block
the file refines (SPECIFICATION.md, "First-Line Bare C4 ID"). This line
ignored it. `c4 patch FILE`, `c4 patch FILE OUT.c4m` and
`c4 patch FILE DIR` presented the file's own entries as the whole tree,
exit 0, so reconciling a directory to such a file deleted every file only
the base names, and `c4 id FILE.c4m` printed the block alone. Now
`c4 patch` backfills the base from the configured store, following a
fetched block's own base in turn, and every other reader refuses the file,
naming the base it cannot read.
*Correction:* that held for one section only. With two or more, every
reader but `c4 patch` took the sections without the base, exit 0; see "A
chain of two or more sections over a base: resolved in full, or refused"
above.

### A file's C4 ID is its bytes on every path ⚠

A file's C4 ID must summon exactly that file. A file whose bytes parsed as
c4m (under any name) was identified by its re-rendered text, not its
bytes, by `c4 id FILE`, by `c4 id` on stdin and by `c4 id -s`, and `-s`
stored the re-rendered text, so `c4 cat` of that ID returned other bytes
than the file; `c4 cat FILE` also wrote it re-rendered. Only a file inside
a scanned folder got its byte ID. Canonical c4m text (plain `c4 id`
output) was unaffected, since re-rendering it changes nothing; the pretty
form that `-e` writes on `c4 id`, `cat`, `diff`, `merge` and `patch` was
not. **C4 IDs change for a non-canonical c4m file identified as a file,
on stdin or through the store.** Every path now hashes and stores the
bytes, and `c4 cat FILE` without `-e` or `-r` writes the file's bytes. A
`.c4m` file given to `c4 id` as an argument is still read as a
description and printed in canonical form. Stdin, or a file
given to `c4 id`, that can't be read is still an error with nothing on
stdout ("Error reading stdin: …", "Error reading FILE: …"), as in 1.0.26;
an ID is never printed for bytes that weren't all read.

### A childless directory's null size is no longer hashed as 0 ⚠

A directory with no children listed under it and a null size was given
size 0 before hashing, whatever its C4 ID said. Only the empty listing's
ID means the directory holds nothing. With any other ID the directory is
collapsed: its listing lives under that ID. With no ID nobody listed it.
In both cases the C4 ID hashed a size the file does not state and
nothing observed. Such a size now stays null, and only the empty
listing's ID gives 0. **C4 IDs change for a description holding a
directory with no listed children, a null size, and a C4 ID other than
the empty listing's or none.** No CLI path writes such a line: `c4 id`
stops at an unreadable directory, and a scan in any mode states size 0
for a directory it listed as empty. `c4 id` output is byte-identical to
1.0.26's in every mode (pinned by `cmd/c4/testdata/blind-upgrade/`,
written by the 1.0.26 binary). In `-m s` and `-m m` this line leaves an
observed empty directory's C4 ID null rather than stating the empty
listing's ID; both are true descriptions, and full mode is identical.
Pinned by `c4m/testdata/childless-dir-vector/`.

### A link whose target starts with `c4` reads back as written

A target that starts with `c4` (a C4 ID's text, `<C4 ID>.exr`, `c4studio`),
under a mode that does not say symlink (the null mode views carry links
with), was read as an ungrouped hard link and the rest of the line as its
C4 ID, and the line was refused. Through 1.0.26 this line refused three of
the shared link-target vector's ten lines that every other implementation
reads. After a link operator a single field is now the C4 ID field and two
fields are a target and the C4 ID field, as the entry format already
implies: the C4 ID is always the last field and a target escapes its
spaces. Pinned by `c4m/testdata/link-target-vector/`. (The pretty-padding
half of this rule shipped in 1.0.25.) Unruled and not pinned: a null-mode
link whose target is shaped like a flow target (`host:path`) still reads as
a flow link.

### A raw space, quote or control byte in a name is refused

A written name escapes a space as `\ `, a double quote as `\"`, and control
bytes through SafeName. The decoder used to read a raw one as part of the
name. So a damaged C4 ID field joined the name: `real.txt junk` read as one
name, and the line's ID was dropped. It now refuses such a line, naming it.
Pinned by the shared `c4m/testdata/name-escape-vector/`.

Indentation stays readable in any consistent unit, because the library's
own `Encoder.SetIndent` and `Entry.Format` can write one.

An entry marked `IsSequence` whose name holds no range was written raw,
with no SafeName: the one writer path that could leave these characters
unescaped. It is now written as an ordinary escaped name.

### A name holding a backslash is valid

Only `/` separates paths in c4m. A backslash, a colon and every other
byte is a literal character in a name, written `\\` by SafeName where
needed. The scanner, the decoder and `c4 patch` already handled such
names, but the library refused them: `Manifest.Validate` reported a name
like `trail\` as path traversal, and the line Validator rejected any
backslash in a name, so a description of a real tree failed validation.
Both now accept it; `/` and null bytes are still refused. Through 1.0.26
this was library-only: the CLI does not call `Validate`.
SPECIFICATION.md's name rules say `/` where they said "path separators".

### A name is never a path: read and write

The decoder cut a name at its first `/` and dropped the rest of the line,
C4 ID included. So `sub/real.txt` on a file line read as a directory `sub/`
with no ID, with exit 0. The names `.`, `..`, `./`,
`../` and `/` decoded as names. The encoder wrote all of these raw, so the
library broke its own round trip.

Now:
- **The decoder** refuses a line whose name holds a `/` other than a
  directory's trailing one, or is a path component, with an error naming
  the line. The check runs on the decoded name, so an escaped `/` is refused
  too.
- **`Manifest.ComputeC4ID`** gives the nil C4 ID for a manifest holding such
  a name, at any depth, since no conforming text exists to hash. `Canonical`
  gives "", and `WriteCanonical` writes nothing and errs. `Validate` names
  the entry.
- **`Encoder.Encode` and `EncodePatch`** refuse to write such a name, with
  `ErrPathTraversal`, before writing anything.

Pinned by the shared `c4m/testdata/name-rule-vector/`, made by the library.
No scan writes such a name, since a filesystem cannot hold one. `c4 paths`
could: it turned a `./`-prefixed path list (`find . -type f` output) into
a `./` directory line. Such a list is now refused, naming each such line
(see "`c4 paths` wrote names a c4m can't hold" above; corrected before
release, where this said it gave no output), so strip the prefix first:
`find . -type f | sed 's|^\./||' | c4 paths`.

## v1.0.26

### `c4 patch` no longer pairs one file's name with another's bytes on a case-insensitive volume ⚠

A description made on Linux or a case-sensitive volume can hold names
that differ only in case (`README.md` and `readme.md`; `Docs/` and
`docs/`). On a case-insensitive volume (default APFS, NTFS) the folder
takes them for one (APFS also folds Unicode forms: the NFC and NFD
spellings of `é.txt`), and through 1.0.25 `c4 patch` wrote one over the
other with exit 0: measured on macOS, one file named `readme.md` holding
`README.md`'s bytes, and the two directories merged into one. Now the
collision is measured on each destination folder before anything is
written (its names are made as empty files in byte order in a throwaway
folder there, and names that resolve to one file are one set), with no
rule for how the volume folds: case, Unicode forms, ß and ss all show.
The last name in byte order is written whole (name and bytes), the
others are refused and
named on stderr (`refused: README.md: this folder takes it for
readme.md (measured)`), a directory with its subtree, and the run exits
2; a folder that already listed it under a losing spelling is renamed
to its exact one. A dry run writes nothing and only hints at case
collisions, unmeasured. On a volume that tells the names apart nothing
changes. A description that only changes an entry's case (`Readme.md` on disk,
`readme.md` in the target) no longer deletes it: through 1.0.25 the
existing entry counted as unlisted and was removed after the target's
bytes were written into it, leaving the folder empty with exit 0. A
lookup on the destination recognises it as the target's own entry, by
identity; it is kept, given the target's bytes and respelled, and a
directory renamed this way keeps every file in it. An entry the target
does not list under any spelling is still removed.

### `c4 patch` no longer empties a directory the target lists only as one line ⚠

A one-level record shows each subdirectory as one line carrying its own
C4 ID, with nothing listed under it; c4 1.1 stores trees that way, and
the library writes such files. Through 1.0.25 `c4 patch record.c4m dir`
read every such line as "this directory is empty" and removed all the
files under it, with exit 0 (measured on a real tree: `sub/child.txt`
and `sub/deep/` removed). A directory with no children listed is now
emptied only when its C4 ID is the empty listing's; with any other ID
(collapsed) or none (unread) it is left as it is, and nothing under it
is walked or removed.

### A name or link target ending in a backslash reads back as itself ⚠

A backslash is a literal in a c4m name, written `\\` by SafeName. Through
1.0.25 the decoder consumed only the backslash of that escape, so its
second byte started a new escape with the field separator after it. A
real file named `trail\` scanned as `trail\\` and read back as `trail\ `,
a different name. `c4 patch` of a scan holding it and `end\\` silently
left both files out of the materialised tree, and a symlink whose target
ended in a backslash was created pointing at `target\ -` (measured with
the 1.0.25 binary on a real tree, 2026-11-11). Every backslash escape is
now consumed as a two-byte unit, in names and in link targets. Pinned by
`c4m/testdata/backslash-name-vector/`, byte-identical to master's.

### A damaged size or mode field is an error, not a different value

The decoder read `6x real.txt` as size 6 and the name `x real.txt`, and a
mode with a character in the wrong place (`-rw-r--r-z`, `-rr-r--r--`,
`-rwtr--r--`) as a clear bit, so a damaged line became a different entry
with no error. A size token now ends at a space, and each permission
position holds its own letter or `-` (with `s`/`S` at the owner- and
group-execute positions and `t`/`T` at the other-execute position); any
other character is an error naming the line. Every encoder in the suite,
the Go CLI at v1.0.21 and v1.0.25 and c4py and c4ts included, writes only
what this accepts (measured on a real tree with setuid and sticky bits).
Pinned for every implementation by `c4m/testdata/damaged-line-vector/`,
which also carries the damaged-C4-ID and impossible-date cases the
decoder already refused.

## v1.0.25

### A pretty line with a null timestamp no longer reads its padding into a link target ⚠

The same fault as the name fix below, in the link-target and flow-target
parsers. A pretty line whose timestamp is null keeps its alignment
padding, and through 1.0.24 that padding joined the target of any link
on the line, symlink or flow, whether its C4 ID was null or present. The
target was then escaped (`real.txt\ \ \ ...`) on the next write, so
the tree's ID changed with exit 0. `c4 id -e` reaches it on any tree
holding a symlink whose own mtime is the epoch, which is what a
materialiser sets when it creates a link from a null timestamp; `c4 id`
and `c4 patch` of that pretty file then describe links that point
somewhere else (measured 2026-11-10 with real binaries on a real tree).
Both parsers now skip the whole run of spaces before asking whether the
C4 ID field starts.

### A pretty line with a null C4 ID no longer reads its padding into the name ⚠

Through 1.0.24 the decoder tested a single space for the field boundary,
so on a pretty (`-e`) line whose C4 ID column is `-` the name absorbed
the alignment padding: `a.txt` decoded as `a.txt` followed by forty
spaces. A names-only pretty description (a `-e -m s` scan, or any file
written by 1.0.21's pretty encoder) therefore named nothing that existed,
and **`c4 patch -q` of it onto its own tree removed every real file**;
`c4 diff` and `c4 explain` misreported every entry as added and removed
(measured 2026-11-09). The decoder now skips the whole run of spaces
before testing the boundary, as master's has. Regression tests apply the
tool's own pretty structure scan and the real 1.0.21 legacy file to their
trees and check nothing is removed. Until this ships, do not `patch -q` a
pretty names-only file on 1.0.x.

### `c4 id -q` without `-s` says on stderr that it printed nothing

On this line `-q` is "quiet": `c4 id -q DIR` prints nothing and exits 0.
On 1.1 the same flag prints the description's ID. A script moving between
the lines got silence with exit 0 here (absfs, 2026-11-09). `-q` without
`-s` now narrates once on stderr that it printed nothing by design and
that the ID is the `stored:` line of `c4 id -s`. stdout and exit codes
are unchanged; with `-s` nothing new is printed.

### `c4 cat -r` names every listing the store lacks and exits 2

`c4 cat -r` on a snapshot whose store is missing a directory's listing
printed the tree as far as it could and exited 0, silently. That hid a
real bug in a c4d prototype whose check read only the exit status
(2026-11-08). Now the tree still prints as far as the store supplies it,
each listing the store cannot supply is named on stderr as
`partial: <path> listing <ID> <why>` (not in store, does not parse, or no
store configured), and cat exits 2, the partial scan's code since 1.0.23.
A listing that fails verification stays fatal (exit 1), as before. `c4 patch <ID> <dir>` given a snapshot that
does not expand in full refuses with exit 1 and the same `partial:`
lines, instead of applying a tree with the store's gaps in it. A
directory already listed with its children, or an empty one, is never
expanded or named.

## v1.0.24

### A partial scan exits 2, not 0

`c4 id DIR` on a tree with a file it could not read recorded the entry
with a null C4 ID (a read error never becomes an ID) but said nothing
and exited 0, so a script could not tell a partial description from a
complete one. Each unreadable file is now declared on stderr ("partial:
PATH recorded with nulls (unreadable)") and the scan exits 2 after
writing the description; a fully readable tree exits 0 as before. Found
on a mount with a non-local file, whose reads fail with EIO.

### `c4 patch` hashes every file; `-c GUIDE.c4m` is the stated way to trust size and mtime

`c4 patch <c4m> <dir>`, `c4 patch <dir> <dir>`, `c4 patch -r` and
`c4 explain patch` hash every file in the destination for the plan: a
file whose bytes changed under the same size and mtime is a change.
Through v1.0.23 they scanned the destination with the target as an
implicit guide and planned with trusted metadata, so such a change was
reported "Reconciled" and left in place. Trust is the caller's choice,
stated out loud: `-c GUIDE.c4m` reuses the guide's C4 ID for a file
whose size and mtime equal the guide's entry, and plans with trusted
metadata. `c4 diff` already hashed in full mode and is unchanged. A
patch that only needs trust for speed on a trusted filesystem adds `-c`;
everything else is unchanged in meaning and gets the hashing it was
documented to do.

### A directory's recorded time is set back after its contents change

Creating, moving, linking or removing an entry bumps its directory's
mtime, so a directory that matched the target when the plan was made no
longer matched after it ran, and a re-run planned the chtimes the first
run should have. The plan now sets the recorded time back on every
directory whose contents it changes, deepest first, after the children.

### `c4 id -s` refuses without a content store

With no store configured and stdin not a terminal (or the create prompt
declined), `-s` silently scanned without storing, printed no "stored:"
line and exited 0. It now refuses before scanning, exit 1, naming
`C4_STORE` and the interactive way to create the default store.
`c4 patch` without a store still warns that the prior state is not
captured and proceeds.

## v1.0.23

Same-day supersede of v1.0.22, whose tag carries this same code but a
binary that reports `c4 1.0.21`: the version constant in `cmd/c4` was
not bumped before the tag. v1.0.22 never reached the suite release or
the Homebrew tap. The tag stays, since c4sh and c4git v1.0.22 pin the
module at it; nothing else differs.

A patch that restates a directory line identically and then lists
children under it deepens that directory; it never removes it (the
2026-07-31 erratum, on master since July, now on the 1.0.x line). Through
v1.0.21, `c4 diff` of a tree whose only change was inside a directory
wrote that directory's unchanged line before its children, and
`c4 patch` read the restatement as a removal of the whole subtree,
silently. The shared deepen-vs-remove conformance vector ships in
`c4m/testdata/deepen-vector/`, and every implementation in the suite
passes it as of this release.

Patch and diff compare timestamps at the format's one-second resolution,
so a scanned tree's sub-second times no longer put unchanged entries in a
patch.

`c4 id -s` no longer warns "failed to store l: is a directory" on a tree
with a symlink to a directory: the link carries the directory's C4 ID,
whose record the directory's own entry stores.

Pull requests against a release line now run the CI matrix.

## v1.0.21

`c4 explain patch` now reports the plan `c4 patch` would make, from the
same sources: content the folder already holds under another name counts
(patch moves it), as do the store and any `--source` path. Before, it
counted the store alone, so it said "Missing" for a switch between two
views of files a folder holds, which `c4 patch` itself performs.

Otherwise lockstep: no other change to c4. The suite archives and the
Homebrew formula bring the farm tools from c4-operator v0.2.2, whose
embedded HUD matches its server (on v0.2.1 every write from the browser
was refused), whose `c4 farm up` keeps an existing farm and its ports,
and whose `c4 farm down` no longer deletes c4-local by default.

## v1.0.20

### `c4 <name>` runs `c4-<name>` from PATH; `c4 help`

External tools dispatch like git plugins, in the additive form only:
after the built-in verbs, a first argument that names an existing file
or directory keeps the bare shortcut exactly as before; otherwise, when
`c4-<name>` is on PATH, `c4 <name>` runs it with arguments, stdin,
stdout, stderr and the exit code passed through. `c4 help` (also
`--help`, `-h`) prints the usage on stdout, then the installed tools.
No existing invocation changes meaning (v1.1 reserves `farm` and
`agent` so they win over a same-named directory; a patch does not). The
suite now ships `c4-farm`, `c4-agent` and `c4-unit` from c4-operator,
so `brew install mrjoshuak/tap/c4` ends with a working `c4 farm`.

### `c4 -S` stores the frames of a nested sequence

Folding put each folded range, then the directories, at the end of the
listing in map order, so a sequence inside a subdirectory came before
its parent and `c4 -S` built the frame paths against the root: "cannot
read sequence member", and no frame stored, while the snapshot printed
`stored:`. Folding now keeps the tree in order (a range replaces its
first frame) and its output is deterministic.

### `c4 version` and `c4 help` name any other c4 on PATH

A dev build in `~/bin` ahead of Homebrew's c4 was invisible until `c4
farm` did nothing. Both verbs now narrate on stderr every other `c4`
executable on PATH, saying which comes first (and so runs when you type
`c4`) and which comes later. Nothing when this binary is the only one.

## v1.0.19

### Cancelling a scan no longer panics

The progressive scanner's completion monitor closed the work channels
when the context was cancelled, while a structure worker could still be
queueing a child directory: "send on closed channel", seen on Windows
CI and reachable from Ctrl-C mid-scan. On cancel the monitor now only
signals completion; every worker already leaves on the context.
Regression test: `TestStopDuringStructureScanDoesNotPanic`.

### Natural order compares digit runs of any length (IDs of rare trees change)

`c4m.NaturalLess` parsed each digit run into an int64, so a run of 20 or
more digits wrapped: two different runs could compare equal, and then
the canonical order, and the tree's ID, depended on input order (one
tree, several IDs across runs), or two runs compared in the wrong
order. Runs now compare as integers of any length with no parse (drop
leading zeros, shorter remainder first, then digit by digit, then the
shorter spelling first). Names with runs of 18 digits or fewer sort
exactly as before, so their IDs are unchanged; a tree with a longer run
now has the one ID the specification always defined, which is the ID
c4py already computed. Conformance vectors:
`c4m/testdata/natural_sort_vectors.json`, shared with c4py and c4ts
(whose double-precision parse lost digits past 16).

## v1.0.18

Verification patch: eight defects where c4 trusted metadata or stored
names instead of rechecking bytes. All were found while dogfooding c4 to
sync live state between two machines. IDs are unchanged: `c4 id` output
for a stable tree is byte-identical to v1.0.17.

### `c4 diff <c4m> <dir>` hashes the directory

Diffing a c4m file against a directory used the c4m as a guide and
trusted any file whose size and timestamp matched, so a corrupted copy
(same size, same mtime, as `cp -p` and rsync preserve) reported no
differences. The directory side is now always content-hashed in the
default mode. Copy verification (`c4 diff card.c4m /mnt/shuttle/`) now
catches silent corruption. The output also no longer lists unchanged
entries, and its closing ID is now correct.

### Scans settle racy files (git's racy rule)

c4m timestamps have one-second precision, so a file rewritten at the same
size within the second a scan saw it could be recorded with stale
content, and `c4 patch` would trust it. Scans now re-check any file
modified in the second the scan began, once that second has passed, and
record the settled content. A file that never settles gets a null
timestamp. Stable trees are unaffected. Expect up to ~1 s extra when files
were written just before the scan.

### `c4 patch` verifies what it writes

Content copied out of the store or a `--source` directory is hashed in
the same pass and must match its ID before it is renamed into place. A
damaged or altered object is refused and the destination file is left
untouched; previously the bad bytes were written. c4m records read from
the store (`cat -r`, `patch` record expansion, `diff -r`) are verified
before they are parsed.
⚠ `c4 patch` now exits 1 when any operation fails. It previously
reported failures and still exited 0.

### `c4 cat <id>` verifies before it prints

`c4 cat` checks that the stored bytes hash to the requested ID before
writing anything. A mismatch exits 1 with nothing on stdout.

### Stores copied from macOS read on Linux

Shard directories are named from ID characters, and IDs are
case-sensitive. On case-insensitive filesystems (default APFS), objects
whose IDs differ only in case shared one directory, which Linux could not
find (40% of one real store). Lookups now fall back to case-variant
directories after an exact-case miss. The fast path is unchanged.

### `c4 patch` restores nested directory times

Directories whose files were replaced were left with the time of the
write rather than the target's, so `c4 id` after a sync differed from the
target even though every byte matched. Every parent of a write now gets
its recorded time back, deepest first.

### `c4 diff … | c4 paths` lists the changed paths

`c4 paths` now recognizes a c4m patch stream and prints the paths it
names; previously it escaped every line as a filename.

### Malformed c4m is an error, not a crash

An entry whose depth skips its parent panicked the process. The CLI now
exits 1 naming the entry. Library callers of `ApplyPatch` and
`ResolvePatchChain` still receive a panic, but its value is an error
wrapping `c4m.ErrInvalidEntry`.

### Known limitations (unchanged in this release)

- `c4 patch` still trusts a destination file whose size and timestamp
  match the target, so it does not heal a corrupted destination file.
  Verify a materialized tree with `c4 id`.
- Symbolic links' own timestamps are not restored (needs a dependency;
  planned for v1.1).
- A symlink's recorded ID is its target's, read through absolute paths
  outside the scanned tree (changes IDs; v1.1).

## v1.0.17

Correctness and safety patch. IDs are unchanged: `c4 id` output for any
tree is byte-identical to v1.0.16.

### Stored bytes are the file's bytes (#43)

`c4 id -s` re-serialized any file whose content parsed as c4m (or whose
name ended in `.c4m`) before storing it. The store held different bytes
than the disk, the entry line's size and ID named different bytes, and
the original was unrecoverable: `c4 patch` restored a 342-byte
`guide.c4m` as 269 bytes, at exit 0. Files inside a scanned tree are now
stored exactly as read, and `c4 cat <id>` writes the stored bytes
verbatim (`-e`/`-r` still format c4m output on request). **If you
snapshotted trees containing c4m files with ≤ v1.0.16, those files'
original bytes are not in your store; re-snapshot them.** A file that
changes between hashing and storing is now recorded with a null ID and a
warning, rather than under an ID the scan never saw.

### Restore never writes through a symbolic link

`c4 patch <c4m> <dir>` followed symbolic links already present in the
destination, so a link from one snapshot followed by a directory of the
same name in the next wrote files outside `<dir>`. Every write is now
checked against the destination root and refused through a link, and a
link where the target records a directory is replaced by the directory.

### Scanning a symlink cycle no longer crashes

A link naming one of its own ancestors (`up -> ..`, common as `current`
or `latest`) recursed until a stack overflow, exiting 2 as if the
description were partial. The cycle now yields a null ID for the link,
the standard's answer for an unidentifiable target.

### Sequences: the folded ID-list object is stored (#45)

A folded entry's ID names the list of its members' IDs; `-S` snapshots
now store that object too, so the description resolves from the store.
`c4 patch` still cannot expand folded entries into member files; it
reports them as missing content and changes nothing, as in v1.0.16,
rather than writing the ID list under the range pattern's name.

## v1.0.16

Correctness patch: three defects found by adversarial review of the
shipped binary.

### Durability: batch objects publish only after the barrier

In batch mode (the only mode since v1.0.15), objects were renamed to
their final hash names *before* the end-of-command device barrier. A
power cut in that window could leave a torn object at a valid hash
name, which a later run's presence-gated write-skip would adopt
silently. Objects now stay at temp names until `Sync` issues the
barrier, then publish — presence at a hash name always implies bytes
on stable media. During a run, pending objects are still served by
`Has`/`Open`/`ContentPath`, so behavior is unchanged apart from the
crash window. (Stores written by ≤ v1.0.15 cannot be repaired
retroactively; objects verify on read as always.)

### `c4 log`: linear chain resolution

`c4 log` resolved the entire patch chain from scratch for every
section — super-quadratic: 500 sections took ~60 s and 1000 did not
finish. The chain now resolves incrementally (one patch application
per section): 1000 sections in ~5 s including per-step IDs.

### Sequences: `-S` ingest stores member content

With sequence folding, the store pass reconstructed paths from entry
names — a folded pattern (`frame.[0001-0100].exr`) is not a file, so
every member was silently skipped and a "stored" sequence snapshot
held none of its frames. Folded entries now expand to their member
files at store time; unreadable members warn instead of vanishing.

## v1.0.15

Same-day supersede of v1.0.14: identical content plus the Windows
batch-barrier fix and Go 1.16 test compatibility below. v1.0.14's tags
remain for module-proxy immutability; install v1.0.15.

### Windows: batch barrier fixed

v1.0.14's batch durability barrier fsync'd the store root (and, in
reconcile, the destination) as a directory handle, which Windows
refuses (`Access is denied`): four store tests failed and every
`c4 id -s` / `c4 patch` printed spurious warnings on Windows. The
barrier now goes through the platform-conditional `store.SyncDir` —
a no-op on Windows, where per-file `Sync` already reaches stable
storage and NTFS journals rename metadata; unchanged elsewhere
(F_FULLFSYNC device flush on darwin, directory fsync on other
Unixes). No data was ever at risk on Windows. Verified on real
Windows hardware: full suite green, smoke-tested ingest and
materialize clean. The new platform files also restore the paired
legacy `// +build` lines, keeping the Go 1.16 build pledge.

## v1.0.14 (superseded by v1.0.15)

Released and superseded the same day: on Windows the batch barrier
printed spurious "Access is denied" warnings/errors (no data loss) and
four store tests failed. Use v1.0.15.

### Scan correctness: guided-scan directory IDs (action required)

**If you ever ran `c4 id --continue` (guided scan) on v1.0.13 or
earlier, regenerate those c4m files.** A bug caused every *directory*
entry produced by a guided scan to be silently written with the
empty-input C4 ID instead of the directory's real ID. File entries
were unaffected — file IDs are hashed directly from content — so the
damage is confined to directory roll-up IDs, but any tool comparing
directory or tree identity against an affected c4m file gets wrong
answers. A fresh scan (`c4 id <dir>` or `c4 id --continue` on
v1.0.14) produces correct IDs.

Root cause: directory IDs were computed by re-scanning each
directory's subtree with a cloned scanner that incorrectly inherited
the guide filter; root-relative guide paths never match a re-rooted
sub-scan, so every sub-scan came back empty, and the empty manifest's
ID was assigned without error. Two fixes at once:

- **Directory C4 IDs are now computed bottom-up** from the
  already-scanned children — the canonical one-level listing of the
  directory's direct entries, byte-identical to a fresh scan rooted
  there. Directories are never re-scanned, guided scans stay
  root-anchored, and the regression is pinned by tests that assert a
  guided re-scan of an unchanged tree reproduces the original
  manifest exactly.
- **Deep trees now scan in linear time.** The per-directory subtree
  re-scan made full-mode scans O(2^depth): ~93 s at depth 20, never
  finishing at depth 40. Bottom-up computation is O(N): ~0.007 s at
  depth 20.

Cross-implementation audit: the defect is Go-only. `c4py` computes
directory IDs bottom-up in memory and has no guided-scan feature;
`c4ts`, `c4-swift`, and `libc4` do not compute directory entry IDs at
all (parsed or caller-supplied only). No equivalent fix is needed
elsewhere in the suite.

### Diff correctness: entries keyed by full path

`c4m.Diff` keyed entries by bare name, so same-named files in
different directories could collide and misreport. Entries are now
keyed by full path.

### Structure mode: null timestamps render as `-`

Structure-mode scans render unstated timestamps as the null sentinel
`-`, not the zero time `0001-01-01T00:00:00Z`.

### Safety defaults: self-capturing snapshots and patch pre-state

Two gaps between "the store is the safety net" and what the CLI put in
it are closed. See `design/safety-defaults.md`.

**Behavior change — `c4 patch` reconcile forms now store the prior
state by default.** `c4 patch <file.c4m> <dir>`, `c4 patch <dir>
<dir>`, and `c4 patch -r` capture the destination's pre-state before
applying: content that would be removed or overwritten, every
directory's one-level record, the root record, and the pre-state
manifest text — durable (batch barrier) before the first destructive
operation. After applying, stderr reports:

    prior state stored: <id> (revert: c4 patch -r <id> <dir>)

and that revert command works verbatim. `--no-store` opts out;
`--dry-run` still changes (and captures) nothing; `-s` remains as a
removal-time belt (now redundant in normal use). When no store is
configured, reconcile forms offer to create the default store;
non-interactive runs proceed with a warning. Measured on a 5,050-file
dest: worst case (everything vanishes) 1.0 s → 2.7 s; typical patch
(50 files change) unchanged at 0.4 s.

**Snapshots capture themselves.** `c4 id -s` (and every other ingest
path) now also stores the manifest's canonical text — retrievable by
the manifest's own C4 ID — and the scan root's one-level record
(retrievable by the root directory ID), and reports `stored:
<manifest-id>` on stderr after the durability barrier. Lose the tree
and the `.c4m` file: `c4 cat <manifest-id>` reproduces the manifest
byte-identically and `c4 patch <recovered.c4m> <dir>/` materializes
the tree from the store alone.

- `c4 patch -r` accepts a stored manifest ID as well as a changeset
  file. The changeset form is fixed for nested trees (the OldID names
  the root record, which now exists in the store and expands through
  stored directory records; previously the lookup always failed with
  "pre-patch manifest not found"). A revert target with a missing
  directory record is refused instead of silently truncating the tree.
- Capture rides the same batch durability barrier as every other
  write: the prior state is on stable storage before the first
  destructive operation.

### Store ingest performance: 44x faster snapshots

Snapshotting a 20,050-file / 105 MB tree with `c4 id -s` took ~180 s:
`TreeStore.Put` flushed every object with `F_FULLFSYNC` (6–13 ms per
device flush on darwin), sequentially, plus an O(n) `ReadDir` split
check per Put. See `design/store-ingest-performance.md`.

- New write-durability policy on the store: `store.SyncMode`
  (`SyncEach` / `SyncBatch` / `SyncNone`), selected via
  `(*TreeStore).SetSyncMode`, with `(*TreeStore).Sync` as the batch
  barrier and optional-interface discovery via `store.Syncer`.
  `MultiStore` forwards both. Library default unchanged (`SyncEach`,
  per-object F_FULLFSYNC).
- The CLI uses the batch barrier everywhere, with no flag to change
  it: objects land atomically with a cheap plain `fsync(2)` each, and
  one `F_FULLFSYNC` at command completion makes the whole batch
  durable. Durability is one default behavior — anything `c4` prints
  (IDs, revert commands) refers to durable state.
- `storeManifestContent` stores objects on a bounded worker pool
  (min(GOMAXPROCS, 16)); `TreeStore.Put` is now safe for concurrent
  use (publish step serialized under the store mutex).
- Leaf split accounting is now O(1) amortized via cached per-directory
  counts instead of a `ReadDir` per Put.

Gate benchmark (M-series, APFS, 20k files / 105 MB, fresh store per
run, store contents verified identical and materializing byte-identical
trees): master 178–180 s → batch-barrier default **4.3 s**
(re-measured flagless). Small-repo case (182 files): 1.4 s → 0.05 s.

### Reconcile performance: 43x faster materialization

Materializing a 20,050-file / 105 MB tree via `c4 patch snap.c4m dest/`
took 164.6 s wall against 13.5 s CPU — the process was blocked, not
computing. Root cause: `store.DurableWriter.Close` issues a per-file
`F_FULLFSYNC` (a full device write-cache flush on darwin), serialized by
a fully sequential Apply. See `design/reconcile-performance.md`.

- `reconcile.WithSyncMode` — created-file durability mirroring
  `store.SyncMode`: `SyncEach` (library default, durable per file),
  `SyncBatch` (atomic writes + one device barrier at the end of
  Apply — the CLI's mode for reconcile forms), `SyncNone` (scratch).
- Apply now runs consecutive create operations on a bounded worker pool
  (`reconcile.WithMaxConcurrency`, default min(GOMAXPROCS, 16));
  counters and errors merge in operation order.
- `reconcile.WithTrustedMetadata(true)` — Plan reuses target IDs when
  size+mtime match instead of re-hashing every existing file (the
  guided-scan contract). Enabled by the CLI, matching its guided scan.
- `reconcile.LocalSource` (optional `ContentPath` on sources) —
  Apply copies file-to-file from local stores; `store.DurableWriter`
  gained `ReadFrom` so copies use OS acceleration (`copy_file_range`
  reflinks on Linux CoW filesystems). `store.NewAtomicWriter` is the
  non-fsync writer. `Folder`, `ShardedFolder`, `TreeStore`,
  `MultiStore`, and `DirSource` implement `ContentPath`.

Gate benchmark (M-series, APFS, 20k files / 105 MB, verified
byte-identical): master 171.2 s → per-file durable 129.3 s →
batch-barrier default **4.4 s** (re-measured with the barrier as the
only mode; reference `cp -Rc` whole-tree clone: 2.9 s). No-op
re-apply: 0.74 s → 0.30 s.

## v1.0.13

### Scan performance: quadratic propagation eliminated

Whole-tree metadata propagation (computing directory sizes / timestamps from
children) was `O(directories × entries)` because three separate
implementations — `c4m.propagateMetadata`, `scan.PropagateMetadata`, and the
duplicate in `cmd/c4/internal/scan/metadata.go` — each rescanned the full
entry slice once per null-sized directory. On a 5.14M-entry tree this caused
a 16–20 minute hang at 100% CPU on a fast single-user host.

Replaced all three with one canonical implementation in `c4m` using a
single-pass depth-stack accumulator. New behavior:

- `c4m.PropagateMetadata([]*Entry)` is now an **exported function** — the
  one true implementation that producers of `*c4m.Manifest` should use.
- Algorithm is `O(N)` work, `O(max-depth)` memory.
- Empty directories resolve to `Size = 0` and keep their null `Timestamp`
  (matched explicitly via a `hadChildren` flag — fixes a latent edge case in
  the original sketch where empty-dir timestamps would have rendered as
  `time.Time{}` instead of `NullTimestamp()`).
- Cheap whole-manifest early-out: if no directory has any null Size /
  Timestamp / Mode, the call returns immediately (the common case for
  `ComputeC4ID` re-running `Canonicalize` on an already-resolved manifest).
- Nil-infectious semantics preserved per `c4m/SPECIFICATION.md`: any
  descendant with null Size or Timestamp poisons the parent recursively.
  This **fixes a pre-existing spec violation** in the scan-package
  implementation, which silently skipped null values instead of poisoning.

Removed: `scan.PropagateMetadata`, `scan.CalculateDirectorySize`,
`scan.GetMostRecentModtime`, plus the same set in
`cmd/c4/internal/scan/metadata.go`. The scan packages call
`c4m.PropagateMetadata` directly. `c4m/readiness_test.go` now asserts
PropagateMetadata IS exported (was previously asserted unexported).

Result on the original reproducer (`~/ws/repos`, 6.08M entries,
323 GB): **16–20 min hang → 2 min 24 s** (dominated by filesystem I/O). On
122K entries: walk + assemble 2.63s → 0.72s (3.6×). All canonical bytes
byte-identical pre/post.

### `c4m.Manifest.SortEntries` linearized

`sortSiblingsHierarchically` was `O(N²)` worst case on pathologically
nested chains because each recursive `processLevel` rescanned the
remaining tail. Replaced with a single-pass children-by-parent index
built via depth stack, plus a sort-each-group / depth-first emit phase.

Pathological-chain bench (depth = N, one child each):

|    N |     Old |     New |  Speedup |
| ---: | ------: | ------: | -------: |
|   1K |  553 µs |  153 µs |     3.6× |
|  10K | 50.9 ms | 1.80 ms |      28× |
| 100K |  10.9 s | 33.3 ms | **327×** |

Normal tree shapes (sqrt-fanout): unchanged ~`O(N log N)`. Dedup-keeps-last
and tail-append-orphans semantics preserved.

### New: `scan.WithProgress`

```go
type ScanStats struct {
    Entries, Bytes, Files, Dirs int64
    Current string
    Elapsed time.Duration
}

scan.WithProgress(func(ScanStats))
```

Fires at most every 1000 entries OR every 250 ms, whichever first, plus
once at end. Zero overhead when not registered. The callback receives a
value-copy `ScanStats` so it's safe even with the parallel walk added
below. Sub-scans triggered for directory C4 ID computation in `ModeFull`
do not report (would double-count).

### New: `scan.WithMaxConcurrency` (bounded parallel subdirectory walk)

```go
scan.WithMaxConcurrency(n)
// n =  0: auto (min(GOMAXPROCS, 16))
// n =  1: purely sequential (preserves pre-parallelism behavior)
// n >  1: explicit cap
```

A single shared buffered-channel semaphore is created in `GenerateFromPath`
and inherited by all `clone()`d sub-scans so the cap is global, not
per-call. `generateDir` does a non-blocking `select` per subdirectory: if
a slot is free it launches a goroutine, otherwise it walks inline. This
guarantees forward progress on any tree shape, never deadlocks, never
oversubscribes the disk. Each subdir's result slice is written to a
pre-allocated slot in source order so the post-walk stitch is
deterministic — **output is byte-identical regardless of `n`**.

Bench on 122K-entry tree, cold cache: **2.53s → 0.45s (5.6×)**. Warm cache:
0.78s → 0.46s (1.7×).

### New: `scan.WithContext` and `scan.WithEntryStream`

```go
scan.WithContext(ctx context.Context)
scan.WithEntryStream(cb func(*c4m.Entry) error)
```

`WithContext` attaches a context whose cancellation is observed at every
directory boundary and between entries within a directory. A partial
manifest is returned on cancel.

`WithEntryStream` installs a per-entry callback that fires once per
discovered entry, before it is added to the manifest. Returning a non-nil
error halts the scan and is returned alongside the partial manifest.
Under parallel walk the callback may be invoked from multiple goroutines
but is serialized by an internal mutex, so callback bodies themselves do
not need to be thread-safe. Order is the discovery order of the worker
pool — pair with `WithMaxConcurrency(1)` if strict walk-order is
required.

When either option is set, `GenerateFromPath` / `Dir` return the partial
manifest alongside the error rather than `nil` — this is opt-in behavior
that preserves the historical nil-on-error contract for existing callers.

The callback is not invoked for entries emitted by internal sub-scans
used to compute directory C4 IDs in `ModeFull` — only top-level walk
entries are streamed.

### New: `c4m.Manifest.WriteCanonical(io.Writer) error`

Streams the canonical form one entry per line, so very large manifests can
be hashed (or otherwise consumed) without materializing the full canonical
text as a single string allocation. `Canonical()` is unchanged in behavior:
it now calls `WriteCanonical` into a `bytes.Buffer` for back-compat.
`ComputeC4ID()` now streams canonical bytes through `io.Pipe` into
`c4.Identify`, dropping bytes/op by ~23% on a 100K-entry manifest. Useful
for the multi-million-entry case where the eliminated allocation would
otherwise be hundreds of MB. C4 IDs are byte-identical to prior versions.

### Progressive scanner: wired `c4m.PropagateMetadata`

`cmd/c4/internal/scan/progressive_scanner.go` previously never called any
propagation pass — directories in its output had null `Size` (-1) and
sometimes null `Timestamp`, diverging from the synchronous scanner. Fixed
by inserting `manifest.SortEntries()` + `c4m.PropagateMetadata(...)`
inside `OutputCurrentState`, after the recursive `addEntriesToManifest`
walk and before encoding. The streaming property of the producer pipeline
is preserved — propagation runs only at emit, not during streaming.

### Breaking changes

None for the c4m wire format or C4 ID values. Canonical bytes are
byte-identical pre/post for any tree that previously had no null
sizes/timestamps (the normal disk-scan case). The pre-existing spec
violation in `scan.PropagateMetadata` (permissive null handling) was
fixed in favor of the spec — manifests with mixed null/known sizes will
now propagate null to the root as the spec requires, where previously
the scan path would silently produce a partial sum.

Removed unexported helpers (`getDirectoryChildren`,
`calculateDirectorySize`, `getMostRecentModtime`, plus their
scan-package siblings) had no external users.

`c4m.PropagateMetadata` was renamed from the unexported
`c4m.propagateMetadata`. The previously-exported
`scan.PropagateMetadata`, `scan.CalculateDirectorySize`, and
`scan.GetMostRecentModtime` are gone — external callers (none were found
in the workspace) should migrate to `c4m.PropagateMetadata` (which is
the One True Implementation).

## v1.0.12

### Bug fixes

- Fix empty directory size reporting: size is 0, not null, when scanned

## v1.0.11

### Bug fixes

- Fix data races in ProgressiveScanner: added mutex for stage field and proper goroutine tracking for progressReporter
- Fix directory size calculation in internal scan: add c4m content size to match the public library behavior

### Code quality

- Fix typos in store package: mathods, cusomizable, contianed, writting

### Documentation

- Add `explain`, `paths`, `intersect` to CLI reference and README command table
- Create ARCHITECTURAL_CATALOG.md documenting package layout, types, and dependencies

## v1.0.10

### New: `c4 explain`, `c4 paths`, `c4 intersect` commands

Three new commands for querying and understanding c4m data:

- `c4 explain id|diff|patch` — human-readable narration of what a command would do, without modifying anything
- `c4 paths` — bidirectional conversion between c4m format and plain path lists
- `c4 intersect id|path` — find common entries between two c4m files, by content identity or by path

### Block link semantics

Patch chain checkpoints replaced with O(1) block links in the decoder and spec. Block links allow the decoder to verify chain integrity without scanning all preceding content.

### Directory size includes c4m content

Directory entry sizes now include the size of the c4m content that describes the directory, giving a more accurate picture of total storage.

### Documentation

- Block link semantics design doc
- Large directory blocks design doc
- c4m identity paradox doc: rationale, edge cases, and open questions

## v1.0.9

### c4m canonical identification

All ID paths now detect c4m content and canonicalize it before identification. This ensures that semantically identical c4m files always produce the same C4 ID regardless of whitespace or field formatting differences.

### Enhanced `c4 cat`

- `-e` flag for ergonomic (pretty-printed) output
- `-r` flag for recursive directory expansion
- File path support: `c4 cat file.c4m` reads from disk, not just from store

### Bug fixes

- `storeDirectoryC4m` now uses Canonicalize+Canonical to match ComputeC4ID

### Documentation

- c4m canonical storage design document
- c4m detection design doc: two-phase check for recognizing c4m content

## v1.0.8

### Bare `c4` shortcuts

- `c4 <path>` works as `c4 id -s`: identify and store in one step
- Bare stdin stores by default; `-x` flag skips storage
- CR (`\r`) bytes rejected in c4m input to enforce Unix line endings

### Auto-sort on read

The decoder now auto-sorts entries to canonical order on decode. If the input was not in canonical order, a note is emitted to stderr.

### Spec clarifications

- Null mode (`-`) vs zero mode (`----------`) are semantically different and must not be conflated

### Bug fixes

- Null mode rendering fixed in pretty-print encoder and paths output

### Documentation

- Design docs: auto-sort-on-read, bare-command-defaults
- Updated progressive-scanning design doc

## v1.0.7

### New commands

- `c4 explain` — human-readable narration for `id`, `diff`, and `patch` operations
- `c4 paths` — convert between c4m format and plain path lists (bidirectional)
- `c4 intersect id|path` — find common entries between two c4m files by content or path

### README and install

- Rewrite of install section with Homebrew, binary downloads, and from-source options
- Toolkit table showing the cross-language C4 ecosystem
- License corrected to Apache 2.0

## v1.0.6

Version bump only (no functional changes).

## v1.0.5

### Scan: nothing is skipped

The scanner no longer hardcodes a `.git` skip or hides hidden files. Everything is included by default. Exclusions are runtime-only via `--exclude`, `--exclude-file`, or the `C4_EXCLUDE_FILE` environment variable.

### License

Switched from MIT to Apache 2.0.

### Documentation

- FAQ: SHA-512 permanence rationale
- FAQ: text vs binary format rationale (2% overhead finding)
- README: merge example added
- FAQ: fix c4py repo URL

## v1.0.4

### New: Multi-target distribution

`reconcile.Distribute` reads a source directory once and writes to
multiple destinations simultaneously — directories, stores, or both.
Content is hashed during the single read pass. This is the library
primitive behind c4sh's multi-destination copy.

```go
result, err := reconcile.Distribute("/mnt/card/",
    reconcile.ToDir("/mnt/shuttle/"),
    reconcile.ToDir("/mnt/backup/"),
    reconcile.ToStore(myStore),
)
```

### Documentation

- Terminology cleanup: "c4m file" used consistently in user-facing docs
- Removed unqualified performance claims ("instant" → specific descriptions)

## v1.0.3

### New: Public scan package

The directory scanner is now a public package (`github.com/Avalanche-io/c4/scan`)
for use by ecosystem tools (c4sh, c4-mcp, etc.):

```go
m, err := scan.Dir("/path/to/dir")
m, err := scan.Dir("/path", scan.WithMode(scan.ModeFull))
```

### New: Quiet mode (`-q`)

`c4 id -q`, `c4 diff -q`, and `c4 patch -q` suppress stdout output
for commands run for their side effects (e.g., `c4 id -sq .` stores
content silently).

### Performance: Guided scan

`c4 diff` and `c4 patch` now use guided scanning when comparing a c4m
file against a directory. Only files with changed size or timestamp are
hashed — unchanged files reuse the C4 ID from the reference manifest.

### Bug fixes

- Directory timestamps now set correctly after reconciliation (deepest first)
- Existing directories get metadata updates, not just newly created ones
- Timestamp comparisons truncated to second precision at the c4m/filesystem
  boundary (prevents spurious diffs from sub-second differences)
- `isTerminal()` checks stdin, not stderr, for interactive prompts
- Store setup prompt appears before scanning, not after
- 12 code quality fixes: unchecked error returns on `Put()`, `Remove()`,
  `MkdirAll()`; TOCTOU race in content sourcing; `os.Lstat` for symlink
  safety; `filepath.Join` for Windows path construction

## v1.0.2

- `-q` (quiet) flag on `id`, `diff`, and `patch` for silent side-effect operations
- Directory metadata (timestamps, permissions) now set on existing directories during reconciliation
- Directory chtimes deferred to post-pass for both new and existing directories

## v1.0.1

- Guided scan optimization for `diff` and `patch` — only hashes files with changed metadata
- Timestamp precision fix at c4m/filesystem boundary (second vs nanosecond)
- Interactive prompt timing fix (before scan, not after)
- `isTerminal()` checks stdin instead of stderr

## v1.0.0

First stable release.

### CLI

Eight commands with consistent semantics — all accept c4m files or directories interchangeably:

- `c4 id` — Identify files, directories, or c4m files
- `c4 cat` — Retrieve content by C4 ID from store
- `c4 diff` — Compare two states, produce patches
- `c4 patch` — Apply target state: reconcile directories, resolve patch chains
- `c4 merge` — Combine two or more filesystem trees
- `c4 log` — List patches in a chain
- `c4 split` — Split a patch chain at a given point
- `c4 version` — Print version

### c4m Format

Formally specified manifest format (SMPTE ST 2114:2017) for describing filesystem trees as plain text. Includes:

- Entry-only format with no directives — works natively with grep, awk, sort, diff
- Patch chains for incremental versioning
- Media file sequence notation (`frame.[0001-0100].exr`)
- Inline range data for self-contained c4m files
- Progressive resolution: structure, metadata, and full scan modes
- Universal Filename Encoding for arbitrary byte sequences in filenames
- Flow links for cross-location data relationships

### Content Store

- Local: adaptive trie-sharded directory with atomic writes
- S3: any S3-compatible object store (AWS, MinIO, Backblaze, Wasabi, Ceph)
- Multi-store: write to first, read from all (`C4_STORE=a,b,c`)
- Zero external dependencies — S3 SigV4 signing implemented with stdlib

### Filesystem Reconciliation

`c4 patch` materializes c4m descriptions to real directories with:

- Pre-flight content availability check — never starts what it can't finish
- Idempotent operations — safe to re-run after interruption
- Move optimization — reuses content already present at different paths
- `-s` stores pre-patch state and removed content for reversal
- `-r` reverts to pre-patch state using stored manifest
- `--dry-run` previews changes without modifying the filesystem

### Platform Support

- macOS, Linux, Windows (amd64, arm64)
- Go 1.16+ minimum
- Zero external dependencies

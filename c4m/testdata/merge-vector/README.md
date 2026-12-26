# Cross-implementation vector: a merge of two trees

The shared conformance fixture for a merge with no base (`c4 merge A B`,
`c4m.Merge(nil, local, remote)`). Each case folder holds two inputs and
what the merge gives:

| File            | Made by                                                                                       |
| --------------- | --------------------------------------------------------------------------------------------- |
| `local.c4m`     | this line's scanner on a tree on disk, dated 2026-01-02T09:04:05Z                             |
| `remote.c4m`    | the same, dated 2026-01-03T10:05:06Z; an entry alike on both sides carries the local time     |
| `merged.c4m`    | `Marshal(Merge(nil, local, remote))`, with the merge's time at 2026-01-05T12:00:00Z           |
| `conflicts.txt` | the conflicts it reports, one per line, sorted: `PATH local=NAME remote=NAME` (empty if none) |

## Cases

| Case                | local                                                        | remote                                                    | What it pins                                                                                                                                |
| ------------------- | ------------------------------------------------------------ | --------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------- |
| `flat-add`          | `sub/a.txt`                                                  | `sub/b.txt`                                               | no conflict; `sub/` is derived from what it holds and takes the merge's time                                                                |
| `nested`            | `deep/x/a.txt`, `same/s.txt`, `onlyL/o.txt`                  | `deep/x/b.txt`, `same/s.txt`                              | `deep/x/` and `deep/` above it are derived; `same/` (alike on both sides) and `onlyL/` (one side only) keep their lines, time included      |
| `remote-holds-more` | `empty/`, `more/a.txt`, `deep/x/a.txt`                       | the same, and `empty/r.txt`, `more/b.txt`, `deep/x/b.txt` | every folder of the result is the remote's, unchanged, and keeps the remote's time: the result is `remote.c4m`                              |
| `kind-file-dir`     | the file `name`, `keep.txt`                                  | the folder `name/` holding `inner.txt`                    | a file and a folder of one name are a conflict on `name`; both are kept as they are, neither renamed                                        |
| `kind-dir-file`     | the folder `name/`                                           | the file `name`                                           | the same, the other order                                                                                                                   |
| `kind-deep`         | `sub/name`                                                   | `sub/name/inner.txt`                                      | the same, one folder down; `sub/` is derived holding both                                                                                   |
| `content`           | `a.txt` "one"                                                | `a.txt` "two"                                             | one name, two contents: a conflict; the newer (remote) keeps the name, the other is kept as `a.txt.conflict`                                |
| `folder-both-add`   | `sub/a.txt`, `sub/x.txt` "one"                               | `sub/b.txt`, `sub/x.txt` "two"                            | a content conflict inside a folder both sides add to; `sub/` keeps its line in place, holds all four files, and is derived from them        |
| `null-id`           | `a.txt`, 20 bytes, unreadable                                | `a.txt`, 30 bytes, unreadable                             | two files whose C4 IDs are null, with different lines: a conflict; the newer (remote) keeps the name, the other is kept as `a.txt.conflict` |
| `null-id-swapped`   | `a.txt`, 30 bytes, unreadable                                | `a.txt`, 20 bytes, unreadable                             | the same, with the sizes exchanged                                                                                                          |
| `null-id-hardlink`  | `a.txt`, 20 bytes, unreadable, and `b.txt` hard-linked to it | `a.txt`, 20 bytes, unreadable                             | two files with null C4 IDs whose lines differ only by a hard-link marker: a conflict; at equal times the local one keeps the name           |

In `null-id` and `null-id-swapped` each `a.txt` is unreadable when its tree is scanned, so the scan records it with a null C4 ID. Its mode is null (`-`) as well, because this line's scanner records an unreadable file's mode as null. If that rule changes, those lines change, and the vector is regenerated.

In `null-id-hardlink` the same holds for `a.txt` on both sides. On the local side `b.txt` is a hard link to `a.txt`, and both carry the hard-link marker `->1`. This line's scanner records no hard-link marker, so the test sets it on those two entries through `c4m.Entry` (`HardLink`) after the scan, before `Marshal`. The c4m text is never edited.

## What every implementation must do

Run each case with the merge clock set to 2026-01-05T12:00:00Z, and give
exactly `merged.c4m` and `conflicts.txt`:

- report every conflict `conflicts.txt` names, a file and a folder of one
  name included;
- keep both versions of a conflicting file, the newer under the name and the
  other under `NAME.conflict`; keep both entries of a file-and-folder clash
  as they are;
- give every folder the merge changes the size and C4 ID derived from what
  the result holds under it, and the merge's time; a folder whose derived C4
  ID equals the same folder's in an input, either one, is unchanged and keeps
  that input's time, a null one included (the local one's when it equals
  both);
- keep every entry at its own depth under its own folder: a folder that holds
  a conflict keeps its line.

A merged c4m that names both `name` and `name/` describes no folder a disk
can hold; a caller resolves every conflict before using the result. `c4
merge` prints the conflicts, exits 1 and writes nothing.

## Regenerating

No line is composed by hand. `C4M_UPDATE_VECTORS=1 go test ./scan -run
TestMergeVectorInputs` rewrites the inputs from trees made on disk, and
`C4M_UPDATE_VECTORS=1 go test ./c4m -run TestMergeVector` rewrites
`merged.c4m` and `conflicts.txt`. Each test fails when the files differ
from what this line writes. Core's normaliser (`c4 id merged.c4m`) leaves
every `merged.c4m` byte-identical.

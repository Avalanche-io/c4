# Cross-implementation vector: merging a folder given as one line

A c4m can hold a folder as one line: its C4 ID, with nothing listed under it,
as `c4 cat ID` prints a stored description. What the folder holds is not in
the c4m; it is in the folder's listing, which has that C4 ID. A library's
merge reads no store, so it can't see into such a folder.

**The rule.** One C4 ID is one listing, so where any input lists the folder at
the same path with the same C4 ID, that listing answers for all of them.
After that, a function that makes a tree refuses when its answer depends on
what an unlisted folder holds, naming the folder. It doesn't depend on it when
every input that has the folder has it by one C4 ID, when only one side has it
and the base doesn't, or when the base and one side have it unchanged and the
other side lists it. Then the line is carried as stated, or is gone where one
side removed it. Never is the folder taken for an empty one: through 1.0.28
every implementation did, and the files in it were missing from the result
with nothing said.

A folder the merge leaves with nothing in it is an empty folder: size 0 and
the empty listing's C4 ID. Through 1.0.28 it kept its line, and so read as the
folder it had been, given as one line.

## Files

| File          | What it is                                                                  |
| ------------- | --------------------------------------------------------------------------- |
| `base.c4m`    | the common ancestor; absent for a merge with no base                        |
| `local.c4m`   | the first side                                                              |
| `remote.c4m`  | the second side                                                             |
| `merged.c4m`  | the result, with the merge's time at 2026-01-05T12:00:00Z; no conflicts     |
| `refused.txt` | in place of `merged.c4m`: the full path of the folder the refusal must name |

## Cases

| Case                                                            | What it pins                                                                                                            |
| --------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------- |
| `remote`, `local`                                               | one side lists `d/`, the other gives a different one as one line: refused                                               |
| `both`                                                          | both give `d/` as one line, by two C4 IDs: refused                                                                      |
| `a-folder-down`                                                 | `d/` is listed on both sides and `d/x/` is one line on one: refused, naming `d/x/`                                      |
| `same-remote`, `same-local`                                     | one C4 ID, listed on one side: the result lists it                                                                      |
| `same-both`                                                     | one C4 ID, one line on both sides: the result has the line as stated                                                    |
| `one-side-only`                                                 | only one side has `d/`: its line as stated                                                                              |
| `base-local-unchanged`, `base-remote-unchanged`                 | the base and one side have the same one line, the other side lists what it changed: that side's folder, with its time   |
| `base-both-changed`                                             | the base is one line and both sides changed the folder: refused                                                         |
| `base-changed-side`                                             | the side that changed gives the folder as one line: refused                                                             |
| `base-removed`                                                  | one side removed the folder, the other has it as the base does, one line: removed                                       |
| `base-removed-listed`                                           | the same, but the other side lists it: its listing answers for the base, and the folder is removed                      |
| `base-listed-remote-same`, `base-listed-local-same`             | the base and one side list it, the other has the same folder as one line: nothing changed, nothing is lost              |
| `base-local-unchanged-emptied`, `base-remote-unchanged-emptied` | the base and one side have the same one line, the other side emptied the folder: an empty folder, with that side's time |
| `emptied-by-both`                                               | each side removed a different one of the two files: an empty folder, with the merge's time                              |
| `emptied-one-line-other`                                        | the base lists it, one side has the same folder as one line, the other emptied it: an empty folder                      |

## Regenerating

No line is composed by hand. `C4M_UPDATE_VECTORS=1 go test ./c4m -run
TestByReferenceVector` rewrites every file but this one from trees built
through the c4m package. The test fails when a file differs from what the
library writes.

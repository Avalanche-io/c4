# c4 intersect — Find Common Entries Between C4M Files

## Summary

`c4 intersect` finds entries that appear in both of two c4m files, matching by either content identity or path. No default mode — the user must specify `id` or `path`.

## Usage

```
c4 intersect id <a.c4m> <b.c4m>      # match by C4 ID
c4 intersect path <a.c4m> <b.c4m>    # match by path
```

Both arguments can be c4m files or directories (scanned on the fly).

## Output

A valid c4m file containing the entries from the **second** argument that match entries in the first. Parent directories are included to preserve hierarchy.

## c4 intersect id

Find entries in `b.c4m` whose C4 IDs appear anywhere in `a.c4m`, regardless of path.

This is the operation only C4 can do — matching by content identity across different directory structures.

```
$ c4 intersect id found.c4m animatedFeature.c4m
drwxr-xr-x - - shots/
  drwxr-xr-x - - sh010/
    -rw-r--r-- 2026-03-24T10:15:00Z 842K monkey.blend  c46tRvWx...
    drwxr-xr-x - - renders/
      -rw-r--r-- 2026-03-24T11:30:00Z 2.1M render_001.png  c45KgBYE...

$ c4 intersect id found.c4m animatedFeature.c4m | c4 paths
shots/sh010/monkey.blend
shots/sh010/renders/render_001.png
```

Use case: "I found files on a server. Which project are they from, and where do they belong?"

## c4 intersect path

Find entries in `b.c4m` whose full paths also appear in `a.c4m`, regardless of content.

```
$ c4 intersect path v1.c4m v2.c4m
-rw-r--r-- 2026-03-20T10:00:00Z 842K scenes/monkey.blend  c46tRvWx...

$ c4 intersect path v2.c4m v1.c4m
-rw-r--r-- 2026-03-22T14:00:00Z 851K scenes/monkey.blend  c48nYqLm...
```

Use case: "These two versions have the same paths. Show me the entries from the second one." Diffing the two outputs shows what changed at each path.

### The output is the new filesystem (2026-11-24, rebuilt 2026-12-11)

The maintainer, 2026-11-24: "I think c4 intersect should do what we'd expect such an operation to do on a filesystem comparison. Point is you want a new filesystem that represents the intersection, so necessarily you need the correct new system's full directory structure. And how directories are represented is already defined for a filesystem so that should simply comply to the spec. If a folder remains, but it has no files, then the size should be zero not null and not the previous size as one might have from a naive line copy."

The same day: "In the c4 universe there is no special meaning to 'observed' that limits it to a 'real' filesystem. As far as we are concerned a c4m file IS a real file system", "now is the mod time of a c4m being created now unless the specific item in question has a known other value", and "the mod time should NEVER be based on contents, that has bad side effects." And on weighing the time: "Another argument is to prefer idempotency, and we break that whenever we introduce `now`."

Through 1.0.26 both verbs made up every folder above a match with a null mode, size and time, and `path` skipped folders, so a folder named alone selected nothing. Now both build one result (`intersection` in `cmd/c4/intersect.go`), following `c4m/SPECIFICATION.md`, "A C4M Made From Others" (awaiting the maintainer's approval). How it is built:

- every matched entry is `b`'s line, and so is every folder above one, with `b`'s mode;
- each folder's size and C4 ID are derived from what the result holds, by the one derivation the store pass and the normaliser use (`rederiveDirectory`, `cmd/c4/derive.go`), never copied from `b`;
- a folder's time is decided in one function, `folderTime`: a folder whose derived C4 ID equals the same folder's in an input is unchanged and keeps that input's time (`b`'s first, then `a`'s), which is also what keeps `intersect(RESULT, FULL)` equal to RESULT; every other folder takes `madeFolderTime`, the operation's time, one instant read once per run (`intersectNow`), UTC, whole seconds. No time is derived from contents;
- for `path`, `a` names each file, link or range it lists, and each folder it lists with nothing under it. A folder named alone, or any folder left with nothing in it, is an empty folder (size 0, the empty listing's C4 ID); it does not bring `b`'s contents. This reading of the ruling is put to the maintainer with the change;
- a folded range named whole is kept with its ID list.

So the output is the c4m a scan of a real folder holding exactly those entries, with those folder times, gives (`TestIntersectIsTheNewFilesystem`).

**The open question: the time of a folder the operation makes or changes.** The default is the operation's time; the alternative is null. Both are built behind `madeFolderTime`; test builds select the null one with `C4_TEST_FOLDER_TIME=null` (`cmd/c4/testhooks.go`, build tag `c4testhooks`), and a release build has neither seam. Measured on release/1.0.27 (`TestIntersectTimeAlternatives`, pinned):

|                         | 1. two clocks, same C4 ID | 2. intersect(RESULT, FULL) = RESULT | 3. patch and rescan, same C4 ID |
| ----------------------- | ------------------------- | ----------------------------------- | ------------------------------- |
| A: the operation's time | no                        | yes                                 | yes                             |
| B: null                 | yes                       | yes                                 | yes                             |

Left as before, both open questions: a folded range named in part (naming some frames selects nothing of it), and selecting nothing (the empty c4m).

## Composition

```
# Which of my mystery files are in any project?
for proj in ~/projects/*.c4m; do
  echo "--- $proj ---"
  c4 intersect id found.c4m "$proj" | c4 paths
done

# Files in both v1 and v2, with their v2 metadata
c4 intersect path v1.c4m v2.c4m

# Files in v1 but NOT in v2 (subtract = v1 minus intersection)
c4 diff <(c4 intersect path v1.c4m v2.c4m) v1.c4m
```

## Future extensions

```
c4 intersect name <a.c4m> <b.c4m>   # match by bare filename
c4 intersect size <a.c4m> <b.c4m>   # match by file size
```

These are natural extensions but not needed for the initial release.

## Notes

- No default mode. `c4 intersect` with no subcommand prints usage.
- Output is always a valid c4m from the second argument's perspective.
- Both inputs can be directories (scanned with `c4 id` internally).
- Output composes with `c4 paths`, `c4 diff`, `grep`, etc.

# Cross-implementation vector: a chain over an external base

The shared conformance fixture for a c4m whose first line names an external
base (SPECIFICATION.md, "First-Line Bare C4 ID"), with one section after the
base and with two. Every c4m implementation (Go `c4m`, c4py, c4ts, c4m-swift,
libc4) must pass it.

## Files

| File                 | What it is                                                                     |
| -------------------- | ------------------------------------------------------------------------------ |
| `base.c4m`           | the base: a one-file tree, `in.txt`. Its bytes' C4 ID is `base-id.txt`         |
| `base-id.txt`        | the base's C4 ID, the first line of `d1.c4m` and `chain2.c4m`                   |
| `d1.c4m`             | one section over the base: `a.txt` added                                       |
| `chain2.c4m`         | two sections over the base: `a.txt` added, then `b.txt`                        |
| `d1-root-id.txt`     | the description ID of the base with `d1.c4m` applied (`in.txt`, `a.txt`)       |
| `chain2-root-id.txt` | the description ID of the base with both sections applied (`in.txt`, `a.txt`, `b.txt`) |

The files' contents: `in.txt` is `in` plus a newline, `a.txt` is `a` plus a
newline, `b.txt` is `b` plus a newline. Every file is dated
2026-01-02T03:04:00Z with mode `-rw-r--r--`.

`chain2.c4m`'s interior boundary line is the state after its first section,
which is `d1-root-id.txt`.

## What a conforming implementation must do

| Reader                                           | `d1.c4m`                                          | `chain2.c4m`                                    |
| ------------------------------------------------ | ------------------------------------------------- | ----------------------------------------------- |
| a plain decoder (no store)                       | the section (`a.txt`) with the base named          | refuse, naming the ID in `base-id.txt`          |
| a reader that reads no store and returns a state | refuse, naming the ID in `base-id.txt`            | refuse, naming the ID in `base-id.txt`          |
| a resolver that can read `base.c4m` by its ID    | resolve to `d1-root-id.txt`                       | resolve to `chain2-root-id.txt`                 |

A plain decoder never returns `chain2.c4m`'s sections without the base. Each
section is a patch over the state the ones before it made, starting from
the base, and folding the sections into one patch is not the same: a section
that puts back an earlier change would turn into a removal.

## How it was made

With the reference `c4` CLI (release/1.0.27 at 98a6f80), never by hand:

- three trees, t0 = {`in.txt`}, t1 = t0 + `a.txt`, t2 = t1 + `b.txt`;
- `c4 id -s` of each; `base.c4m` is t0's;
- `c4 diff t0 t1 > d1.c4m`, `c4 diff t1 t2 > d2.c4m`, `cat d1.c4m d2.c4m > chain2.c4m`;
- `c4 patch d1.c4m` and `c4 patch chain2.c4m` give exactly the t1 and t2
  scans; the root IDs are those scans' description IDs.

The Go reference pins it in `c4m/chain_base_vector_test.go`.

# Checkpoints written by c4 1.0.26 over a null-time top folder

Two chains over the same three trees. Each chain is a scan of the first
tree, then a patch to the second, then a patch to the third; each patch
opens with a bare C4 ID, its checkpoint, naming the state it was made
for.

The trees: a file `a.txt` at the top, and a folder `x/` at the top whose
time is null, holding only a folder `y/` whose time is null, which holds
only `z.txt`, the one dated entry. Every other time is null. The second
tree adds `b.txt`, the third `c.txt`.

| File                       | Written by                                                                                                                                                                                                               | A resolving reader MUST                                                                                             |
| -------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------- |
| `refused-1.0.26-diffs.c4m` | The scans by `c4 id` 1.0.27; the patches by `c4 diff` 1.0.26; then the bare C4 ID that 1.0.26's `c4 diff` wrote at the end of its output removed with the awk repair in the repository README, as a user would have done | refuse it with `ErrPatchIDMismatch` at the second section's checkpoint (`c4 patch FILE` exits 1, nothing on stdout) |
| `resolves-1.0.27.c4m`      | c4 1.0.27 throughout: `c4 id`, then `c4 diff … >>` twice                                                                                                                                                                 | resolve it (`c4 patch FILE` exits 0)                                                                                |

The two files hold the same entries line for line and differ only in
their checkpoints.

## Why the first is refused

Through 1.0.26, computing a state's C4 ID gave a top-level folder with a
null time the time of its newest entry, when nothing beneath it stayed
null, before hashing. 1.0.27 stopped filling folder times from their
contents. So 1.0.26 named the first state by an ID in which `x/` carries
`z.txt`'s time, and a reader that checks checkpoints computes another ID
for that state, the one `resolves-1.0.27.c4m` carries at the same line.
1.0.27 read both files without checking, rc 0.

The repair is in CHANGELOG.md: flatten the chain with a 1.0.27 `c4`
(`c4 patch FILE > flat.c4m`), then grow it again from `flat.c4m` with
`c4 diff`.

The tests: `c4m/legacy_checkpoint_test.go` and
`cmd/c4/legacy_checkpoint_test.go`.

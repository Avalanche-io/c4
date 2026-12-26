# Cross-implementation vector: the folder lines of a patch

A patch that changes something in a folder restates the folder's line, with
the entries that change under it. That line, and the line of a folder the
patch adds, states the size and C4 ID of what the folder holds once the patch
is applied. Every c4m implementation (Go `c4m`, c4py, c4ts, c4-swift, libc4)
checks them then, and refuses the patch when they are not that folder's. It
never derives them again to make them fit: the line and what is listed
disagree about what the folder is, and the patch doesn't say which is right.

Each folder here holds `chain.c4m`, one tree and a patch to it. It adds
`new/` with a file in it, and a file in `sub/deep/`. The patch differs
between the cases in one line at most, and in the line above where noted.

| Case               | The patch                                                               | A reader MUST            |
| ------------------ | ----------------------------------------------------------------------- | ------------------------ |
| `right`            | as the library writes it                                                | resolve to `resolved.c4m` |
| `null-size`        | `sub/` states no size, and its C4 ID                                    | resolve to `resolved.c4m` |
| `wrong-size`       | `sub/` is one byte larger than it is                                    | refuse, naming `sub/`    |
| `wrong-id`         | `sub/` states another folder's C4 ID                                    | refuse, naming `sub/`    |
| `wrong-id-below`   | `sub/deep/` states another folder's C4 ID; `sub/` is right for that line | refuse, naming `sub/deep/` |
| `added-wrong-size` | `new/` is one byte larger than it is                                    | refuse, naming `new/`    |
| `added-wrong-id`   | `new/` states another folder's C4 ID                                    | refuse, naming `new/`    |

`refused.txt` holds the path the refusal names.

A folder line restated byte for byte is not checked: it is context for what
is listed under it (`deepen-vector`). Nor is one with a null C4 ID.

The Go library has refused these since 1.0.28; through 1.0.27 it applied them.
Through 1.0.28 the other four applied them.

No line is composed by hand. `C4M_UPDATE_VECTORS=1 go test ./c4m -run
TestChangedFolderVector` rewrites every file but this one from the library,
and the test fails if they differ from what it writes.

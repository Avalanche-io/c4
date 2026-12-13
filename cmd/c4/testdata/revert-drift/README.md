# revert-drift

`changeset-1.0.26.c4m` is the changeset the released `c4` 1.0.26 printed
for `c4 patch T.c4m d/`, written by that binary (not by hand), where:

- `d` held `a` ("one\n") and `k` ("keep\n");
- `t`, described by `T.c4m` with `c4 id -s`, held `a` ("two\n"), `k`
  ("keep\n") and `n` ("new\n");
- every file and folder was dated 2021-03-04T05:06:00Z, mode 0644 for files.

It is 1.0.26's form: the prior state's C4 ID, the patch's entries, then a
bare C4 ID naming the state after the patch. `TestRevertByChangesetWarnsOnlyOnDrift`
rebuilds the same tree, so the prior state this changeset names is the one
the test's forward patch stores, and reverts with it.

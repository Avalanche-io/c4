# c4 paths — Bidirectional Path/C4M Converter

> **On this line:** a path list must be relative to the tree, with no
> leading `./`, `/` or `../`; since 1.0.27 `c4 paths` refuses such a list,
> naming each such line, so the `find . -type f | c4 paths` examples below
> need `| sed 's|^\./||'` first (`docs/cli-reference.md`). `c4 id -c` takes
> a file, not `-` (stdin).

## Summary

`c4 paths` is a Unix filter that converts between c4m format and plain paths.

- c4m input → path output
- path input → c4m structure output (null metadata)

It detects the input format automatically.

## Usage

```
c4 paths <file.c4m>          # c4m to paths
c4 paths -                    # read c4m from stdin
cat file.c4m | c4 paths       # pipe
find . -type f | c4 paths     # paths to c4m
echo "src/main.go" | c4 paths # single path to c4m
```

## Examples

### c4m to paths

```
$ c4 paths project.c4m
.blenderrc
scenes/monkey.blend
renders/render_001.png
assets/
```

One path per line. Directories end with `/`. Full paths reconstructed from c4m depth/indentation.

### paths to c4m

```
$ echo -e "scenes/monkey.blend\nrenders/render_001.png" | c4 paths
drwxr-xr-x - - renders/
  - - - render_001.png -
drwxr-xr-x - - scenes/
  - - - monkey.blend -
```

Parent directories are created automatically. All metadata fields are null (`-`). This produces a structure-only c4m that can be filled in with `c4 id -c`.

### Composition

```
# List all .blend files in a project
c4 paths project.c4m | grep '\.blend$'

# Create a c4m from a find command
find /farm/output -name '*.exr' | c4 paths > renders.c4m

# Fill in metadata
find . -type f | c4 paths | c4 id -c - .
```

## Detection

The first line that is not blank or all whitespace decides (a line of only whitespace is skipped here, as the c4m decoder skips it):

- **c4m patch stream**: it is a bare C4 ID, and the first line after the opening bare C4 IDs is a c4m entry (below). A list of files named by C4 ID alone stays a path list.
- **c4m**: with its indentation (spaces and tabs) removed, it starts with a mode field followed by a space: the null mode `-`, or ten characters, a type (`-`, `d`, `l`, `p`, `s`, `b`, `c`) and nine permission characters (`r`, `w`, `x`, `-`, `s`, `S`, `t`, `T`).
- **Path list**: anything else. So ` front.txt`, `docs/a.txt` and `-dash.txt` begin path lists.

Detection only classifies the input. A path list's names are its lines exactly: reading removes only the line ending (`\n`, and one `\r` immediately before it; a `\r` that ends the input is that ending without its `\n`), and skips a blank line; a line of spaces is a name.

(Corrected for 1.0.28: this section said input is c4m if any line starts with a mode character or whitespace, which 1.0.27 does not do: it reads lists starting with ` front.txt`, `docs/a.txt` or `-dash.txt` as lists.)

## Output

- c4m → paths: one path per line, no trailing newline on last line
- paths → c4m: canonical c4m format, sorted, null metadata

# The shared C4 ID parse vector

What every implementation's C4 ID parser accepts and refuses (1.0.28). A C4
ID is exactly 90 characters: `c4`, then 88 base-58 digits, left-padded with
`1`, naming a number below 2^512 (the 64-byte SHA-512 digest). Anything else
is not a C4 ID, and is refused: never truncated, wrapped, or read as some
other ID.

## Files

| File        | What it is                                                        |
| ----------- | ----------------------------------------------------------------- |
| `cases.tsv` | The vector: one case per line. Never edit it by hand.             |
| `gen.py`    | Its generator: `python3 gen.py cases.tsv` writes it byte for byte. |

## Format

Lines starting `#` are comments. Every other line is one case, two fields
separated by a tab:

    <the input text, as hex>  <expected>

`<expected>` is one of:

- `ok <digest>`: the text parses to that 64-byte digest (128 lowercase hex
  digits);
- `refuse length`: the text is not 90 bytes long;
- `refuse prefix`: its first two bytes are not exactly `c4`;
- `refuse character <N>`: byte N (0-based) is outside the base-58
  alphabet, and it is the first such byte;
- `refuse range`: 88 valid digits naming a number of 2^512 or more.

The checks are made in that order: length, then prefix, then the first bad
character, then range. A parser refuses each case naming the kind given.
Every byte value is a possible input (the texts include NUL, CR, LF, tab
and bytes above 0x7F), which is why they are written as hex.

The largest C4 ID, 2^512 - 1, is
`c467rpwLCuS5DGA8KGZXKsVQ7dnPb9goRLoKfgGbLfQg9WoLUgNY77E2jT11fem3coV9nAkguBACzrU1iyZM4B8roQ`.
Every C4 ID has 88 digits of fixed width, so a value of 2^512 or more is
exactly a text whose digits compare greater than that one's, digit by digit
in alphabet order: a range check needs no arithmetic.

`cases.tsv` is made by `gen.py` beside it, and is the same file, byte for
byte, in core and every port of the suite (SHA-256
`fb6785104a60d1e860ca5e9945c662fa945dac3bdf4036dd0f5b0cb84c08517a`). Core's
test is `TestParseVector` (`id_parse_vector_test.go`).

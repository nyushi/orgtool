# orgtool

orgtool reads and searches Org mode files from the command line. It uses only
the Go standard library. This release provides four read-only commands.

## Install

With Go 1.22 or later, run this from a checkout of the repository. Go installs
the binary in `GOBIN` or, if unset, in `GOPATH/bin`.

```sh
go install .
```

## Addresses and output

A heading path uses `/` between headings. Escape a literal slash as `\/` and a
literal backslash as `\\`. Match exact heading titles after trimming surrounding
whitespace. Quote paths in the shell to preserve escapes. An empty path
(`''`) selects everything before the first heading, including an empty preamble.

For `get` and `find`, `--id ID` selects by the value of a heading's `:ID:`
property in place of a path. Both address forms select every match in document
order. Use `--nth N` to select a single one-based occurrence within each file.
For `find`, occurrence selection precedes property filtering and line matching.

Use `--format text|json|tsv`. Text is the default. Text and TSV rows use tabs
between columns and have no header. TSV escapes backslashes, tabs, line feeds
and carriage returns as `\\`, `\t`, `\n` and `\r` within fields. Decode TSV
escaping before reusing a path as a CLI argument.

## Commands

### outline

`orgtool outline FILE` lists headings in document order. Text and TSV columns
are depth, one-based line number, character count and path. The character
count covers the entire subtree, including the heading and line endings, and
counts Unicode code points. JSON also includes the individual heading name.

```console
$ orgtool outline testdata/workshop.org
1	5	212	Models
2	9	105	Models/Fold\/Map\\Draft
2	17	64	Models/Fold\/Map\\Draft
1	22	22	Supplies
```

### get

`orgtool get FILE (PATH | --id ID) [--nth N] [--body-only] [--json]` returns
the addressed heading through the end of its subtree. Use `--body-only` to
omit the opening heading line. Text writes the selected bytes in order.
TSV columns are path, heading line number and content. With `--json` or
`--format json`, the object contains the lowercase SHA-256 hash of the full
file and a `sections` array with `path`, `line` and `content`. The preamble's
line field is zero.

```console
$ orgtool get testdata/workshop.org 'Models/Fold\/Map\\Draft' --nth 2 --body-only
:PROPERTIES:
:STATE: waiting
:END:
mark green
```

### keys

`orgtool keys FILE` returns `#+key: value` entries from the preamble followed
by heading properties from closed `:PROPERTIES:` drawers. It preserves key
spelling and duplicate entries. Output fields are kind, path, key and value.
Preamble entries have an empty path.

```console
$ orgtool keys testdata/preamble.org --format json
[{"kind":"keyword","path":"","key":"title","value":"Paper scraps"}]
```

### find

`orgtool find FILE... (--section PATH | --id ID) --match REGEX [--nth N]
[--prop KEY=VALUE] [--fields F] [--limit N]` searches each selected subtree
below its opening heading. Each line is matched using Go regular expressions
after removing its line ending. Results follow file argument order and then
document order. The property filter checks the selected heading's own
properties. Property names are case-insensitive and values are exact.

Choose comma-separated fields from `file,section,line` in the desired column
order. The default is all three, and `line` is the matched line text. JSON
returns an array of objects containing the selected fields. The limit applies
across files. Zero means unlimited.

```console
$ orgtool find testdata/workshop.org testdata/sketch.org --section 'Models/Fold\/Map\\Draft' --match '^mark' --prop STATE=ready --fields line --limit 1 --format tsv
mark blue
```

## Exit codes

| Code | Meaning | Stage |
| --- | --- | --- |
| 0 | Success | M1 |
| 1 | No match | M1 |
| 2 | Invalid argument, format, or I/O failure | M1 |
| 3 | Ambiguous write address | Reserved for write commands |
| 4 | File hash changed | Reserved for write commands |
| 5 | Validation rejected the change | Reserved for write commands |
| 6 | Lock timed out | Reserved for write commands |

JSON errors go to stdout with `error`, `message` and `hint` fields. Text and
TSV errors go to stderr in plain text.

## File safety

M1 opens input files for reading and stores the original bytes. Text extraction
uses ranges of those bytes, preserving line endings and the final newline
where present. Heading recognition skips the contents of `#+BEGIN_…` blocks
through their matching `#+END_…` markers.

## License

MIT. See [LICENSE](LICENSE).

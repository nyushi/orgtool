# orgtool

orgtool reads, searches, and edits Org mode files from the command line. It
uses only the Go standard library. File locking requires an OS with Unix
`flock` support, such as Linux or macOS.

## Install

With Go 1.22 or later, run this from a checkout of the repository. Go installs
the binary in `GOBIN` or, if unset, in `GOPATH/bin`.

```sh
go install .
```

## Help and version

Use `orgtool --help`, `orgtool -h`, or `orgtool help` for the command
list. For command usage and options, use `orgtool COMMAND --help`,
`orgtool COMMAND -h`, `orgtool COMMAND help`, or `orgtool help COMMAND`.
Help goes to stdout and exits 0. Running `orgtool` with no arguments
prints the same top-level help to stderr and exits 2.

`orgtool --version` and `orgtool version` print the same version line.

```console
$ orgtool --version
orgtool 0.1.0
```

## Addresses and output

A heading path uses `/` between headings. Escape a literal slash as `\/` and a
literal backslash as `\\`. Quote paths in the shell to preserve escapes.

At each level, orgtool first looks for a full heading title that matches the
path segment among siblings. If there are no exact matches, it compares the
segment to each sibling title after removing one leading all-uppercase word
followed by whitespace and a trailing tag run such as `:work:review:` preceded
by whitespace. Tag names can contain letters, numbers, `_`, `@`, `#`, and
`%`. The fallback trims surrounding whitespace from the resulting title.
The path segment is used as typed after unescaping. Output paths retain the
full heading titles.

```console
$ printf '* Projects\n** TODO Task one :work:review:\nmark blue\n' | orgtool get - 'Projects/Task one'
** TODO Task one :work:review:
mark blue
```

An empty path (`''`) selects everything before the first heading, including
an empty preamble.

For `get` and `find`, `--id ID` selects by the value of a heading's `:ID:`
property in place of a path. Both address forms select every match in document
order. Use `--nth N` to select a single one-based occurrence within each file.
For `find`, occurrence selection precedes property filtering and line matching.
The section commands `set-line`, `append`, `insert`, `set-body`, and `delete` also
accept `--id ID` and require a unique address. An empty path lets `set-line`
and `insert` search preamble lines, `append` insert before the first heading,
`set-body` replace the preamble, and `delete` remove it.

Use `--format text|json|tsv`. Text is the default. Text and TSV rows use tabs
between columns and have no header. TSV escapes backslashes, tabs, line feeds
and carriage returns as `\\`, `\t`, `\n` and `\r` within fields. Decode TSV
escaping before reusing a path as a CLI argument.

## Standard input

Use `-` as FILE with `outline`, `get`, `keys`, or `find` to read
standard input. In a multi-file `find`, stdin is consumed at the first
`-` in argument order. Any later `-` sees empty input. Matches from
stdin use `-` in the file column.

`set-line`, `append`, `insert`, `set-body`, `delete`, `apply`, and `put` reject `-` as
the target FILE with exit code 2. Locking and atomic replacement require a
file path. `append` and `insert` read the text to add from stdin. `set-body`
reads the replacement body from stdin, and `put` reads the complete file.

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

`orgtool find FILE... [--section PATH | --id ID] --match REGEX [--nth N]
[--prop KEY=VALUE] [--fields F] [--limit N]` searches the whole file by
default, including heading lines. The section column shows the path of the
heading that contains each match and is empty for preamble matches. The
property filter checks the containing heading's own properties.

With `--section` or `--id`, find searches each selected subtree below its
opening heading. The section column and property filter use the selected
heading, including for matches within descendants. Use `--section ''` to
search only the preamble. `--nth` requires `--section` or `--id`.

Each line is matched using Go regular expressions after removing its line
ending. Results follow file argument order and then document order.
Property names are case-insensitive and values are exact.

Choose comma-separated fields from `file,section,line` in the desired column
order. The default is all three, and `line` is the matched line text. JSON
returns an array of objects containing the selected fields. The limit applies
across files. Zero means unlimited.

```console
$ orgtool find testdata/workshop.org testdata/sketch.org --section 'Models/Fold\/Map\\Draft' --match '^mark' --prop STATE=ready --fields line --limit 1 --format tsv
mark blue
```

```console
$ printf 'mark ink\n* Shapes\nmark oval\n' | orgtool find - --match '^mark' --fields section,line
	mark ink
Shapes	mark oval
```

The write commands below share these options.

```text
--lock-dir DIR           Store locks in DIR
--lock-timeout DURATION  Wait for the lock for up to DURATION (default 2s)
```

### set-line

`orgtool set-line FILE (PATH | --id ID) --match REGEX --replace TEXT`
replaces exactly one matching line below the selected heading, including
within descendants. The regex runs on lines with their terminators removed.
The replacement is literal text and can be empty. Zero matches return code 1
and multiple matches return code 2. A successful write produces no output.

The write examples share this fictional file. Paths in the diff reflect the
file argument.

```console
$ printf '* Shapes\nmark oval\n* Scraps\npaper\n' > demo.org
$ orgtool set-line demo.org Shapes --match '^mark oval$' --replace 'mark square' --dry-run
--- demo.org
+++ demo.org
@@ -2,1 +2,1 @@
-mark oval
+mark square
$ orgtool set-line demo.org Shapes --match '^mark oval$' --replace 'mark square'
$ orgtool get demo.org Shapes
* Shapes
mark square
```

### append

`orgtool append FILE (PATH | --id ID) [--unique-key REGEX]` adds stdin at
the end of the addressed subtree. With `--unique-key`, a matching line
anywhere below the selected heading makes the append a successful no-op.
Choose a regex that matches a line the input adds to that subtree. Empty
stdin also succeeds without changing the file. Line endings supplied in
stdin are kept except for the final separator when needed to preserve
the file's trailing newline state.

```console
$ printf 'label triangle\n' | orgtool append demo.org Shapes --unique-key '^label triangle$' --lock-dir locks --lock-timeout 5s
$ printf 'label triangle\n' | orgtool append demo.org Shapes --unique-key '^label triangle$' --lock-dir locks --lock-timeout 5s
$ orgtool get demo.org Shapes
* Shapes
mark square
label triangle
```

### insert

`orgtool insert FILE (PATH | --id ID) --after REGEX [--unique-key REGEX]`
inserts stdin immediately after the one line matching `--after`. The search
includes the opening heading and all descendants. Zero matches return code
1, and multiple matches return code 2. If `--unique-key` matches anywhere in
the same range, the command succeeds without checking for an anchor match
or running validation or saving history.

In a CRLF file, inserted line endings use CRLF. The file retains its final
newline state. At an unterminated EOF, trailing line endings in stdin are
removed before insertion. Empty stdin leaves the file unchanged after a
successful match.

```console
$ printf '* Models\n- 状態: drafted\nFold paper\n' > models.org
$ printf '%s\n' '- Note: fold twice' | orgtool insert models.org Models --after '^- 状態:' --unique-key '^- Note: fold twice$'
$ orgtool get models.org Models
* Models
- 状態: drafted
- Note: fold twice
Fold paper
```

### set-body

`orgtool set-body FILE (PATH | --id ID)` replaces the exact range returned
by `get --body-only` with stdin, including any property drawers and child
headings in that range. The opening heading stays in place. Empty stdin
clears the body. The address must match exactly one section.

Supplied line endings are kept. When a separator or final newline is
needed, orgtool uses the file's line-ending style. At an unterminated EOF,
trailing line endings are removed from the replacement. If clearing the
final body would expose the heading's newline in an unterminated file,
the edit fails with code 2 to preserve both the heading and the original
EOF state. Identical results skip validation and history.

```console
$ printf '* TODO Shapes :fold:\nold\n** Triangle\ncrease\n* Scraps\npaper\n' > body.org
$ printf 'mark square' | orgtool set-body body.org Shapes
$ orgtool get body.org Shapes
* TODO Shapes :fold:
mark square
```

### delete

`orgtool delete FILE (PATH | --id ID)` removes the selected heading and its
subtree. It leaves an empty file when the selected range covers the whole
file.

```console
$ orgtool delete demo.org Scraps
$ orgtool outline demo.org
1	1	36	Shapes
```

### apply

`orgtool apply FILE OPS.json` reads a JSON array of edit objects. It runs
them in array order against the result of each preceding edit, so later
operations can use newly added headings or text. A failure in any operation
leaves the original file intact. A changed result uses one lock and one
replacement. An empty array or a batch whose final bytes match the original
succeeds silently.

Each object has an `op` string and exactly one address, either `path`
(which can be empty to select the preamble) or a nonempty `id`. The other
fields are strings and depend on the operation.

| `op` | Required fields besides the address | Optional field |
| --- | --- | --- |
| `set-line` | `match`, `replace` | |
| `append` | `text` (the equivalent of stdin) | `unique-key` |
| `insert` | `after` (anchor regex), `text` (the equivalent of stdin) | `unique-key` |
| `set-body` | `text` (the equivalent of stdin, including an empty string) | |
| `delete` | None | |

The example continues with the file from the previous commands. The
validator checks the final proposed content, and the history file contains
the bytes from immediately before the batch.

```console
$ printf '%s\n' '[{"op":"set-line","path":"Shapes","match":"^mark square$","replace":"mark hexagon"},{"op":"insert","path":"Shapes","after":"^label triangle$","text":"label star","unique-key":"^label star$"}]' > ops.json
$ orgtool apply demo.org ops.json --validate 'grep -q "^label star$"' --history-dir history --keep 2
$ orgtool get demo.org Shapes
* Shapes
mark hexagon
label triangle
label star
$ cat history/orgtool-*
* Shapes
mark square
label triangle
```

### put

`orgtool put FILE [--create]` replaces the entire file with stdin bytes
verbatim, including line endings and any missing final newline. Empty stdin
truncates an existing file to zero bytes. Identical bytes succeed silently
and skip replacement, validation, and history.

A missing file returns exit code 2 unless `--create` is given. Creation
requires an existing parent directory and gives the file mode `0600` (owner
read and write). It saves no history snapshot because there is no previous
version. With `--create`, an absent file fails any `--expect-hash` check.
Successful writes are silent. Use `--dry-run` for a diff.

```console
$ printf '* Plan\nFold paper\n' | orgtool put plan.org --create
$ printf '* Plan\nCut paper\n' | orgtool put plan.org --dry-run
--- plan.org
+++ plan.org
@@ -2,1 +2,1 @@
-Fold paper
+Cut paper
$ orgtool get plan.org Plan
* Plan
Fold paper
```

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | Success |
| 1 | No match |
| 2 | Invalid argument, format, or I/O failure, including an unusable lock directory or lock file |
| 3 | Ambiguous write address |
| 4 | File hash changed |
| 5 | Validation rejected the change |
| 6 | Lock timed out |

JSON errors go to stdout with `error`, `message` and `hint` fields. Text and
TSV errors go to stderr in plain text.

## File safety

Write commands accept `--expect-hash HASH`. Pass the lowercase SHA-256
returned by `get --json` to refuse edits if any bytes have changed since
that read. Use `--dry-run` to preview the same edit against a read-only
snapshot. Text prints a unified diff, JSON returns a `diff` field, and TSV
returns the escaped diff as a single field. A no-op emits no diff.

Writes take an exclusive advisory lock with `flock`. By default, lock files
are stored in `orgtool/locks` under the directory returned by Go's
`os.UserCacheDir()`. Use `--lock-dir DIR` to override the location. orgtool
creates the lock directory as needed and exits with code 2 if it cannot
locate, create, or use the lock storage. The lock file name is the lowercase
SHA-256 of the resolved absolute target path followed by `.lock`. Writers
using the same lock directory share a lock across symlink aliases and
target replacements. Use the same lock directory for all writers that
need to coordinate. orgtool leaves the lock file in place after release.

The default wait is two seconds. Use `--lock-timeout DURATION` with a Go
duration such as `500ms` or `5s`. A zero duration tries the lock once.
Negative durations are invalid. A timeout exits with code 6. Dry runs
skip locking.

A changed file is written and synced as a temporary file in the target's
directory, then renamed over the original with its permission bits
preserved. A symbolic link continues to point at the resolved target.
Hard links retain the old inode.

Use `--validate CMD` to check the complete proposed file before writing.
orgtool runs CMD through `/bin/sh -c` and sends the proposed bytes to its
stdin. Validator stdout and stderr are discarded. A failed validator returns
code 5 and leaves the file and history intact.

Use `--history-dir DIR --keep N` together to save the previous file bytes
before replacing the target and prune to the newest N snapshots after
replacement. N must be a nonnegative integer. With zero, all snapshots for
that file are pruned. orgtool creates DIR if needed. Snapshot names are
`orgtool-<SHA-256 of resolved absolute target path>-<20-digit sequence>`.
Retention is per resolved target, so several targets can share DIR. Only
snapshots in the target's history stream are pruned. If pruning fails after
replacement, orgtool reports an I/O error and the new file remains in place.
Dry runs and edits that leave the final bytes identical skip validation and
history.

Section edits preserve bytes outside their target and keep the final newline
state when the result contains bytes. A section edit that cannot meet both
requirements fails with code 2. For example, deleting an unterminated final section after
another section would expose the previous section's terminating newline.
Heading recognition skips contents of `#+BEGIN_…` blocks through their
matching `#+END_…` markers, with block names matched case-insensitively.
A begin marker with no matching end later in the file is an ordinary line.

## License

MIT. See [LICENSE](LICENSE).

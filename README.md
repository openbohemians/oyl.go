# oyl.go

Go bindings for [Oyl](https://github.com/openbohemians/oyl), the optimized
YAML library: decoding YAML into Go values and writing them as YAML, with
go-yaml's API (its Nodes too), YAML read and written as events, and YAML
to JSON the way Kubernetes reads it. Three to seven times as fast as
go-yaml and sigs.k8s.io/yaml on real manifests.

```go
import "github.com/openbohemians/oyl.go"

var cfg Config
err := oyl.Unmarshal(data, &cfg)  // YAML 1.2
out, err := oyl.Marshal(cfg)

json, err := oyl.YAMLToJSON(manifest)  // as Kubernetes reads YAML
```

**Status:** it vendors Oyl 1.5.0; `c/COMMIT` names the commit. Oyl's work
is done in C, one call per document. Its sources are vendored in `c/`, so
building needs only a C compiler: cgo must be on (`CGO_ENABLED=1`, the
default when not cross-compiling). It's tested on Linux, macOS and
Windows (with MinGW's GCC, which cgo uses there).

## Decoding and encoding

`Unmarshal`, `Marshal`, `NewDecoder` and `NewEncoder` work as go-yaml's
do:

- A struct's keys are its fields' `yaml` tags, else their `json` tags (so
  Kubernetes types work, `json:",inline"` included), else the field names
  lowercased; with `omitempty`, `flow`, `inline` and `-`.
- A struct tagged for encoding/json alone (no `yaml` tags) is also read
  by encoding/json's rules, as sigs.k8s.io/yaml reads it: an embedded
  struct with no name in its tag is inlined (Helm's `ChartVersion` embeds
  `*chart.Metadata` so), and a key two fields claim goes to the shallower
  field, then the tagged one, else to neither. Elsewhere, as in go-yaml,
  an untagged embedded struct is a key of its own and a key claimed twice
  is an error.
- Decoding into an interface gives `map[string]any` (or `map[any]any`
  when a key isn't a string), `[]any`, `int` (else `int64` or `uint64`),
  `float64`, `bool`, `string` and `nil`. A string field takes any
  scalar's text, and null sets the zero value.
- Aliases are followed and `<<` merge keys applied. A key written twice in
  a mapping is an error, as YAML says. Alias bombs fail instead of
  exhausting memory.
- `time.Time` reads timestamps and is written `!!timestamp`;
  `time.Duration` reads and writes Go durations (`1m30s`); `[]byte` reads
  and writes `!!binary`. Types implementing `Marshaler`, `Unmarshaler`,
  `encoding.TextMarshaler` or `encoding.TextUnmarshaler` handle
  themselves. `Unmarshaler` takes go-yaml v3's form,
  `UnmarshalYAML(*oyl.Node) error`; go-yaml v2's,
  `UnmarshalYAML(func(any) error) error`, works too.
- `WithKnownFields()` (or `Decoder.KnownFields`) makes a key no field
  matches an error. A `Decoder` reads a stream's documents one by one,
  then gives `io.EOF`.

Scalars are typed by YAML 1.2 by default: `yes`, `on` and dates are
strings, `0777` is 777. `WithDialect` reads older YAML:

```go
var v map[string]any
oyl.Unmarshal([]byte("enabled: yes\nmode: 0755\n"), &v, oyl.WithDialect(oyl.YAML11))
// map[enabled:true mode:493]
```

| Dialect | Types |
|---------|-------|
| `YAML12` | YAML 1.2's Core schema (the default) |
| `YAML11` | YAML 1.1 as PyYAML reads it: also `yes`/`no`/`on`/`off`, 0-octal, `0b`, base 60, timestamps |
| `GoYAML2` | go-yaml v2's, as Kubernetes reads YAML: YAML 1.1's and `y`/`n`; its merge order |

A document that starts with `%YAML 1.1` is read as YAML 1.1 whatever the
dialect.

What `Marshal` writes reads back as the same data in YAML 1.2, YAML 1.1
and go-yaml v2 readers alike: a string any of them would read as another
type is quoted (`"yes"`, `"on"`, `"y"`, `"017"`, `"1:30"`, `""`), text with
line breaks is a literal block (`|`), and a float always has a dot (`1.0`,
`1.0e+20`). Map keys are sorted; nil slices and maps are `[]` and `{}`.
Values nested deeper than `MaxDepth` are an error, which catches cycles.

Where it differs from go-yaml v3: decoding stops at the first error, an
`*oyl.Error` with the line and column; integers beyond 64 bits are
strings; plain scalars are typed by YAML 1.2 alone by default (v3 mixes
in YAML 1.1's: a date is a timestamp, `0777` is 511).

## Nodes

`oyl.Node` is go-yaml v3's `yaml.Node`: a document as written, with each
node's kind, style, tag, value, anchor, aliases, and line and column.
Unmarshal into a `Node` to look at a document or edit it, and `Marshal`
it to write it back; give a struct a field of type `Node` (or `*Node`)
to leave that part undecoded, and decode it later with `Node.Decode`:

```go
var doc struct {
    Kind string
    Spec oyl.Node  // decoded once the kind is known
}
err := oyl.Unmarshal(data, &doc)
var spec DeploymentSpec
err = doc.Spec.Decode(&spec)  // errors give the line in data
```

- Read from YAML, a node's `Tag` is the tag written (and `Style` has
  `TaggedStyle`), else the one its dialect resolved: `!!str`, `!!int`,
  `!!map`... Lines and columns count from 1, columns in characters, as
  v3's do: checked against v3 on the 866 Kubernetes documents of "Same
  output, checked" below, where the only differences are YAML 1.2's.
- `Node.Decode` decodes a node as `Unmarshal` decodes the document it
  came from, in the dialect that read it, merges and aliases included,
  even to anchors outside the node. An edited node decodes as edited.
- `Marshal` writes a node's styles, anchors and aliases, and its tag
  only where it's written (`TaggedStyle`) or needed to read back the
  same. A `!!str` that any reader would type otherwise is quoted (`"12"`,
  `"yes"`); a node read as YAML 1.1 is written as YAML 1.1, so `on: yes`
  stays `on: yes`.
- `Node.Encode`, `ShortTag`, `LongTag`, `IsZero` and `SetString` work as
  v3's do.
- **Comments aren't kept yet**: `HeadComment`, `LineComment` and
  `FootComment` stay empty, and `Marshal` ignores them.

Where nodes differ from v3's: tags follow YAML 1.2 by default, so a
plain date is `!!str` (v3: `!!timestamp`) and `! 12` is `!!str` (v3:
`!!int`); a block scalar ending the input without a line break gets one,
as YAML 1.2's test suite has it; a `*Node` field takes its node (v3
fails); invalid UTF-8 is written as it is (v3 makes it `!!binary`); and
`Marshal` writes a tag v3 drops when the node wouldn't read back without
it (`!!int "12"`).

## Events

A `Parser` reads a stream as events, one at a time, and an `Emitter`
writes events as YAML. go-yaml has no such API; these are Oyl's, as its
Rust and Crystal libraries have them:

```go
p := oyl.NewParser(r)
for {
    ev, err := p.Next()
    if err == io.EOF {
        break
    } else if err != nil {
        return err
    }
    if ev.Kind == oyl.ScalarEvent {
        fmt.Println(ev.Start.Line, ev.Value)
    }
}
```

- The events are `StreamStartEvent`, each document's
  `DocumentStartEvent`, its nodes and `DocumentEndEvent`, then
  `StreamEndEvent`. A node is a `ScalarEvent`, an `AliasEvent`, or a
  mapping or sequence: its start event, what it holds (a mapping's keys
  and values alternating), and its end event.
- An event is the stream as written: a `Tag` only where one is written
  (short, as nodes have it: `!!int`, `!foo`), aliases as aliases, merge
  keys as keys, each scalar's `Style`, and where it starts and ends (byte
  offset, line, and column in characters, as for nodes). A document's
  start carries its `%YAML` and `%TAG` `Directives`, and `Parser.Dialect`
  names the dialect reading it.
- An `Emitter` writes what reads back as the same events, but for their
  places and some styles: a folded scalar is written literal (its text is
  already folded), and a scalar is double-quoted where its style can't
  keep its text, as is a `!!str` that would read as a number or bool
  untagged. It writes each document to its `io.Writer` at the document's
  `DocumentEndEvent`, in one `Write`, so it holds a stream one document
  at a time. Events out of order are an error by the end of their
  document, naming the event; the documents before it stay written.
  Checked on the 866 Kubernetes documents of "Same output, checked"
  below: their events, written and read back, are the same in all three
  dialects.

## YAML to JSON

`oyl.YAMLToJSON` and `oyl.YAMLToJSONStrict` give byte for byte the JSON of
[sigs.k8s.io/yaml](https://github.com/kubernetes-sigs/yaml)'s functions of
the same names, the ones behind kubectl and client-go's YAML decoding:
go-yaml v2's types (`yes` and `on` are true, `0777` is octal, `1e3` is a
float), its merge-key order, the first document only, keys sorted, and
numbers and strings written as Go's `encoding/json` writes them. They can
replace `sigs.k8s.io/yaml`'s anywhere it converts YAML to JSON.

### Same output, checked

`go test` converts every file in `testdata/` with both libraries and
compares the bytes (or that both fail). Point `OYL_COMPARE` at a directory
to compare your own YAML:

```sh
OYL_COMPARE=path/to/manifests go test -run TestSameAsSigsYAML -v
```

It was run on 866 documents of public Kubernetes manifests (the
Kubernetes examples and website, and the Argo CD, cert-manager and
Prometheus Operator install bundles): all identical, or failing in both.

Where they can differ:

- **Nesting deeper than 256 levels** is an error here (`MaxDepth`); go-yaml
  v2 allows 10,000. Oyl's parser recurses on some input, and cgo runs it
  on threads whose stacks may be small.
- **Error messages** differ. As with `sigs.k8s.io/yaml`, they carry no
  compatibility promise; Oyl's give the line (`yaml: line 3: ...`) and
  are an `*oyl.Error` with the column too.
- **Some of libyaml's syntax quirks** aren't copied: `?x` as an explicit
  key, anchor names cut at `:`, and text after the first document's root
  node ignored even when malformed. Each is malformed or rare YAML.

## Upgrading YAML 1.1 to 1.2

`oyl.Upgrade` makes a YAML 1.1 file read the same in YAML 1.2, rewriting
only what a 1.2 reader would read otherwise and keeping every other byte:
comments, layout, quoting, key order. Name the file's reader (`oyl.GoYAML2`
for go-yaml v2 and Kubernetes, `oyl.YAML11` for PyYAML and Ansible), and
afterwards the file reads the same in it and in YAML 1.2:

```go
out, fixes, err := oyl.Upgrade([]byte("enabled: yes\nmode: 0755\nid: y\n"), oyl.WithDialect(oyl.GoYAML2))
// out: "enabled: true\nmode: 0o755\nid: true\n"
for _, f := range fixes {
    fmt.Printf("%d:%d %s -> %s  %s\n", f.Line, f.Column, f.Before, f.After, f.Message)
}
```

Values keep the reader's meaning (`yes` was true), keys their text (`on:`
is a name); `oyl.UpgradeKeysKeepValue()` and `oyl.UpgradeValuesKeepText()`
flip either. Without `WithDialect`, what PyYAML and go-yaml v2 read alike
is fixed, and what they read otherwise is reported (`Fixed` false), left
for you.

## Speed

```sh
go test -run '^$' -bench .
OYL_BENCH=path/to/manifests go test -run '^$' -bench Dir   # your own YAML
```

YAML to JSON:

| Input | oyl | sigs.k8s.io/yaml | |
|---|---|---|---|
| 866 public Kubernetes documents, 7.3 MB (the comparison set above) | 333 MB/s | 48 MB/s | 7.0x |
| small manifests (`testdata/`, a few hundred bytes each) | 81 MB/s | 13.4 MB/s | 6.1x |
| a synthetic 1 MB CRD, all short keys | 124 MB/s | 16 MB/s | 7.7x |

Small documents spend more of their time on the fixed cost of a call.

Decoding into interface values and into Nodes, and writing values back,
against go-yaml v3 (`go.yaml.in/yaml/v3`) and sigs.k8s.io/yaml (go-yaml
v2, then `encoding/json`). Speeds count the bytes of YAML read, for
writing too:

| Input | oyl | go-yaml v3 | sigs.k8s.io/yaml |
|---|---|---|---|
| decode, the 866 Kubernetes documents | 207 MB/s | 45 MB/s (4.6x) | 37 MB/s (5.6x) |
| decode, the synthetic CRD | 73 MB/s | 12.9 MB/s (5.7x) | 12.2 MB/s (6.0x) |
| decode into a Node, the 866 Kubernetes documents | 194 MB/s | 55 MB/s (3.5x) | |
| decode into a Node, the synthetic CRD | 89 MB/s | 19 MB/s (4.7x) | |
| encode, the 866 Kubernetes documents | 176 MB/s | 28 MB/s (6.3x) | |
| encode, the synthetic CRD | 58 MB/s | 10.4 MB/s (5.6x) | 7.2 MB/s (8.1x) |

Events have no counterpart in go-yaml: a `Parser` reads the 866
documents at 308 MB/s and the CRD at 165 MB/s, and an `Emitter` writes
their events at 437 and 213 MB/s.

(Intel Core Ultra 7 155H, one core, Go 1.27.)

## Updating Oyl

`c/` holds a copy of Oyl's sources, and `c/COMMIT` names the commit they
came from. From a checkout of Oyl:

```sh
scripts/sync-oyl.sh path/to/oyl          # its committed HEAD
scripts/sync-oyl.sh path/to/oyl v1.5.0   # or a release tag
go test
```

The script also writes one small `.c` file per Oyl source in the package
directory, which includes it: cgo compiles only the package's own
directory.

## License

MIT; Oyl's own license is in `c/LICENSE`.

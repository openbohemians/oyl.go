package oyl

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	yamlv3 "sigs.k8s.io/yaml/goyaml.v3"
)

// nodeInputs are YAML documents whose Nodes are compared with go-yaml v3's.
var nodeInputs = []string{
	"a: 1\n",
	"---\na: &x 1\nb: *x\n",
	"%YAML 1.1\n---\nfoo\n",
	"# c\n\n  - x\n  - é: ü\n",
	"key:\n  - ? q\n  - k:\n",
	"y: !!str 12\nz: \"12\"\nw: <<\nu: !foo bar\nt: [a, {b: c}]\n",
	"---\n",
	"--- !!map\n? a\n: b\n",
	"é: &a [1]\nü: *a\n",
	"a: |\n  lit\nb: >-\n  fold\nc: 'single'\nd: \"dq\\tx\"\n",
	"base: &b {x: 1, y: 2}\nderived:\n  <<: *b\n  y: 3\n",
	"- &a !!str x\n- *a\n- &a y\n- *a\n",
	"[1, 2.5, true, null, ~, '', \"\", 0x1F, 0o17, -.inf, .nan]\n",
	"{a: [b, {c: d}], e: f}\n",
	"a:\n  b:\n    c: d\n  e: |-\n    x\n    y\nf: g\n",
	"? [a, b]\n: c\n? {d: e}\n: f\n",
	"a: 1\n---\nb: 2\n...\n---\nc: 3\n",
	"\xef\xbb\xbfa: b\n",
	"日本: 語\n語: [日, 本]\n",
	"a: b # comment\n# another\nc: d\n",
	"- - a\n  - b\n- - c\n",
	"plain multi\n  line\n",
	"a: !!binary aGVsbG8=\nb: !!timestamp 2001-12-14\nc: !!float 1\n",
}

// TestNodeSameAsV3 reads documents into Nodes as go-yaml v3 does: kinds,
// styles, tags, values, anchors, aliases and positions.
func TestNodeSameAsV3(t *testing.T) {
	for name, in := range nodeTestInputs() {
		if v3Differs[filepath.Base(name)] {
			continue
		}
		dec := NewDecoder(strings.NewReader(string(in)))
		ref := yamlv3.NewDecoder(strings.NewReader(string(in)))
		for k := 0; ; k++ {
			var got Node
			var want yamlv3.Node
			err1 := dec.Decode(&got)
			err2 := ref.Decode(&want)
			if err1 != nil || err2 != nil {
				if (err1 == nil) != (err2 == nil) && !strings.Contains(name, "error") && !strings.Contains(name, "duplicate") {
					t.Errorf("%s doc %d: oyl %v, v3 %v", name, k, err1, err2)
				}
				break
			}
			for _, diff := range diffNodes(&got, &want, "$", map[*Node]*yamlv3.Node{}) {
				t.Errorf("%s doc %d: %s", name, k, diff)
			}
		}
	}
}

// nodeTestInputs are nodeInputs, the files of testdata, and YAML files
// under the directories OYL_COMPARE lists.
func nodeTestInputs() map[string][]byte {
	inputs := map[string][]byte{}
	for i, in := range nodeInputs {
		inputs[fmt.Sprintf("input %d", i)] = []byte(in)
	}
	dirs := []string{"testdata"}
	if d := os.Getenv("OYL_COMPARE"); d != "" {
		dirs = append(dirs, filepath.SplitList(d)...)
	}
	for _, dir := range dirs {
		filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || (!strings.HasSuffix(path, ".yaml") && !strings.HasSuffix(path, ".yml")) {
				return err
			}
			in, err := os.ReadFile(path)
			if err == nil {
				inputs[path] = in
			}
			return err
		})
	}
	return inputs
}

// Files of testdata read otherwise by go-yaml v3, which reads YAML 1.1 as
// libyaml does, than by YAML 1.2:
var v3Differs = map[string]bool{
	"configmap-no-final-newline.yaml": true, // a block scalar ending the input without a line break gets one
	"secret-no-final-newline.yaml":    true,
	"quirks.yaml":                     true, // "\'" isn't an escape
	"yaml11-directive.yaml":           true, // read as YAML 1.1: yes is true
	"yaml12-directive.yaml":           true, // go-yaml v3 rejects %YAML 1.2
}

func diffNodes(got *Node, want *yamlv3.Node, path string, seen map[*Node]*yamlv3.Node) []string {
	var diffs []string
	add := func(format string, args ...any) {
		diffs = append(diffs, path+": "+fmt.Sprintf(format, args...))
	}
	if got == nil || want == nil {
		if (got == nil) != (want == nil) {
			add("nil: oyl %v, v3 %v", got == nil, want == nil)
		}
		return diffs
	}
	seen[got] = want
	if uint32(got.Kind) != uint32(want.Kind) {
		add("kind %d, v3 %d", got.Kind, want.Kind)
		return diffs
	}
	if uint32(got.Style) != uint32(want.Style) {
		add("style %d, v3 %d", got.Style, want.Style)
	}
	if got.Tag != want.Tag {
		add("tag %q, v3 %q (value %q)", got.Tag, want.Tag, got.Value)
	}
	if got.Value != want.Value {
		add("value %q, v3 %q", got.Value, want.Value)
	}
	if got.Anchor != want.Anchor {
		add("anchor %q, v3 %q", got.Anchor, want.Anchor)
	}
	if got.Line != want.Line || got.Column != want.Column {
		add("at %d:%d, v3 %d:%d (%v %q)", got.Line, got.Column, want.Line, want.Column, got.Kind, got.Value)
	}
	if got.Kind == AliasNode && seen[got.Alias] != want.Alias {
		add("alias to another node")
	}
	if len(got.Content) != len(want.Content) {
		add("%d children, v3 %d", len(got.Content), len(want.Content))
		return diffs
	}
	for i := range got.Content {
		diffs = append(diffs, diffNodes(got.Content[i], want.Content[i], fmt.Sprintf("%s[%d]", path, i), seen)...)
	}
	return diffs
}

// A Node decodes as its document does, in each dialect, and Marshal
// writes it as YAML that reads back the same.
func TestNodeDecodeSameAsUnmarshal(t *testing.T) {
	for name, in := range nodeTestInputs() {
		for _, d := range []Dialect{YAML12, YAML11, GoYAML2} {
			values := NewDecoder(strings.NewReader(string(in)), WithDialect(d))
			nodes := NewDecoder(strings.NewReader(string(in)), WithDialect(d))
			for k := 0; ; k++ {
				var want any
				err1 := values.Decode(&want)
				var n Node
				err2 := nodes.Decode(&n)
				if err1 == io.EOF || err2 == io.EOF {
					if err1 != err2 {
						t.Errorf("%s %v doc %d: %v, %v", name, d, k, err1, err2)
					}
					break
				}
				if err2 != nil {
					if err1 == nil {
						t.Errorf("%s %v doc %d: decoding a Node: %v", name, d, k, err2)
					}
					break
				}
				if !sameNodeDecode(t, fmt.Sprintf("%s %v doc %d", name, d, k), &n, want, err1) {
					break
				}
			}
		}
	}
}

// sameNodeDecode checks that n decodes as its document did (want, err1),
// and that Marshal writes it as YAML that reads back the same. False
// when the document failed, which ends its stream.
func sameNodeDecode(t *testing.T, name string, n *Node, want any, err1 error) bool {
	t.Helper()
	var got any
	err := n.Decode(&got)
	if fmt.Sprint(err1) != fmt.Sprint(err) || fmt.Sprintf("%#v", got) != fmt.Sprintf("%#v", want) {
		t.Errorf("%s: Decode gave %#v (%v), the document %#v (%v)", name, got, err, want, err1)
	}
	if err1 != nil {
		return false
	}
	out, err := Marshal(n)
	if err != nil {
		t.Errorf("%s: Marshal: %v", name, err)
		return true
	}
	var back any // in the dialect that read it, %YAML 1.1 aside
	if err := Unmarshal(out, &back, WithDialect(n.dialect)); err != nil || fmt.Sprintf("%#v", back) != fmt.Sprintf("%#v", want) {
		t.Errorf("%s: Marshal wrote\n%s\nread back as %#v (%v), want %#v", name, out, back, err, want)
	}
	return true
}

type upper string

func (u *upper) UnmarshalYAML(n *Node) error {
	var s string
	if err := n.Decode(&s); err != nil {
		return err
	}
	*u = upper(strings.ToUpper(s))
	return nil
}

type oldStyle struct{ v string }

func (o *oldStyle) UnmarshalYAML(unmarshal func(any) error) error {
	return unmarshal(&o.v)
}

// switched decodes its value by the node's kind, as v3 Unmarshalers do.
type switched struct {
	kind  Kind
	items []int
	one   int
	line  int
}

func (s *switched) UnmarshalYAML(n *Node) error {
	s.kind, s.line = n.Kind, n.Line
	if n.Kind == SequenceNode {
		return n.Decode(&s.items)
	}
	return n.Decode(&s.one)
}

func TestNodeUnmarshalers(t *testing.T) {
	type doc struct {
		Name  upper
		Names []upper
		Old   oldStyle
		Ptr   *upper
		A     switched
		B     switched
		Flag  bool
	}
	in := "x: &n tom\nname: *n\nnames: [ann, *n]\nold: kept\nptr: bob\na: [1, 2]\nb: 7\nflag: yes\n"
	var d doc
	if err := Unmarshal([]byte(in), &d, WithDialect(YAML11)); err != nil {
		t.Fatal(err)
	}
	if d.Name != "TOM" || len(d.Names) != 2 || d.Names[1] != "TOM" || d.Old.v != "kept" || d.Ptr == nil || *d.Ptr != "BOB" || !d.Flag {
		t.Errorf("got %+v", d)
	}
	if d.A.kind != SequenceNode || fmt.Sprint(d.A.items) != "[1 2]" || d.A.line != 6 || d.B.kind != ScalarNode || d.B.one != 7 {
		t.Errorf("switched: %+v %+v", d.A, d.B)
	}
	// a null leaves the Unmarshaler unasked, as go-yaml v3 does
	d = doc{Name: "X"}
	if err := Unmarshal([]byte("name: null\n"), &d); err != nil || d.Name != "" {
		t.Errorf("null: %q %v", d.Name, err)
	}
	// errors inside an Unmarshaler's Decode give the node's place
	var s switched
	err := Unmarshal([]byte("# c\n[1, x]\n"), &s)
	if fmt.Sprint(err) != "yaml: line 2: cannot unmarshal !!str `x` into int" || err.(*Error).Column != 5 {
		t.Errorf("got %v (%#v)", err, err)
	}
}

func TestNodeFields(t *testing.T) {
	var d struct {
		Meta    Node
		Spec    *Node
		Missing *Node
		Null    *Node
		Alias   Node
	}
	in := "meta: &m {name: x}\nspec:\n  replicas: many\n  <<: *m\nnull: ~\nalias: *m\n"
	if err := Unmarshal([]byte(in), &d); err != nil {
		t.Fatal(err)
	}
	if d.Meta.Kind != MappingNode || d.Meta.Anchor != "m" || d.Meta.Line != 1 || d.Meta.Column != 7 {
		t.Errorf("meta: %+v", d.Meta)
	}
	if d.Spec == nil || d.Spec.Kind != MappingNode || d.Spec.Line != 3 || d.Missing != nil || d.Null != nil {
		t.Errorf("spec %+v, missing %v, null %v", d.Spec, d.Missing, d.Null)
	}
	if d.Alias.Kind != AliasNode || d.Alias.Value != "m" || d.Alias.Alias == nil || d.Alias.Alias.Kind != MappingNode {
		t.Errorf("alias: %+v", d.Alias)
	}
	// decoding later: the merge's mapping is outside the node, and errors
	// give the place in the document read
	var spec struct {
		Replicas int
		Name     string
	}
	err := d.Spec.Decode(&spec)
	if fmt.Sprint(err) != "yaml: line 3: cannot unmarshal !!str `many` into int" || err.(*Error).Column != 13 {
		t.Errorf("got %v", err)
	}
	var m map[string]any
	if err := d.Spec.Decode(&m); err != nil || fmt.Sprint(m) != "map[name:x replicas:many]" {
		t.Errorf("got %v %v", m, err)
	}
	var v any
	if err := d.Alias.Decode(&v); err != nil || fmt.Sprint(v) != "map[name:x]" {
		t.Errorf("alias decoded as %v %v", v, err)
	}
	// a Node in a Node is the same node
	var inner struct{ Name Node }
	if err := d.Meta.Decode(&inner); err != nil || inner.Name.Value != "x" || inner.Name.Line != 1 || inner.Name.Column != 17 {
		t.Errorf("inner: %+v %v", inner.Name, err)
	}
}

// A node read in a dialect decodes and is written in that dialect.
func TestNodeDialect(t *testing.T) {
	var n Node
	if err := Unmarshal([]byte("on: yes\nmode: 0755\n"), &n, WithDialect(YAML11)); err != nil {
		t.Fatal(err)
	}
	m := n.Content[0]
	if m.Content[0].Tag != "!!bool" || m.Content[1].Tag != "!!bool" || m.Content[3].Tag != "!!int" || m.Content[1].ShortTag() != "!!bool" {
		t.Errorf("tags: %v %v %v", m.Content[0].Tag, m.Content[1].Tag, m.Content[3].Tag)
	}
	var v map[any]any
	if err := n.Decode(&v); err != nil || fmt.Sprint(v) != "map[mode:493 true:true]" {
		t.Errorf("decoded as %v %v", v, err)
	}
	out, err := Marshal(&n)
	if err != nil || string(out) != "on: yes\nmode: 0755\n" {
		t.Errorf("wrote %q %v", out, err)
	}
}

func TestMarshalNode(t *testing.T) {
	scalar := func(tag, value string, style Style) *Node {
		return &Node{Kind: ScalarNode, Tag: tag, Value: value, Style: style}
	}
	for _, c := range []struct {
		n    *Node
		want string
	}{
		{scalar("!!str", "12", 0), "\"12\"\n"},
		{scalar("!!str", "yes", 0), "\"yes\"\n"}, // go-yaml v3 writes yes, which YAML 1.1 reads as true
		{scalar("!!str", "x", 0), "x\n"},
		{scalar("!!int", "12", DoubleQuotedStyle), "!!int \"12\"\n"}, // go-yaml v3 drops the tag
		{scalar("!!int", "12", 0), "12\n"},
		{scalar("!!int", "12", TaggedStyle), "!!int 12\n"},
		{scalar("!!bool", "yes", 0), "!!bool yes\n"},
		{scalar("!!merge", "<<", 0), "<<\n"},
		{scalar("", "<<", 0), "<<\n"},
		{scalar("!!str", "<<", 0), "\"<<\"\n"},
		{scalar("!!str", "a\nb", 0), "|-\n  a\n  b\n"},
		{scalar("", "x", SingleQuotedStyle), "'x'\n"},
		{scalar("!foo", "bar", 0), "!foo bar\n"},
		{scalar("", "\xff", 0), "\xff\n"}, // as Oyl reads it; go-yaml v3 writes !!binary
		{&Node{Kind: MappingNode}, "{}\n"},
		{&Node{Kind: SequenceNode, Style: FlowStyle, Content: []*Node{scalar("", "a", 0), scalar("", "1", 0)}}, "[a, 1]\n"},
		{&Node{}, "null\n"},
		{&Node{Kind: DocumentNode, Content: []*Node{scalar("", "x", 0)}}, "x\n"},
	} {
		out, err := Marshal(c.n)
		if err != nil || string(out) != c.want {
			t.Errorf("%+v: wrote %q (%v), want %q", *c.n, out, err, c.want)
		}
	}
	for _, n := range []*Node{
		{Kind: DocumentNode},
		{Kind: SequenceNode, Content: []*Node{{Kind: DocumentNode}}},
		{Kind: 99},
	} {
		if out, err := Marshal(n); err == nil {
			t.Errorf("%+v: wrote %q", *n, out)
		}
	}
	// anchors and aliases, and a Node inside a value
	a := scalar("", "x", 0)
	a.Anchor = "a"
	seq := &Node{Kind: SequenceNode, Content: []*Node{a, {Kind: AliasNode, Value: "a", Alias: a}, {Kind: AliasNode, Alias: a}}}
	out, err := Marshal(map[string]any{"s": seq})
	if err != nil || string(out) != "s:\n  - &a x\n  - *a\n  - *a\n" {
		t.Errorf("wrote %q %v", out, err)
	}
}

func TestNodeMethods(t *testing.T) {
	var n Node
	if err := n.Encode(map[string]any{"a": []int{1, 2}, "b": "yes", "c": "x\ny"}); err != nil {
		t.Fatal(err)
	}
	if n.Kind != MappingNode || n.Tag != "!!map" || len(n.Content) != 6 || n.Line != 0 ||
		n.Content[3].Style != DoubleQuotedStyle || n.Content[3].Tag != "!!str" ||
		n.Content[5].Style != LiteralStyle || n.Content[1].Content[1].Tag != "!!int" {
		t.Errorf("encoded as %+v", n)
	}
	for _, c := range []struct {
		n           Node
		short, long string
	}{
		{Node{Kind: ScalarNode, Value: "12"}, "!!int", "tag:yaml.org,2002:int"},
		{Node{Kind: ScalarNode, Value: "yes"}, "!!str", "tag:yaml.org,2002:str"},
		{Node{Kind: ScalarNode, Value: "12", Style: DoubleQuotedStyle}, "!!str", "tag:yaml.org,2002:str"},
		{Node{Kind: ScalarNode, Value: "<<"}, "!!merge", "tag:yaml.org,2002:merge"},
		{Node{Kind: ScalarNode, Tag: "!", Value: "12"}, "!!str", "tag:yaml.org,2002:str"},
		{Node{Kind: ScalarNode, Tag: "tag:yaml.org,2002:float", Value: "1"}, "!!float", "tag:yaml.org,2002:float"},
		{Node{Kind: MappingNode}, "!!map", "tag:yaml.org,2002:map"},
		{Node{Kind: ScalarNode, Tag: "!foo"}, "!foo", "!foo"},
		{Node{}, "!!null", "tag:yaml.org,2002:null"},
	} {
		if s, l := c.n.ShortTag(), c.n.LongTag(); s != c.short || l != c.long {
			t.Errorf("%+v: %s %s, want %s %s", c.n, s, l, c.short, c.long)
		}
	}
	var s Node
	s.SetString("a\nb")
	if s.Kind != ScalarNode || s.Tag != "!!str" || s.Style != LiteralStyle {
		t.Errorf("SetString: %+v", s)
	}
	s.SetString("\xff")
	if s.Tag != "!!binary" || s.Value != "/w==" {
		t.Errorf("SetString: %+v", s)
	}
	// long binary goes in lines of 70, as go-yaml v3 writes it, and reads back
	var long Node
	raw := strings.Repeat("\xff", 60)
	long.SetString(raw)
	if want := strings.Repeat("/", 70) + "\n" + strings.Repeat("/", 10) + "\n"; long.Value != want || long.Style != LiteralStyle {
		t.Errorf("SetString long: %q %v", long.Value, long.Style)
	}
	var back struct{ B []byte }
	bin := &Node{Kind: MappingNode, Content: []*Node{{Kind: ScalarNode, Value: "b"}, &long}}
	if out, err := Marshal(bin); err != nil || Unmarshal(out, &back) != nil || string(back.B) != raw {
		t.Errorf("long binary: %q %v %q", out, err, back.B)
	}
	// a nil root or child is an error, not a panic
	nilRoot := &Node{Kind: DocumentNode, Content: []*Node{nil}}
	nilKid := &Node{Kind: SequenceNode, Content: []*Node{nil}}
	if _, err := Marshal(nilRoot); err == nil {
		t.Error("marshaled a nil root")
	}
	if _, err := Marshal(nilKid); err == nil {
		t.Error("marshaled a nil child")
	}
	var anything any
	if err := nilRoot.Decode(&anything); err == nil {
		t.Error("decoded a nil root")
	}
	if !(&Node{}).IsZero() || (&Node{Line: 1}).IsZero() {
		t.Error("IsZero")
	}
	// a Node decodes into a Node as a copy; a document with no root
	// decodes as nothing
	var c Node
	if err := s.Decode(&c); err != nil || c.Value != s.Value {
		t.Errorf("copy: %+v %v", c, err)
	}
	v := 5
	if err := (&Node{Kind: DocumentNode}).Decode(&v); err != nil || v != 5 {
		t.Errorf("empty document: %v %v", v, err)
	}
	if err := s.Decode(v); err == nil {
		t.Error("decoded into a non-pointer")
	}
	// ! is a string in YAML 1.2
	var doc Node
	if err := Unmarshal([]byte("x: ! 12\n"), &doc); err != nil || doc.Content[0].Content[1].Tag != "!!str" || doc.Content[0].Content[1].Style != 0 {
		t.Errorf("! 12: %+v %v", doc.Content[0].Content[1], err)
	}
}

// An edited node reads back as edited, its aliases following their nodes.
func TestNodeEdit(t *testing.T) {
	var n Node
	in := "base: &b {x: 1}\nitems:\n- *b\n- *b\n"
	if err := Unmarshal([]byte(in), &n); err != nil {
		t.Fatal(err)
	}
	base := n.Content[0].Content[1]
	base.Content[1].Value = "2"
	items := n.Content[0].Content[3]
	var v []map[string]int
	if err := items.Decode(&v); err != nil || fmt.Sprint(v) != "[map[x:2] map[x:2]]" {
		t.Errorf("decoded as %v %v", v, err)
	}
	items.Content = append(items.Content, &Node{Kind: MappingNode, Content: []*Node{{Kind: ScalarNode, Value: "x"}, {Kind: ScalarNode, Value: "3"}}})
	out, err := Marshal(&n)
	if err != nil || string(out) != "base: &b {x: 2}\nitems:\n  - *b\n  - *b\n  - x: 3\n" {
		t.Errorf("wrote %q %v", out, err)
	}
}

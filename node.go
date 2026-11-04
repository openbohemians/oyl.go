package oyl

/*
#include "oyl/oyl.h"

// The tag dialect d gives text written plain.
static oyl_str oyl_go_resolve(const char *text, size_t len, int d) {
    const oyl_schema *s = d == 1 ? oyl_schema_yaml11() : d == 2 ? oyl_schema_goyaml2() : oyl_schema_core();
    return oyl_schema_resolve(s, (oyl_str){ len ? text : "", len }, OYL_SCALAR_PLAIN);
}
*/
import "C"

import (
	"encoding/base64"
	"fmt"
	"reflect"
	"strings"
	"unicode/utf8"
	"unsafe"
)

// Kind is what a Node is.
type Kind uint32

const (
	DocumentNode Kind = 1 << iota
	SequenceNode
	MappingNode
	ScalarNode
	AliasNode
)

// Style is how a Node is written.
type Style uint32

const (
	TaggedStyle Style = 1 << iota
	DoubleQuotedStyle
	SingleQuotedStyle
	LiteralStyle
	FoldedStyle
	FlowStyle
)

// Node is a node of a YAML document as written, go-yaml v3's yaml.Node:
// decode into a Node (or a struct field of type Node or *Node) to keep a
// part of a document undecoded, look at its tags, styles and positions,
// or edit it and write it back with Marshal.
//
// Unmarshal into a *Node gives a DocumentNode whose Content is the
// document's root. Tag is always set: the tag written, else the one the
// dialect resolved (!!str, !!int, ...); TaggedStyle marks a tag written.
// Line and Column are 1-based, Column counting characters.
//
// Comments aren't read or written yet: HeadComment, LineComment and
// FootComment stay empty, and Marshal ignores them.
type Node struct {
	// Kind is what the node is: a document, mapping, sequence, scalar or
	// alias.
	Kind Kind

	// Style is how it is written: tagged, quoted, block or flow.
	Style Style

	// Tag is the node's tag. When decoding, it is the tag written, else
	// the one the dialect resolved. When encoding, it is written only when
	// TaggedStyle is set or the node wouldn't read back with it otherwise;
	// "" leaves the reader to resolve it.
	Tag string

	// Value is a scalar's text, unquoted and unescaped, or the anchor an
	// alias names.
	Value string

	// Anchor is the anchor the node is given, or "".
	Anchor string

	// Alias is the node an alias refers to.
	Alias *Node

	// Content holds a document's root, a sequence's items, and a mapping's
	// keys and values, alternating.
	Content []*Node

	// Comments: kept for go-yaml v3's API; always empty for now.
	HeadComment string
	LineComment string
	FootComment string

	// Line and Column are where the node starts, from 1 (0 when it wasn't
	// read from text). They are ignored when encoding.
	Line   int
	Column int

	dialect Dialect // what read the node: Decode and ShortTag read it the same way
}

var (
	nodeType    = reflect.TypeFor[Node]()
	nodePtrType = reflect.TypeFor[*Node]()
)

// IsZero reports whether every field of the node is unset.
func (n *Node) IsZero() bool {
	return n.Kind == 0 && n.Style == 0 && n.Tag == "" && n.Value == "" && n.Anchor == "" && n.Alias == nil &&
		n.Content == nil && n.HeadComment == "" && n.LineComment == "" && n.FootComment == "" &&
		n.Line == 0 && n.Column == 0
}

// ShortTag is the node's tag in its short form (!!str, !!int, !foo). When
// Tag is unset, it is the tag the node's kind implies or, for a plain
// scalar, the one its dialect resolves for Value.
func (n *Node) ShortTag() string {
	if n.indicatedString() {
		return "!!str"
	}
	if n.Tag == "" || n.Tag == "!" {
		switch n.Kind {
		case MappingNode:
			return "!!map"
		case SequenceNode:
			return "!!seq"
		case AliasNode:
			if n.Alias != nil {
				return n.Alias.ShortTag()
			}
		case ScalarNode:
			if n.Tag == "!" && n.dialect != YAML11 {
				return "!!str" // a scalar tagged ! is a string (PyYAML resolves it as plain)
			}
			if n.Value == "<<" {
				return "!!merge"
			}
			return shortTag(resolveTag(n.Value, n.dialect))
		case 0:
			if n.IsZero() {
				return "!!null"
			}
		}
		return ""
	}
	return shortTag(n.Tag)
}

// LongTag is the node's tag in full (tag:yaml.org,2002:str), as ShortTag
// finds it.
func (n *Node) LongTag() string {
	return longTag(n.ShortTag())
}

// indicatedString is whether the node is a string by its tag or quoting.
func (n *Node) indicatedString() bool {
	return n.Kind == ScalarNode && (shortTag(n.Tag) == "!!str" ||
		(n.Tag == "" || n.Tag == "!") && n.Style&(SingleQuotedStyle|DoubleQuotedStyle|LiteralStyle|FoldedStyle) != 0)
}

// SetString makes the node the string s: a !!str scalar, a literal block
// if s has line breaks. Invalid UTF-8 is set as !!binary, base64-encoded
// (in lines of 70 once it's that long, a literal block too).
func (n *Node) SetString(s string) {
	n.Kind = ScalarNode
	if utf8.ValidString(s) {
		n.Value = s
		n.Tag = "!!str"
	} else {
		n.Value = base64Lines(s)
		n.Tag = "!!binary"
	}
	if strings.Contains(n.Value, "\n") {
		n.Style = LiteralStyle
	}
}

// base64Lines is s in base64 as go-yaml v3 writes it: one line if under
// 70 characters, else lines of 70, each ended by a line break.
func base64Lines(s string) string {
	const lineLen = 70
	enc := base64.StdEncoding.EncodeToString([]byte(s))
	if len(enc) < lineLen {
		return enc
	}
	var b strings.Builder
	for len(enc) > 0 {
		k := min(lineLen, len(enc))
		b.WriteString(enc[:k])
		b.WriteByte('\n')
		enc = enc[k:]
	}
	return b.String()
}

// Decode decodes the node into v, a non-nil pointer, as Unmarshal decodes
// a document (see Unmarshal), in the dialect that read the node (YAML 1.2
// for a node made in Go). Errors give the line and column of the node at
// fault. Decoding into a *Node copies the node.
func (n *Node) Decode(v any) error {
	out := reflect.ValueOf(v)
	if out.Kind() != reflect.Pointer || out.IsNil() {
		return &Error{Msg: fmt.Sprintf("cannot decode into %T: want a non-nil pointer", v)}
	}
	switch out.Type().Elem() {
	case nodeType:
		out.Elem().Set(reflect.ValueOf(n).Elem())
		return nil
	case nodePtrType:
		out.Elem().Set(reflect.ValueOf(n))
		return nil
	}
	root := n
	if n.Kind == DocumentNode {
		if len(n.Content) != 1 {
			return nil // as go-yaml v3: there's nothing to decode
		}
		root = n.Content[0]
	}
	// The node is written as YAML that reads back as the node, and that
	// is decoded, so a node decodes exactly as the text it stands for.
	text, size, origin, err := nodeText(root, n.dialect)
	if err != nil {
		return err
	}
	d, err := openOwnedDoc(text, size, options{dialect: n.dialect})
	if err != nil {
		return err
	}
	defer d.close()
	if ok, err := d.next(); err != nil || !ok {
		if e, ok := err.(*Error); ok {
			e.Line, e.Column = 0, 0 // a place in text the caller never saw
		}
		return err
	}
	if len(origin) == len(d.nodes) {
		d.origin = origin
	}
	return d.decodeRoot(v)
}

// Encode sets the node to v as Marshal would write it: v's YAML, read
// back as a Node (without positions).
func (n *Node) Encode(v any) error {
	out, err := marshal(v, 2)
	if err != nil {
		return err
	}
	d, err := openDoc(out, options{})
	if err != nil {
		return err
	}
	defer d.close()
	if _, err := d.next(); err != nil {
		return err
	}
	root, err := d.buildNode(0, true)
	if err != nil {
		return err
	}
	*n = *root
	return nil
}

const longTagPrefix = "tag:yaml.org,2002:"

// shortTag writes the YAML tags as !!name.
func shortTag(tag string) string {
	if s, ok := strings.CutPrefix(tag, longTagPrefix); ok {
		return "!!" + s
	}
	return tag
}

// longTag writes !!name in full.
func longTag(tag string) string {
	if s, ok := strings.CutPrefix(tag, "!!"); ok {
		return longTagPrefix + s
	}
	return tag
}

// resolveTag is the tag dialect gives text written plain.
func resolveTag(text string, dialect Dialect) string {
	t := C.oyl_go_resolve((*C.char)(unsafe.Pointer(unsafe.StringData(text))), C.size_t(len(text)), C.int(dialect))
	return C.GoStringN(t.data, C.int(t.len))
}

// ── Nodes from a document ───────────────────────────────────

// The tags oyl_go_node_info names by number.
var tagCodes = [...]string{1: "!!str", 2: "!!int", 3: "!!float", 4: "!!bool", 5: "!!null",
	6: "!!seq", 7: "!!map", 8: "!!timestamp", 9: "!!binary", 10: "!!merge"}

var scalarStyles = [...]Style{0, SingleQuotedStyle, DoubleQuotedStyle, LiteralStyle, FoldedStyle}

// node is node i as a Node: the one it was written from when decoding a
// Node, else one built.
func (d *doc) node(i uint32) (*Node, error) {
	if d.origin != nil {
		return d.origin[i], nil
	}
	return d.buildNode(i, false)
}

// document is the current document as a DocumentNode.
func (d *doc) document() (*Node, error) {
	root, err := d.buildNode(0, false)
	if err != nil {
		return nil, err
	}
	line, col := d.docMark()
	return &Node{Kind: DocumentNode, Content: []*Node{root}, Line: line, Column: col, dialect: d.dialect}, nil
}

// buildNode builds node i and its subtree as Nodes, without positions if
// textless. Aliases to nodes outside it get those nodes built too.
func (d *doc) buildNode(i uint32, textless bool) (*Node, error) {
	b := nodeBuilder{d: d, textless: textless}
	return b.build(i)
}

type nodeBuilder struct {
	d        *doc
	textless bool
	outside  map[uint32]*Node // nodes built outside the subtree, for aliases
}

func (b *nodeBuilder) build(i uint32) (*Node, error) {
	d := b.d
	span := uint32(d.nodes[i].span)
	if d.budget -= int(span); d.budget < 0 {
		return nil, d.errorf(i, "document is too large after expanding aliases")
	}
	nodes := make([]Node, span)
	var content []*Node
	if span > 1 {
		content = make([]*Node, span-1) // every node but i is a child once
	}
	info := d.nodeInfo(i, span, !b.textless)
	for k := range nodes {
		j := i + uint32(k)
		c := &d.nodes[j]
		n := &nodes[k]
		n.Line, n.Column = int(info[3*k]), int(info[3*k+1])
		n.dialect = d.dialect
		switch c.kind {
		case C.OYL_NODE_ALIAS:
			n.Kind = AliasNode
			n.Value = d.text(j)
			t := uint32(c.props)
			if t >= i && t < i+span {
				n.Alias = &nodes[t-i]
			} else {
				var err error
				if n.Alias, err = b.outsideNode(t); err != nil {
					return nil, err
				}
			}
			continue
		case C.OYL_NODE_SCALAR:
			n.Kind = ScalarNode
			n.Value = d.text(j)
			if int(c.style) < len(scalarStyles) {
				n.Style = scalarStyles[c.style]
			}
		default:
			count := int(c.len)
			n.Kind = SequenceNode
			if c.kind == C.OYL_NODE_MAPPING {
				n.Kind = MappingNode
				count *= 2
			}
			if c.flags&C.OYL_NODE_FLOW != 0 {
				n.Style = FlowStyle
			}
			if count > 0 {
				kids := content[:count:count]
				content = content[count:]
				child := j + 1
				for x := range kids {
					kids[x] = &nodes[child-i]
					child += uint32(d.nodes[child].span)
				}
				n.Content = kids
			}
		}
		n.Anchor = d.anchor(j)
		var tagged bool
		n.Tag, tagged = d.nodeTag(j, info[3*k+2])
		if tagged {
			n.Style |= TaggedStyle
		}
	}
	return &nodes[0], nil
}

func (b *nodeBuilder) outsideNode(t uint32) (*Node, error) {
	if n, ok := b.outside[t]; ok {
		return n, nil
	}
	n, err := b.build(t)
	if err != nil {
		return nil, err
	}
	if b.outside == nil {
		b.outside = map[uint32]*Node{}
	}
	b.outside[t] = n
	return n, nil
}

// nodeTag is a node's tag as a Node holds it, and whether it was written:
// the tag written, else the one resolved (code, from oyl_go_node_info).
func (d *doc) nodeTag(i uint32, code uint32) (string, bool) {
	tag := d.tag(i)
	switch {
	case tag == "!": // resolved as its value was
		tag = d.valueTag(i)
	case tag != "":
		return shortTag(tag), true
	case code > 0 && int(code) < len(tagCodes):
		tag = tagCodes[code]
	default:
		tag = shortTag(d.resolvedTag(i))
	}
	if n := &d.nodes[i]; n.kind == C.OYL_NODE_SCALAR && n.style == C.OYL_SCALAR_PLAIN && n.len == 2 && d.text(i) == "<<" {
		tag = "!!merge" // as go-yaml v3 has it, wherever it is
	}
	return tag, false
}

// valueTag is the tag of the value node i was read as.
func (d *doc) valueTag(i uint32) string {
	switch d.kind(i) {
	case C.OYL_NODE_SEQUENCE:
		return "!!seq"
	case C.OYL_NODE_MAPPING:
		return "!!map"
	}
	a := &d.aux[i]
	if a.status != C.OYL_OK {
		return "!!str"
	}
	switch a.vkind {
	case C.OYL_VALUE_NULL:
		return "!!null"
	case C.OYL_VALUE_BOOL:
		return "!!bool"
	case C.OYL_VALUE_INT, C.OYL_VALUE_UINT:
		return "!!int"
	case C.OYL_VALUE_FLOAT:
		return "!!float"
	}
	switch a.tagk {
	case 1:
		return "!!timestamp"
	case 2:
		return "!!binary"
	}
	return "!!str"
}

// anchor is the anchor node i is given, or "".
func (d *doc) anchor(i uint32) string {
	n := &d.nodes[i]
	if n.kind == C.OYL_NODE_ALIAS || n.props == 0 {
		return ""
	}
	p := &d.props[n.props]
	return string(d.pool[p.anchor : p.anchor+p.anchor_len])
}

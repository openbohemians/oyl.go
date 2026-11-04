package oyl

/*
#include <limits.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include "oyl/oyl.h"

// The events Go sends, one byte each, then their arguments: a string is
// a length (uint32, native order) and its bytes.
enum {
    OYL_GO_DOC = 1,     // a document
    OYL_GO_DOC_END,
    OYL_GO_PLAIN,       // text written as given: a number, a bool, null
    OYL_GO_STRING,      // a string, quoted where a reader would type it
    OYL_GO_TAGGED,      // a tag, then text
    OYL_GO_SEQ,         // then 1 for flow style, else 0
    OYL_GO_SEQ_END,
    OYL_GO_MAP,         // then 1 for flow style, else 0
    OYL_GO_MAP_END,
    OYL_GO_NODE_SCALAR, // a Node's: then flags (a style 0-4, 8 tagged, its dialect << 4), anchor, tag, text
    OYL_GO_NODE_SEQ,    // then flags (1 flow, 8 tagged), anchor, tag; ended by OYL_GO_SEQ_END
    OYL_GO_NODE_MAP,    // the same, ended by OYL_GO_MAP_END
    OYL_GO_ALIAS,       // then the anchor's name
    OYL_GO_STREAM,      // an Emitter's events: the stream starts
    OYL_GO_STREAM_END,
    OYL_GO_EV_DOC,      // a document starts: then 1 if implicit (no "---"), else 0
    OYL_GO_EV_DOC_END,  // then 1 if implicit (no "..."), else 0
    OYL_GO_YAML,        // %YAML for the next document: then major and minor (uint32 each)
    OYL_GO_TAG,         // %TAG for the next document: then handle, prefix
};

typedef struct {
    char  *out;     // oyl_go_emit's: malloc'd, for Go to copy and free;
                    // oyl_go_write's: the emitter's, until its next call
    size_t len;
    int    status;
    size_t event;   // given events: the one that failed, from 0
    char   msg[200];
} oyl_go_emitted;

static int oyl_go_same(oyl_str a, oyl_str b) {
    return a.len == b.len && (a.len == 0 || !memcmp(a.data, b.data, a.len));
}

// Whether YAML 1.2, YAML 1.1 or go-yaml v2 reads text, written plain, as
// anything but a string.
static int oyl_go_typed(oyl_str text) {
    const oyl_schema *schemas[] = { oyl_schema_core(), oyl_schema_yaml11(), oyl_schema_goyaml2() };
    for (int k = 0; k < 3; k++)
        if (!oyl_go_same(oyl_schema_resolve(schemas[k], text, OYL_SCALAR_PLAIN), OYL_TAG_STR)) return 1;
    return 0;
}

static oyl_str oyl_go_read_str(const unsigned char **at) {
    uint32_t n;
    memcpy(&n, *at, 4);
    oyl_str s = { (const char *)*at + 4, n };
    *at += 4 + n;
    return s;
}

// A string that may be absent: empty is none.
static oyl_str oyl_go_read_opt(const unsigned char **at) {
    oyl_str s = oyl_go_read_str(at);
    return s.len ? s : OYL_STR_NULL;
}

static const oyl_schema *oyl_go_schema(int d) {
    return d == 1 ? oyl_schema_yaml11() : d == 2 ? oyl_schema_goyaml2() : oyl_schema_core();
}

// A Node's scalar, its tag written only where the node is tagged (flag 8)
// or wouldn't read back the same without it. A string written plain that
// a reader would type otherwise is quoted instead.
static oyl_status oyl_go_node_scalar(oyl_emitter *e, unsigned f, oyl_str anchor, oyl_str tag, oyl_str s) {
    static const oyl_scalar_style styles[] = { OYL_SCALAR_PLAIN, OYL_SCALAR_SINGLE_QUOTED, OYL_SCALAR_DOUBLE_QUOTED,
                                               OYL_SCALAR_LITERAL, OYL_SCALAR_FOLDED };
    const oyl_str merge = { "<<", 2 };
    oyl_scalar_style style = styles[(f & 7) < 5 ? (f & 7) : 0];
    if (!(f & 8) && tag.len) {
        if (style != OYL_SCALAR_PLAIN) {
            if (oyl_go_same(tag, OYL_TAG_STR)) tag = OYL_STR_NULL;
        } else if (oyl_go_same(tag, OYL_TAG_STR)) {
            tag = OYL_STR_NULL;
            if (oyl_go_typed(s) || oyl_go_same(s, merge)) style = OYL_SCALAR_DOUBLE_QUOTED;
        } else if (oyl_go_same(tag, OYL_TAG_MERGE)
                       ? oyl_go_same(s, merge)
                       : oyl_go_same(oyl_schema_resolve(oyl_go_schema(f >> 4 & 3), s, OYL_SCALAR_PLAIN), tag)) {
            tag = OYL_STR_NULL;
        }
    }
    return oyl_emit_scalar(e, s, style, anchor, tag);
}

static uint32_t oyl_go_read_u32(const unsigned char **at) {
    uint32_t n;
    memcpy(&n, *at, 4);
    *at += 4;
    return n;
}

// Gives e the events ev holds, counting in r->event those that are an
// Emitter's events (a document's directives are part of its start).
static oyl_status oyl_go_apply(oyl_emitter *e, const unsigned char *ev, size_t len, oyl_go_emitted *r) {
    oyl_status st = OYL_OK;
    const unsigned char *at = ev, *end = ev + len;
    while (st == OYL_OK && at < end) {
        unsigned char op = *at++;
        switch (op) {
        case OYL_GO_DOC:     st = oyl_emit_document_start(e, true); break;
        case OYL_GO_DOC_END: st = oyl_emit_document_end(e, true); break;
        case OYL_GO_PLAIN:
            st = oyl_emit_scalar(e, oyl_go_read_str(&at), OYL_SCALAR_PLAIN, OYL_STR_NULL, OYL_STR_NULL);
            break;
        case OYL_GO_STRING: {
            oyl_str s = oyl_go_read_str(&at);
            oyl_scalar_style style = s.len && memchr(s.data, '\n', s.len) ? OYL_SCALAR_LITERAL
                                   : oyl_go_typed(s) ? OYL_SCALAR_DOUBLE_QUOTED : OYL_SCALAR_PLAIN;
            st = oyl_emit_scalar(e, s, style, OYL_STR_NULL, OYL_STR_NULL);
            break;
        }
        case OYL_GO_TAGGED: {
            oyl_str tag = oyl_go_read_str(&at);
            st = oyl_emit_scalar(e, oyl_go_read_str(&at), OYL_SCALAR_PLAIN, OYL_STR_NULL, tag);
            break;
        }
        case OYL_GO_SEQ:     st = oyl_emit_sequence_start(e, OYL_STR_NULL, OYL_STR_NULL, *at++ != 0); break;
        case OYL_GO_SEQ_END: st = oyl_emit_sequence_end(e); break;
        case OYL_GO_MAP:     st = oyl_emit_mapping_start(e, OYL_STR_NULL, OYL_STR_NULL, *at++ != 0); break;
        case OYL_GO_MAP_END: st = oyl_emit_mapping_end(e); break;
        case OYL_GO_NODE_SCALAR: {
            unsigned f = *at++;
            oyl_str anchor = oyl_go_read_opt(&at), tag = oyl_go_read_opt(&at);
            st = oyl_go_node_scalar(e, f, anchor, tag, oyl_go_read_str(&at));
            break;
        }
        case OYL_GO_NODE_SEQ:
        case OYL_GO_NODE_MAP: {
            int seq = at[-1] == OYL_GO_NODE_SEQ;
            unsigned f = *at++;
            oyl_str anchor = oyl_go_read_opt(&at), tag = oyl_go_read_opt(&at);
            if (!(f & 8) && oyl_go_same(tag, seq ? OYL_TAG_SEQ : OYL_TAG_MAP)) tag = OYL_STR_NULL;
            st = seq ? oyl_emit_sequence_start(e, anchor, tag, f & 1) : oyl_emit_mapping_start(e, anchor, tag, f & 1);
            break;
        }
        case OYL_GO_ALIAS:   st = oyl_emit_alias(e, oyl_go_read_str(&at)); break;
        case OYL_GO_STREAM:     st = oyl_emit_stream_start(e); break;
        case OYL_GO_STREAM_END: st = oyl_emit_stream_end(e); break;
        case OYL_GO_EV_DOC:     st = oyl_emit_document_start(e, *at++ != 0); break;
        case OYL_GO_EV_DOC_END: st = oyl_emit_document_end(e, *at++ != 0); break;
        case OYL_GO_YAML: {
            uint32_t major = oyl_go_read_u32(&at), minor = oyl_go_read_u32(&at);
            st = major > INT_MAX || minor > INT_MAX ? OYL_ERR_EMIT : oyl_emit_yaml_directive(e, (int)major, (int)minor);
            break;
        }
        case OYL_GO_TAG: {
            oyl_str handle = oyl_go_read_str(&at);
            st = oyl_emit_tag_directive(e, handle, oyl_go_read_str(&at));
            break;
        }
        default:             st = OYL_ERR_INPUT; break;
        }
        if (st == OYL_OK && op != OYL_GO_YAML && op != OYL_GO_TAG) r->event++;
    }
    return st;
}

static void oyl_go_failed(oyl_go_emitted *r, oyl_status st) {
    r->status = st;
    snprintf(r->msg, sizeof r->msg, "%s", st == OYL_ERR_MEMORY ? "out of memory" : oyl_status_str(st));
}

// Writes the events ev holds as a stream, started and ended here, for
// Marshal and Node.Decode.
static void oyl_go_emit(const unsigned char *ev, size_t len, int indent, oyl_go_emitted *r) {
    memset(r, 0, sizeof *r);
    oyl_arena *a = oyl_arena_new(256);   // the emitter's output isn't copied into it
    oyl_emitter *e = a ? oyl_emitter_new(a) : NULL;
    if (!e) {
        oyl_go_failed(r, OYL_ERR_MEMORY);
        oyl_arena_free(a);
        return;
    }
    oyl_emitter_set_indent(e, indent);
    oyl_status st = oyl_emit_stream_start(e);
    if (st == OYL_OK) st = oyl_go_apply(e, ev, len, r);
    if (st == OYL_OK) st = oyl_emit_stream_end(e);
    oyl_str out;
    if (st == OYL_OK) st = oyl_emitter_take(e, &out);
    if (st == OYL_OK) {
        if ((r->out = malloc(out.len ? out.len : 1))) {
            memcpy(r->out, out.data, out.len);
            r->len = out.len;
        } else {
            st = OYL_ERR_MEMORY;
        }
    }
    if (st != OYL_OK) oyl_go_failed(r, st);
    oyl_emitter_free(e);
    oyl_arena_free(a);
}

// An Emitter's emitter, kept from one document to the next, and what its
// last write gave.
typedef struct {
    oyl_arena     *arena;
    oyl_emitter   *e;
    oyl_go_emitted r;
} oyl_go_writer;

static oyl_go_writer *oyl_go_writer_new(int indent) {
    oyl_go_writer *w = calloc(1, sizeof *w);
    if (!w) return NULL;
    w->arena = oyl_arena_new(256);
    w->e = w->arena ? oyl_emitter_new(w->arena) : NULL;
    if (!w->e) {
        oyl_arena_free(w->arena);
        free(w);
        return NULL;
    }
    oyl_emitter_set_indent(w->e, indent);
    return w;
}

static void oyl_go_writer_free(oyl_go_writer *w) {
    if (!w) return;
    oyl_emitter_free(w->e);
    oyl_arena_free(w->arena);
    free(w);
}

// Writes the events ev holds; then, when take (between documents), hands
// over the output so far in w->r.out: the emitter's own buffer, for Go to
// write out before its next call. An error is the emitter's last.
static int oyl_go_write(oyl_go_writer *w, const unsigned char *ev, size_t len, int take) {
    oyl_go_emitted *r = &w->r;
    r->out = NULL, r->len = 0, r->event = 0, r->status = OYL_OK;
    oyl_status st = oyl_go_apply(w->e, ev, len, r);
    oyl_str out = { "", 0 };
    if (st == OYL_OK && take) st = oyl_emitter_take(w->e, &out);
    if (st != OYL_OK) {
        oyl_go_failed(r, st);
        return st;
    }
    r->out = (char *)out.data;
    r->len = out.len;
    return OYL_OK;
}
*/
import "C"

import (
	"bytes"
	"encoding"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"reflect"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
	"unsafe"
)

// Marshal writes in as a YAML 1.2 document, in block style with a 2-space
// indent. What it writes reads back as the same data in YAML 1.2, and in
// YAML 1.1 and go-yaml v2 readers alike: a string any of them would read
// as another type is quoted ("yes", "on", "y", "017", "1:30", ""), text
// with line breaks is a literal block (|), and a float always has a dot
// (1.0, 1.0e+20) or is .inf, -.inf or .nan.
//
// Encoding follows go-yaml: struct fields by their yaml tags (else json
// tags, else names lowercased), with omitempty, flow and inline; map keys
// sorted; nil slices and maps as [] and {}. []byte is written as
// !!binary, time.Time as !!timestamp, time.Duration as its string. Types
// implementing Marshaler or encoding.TextMarshaler write themselves.
// Values nested deeper than MaxDepth, which Unmarshal wouldn't read back,
// are an error, and so catch cycles.
func Marshal(in any) ([]byte, error) {
	return marshal(in, 2)
}

// An Encoder writes values as the documents of a YAML stream.
type Encoder struct {
	w      io.Writer
	indent int
	docs   int
}

// NewEncoder returns an Encoder writing to w.
func NewEncoder(w io.Writer) *Encoder {
	return &Encoder{w: w, indent: 2}
}

// SetIndent sets the spaces per indentation level, 1 to 10 (default 2).
func (enc *Encoder) SetIndent(spaces int) {
	enc.indent = spaces
}

// Encode writes v as the stream's next document (see Marshal).
func (enc *Encoder) Encode(v any) error {
	yaml, err := marshal(v, enc.indent)
	if err != nil {
		return err
	}
	if enc.docs > 0 && !bytes.HasPrefix(yaml, []byte("---")) {
		yaml = append([]byte("---\n"), yaml...)
	}
	enc.docs++
	_, err = enc.w.Write(yaml)
	return err
}

// Close is there for go-yaml's Encoder: every document is written when
// it is encoded.
func (enc *Encoder) Close() error {
	return nil
}

func marshal(in any, indent int) ([]byte, error) {
	e := encoder{}
	e.buf = append(e.buf, C.OYL_GO_DOC)
	var err error
	if n := docNode(in); n != nil {
		if len(n.Content) != 1 {
			return nil, &Error{Msg: fmt.Sprintf("cannot encode a document node with %d root nodes", len(n.Content))}
		}
		err = e.node(n.Content[0])
	} else {
		err = e.value(reflect.ValueOf(in), false)
	}
	if err != nil {
		return nil, err
	}
	e.buf = append(e.buf, C.OYL_GO_DOC_END)
	var r C.oyl_go_emitted
	C.oyl_go_emit((*C.uchar)(unsafe.Pointer(&e.buf[0])), C.size_t(len(e.buf)), C.int(indent), &r)
	if r.status != C.OYL_OK {
		return nil, &Error{Msg: C.GoString(&r.msg[0])}
	}
	out := C.GoBytes(unsafe.Pointer(r.out), C.int(r.len))
	C.free(unsafe.Pointer(r.out))
	return out, nil
}

// docNode is in as a DocumentNode, else nil.
func docNode(in any) *Node {
	switch n := in.(type) {
	case *Node:
		if n != nil && n.Kind == DocumentNode {
			return n
		}
	case Node:
		if n.Kind == DocumentNode {
			return &n
		}
	}
	return nil
}

// nodeText writes n as YAML that reads back as n in dialect, for
// Node.Decode: in C memory from malloc, for openOwnedDoc, with the Node
// behind each node written, in order.
func nodeText(n *Node, dialect Dialect) (unsafe.Pointer, int, []*Node, error) {
	e := encoder{decoding: true, dialect: dialect, anchors: map[string]*Node{}}
	e.buf = append(e.buf, C.OYL_GO_DOC)
	if err := e.node(n); err != nil {
		return nil, 0, nil, err
	}
	e.buf = append(e.buf, C.OYL_GO_DOC_END)
	var r C.oyl_go_emitted
	C.oyl_go_emit((*C.uchar)(unsafe.Pointer(&e.buf[0])), C.size_t(len(e.buf)), 2, &r)
	if r.status != C.OYL_OK {
		return nil, 0, nil, &Error{Msg: C.GoString(&r.msg[0])}
	}
	return unsafe.Pointer(r.out), int(r.len), e.origin, nil
}

// encoder turns Go values into events for C.
type encoder struct {
	buf   []byte
	depth int

	// Writing a Node for Node.Decode, to read back in dialect: origin is
	// the Node behind each node written, anchors the node each anchor
	// name was last given to.
	decoding bool
	dialect  Dialect
	origin   []*Node
	anchors  map[string]*Node
}

func (e *encoder) str(s string) {
	e.buf = binary.NativeEndian.AppendUint32(e.buf, uint32(len(s)))
	e.buf = append(e.buf, s...)
}

func (e *encoder) plain(s string) {
	e.buf = append(e.buf, C.OYL_GO_PLAIN)
	e.str(s)
}

func (e *encoder) string(s string) {
	e.buf = append(e.buf, C.OYL_GO_STRING)
	e.str(s)
}

func (e *encoder) tagged(tag, s string) {
	e.buf = append(e.buf, C.OYL_GO_TAGGED)
	e.str(tag)
	e.str(s)
}

func (e *encoder) start(op byte, flow bool) error {
	if e.depth++; e.depth > MaxDepth {
		return &Error{Msg: fmt.Sprintf("nesting deeper than %d (a cycle?)", MaxDepth)}
	}
	f := byte(0)
	if flow {
		f = 1
	}
	e.buf = append(e.buf, op, f)
	return nil
}

func (e *encoder) end(op byte) {
	e.depth--
	e.buf = append(e.buf, op)
}

var (
	marshalerType     = reflect.TypeFor[Marshaler]()
	textMarshalerType = reflect.TypeFor[encoding.TextMarshaler]()
)

func (e *encoder) value(v reflect.Value, flow bool) error {
	for v.IsValid() && (v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface) && !v.IsNil() {
		v = v.Elem() // a pointer's methods are found again below: its target is addressable
	}
	if !v.IsValid() || ((v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface) && v.IsNil()) {
		e.plain("null")
		return nil
	}
	t := v.Type()
	if t == nodeType {
		if v.CanAddr() {
			return e.node(v.Addr().Interface().(*Node))
		}
		n := v.Interface().(Node)
		return e.node(&n)
	}
	if !t.Implements(marshalerType) && !t.Implements(textMarshalerType) && v.CanAddr() {
		if pt := reflect.PointerTo(t); pt.Implements(marshalerType) || pt.Implements(textMarshalerType) {
			v, t = v.Addr(), pt
		}
	}
	switch {
	case t.Implements(marshalerType):
		out, err := v.Interface().(Marshaler).MarshalYAML()
		if err != nil {
			return err
		}
		return e.value(reflect.ValueOf(out), flow)
	case t == timeType:
		e.tagged("tag:yaml.org,2002:timestamp", v.Interface().(time.Time).Format(time.RFC3339Nano))
		return nil
	case t == durationType:
		e.string(time.Duration(v.Int()).String())
		return nil
	case t.Implements(textMarshalerType):
		text, err := v.Interface().(encoding.TextMarshaler).MarshalText()
		if err != nil {
			return err
		}
		e.string(string(text))
		return nil
	}
	switch v.Kind() {
	case reflect.Bool:
		e.plain(strconv.FormatBool(v.Bool()))
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		e.plain(strconv.FormatInt(v.Int(), 10))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		e.plain(strconv.FormatUint(v.Uint(), 10))
	case reflect.Float32:
		e.plain(formatFloat(v.Float(), 32))
	case reflect.Float64:
		e.plain(formatFloat(v.Float(), 64))
	case reflect.String:
		e.string(v.String())
	case reflect.Slice:
		if t.Elem().Kind() == reflect.Uint8 {
			e.tagged("tag:yaml.org,2002:binary", base64.StdEncoding.EncodeToString(v.Bytes()))
			return nil
		}
		return e.sequence(v, flow)
	case reflect.Array:
		return e.sequence(v, flow)
	case reflect.Map:
		return e.mapping(v, flow)
	case reflect.Struct:
		return e.structure(v, flow)
	default:
		return &Error{Msg: fmt.Sprintf("cannot marshal type %v", t)}
	}
	return nil
}

// node writes a Node as it is: its kind, styles, anchor and aliases, and
// its tag where it's needed (see oyl_go_node_scalar). Decoding, an alias
// to a node not written before it is written as that node.
func (e *encoder) node(n *Node) error {
	if n == nil { // a document's root or a node's content, set to nil
		if e.decoding {
			return &Error{Msg: "cannot decode a nil node"}
		}
		return &Error{Msg: "cannot encode a nil node"}
	}
	if n.Kind == 0 && n.IsZero() {
		e.record(n)
		e.plain("null")
		return nil
	}
	dialect := n.dialect
	if e.decoding {
		dialect = e.dialect
	}
	flags := byte(dialect) << 4
	if n.Style&TaggedStyle != 0 {
		flags |= 8
	}
	tag := longTag(n.Tag)
	switch n.Kind {
	case ScalarNode:
		value := n.Value // invalid UTF-8 too, as Oyl reads it (go-yaml v3 makes it !!binary)
		switch {
		case n.Style&DoubleQuotedStyle != 0:
			flags |= 2
		case n.Style&SingleQuotedStyle != 0:
			flags |= 1
		case n.Style&LiteralStyle != 0:
			flags |= 3
		case n.Style&FoldedStyle != 0:
			flags |= 4
		case strings.Contains(value, "\n"):
			flags |= 3
		}
		e.record(n)
		e.buf = append(e.buf, C.OYL_GO_NODE_SCALAR, flags)
		e.str(n.Anchor)
		e.str(tag)
		e.str(value)
		return nil
	case SequenceNode, MappingNode:
		op, end := byte(C.OYL_GO_NODE_SEQ), byte(C.OYL_GO_SEQ_END)
		kids := n.Content
		if n.Kind == MappingNode {
			op, end = C.OYL_GO_NODE_MAP, C.OYL_GO_MAP_END
			kids = kids[:len(kids)&^1] // as go-yaml v3, a key without a value is dropped
		}
		if n.Style&FlowStyle != 0 {
			flags |= 1
		}
		if e.depth++; e.depth > MaxDepth {
			return &Error{Msg: fmt.Sprintf("nesting deeper than %d (a cycle?)", MaxDepth)}
		}
		e.record(n)
		e.buf = append(e.buf, op, flags)
		e.str(n.Anchor)
		e.str(tag)
		for _, kid := range kids {
			if err := e.node(kid); err != nil {
				return err
			}
		}
		e.end(end)
		return nil
	case AliasNode:
		name := n.Value
		if e.decoding {
			// decoded as go-yaml v3 does, by Alias; written as its node
			// when that wasn't written before it under its anchor
			if t := n.Alias; t != nil {
				if t.Anchor == "" || e.anchors[t.Anchor] != t {
					if e.depth++; e.depth > MaxDepth {
						return &Error{Msg: fmt.Sprintf("nesting deeper than %d (a cycle?)", MaxDepth)}
					}
					err := e.node(t)
					e.depth--
					return err
				}
				name = t.Anchor
			}
		} else if name == "" && n.Alias != nil {
			name = n.Alias.Anchor
		}
		e.record(n)
		e.buf = append(e.buf, C.OYL_GO_ALIAS)
		e.str(name)
		return nil
	case DocumentNode:
		return &Error{Msg: "cannot encode a document node inside another node"}
	}
	return &Error{Msg: fmt.Sprintf("cannot encode node with unknown kind %d", n.Kind)}
}

// record notes, decoding, the Node behind the next node written.
func (e *encoder) record(n *Node) {
	if e.decoding {
		e.origin = append(e.origin, n)
		if n.Anchor != "" && n.Kind != AliasNode {
			e.anchors[n.Anchor] = n
		}
	}
}

// formatFloat is Go's shortest float as every reader takes a float: with
// a dot, which YAML 1.1 wants before the exponent too.
func formatFloat(f float64, bits int) string {
	switch {
	case math.IsNaN(f):
		return ".nan"
	case math.IsInf(f, 1):
		return ".inf"
	case math.IsInf(f, -1):
		return "-.inf"
	}
	s := strconv.FormatFloat(f, 'g', -1, bits)
	mantissa, exponent, hasExponent := strings.Cut(s, "e")
	if strings.Contains(mantissa, ".") {
		return s
	}
	if hasExponent {
		return mantissa + ".0e" + exponent // Go signs the exponent
	}
	return s + ".0"
}

func (e *encoder) sequence(v reflect.Value, flow bool) error {
	if err := e.start(C.OYL_GO_SEQ, flow); err != nil {
		return err
	}
	for i := 0; i < v.Len(); i++ {
		if err := e.value(v.Index(i), flow); err != nil {
			return err
		}
	}
	e.end(C.OYL_GO_SEQ_END)
	return nil
}

func (e *encoder) mapping(v reflect.Value, flow bool) error {
	if err := e.start(C.OYL_GO_MAP, flow); err != nil {
		return err
	}
	keys := v.MapKeys()
	sort.Slice(keys, func(a, b int) bool { return keyLess(keys[a], keys[b]) })
	for _, k := range keys {
		if err := e.value(k, flow); err != nil {
			return err
		}
		if err := e.value(v.MapIndex(k), flow); err != nil {
			return err
		}
	}
	e.end(C.OYL_GO_MAP_END)
	return nil
}

func (e *encoder) structure(v reflect.Value, flow bool) error {
	info, err := getStructInfo(v.Type())
	if err != nil {
		return err
	}
	if err := e.start(C.OYL_GO_MAP, flow); err != nil {
		return err
	}
	for _, f := range info.fields {
		fv, ok := fieldGet(v, f.index)
		if !ok || (f.omitEmpty && isZero(fv)) {
			continue
		}
		e.string(f.name)
		if err := e.value(fv, flow || f.flow); err != nil {
			return err
		}
	}
	if m, ok := fieldGet(v, info.inlineMap); ok && info.inlineMap != nil {
		keys := m.MapKeys()
		sort.Slice(keys, func(a, b int) bool { return keys[a].String() < keys[b].String() })
		for _, k := range keys {
			if _, dup := info.byName[k.String()]; dup {
				return &Error{Msg: fmt.Sprintf("key %q in the inlined map of %v is also a field", k.String(), v.Type())}
			}
			e.string(k.String())
			if err := e.value(m.MapIndex(k), flow); err != nil {
				return err
			}
		}
	}
	e.end(C.OYL_GO_MAP_END)
	return nil
}

// fieldGet is v's field at index; false if an embedded pointer on the way
// is nil.
func fieldGet(v reflect.Value, index []int) (reflect.Value, bool) {
	for k, i := range index {
		if k > 0 && v.Kind() == reflect.Pointer {
			if v.IsNil() {
				return reflect.Value{}, false
			}
			v = v.Elem()
		}
		v = v.Field(i)
	}
	return v, true
}

type isZeroer interface {
	IsZero() bool
}

// isZero is omitempty's test, as go-yaml has it.
func isZero(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return true
		}
	}
	if v.CanInterface() {
		if z, ok := v.Interface().(isZeroer); ok {
			return z.IsZero()
		}
	}
	switch v.Kind() {
	case reflect.String, reflect.Slice, reflect.Map, reflect.Array:
		return v.Len() == 0
	case reflect.Bool:
		return !v.Bool()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return v.Int() == 0
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return v.Uint() == 0
	case reflect.Float32, reflect.Float64:
		return v.Float() == 0
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).PkgPath == "" && !isZero(v.Field(i)) {
				return false
			}
		}
		return true
	}
	return false
}

// keyLess orders map keys: null, then booleans, numbers by value,
// strings, and anything else by its printed form.
func keyLess(a, b reflect.Value) bool {
	for a.Kind() == reflect.Interface || a.Kind() == reflect.Pointer {
		if a.IsNil() {
			break
		}
		a = a.Elem()
	}
	for b.Kind() == reflect.Interface || b.Kind() == reflect.Pointer {
		if b.IsNil() {
			break
		}
		b = b.Elem()
	}
	ra, rb := keyRank(a), keyRank(b)
	if ra != rb {
		return ra < rb
	}
	switch ra {
	case 1:
		return !a.Bool() && b.Bool()
	case 2:
		return numLess(a, b)
	case 3:
		return a.String() < b.String()
	case 4:
		return fmt.Sprint(a.Interface()) < fmt.Sprint(b.Interface())
	}
	return false
}

func keyRank(v reflect.Value) int {
	switch v.Kind() {
	case reflect.Invalid, reflect.Interface, reflect.Pointer:
		return 0
	case reflect.Bool:
		return 1
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
		reflect.Float32, reflect.Float64:
		return 2
	case reflect.String:
		return 3
	}
	return 4
}

func numLess(a, b reflect.Value) bool {
	isInt := func(v reflect.Value) bool { return v.CanInt() }
	switch {
	case isInt(a) && isInt(b):
		return a.Int() < b.Int()
	case a.CanUint() && b.CanUint():
		return a.Uint() < b.Uint()
	case isInt(a) && b.CanUint():
		return a.Int() < 0 || uint64(a.Int()) < b.Uint()
	case a.CanUint() && isInt(b):
		return b.Int() >= 0 && a.Uint() < uint64(b.Int())
	}
	return toFloat(a) < toFloat(b)
}

func toFloat(v reflect.Value) float64 {
	switch {
	case v.CanInt():
		return float64(v.Int())
	case v.CanUint():
		return float64(v.Uint())
	}
	return v.Float()
}

// ── Events ──────────────────────────────────────────────────

// Emitter writes YAML from events (see EventKind), given in the order a
// Parser reads them: StreamStartEvent, the documents, StreamEndEvent.
// What it writes reads back as the same events, but for their places and
// where a style can't keep the text. A plain scalar is written plain
// where that reads back as the same text, else double-quoted, as is one
// tagged !!str that would read as a number, bool or null untagged; a
// single-quoted one with line breaks or characters to escape is
// double-quoted; a literal or folded one is written literal (a folded
// value is already folded) where a literal block holds it exactly, else
// double-quoted. Tags are written as given, a document's Directives
// before it, and "---" where YAML needs one though Implicit.
//
// Each document goes to w at its DocumentEndEvent, in one Write, so a
// stream is held a document at a time. Events out of order (two roots, a
// mapping ended after a key, an end that doesn't match its start), and
// anchors, aliases or directives YAML can't hold, are an error by the end
// of their document, naming the event: the documents before it are
// written, and nothing of it.
type Emitter struct {
	w      io.Writer
	indent int
	enc    encoder
	kinds  []byte // of the events in enc
	done   int    // events written before those
	c      *C.oyl_go_writer
	err    error
}

// emitBatch is how much of a long document's events an Emitter collects
// before giving them to C, which keeps its output until the document ends.
const emitBatch = 1 << 20

// NewEmitter returns an Emitter writing to w, in block style with a
// 2-space indent.
func NewEmitter(w io.Writer) *Emitter {
	return &Emitter{w: w, indent: 2}
}

// SetIndent sets the spaces per indentation level, 1 to 10 (default 2),
// for the documents written after.
func (e *Emitter) SetIndent(spaces int) {
	e.indent = max(1, min(spaces, 10))
	if e.c != nil {
		C.oyl_emitter_set_indent(e.c.e, C.int(e.indent))
	}
}

// Emit gives the next event, writing each document at its end. After an
// error, or the stream's end, it returns an error.
func (e *Emitter) Emit(ev Event) error {
	if e.err != nil {
		return e.err
	}
	b := &e.enc
	switch ev.Kind {
	case StreamStartEvent:
		b.buf = append(b.buf, C.OYL_GO_STREAM)
	case StreamEndEvent:
		b.buf = append(b.buf, C.OYL_GO_STREAM_END)
	case DocumentStartEvent:
		if d := ev.Directives; d != nil {
			if d.Version != "" {
				major, minor, ok := yamlVersion(d.Version)
				if !ok {
					return e.fail(&Error{Msg: fmt.Sprintf("event %d (%v): %%YAML %q isn't a version", e.done+len(e.kinds)+1, ev.Kind, d.Version)})
				}
				b.buf = append(b.buf, C.OYL_GO_YAML)
				b.buf = binary.NativeEndian.AppendUint32(b.buf, major)
				b.buf = binary.NativeEndian.AppendUint32(b.buf, minor)
			}
			for _, t := range d.Tags {
				b.buf = append(b.buf, C.OYL_GO_TAG)
				b.str(t.Handle)
				b.str(t.Prefix)
			}
		}
		b.buf = append(b.buf, C.OYL_GO_EV_DOC, flag(ev.Implicit))
	case DocumentEndEvent:
		b.buf = append(b.buf, C.OYL_GO_EV_DOC_END, flag(ev.Implicit))
	case MappingStartEvent, SequenceStartEvent:
		op := byte(C.OYL_GO_NODE_MAP)
		if ev.Kind == SequenceStartEvent {
			op = C.OYL_GO_NODE_SEQ
		}
		b.buf = append(b.buf, op, 8|flag(ev.Style&FlowStyle != 0)) // 8: the tag as given
		b.str(ev.Anchor)
		b.str(longTag(ev.Tag))
	case MappingEndEvent:
		b.buf = append(b.buf, C.OYL_GO_MAP_END)
	case SequenceEndEvent:
		b.buf = append(b.buf, C.OYL_GO_SEQ_END)
	case ScalarEvent:
		b.buf = append(b.buf, C.OYL_GO_NODE_SCALAR, 8|scalarFlag(ev.Style))
		b.str(ev.Anchor)
		b.str(longTag(ev.Tag))
		b.str(ev.Value)
	case AliasEvent:
		b.buf = append(b.buf, C.OYL_GO_ALIAS)
		b.str(ev.Value)
	default:
		return e.fail(&Error{Msg: fmt.Sprintf("event %d: unknown kind %d", e.done+len(e.kinds)+1, int(ev.Kind))})
	}
	e.kinds = append(e.kinds, byte(ev.Kind))
	switch {
	case ev.Kind == DocumentEndEvent:
		return e.write(true)
	case ev.Kind == StreamEndEvent:
		if err := e.write(true); err != nil {
			return err
		}
		e.close()
		e.err = &Error{Msg: "the stream has ended"}
	case len(e.enc.buf) >= emitBatch:
		return e.write(false)
	}
	return nil
}

// write gives C the events collected; then, when take, writes the output
// so far to w.
func (e *Emitter) write(take bool) error {
	if e.c == nil {
		if e.c = C.oyl_go_writer_new(C.int(e.indent)); e.c == nil {
			return e.fail(&Error{Msg: "out of memory"})
		}
		runtime.SetFinalizer(e, (*Emitter).close) // an Emitter left before the end
	}
	buf := e.enc.buf
	st := C.oyl_go_write(e.c, (*C.uchar)(unsafe.Pointer(&buf[0])), C.size_t(len(buf)), C.int(flag(take)))
	e.enc.buf = buf[:0]
	r := &e.c.r
	if st != C.OYL_OK {
		i := min(int(r.event), len(e.kinds)-1)
		return e.fail(&Error{Msg: fmt.Sprintf("event %d (%v): %s", e.done+i+1, EventKind(e.kinds[i]), C.GoString(&r.msg[0]))})
	}
	e.done += len(e.kinds)
	e.kinds = e.kinds[:0]
	if r.len > 0 {
		// the emitter's own buffer: written before the next call on it
		_, err := e.w.Write(unsafe.Slice((*byte)(unsafe.Pointer(r.out)), r.len))
		runtime.KeepAlive(e) // its finalizer would free the buffer
		if err != nil {
			return e.fail(err)
		}
	}
	return nil
}

func (e *Emitter) close() {
	if e.c != nil {
		C.oyl_go_writer_free(e.c)
		e.c = nil
		runtime.SetFinalizer(e, nil)
	}
}

func (e *Emitter) fail(err error) error {
	e.err = err
	e.enc.buf = nil
	e.kinds = nil
	e.close()
	return err
}

func flag(b bool) byte {
	if b {
		return 1
	}
	return 0
}

// scalarFlag is a scalar's style as oyl_go_node_scalar takes it.
func scalarFlag(s Style) byte {
	switch {
	case s&DoubleQuotedStyle != 0:
		return 2
	case s&SingleQuotedStyle != 0:
		return 1
	case s&LiteralStyle != 0:
		return 3
	case s&FoldedStyle != 0:
		return 4
	}
	return 0
}

// yamlVersion reads a %YAML version, major.minor.
func yamlVersion(v string) (uint32, uint32, bool) {
	a, b, ok := strings.Cut(v, ".")
	if !ok {
		return 0, 0, false
	}
	major, err1 := strconv.ParseUint(a, 10, 31)
	minor, err2 := strconv.ParseUint(b, 10, 31)
	return uint32(major), uint32(minor), err1 == nil && err2 == nil
}

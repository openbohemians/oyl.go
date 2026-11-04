package oyl

/*
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include "oyl/oyl.h"

// An event, its columns counted in characters, and for a document start
// what Go asks of the parser there.
typedef struct {
    oyl_event ev;
    uint32_t  start_col, end_col;   // from 1; 0 without a mark
    uint8_t   dialect;              // a DOC_START's: 0 YAML 1.2, 1 YAML 1.1, 2 go-yaml v2
    uint8_t   directives;           // a DOC_START's: whether it has %YAML or %TAG
} oyl_go_event;

enum { OYL_GO_BATCH = 128 };

// A parser read by events, a batch of them per cgo call.
typedef struct {
    oyl_arena   *arena;
    oyl_parser  *parser;
    char        *input;              // a copy: the parser reads it across calls
    size_t       len;
    size_t       cls, coff, cchars;  // the line last counted: its start, how far, its characters
    size_t       line, col;          // where an error is
    char         msg[320];
    int          n;                  // events in the batch
    oyl_go_event batch[OYL_GO_BATCH];
} oyl_go_events;

static void oyl_go_events_close(oyl_go_events *g) {
    if (!g) return;
    oyl_parser_free(g->parser);
    oyl_arena_free(g->arena);
    free(g->input);
    free(g);
}

static oyl_go_events *oyl_go_events_open(const char *in, size_t len, int dialect, int max_depth) {
    oyl_go_events *g = calloc(1, sizeof *g);
    if (!g) return NULL;
    g->input = malloc(len ? len : 1);
    g->arena = oyl_arena_new(len / 4 + 4096);
    if (!g->input || !g->arena) {
        oyl_go_events_close(g);
        return NULL;
    }
    if (len) memcpy(g->input, in, len);
    g->len = len;
    g->cls = SIZE_MAX;
    g->parser = oyl_parser_new(g->input, len, g->arena);
    if (!g->parser) {
        oyl_go_events_close(g);
        return NULL;
    }
    oyl_parser_set_max_events(g->parser, 0);   // aliases aren't expanded: events can't outgrow the input
    oyl_parser_set_max_depth(g->parser, max_depth);
    oyl_parser_set_dialect(g->parser, dialect == 1 ? oyl_dialect_yaml11()
                                    : dialect == 2 ? oyl_dialect_goyaml2() : oyl_dialect_yaml12());
    return g;
}

// m's column in characters, from 1, as Node.Column counts (a byte-order
// mark isn't one); 0 without a mark. Marks come in order, so a long line
// is counted on from the last mark on it.
static uint32_t oyl_go_event_col(oyl_go_events *g, oyl_mark m) {
    if (m.line == 0 || m.col == 0 || m.col - 1 > m.offset || m.offset > g->len) return 0;
    size_t off = m.offset, ls = off - (m.col - 1), from = ls, chars = 0;
    if (ls == g->cls && off >= g->coff) from = g->coff, chars = g->cchars;
    for (size_t j = from; j < off; j++) chars += ((unsigned char)g->input[j] & 0xC0) != 0x80;
    g->cls = ls, g->coff = off, g->cchars = chars;
    if (ls == 0 && off >= 3 && !memcmp(g->input, "\xEF\xBB\xBF", 3)) chars--;
    return (uint32_t)(chars + 1);
}

// Reads the next events into the batch: as many as it holds, stopping
// after STREAM_END, and after a DOC_START with directives, which Go reads
// before the parser reads on.
static int oyl_go_events_read(oyl_go_events *g) {
    g->n = 0;
    while (g->n < OYL_GO_BATCH) {
        const oyl_event *e;
        oyl_status st = oyl_parse_next(g->parser, &e);
        if (st != OYL_OK) {
            if (g->n) return OYL_OK;   // the events before it first: the parser gives it again
            const char *m = oyl_parser_error(g->parser);
            snprintf(g->msg, sizeof g->msg, "%s", m ? m : "invalid YAML");
            oyl_mark at = oyl_parser_error_mark(g->parser);
            g->line = at.line;
            g->col = at.col;
            return st;
        }
        if (e->type == OYL_EVT_NONE) break;
        oyl_go_event *o = &g->batch[g->n++];
        o->ev = *e;
        o->start_col = oyl_go_event_col(g, e->start);
        o->end_col = oyl_go_event_col(g, e->end);
        o->dialect = o->directives = 0;
        if (e->type == OYL_EVT_STREAM_END) break;
        if (e->type == OYL_EVT_DOC_START) {
            const oyl_dialect *d = oyl_parser_document_dialect(g->parser);
            o->dialect = d == oyl_dialect_yaml11() ? 1 : d == oyl_dialect_goyaml2() ? 2 : 0;
            int major, minor;
            oyl_str handle, prefix;
            if (oyl_parser_yaml_version(g->parser, &major, &minor) ||
                oyl_parser_tag_directive(g->parser, 0, &handle, &prefix)) {
                o->directives = 1;
                break;
            }
        }
    }
    return OYL_OK;
}
*/
import "C"

import (
	"fmt"
	"io"
	"runtime"
	"strconv"
	"unsafe"
)

// EventKind is what an Event is.
type EventKind int

// The events of a YAML stream, in the order a Parser reads them:
// StreamStartEvent, each document (DocumentStartEvent, its root node,
// DocumentEndEvent), then StreamEndEvent. A node is a ScalarEvent, an
// AliasEvent, or a mapping or sequence: its start event, the nodes it
// holds (a mapping's keys and values alternating), and its end event.
const (
	StreamStartEvent EventKind = iota + 1
	StreamEndEvent
	DocumentStartEvent
	DocumentEndEvent
	MappingStartEvent
	MappingEndEvent
	SequenceStartEvent
	SequenceEndEvent
	ScalarEvent
	AliasEvent
)

var eventNames = [...]string{"", "StreamStart", "StreamEnd", "DocumentStart", "DocumentEnd",
	"MappingStart", "MappingEnd", "SequenceStart", "SequenceEnd", "Scalar", "Alias"}

func (k EventKind) String() string {
	if k > 0 && int(k) < len(eventNames) {
		return eventNames[k]
	}
	return "EventKind(" + strconv.Itoa(int(k)) + ")"
}

// Mark is a place in the input: Offset bytes from its start, at Line and
// Column, from 1, Column counting characters as Node.Column does.
type Mark struct {
	Offset, Line, Column int
}

// Event is a step of a YAML stream as written (see EventKind): tags as
// written, aliases as aliases, merge keys as keys.
type Event struct {
	Kind EventKind

	// Value is a scalar's text, unquoted and unescaped, or the anchor an
	// alias names.
	Value string

	// Anchor is the anchor a node is given, or "".
	Anchor string

	// Tag is the tag written on a node, short as Node.Tag has it (!!int,
	// !foo), or "": events don't resolve tags.
	Tag string

	// Style is how a scalar is written (DoubleQuotedStyle,
	// SingleQuotedStyle, LiteralStyle or FoldedStyle; 0 for plain), or
	// FlowStyle for a mapping or sequence in flow style.
	Style Style

	// Implicit is a document start without "---", or a document end
	// without "...".
	Implicit bool

	// Directives are a document start's %YAML and %TAG directives, or nil
	// when it has none.
	Directives *Directives

	// Start and End are where the event's text starts and ends.
	Start, End Mark
}

// Directives are a document's %YAML and %TAG directives.
type Directives struct {
	// Version is the %YAML version ("1.1", "1.2"), or "" for none.
	Version string

	// Tags are the %TAG directives, in the order written.
	Tags []TagDirective
}

// TagDirective is a %TAG directive: a tag written Handle+suffix (!e!foo)
// is Prefix+suffix. The Prefix has %-escapes decoded, as tags have.
type TagDirective struct {
	Handle string // !, !! or !name!
	Prefix string
}

// Parser reads a YAML stream as events, as Oyl's parser gives them.
type Parser struct {
	r       io.Reader
	opts    options
	in      []byte
	c       *C.oyl_go_events
	at      int // the batch's next event
	dialect Dialect
	err     error
}

// NewParser returns a Parser reading from r, which it reads to the end at
// the first Next. WithDialect sets the dialect documents are read in (see
// WithDialect); it decides what is valid, as in go-yaml v2's dialect a
// "\'" in double quotes.
func NewParser(r io.Reader, opts ...Option) *Parser {
	p := &Parser{r: r}
	for _, opt := range opts {
		opt(&p.opts)
	}
	p.dialect = p.opts.dialect
	return p
}

// Next returns the next event. After StreamEndEvent it returns io.EOF,
// and after an error the error again.
func (p *Parser) Next() (Event, error) {
	if p.err != nil {
		return Event{}, p.err
	}
	if p.c == nil {
		if err := p.open(); err != nil {
			return Event{}, p.fail(err)
		}
	}
	if p.at == int(p.c.n) {
		if st := C.oyl_go_events_read(p.c); st != C.OYL_OK {
			line := int(p.c.line)
			return Event{}, p.fail(&Error{Line: line, Column: charColumn(p.in, line, int(p.c.col)), Msg: C.GoString(&p.c.msg[0])})
		}
		p.at = 0
		if p.c.n == 0 {
			return Event{}, p.fail(io.EOF)
		}
	}
	ev := p.event(&p.c.batch[p.at])
	p.at++
	if ev.Kind == StreamEndEvent {
		p.fail(io.EOF)
	}
	return ev, nil
}

// Dialect is the dialect of the document whose DocumentStartEvent came
// last: WithDialect's, or the one its %YAML directive chose (see
// WithDialect). Before the first, WithDialect's.
func (p *Parser) Dialect() Dialect {
	return p.dialect
}

func (p *Parser) open() error {
	in, err := io.ReadAll(p.r)
	if err != nil {
		return err
	}
	var ptr *C.char
	if len(in) > 0 {
		ptr = (*C.char)(unsafe.Pointer(&in[0]))
	}
	p.in = in
	if p.c = C.oyl_go_events_open(ptr, C.size_t(len(in)), C.int(p.opts.dialect), C.int(MaxDepth)); p.c == nil {
		return &Error{Msg: "out of memory"}
	}
	runtime.SetFinalizer(p, (*Parser).close) // a Parser left before the end
	return nil
}

func (p *Parser) close() {
	if p.c != nil {
		C.oyl_go_events_close(p.c)
		p.c = nil
	}
	p.in = nil
}

func (p *Parser) fail(err error) error {
	p.err = err
	p.close()
	return err
}

// event is o as an Event, its strings copied out of C.
func (p *Parser) event(o *C.oyl_go_event) Event {
	e := &o.ev
	ev := Event{
		Kind:   EventKind(e._type),
		Value:  goString(e.value),
		Anchor: goString(e.anchor),
		Tag:    shortTag(goString(e.tag)),
		Start:  Mark{Offset: int(e.start.offset), Line: int(e.start.line), Column: int(o.start_col)},
		End:    Mark{Offset: int(e.end.offset), Line: int(e.end.line), Column: int(o.end_col)},
	}
	switch ev.Kind {
	case ScalarEvent:
		if int(e.scalar_style) < len(scalarStyles) {
			ev.Style = scalarStyles[e.scalar_style]
		}
	case MappingStartEvent, SequenceStartEvent:
		if e.flow {
			ev.Style = FlowStyle
		}
	case DocumentStartEvent:
		ev.Implicit = bool(e.implicit)
		p.dialect = Dialect(o.dialect)
		if o.directives != 0 { // the batch's last: the parser hasn't read on
			ev.Directives = p.directives()
		}
	case DocumentEndEvent:
		ev.Implicit = bool(e.implicit)
	}
	return ev
}

// directives are those of the document whose start the parser read last.
func (p *Parser) directives() *Directives {
	d := &Directives{}
	var major, minor C.int
	if C.oyl_parser_yaml_version(p.c.parser, &major, &minor) {
		d.Version = fmt.Sprintf("%d.%d", int(major), int(minor))
	}
	var handle, prefix C.oyl_str
	for i := 0; C.oyl_parser_tag_directive(p.c.parser, C.int(i), &handle, &prefix); i++ {
		d.Tags = append(d.Tags, TagDirective{Handle: goString(handle), Prefix: goString(prefix)})
	}
	return d
}

// goString copies s out of C memory.
func goString(s C.oyl_str) string {
	if s.data == nil || s.len == 0 {
		return ""
	}
	return string(unsafe.Slice((*byte)(unsafe.Pointer(s.data)), s.len))
}

package oyl

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// readEvents reads every event of in, in dialect d.
func readEvents(in []byte, d Dialect) ([]Event, error) {
	p := NewParser(bytes.NewReader(in), WithDialect(d))
	var evs []Event
	for {
		ev, err := p.Next()
		if err == io.EOF {
			return evs, nil
		}
		if err != nil {
			return evs, err
		}
		evs = append(evs, ev)
	}
}

// writeEvents writes evs with an Emitter.
func writeEvents(evs []Event) ([]byte, error) {
	var out bytes.Buffer
	e := NewEmitter(&out)
	for _, ev := range evs {
		if err := e.Emit(ev); err != nil {
			return nil, err
		}
	}
	return out.Bytes(), nil
}

// eventDiff is how b differs from a, but for their places; "" if not.
func eventDiff(a, b Event) string {
	var diffs []string
	if a.Kind != b.Kind {
		diffs = append(diffs, fmt.Sprintf("kind %v, then %v", a.Kind, b.Kind))
	}
	if a.Value != b.Value {
		diffs = append(diffs, fmt.Sprintf("value %q, then %q", a.Value, b.Value))
	}
	if a.Anchor != b.Anchor {
		diffs = append(diffs, fmt.Sprintf("anchor %q, then %q", a.Anchor, b.Anchor))
	}
	if a.Tag != b.Tag {
		diffs = append(diffs, fmt.Sprintf("tag %q, then %q", a.Tag, b.Tag))
	}
	// the emitter's own choices: folded written literal, and double
	// quotes where another style can't keep the text (or a !!str string)
	restyled := b.Style == DoubleQuotedStyle || a.Style == FoldedStyle && b.Style == LiteralStyle
	if a.Style != b.Style && !(a.Kind == ScalarEvent && restyled) {
		diffs = append(diffs, fmt.Sprintf("%v style %d, then %d", a.Kind, a.Style, b.Style))
	}
	// "---" where YAML needs it
	if a.Implicit != b.Implicit && !(a.Kind == DocumentStartEvent && a.Implicit) {
		diffs = append(diffs, fmt.Sprintf("%v implicit %v, then %v", a.Kind, a.Implicit, b.Implicit))
	}
	if !reflect.DeepEqual(a.Directives, b.Directives) {
		diffs = append(diffs, fmt.Sprintf("directives %+v, then %+v", a.Directives, b.Directives))
	}
	return strings.Join(diffs, "; ")
}

// TestEventsRoundTrip writes each document's events and reads them back.
func TestEventsRoundTrip(t *testing.T) {
	inputs := nodeTestInputs()
	names := make([]string, 0, len(inputs))
	for name := range inputs {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		for _, d := range []Dialect{YAML12, YAML11, GoYAML2} {
			evs, err := readEvents(inputs[name], d)
			if err != nil {
				continue
			}
			out, err := writeEvents(evs)
			if err != nil {
				t.Errorf("%s (%v): %v", name, d, err)
				continue
			}
			back, err := readEvents(out, d)
			if err != nil {
				t.Errorf("%s (%v): %v reading back\n%s", name, d, err, out)
				continue
			}
			if len(back) != len(evs) {
				t.Errorf("%s (%v): %d events, %d read back\n%s", name, d, len(evs), len(back), out)
				continue
			}
			for i := range evs {
				if diff := eventDiff(evs[i], back[i]); diff != "" {
					t.Errorf("%s (%v): event %d: %s\n%s", name, d, i, diff, out)
					break
				}
			}
		}
	}
}

// TestEventsSameAsNodes: each node's event starts where the Node does.
func TestEventsSameAsNodes(t *testing.T) {
	for name, in := range nodeTestInputs() {
		evs, err := readEvents(in, YAML12)
		if err != nil {
			continue
		}
		dec := NewDecoder(bytes.NewReader(in))
		var starts []Event
		for _, ev := range evs {
			switch ev.Kind {
			case ScalarEvent, AliasEvent, MappingStartEvent, SequenceStartEvent:
				starts = append(starts, ev)
			}
		}
		var nodes []*Node
		var walk func(n *Node)
		walk = func(n *Node) {
			nodes = append(nodes, n)
			for _, kid := range n.Content {
				walk(kid)
			}
		}
		for {
			var doc Node
			if err := dec.Decode(&doc); err != nil {
				break
			}
			for _, root := range doc.Content {
				walk(root)
			}
		}
		if len(nodes) != len(starts) {
			t.Errorf("%s: %d nodes, %d events", name, len(nodes), len(starts))
			continue
		}
		for i, n := range nodes {
			ev := starts[i]
			if n.Kind == ScalarNode && n.Value == "" && n.Style == 0 {
				continue // an empty value: a Node has it after its key's ':', as go-yaml v3
			}
			if n.Line != ev.Start.Line || n.Column != ev.Start.Column || n.Value != ev.Value && n.Kind != AliasNode {
				t.Errorf("%s: node %d at %d:%d %q, event at %d:%d %q", name, i, n.Line, n.Column, n.Value, ev.Start.Line, ev.Start.Column, ev.Value)
				break
			}
		}
	}
}

func TestEvents(t *testing.T) {
	in := "%YAML 1.1\n%TAG !e! tag:example.com,2000:\n--- !e!x\nä: &a 'ö'\nb: [*a, !!int 1, \"x\\ty\"]\nc: |\n  lit\n...\n"
	evs, err := readEvents([]byte(in), YAML12)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, ev := range evs {
		s := fmt.Sprintf("%v %d:%d", ev.Kind, ev.Start.Line, ev.Start.Column)
		if ev.Value != "" {
			s += fmt.Sprintf(" %q", ev.Value)
		}
		if ev.Anchor != "" {
			s += " &" + ev.Anchor
		}
		if ev.Tag != "" {
			s += " " + ev.Tag
		}
		if ev.Style != 0 {
			s += fmt.Sprintf(" style %d", ev.Style)
		}
		if ev.Implicit {
			s += " implicit"
		}
		if d := ev.Directives; d != nil {
			s += fmt.Sprintf(" %%YAML %s %v", d.Version, d.Tags)
		}
		got = append(got, s)
	}
	want := []string{
		"StreamStart 1:1",
		"DocumentStart 3:1 %YAML 1.1 [{!e! tag:example.com,2000:}]",
		"MappingStart 3:5 tag:example.com,2000:x",
		"Scalar 4:1 \"ä\"",
		"Scalar 4:4 \"ö\" &a style 4",
		"Scalar 5:1 \"b\"",
		"SequenceStart 5:4 style 32",
		"Alias 5:5 \"a\"",
		"Scalar 5:9 \"1\" !!int",
		"Scalar 5:18 \"x\\ty\" style 2",
		"SequenceEnd 5:24",
		"Scalar 6:1 \"c\"",
		"Scalar 6:4 \"lit\\n\" style 8",
		"MappingEnd 8:1",
		"DocumentEnd 8:1",
		"StreamEnd 9:1",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("events:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	out, err := writeEvents(evs)
	if err != nil {
		t.Fatal(err)
	}
	if want := "%YAML 1.1\n%TAG !e! tag:example.com,2000:\n---\n!e!x\nä: &a 'ö'\nb: [*a, !!int 1, \"x\\ty\"]\nc: |\n  lit\n...\n"; string(out) != want {
		t.Errorf("written:\n%s\nwant:\n%s", out, want)
	}
}

func TestEventDialects(t *testing.T) {
	in := "a: \"it\\'s\"\n---\n%YAML 1.1\n---\nb: c\n"
	if _, err := readEvents([]byte(in), YAML12); err == nil {
		t.Error("YAML 1.2 read \\'")
	}
	p := NewParser(strings.NewReader("a: b\n...\n%YAML 1.1\n---\nb: c\n"), WithDialect(GoYAML2))
	var dialects []Dialect
	for {
		ev, err := p.Next()
		if err != nil {
			break
		}
		if ev.Kind == DocumentStartEvent {
			dialects = append(dialects, p.Dialect())
		}
	}
	if !reflect.DeepEqual(dialects, []Dialect{GoYAML2, GoYAML2}) {
		t.Errorf("dialects %v", dialects)
	}
	p = NewParser(strings.NewReader("a: b\n...\n%YAML 1.1\n---\nb: c\n"))
	dialects = nil
	for {
		ev, err := p.Next()
		if err != nil {
			break
		}
		if ev.Kind == DocumentStartEvent {
			dialects = append(dialects, p.Dialect())
		}
	}
	if !reflect.DeepEqual(dialects, []Dialect{YAML12, YAML11}) {
		t.Errorf("dialects %v", dialects)
	}
}

func TestEventErrors(t *testing.T) {
	in := []byte("a: b\nc: [d\n\"ä\": é: f\n")
	_, err := readEvents(in, YAML12)
	var v any
	want := Unmarshal(in, &v)
	if err == nil || want == nil || err.Error() != want.Error() || *err.(*Error) != *want.(*Error) {
		t.Errorf("error %#v, Unmarshal's %#v", err, want)
	}
	// the events before the error come first, then the error, again
	p := NewParser(bytes.NewReader(in))
	var kinds []string
	for {
		ev, err2 := p.Next()
		if err2 != nil {
			if _, err3 := p.Next(); err3 != err2 {
				t.Errorf("after the error: %v", err3)
			}
			break
		}
		kinds = append(kinds, ev.Kind.String()+" "+ev.Value)
	}
	if got := strings.Join(kinds, ", "); got != "StreamStart , DocumentStart , MappingStart , Scalar a, Scalar b, Scalar c, SequenceStart " {
		t.Errorf("events before the error: %s", got)
	}

	stream := func(evs ...Event) error {
		_, err := writeEvents(append(append([]Event{{Kind: StreamStartEvent}}, evs...), Event{Kind: StreamEndEvent}))
		return err
	}
	doc := func(evs ...Event) []Event {
		return append(append([]Event{{Kind: DocumentStartEvent, Implicit: true}}, evs...), Event{Kind: DocumentEndEvent, Implicit: true})
	}
	scalar := func(v string) Event { return Event{Kind: ScalarEvent, Value: v} }
	for _, c := range []struct {
		evs  []Event
		want string
	}{
		{doc(scalar("a"), scalar("b")), "yaml: event 4 (Scalar): emit error"},
		{doc(Event{Kind: MappingStartEvent}, scalar("a"), Event{Kind: MappingEndEvent}), "yaml: event 5 (MappingEnd): emit error"},
		{doc(Event{Kind: SequenceStartEvent}, Event{Kind: MappingEndEvent}), "yaml: event 4 (MappingEnd): emit error"},
		{doc(Event{Kind: AliasEvent, Value: "a b"}), "yaml: event 3 (Alias): emit error"},
		{[]Event{{Kind: DocumentStartEvent, Directives: &Directives{Version: "one"}}}, `yaml: event 2 (DocumentStart): %YAML "one" isn't a version`},
		{append([]Event{{Kind: DocumentStartEvent, Directives: &Directives{Tags: []TagDirective{{"e", "x"}}}}}, doc(scalar("a"))[1:]...), "yaml: event 2 (DocumentStart): emit error"},
		{[]Event{{Kind: EventKind(42)}}, "yaml: event 2: unknown kind 42"},
	} {
		if err := stream(c.evs...); err == nil || err.Error() != c.want {
			t.Errorf("%v: %v, want %s", c.evs, err, c.want)
		}
	}
	// each document is written at its end; one that fails isn't, and the
	// ones before it stay written
	var out bytes.Buffer
	e := NewEmitter(&out)
	for _, ev := range append([]Event{{Kind: StreamStartEvent}}, doc(scalar("a"))...) {
		if err := e.Emit(ev); err != nil {
			t.Fatal(err)
		}
	}
	if out.String() != "a\n" {
		t.Errorf("a document not written at its end: %q", out.String())
	}
	if err := e.Emit(Event{Kind: StreamEndEvent}); err != nil || out.String() != "a\n" {
		t.Errorf("%q %v", out.String(), err)
	}
	if err := e.Emit(Event{Kind: StreamStartEvent}); err == nil {
		t.Error("emitted after the stream's end")
	}
	out.Reset()
	e = NewEmitter(&out)
	for _, ev := range append(append([]Event{{Kind: StreamStartEvent}}, doc(scalar("a"))...), doc(scalar("b"), scalar("c"))...) {
		if err = e.Emit(ev); err != nil {
			break
		}
	}
	if err == nil || err.Error() != "yaml: event 7 (Scalar): emit error" || out.String() != "a\n" {
		t.Errorf("a second root: %q %v", out.String(), err)
	}
	if err2 := e.Emit(Event{Kind: StreamEndEvent}); err2 != err {
		t.Errorf("after the error: %v", err2)
	}
}

// A document too long to collect whole is given to C in parts, and still
// written once, at its end; an error in it names its event.
func TestEmitterLongDocument(t *testing.T) {
	const n = 150000 // over emitBatch bytes of events
	evs := []Event{{Kind: StreamStartEvent}, {Kind: DocumentStartEvent, Implicit: true}, {Kind: SequenceStartEvent}}
	var want strings.Builder
	for i := 0; i < n; i++ {
		v := fmt.Sprintf("x%d", i)
		evs = append(evs, Event{Kind: ScalarEvent, Value: v})
		want.WriteString("- " + v + "\n")
	}
	tail := []Event{{Kind: SequenceEndEvent}, {Kind: DocumentEndEvent, Implicit: true}}
	var out bytes.Buffer
	writes := 0
	e := NewEmitter(writerFunc(func(p []byte) (int, error) { writes++; return out.Write(p) }))
	for _, ev := range append(append(evs, tail...), Event{Kind: StreamEndEvent}) {
		if err := e.Emit(ev); err != nil {
			t.Fatal(err)
		}
		if ev.Kind == ScalarEvent && out.Len() > 0 {
			t.Fatal("written before the document's end")
		}
	}
	if out.String() != want.String() || writes != 1 {
		t.Errorf("%d bytes in %d writes, want %d in 1", out.Len(), writes, want.Len())
	}
	out.Reset()
	e = NewEmitter(&out)
	var err error
	for _, ev := range append(evs, Event{Kind: MappingEndEvent}) {
		if err = e.Emit(ev); err != nil {
			break
		}
	}
	if err == nil {
		err = e.Emit(Event{Kind: DocumentEndEvent, Implicit: true})
	}
	if want := fmt.Sprintf("yaml: event %d (MappingEnd): emit error", n+4); err == nil || err.Error() != want || out.Len() != 0 {
		t.Errorf("%d bytes written, %v, want %s", out.Len(), err, want)
	}
}

// SetIndent between documents sets the next one's indentation.
func TestEmitterIndent(t *testing.T) {
	var out bytes.Buffer
	e := NewEmitter(&out)
	doc := []Event{{Kind: DocumentStartEvent, Implicit: true}, {Kind: MappingStartEvent}, {Kind: ScalarEvent, Value: "a"},
		{Kind: MappingStartEvent}, {Kind: ScalarEvent, Value: "b"}, {Kind: ScalarEvent, Value: "c"}, {Kind: MappingEndEvent},
		{Kind: MappingEndEvent}, {Kind: DocumentEndEvent, Implicit: true}}
	e.SetIndent(3)
	evs := append([]Event{{Kind: StreamStartEvent}}, doc...)
	for i, ev := range append(append(evs, doc...), Event{Kind: StreamEndEvent}) {
		if i == len(evs) {
			e.SetIndent(5)
		}
		if err := e.Emit(ev); err != nil {
			t.Fatal(err)
		}
	}
	if want := "a:\n   b: c\n---\na:\n     b: c\n"; out.String() != want {
		t.Errorf("%q, want %q", out.String(), want)
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

// A Writer's error ends the stream, with the documents before written.
func TestEmitterWriteError(t *testing.T) {
	fail := errors.New("disk full")
	calls := 0
	e := NewEmitter(writerFunc(func(p []byte) (int, error) {
		if calls++; calls == 2 {
			return 0, fail
		}
		return len(p), nil
	}))
	doc := []Event{{Kind: DocumentStartEvent, Implicit: true}, {Kind: ScalarEvent, Value: "a"}, {Kind: DocumentEndEvent, Implicit: true}}
	var err error
	for _, ev := range append(append(append([]Event{{Kind: StreamStartEvent}}, doc...), doc...), doc...) {
		if err = e.Emit(ev); err != nil {
			break
		}
	}
	if err != fail || calls != 2 {
		t.Errorf("%v after %d writes", err, calls)
	}
	if err2 := e.Emit(Event{Kind: StreamEndEvent}); err2 != fail {
		t.Errorf("after the error: %v", err2)
	}
}

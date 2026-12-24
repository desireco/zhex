package zhexrt

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Typed json.encode and json.decode (#287), with the interpreter's rules
// (internal/lang/json_codec.go). The compiled program holds one write and one
// read function per record type; everything else is here. Nothing reflects.
// Failures panic with a *jsonFailure that JsonEncodeValue and JsonDecodeValue
// turn into the Result's error, and paths are only spelled out for a failure.

const jsonDepthLimit = 256

// jsonSegment is one step of the path to the value in hand.
type jsonSegment struct {
	key     string
	index   int
	indexed bool
}

type jsonTrail []jsonSegment

func (t *jsonTrail) key(key string)  { *t = append(*t, jsonSegment{key: key}) }
func (t *jsonTrail) index(index int) { *t = append(*t, jsonSegment{index: index, indexed: true}) }
func (t *jsonTrail) leave()          { *t = (*t)[:len(*t)-1] }
func (t jsonTrail) String() string {
	var b strings.Builder
	for _, s := range t {
		b.WriteByte('/')
		if s.indexed {
			b.WriteString(strconv.Itoa(s.index))
		} else {
			b.WriteString(strings.ReplaceAll(strings.ReplaceAll(s.key, "~", "~0"), "/", "~1"))
		}
	}
	return b.String()
}

// jsonRecover turns a codec's panic back into the failure it carries.
func jsonRecover(pos Pos, op string, failed **Error) {
	if r := recover(); r != nil {
		f, ok := r.(*jsonFailure)
		if !ok {
			panic(r)
		}
		*failed = jsonErr(pos, op, f)
	}
}

// ---------------------------------------------------------------- encode

// JsonWriter is the text being encoded. The path's length is the depth.
type JsonWriter struct {
	out  bytes.Buffer
	path jsonTrail
}

// JsonWrite encodes one value of type T.
type JsonWrite[T any] func(*JsonWriter, T)

// JsonEncodeValue is json.encode of a typed value.
func JsonEncodeValue[T any](pos Pos, v T, write JsonWrite[T]) (result Result[string]) {
	defer jsonRecover(pos, "json.encode", &result.Err)
	var w JsonWriter
	write(&w, v)
	return Ok(w.out.String())
}

func (w *JsonWriter) fail(message, code, expected, actual string) {
	panic(&jsonFailure{path: w.path.String(), message: message, code: code, expected: expected, actual: actual})
}

// enter checks the depth of the value about to be written.
func (w *JsonWriter) enter() {
	if len(w.path) > jsonDepthLimit {
		w.fail("JSON nesting limit exceeded", "json-depth", "", "")
	}
}

// quote writes text as encoding/json spells it.
func (w *JsonWriter) quote(text string) {
	for i := 0; i < len(text); i++ {
		if c := text[i]; c < 0x20 || c >= utf8.RuneSelf || c == '"' || c == '\\' || c == '<' || c == '>' || c == '&' {
			b, _ := json.Marshal(text)
			w.out.Write(b)
			return
		}
	}
	w.out.WriteByte('"')
	w.out.WriteString(text)
	w.out.WriteByte('"')
}

// Open starts a record.
func (w *JsonWriter) Open() {
	w.enter()
	w.out.WriteByte('{')
}

// Close ends a record.
func (w *JsonWriter) Close() { w.out.WriteByte('}') }

// JsonWriteMember writes one field of the open record.
func JsonWriteMember[T any](w *JsonWriter, name string, v T, write JsonWrite[T]) {
	// only the record's own brace can precede its first member
	if b := w.out.Bytes(); b[len(b)-1] != '{' {
		w.out.WriteByte(',')
	}
	w.quote(name)
	w.out.WriteByte(':')
	w.path.key(name)
	write(w, v)
	w.path.leave()
}

func JsonWriteInt(w *JsonWriter, v Int) {
	w.enter()
	w.out.WriteString(Str(v))
}

func JsonWriteBool(w *JsonWriter, v bool) {
	w.enter()
	w.out.WriteString(strconv.FormatBool(v))
}

func JsonWriteString(w *JsonWriter, v string) {
	w.enter()
	if !utf8.ValidString(v) {
		w.fail("string is not valid UTF-8", "json-type", "String", "invalid UTF-8")
	}
	w.quote(v)
}

// JsonWriteOption writes None as null and Some as its value.
func JsonWriteOption[T any](item JsonWrite[T]) JsonWrite[Option[T]] {
	return func(w *JsonWriter, v Option[T]) {
		w.enter()
		if !v.Some {
			w.out.WriteString("null")
			return
		}
		item(w, v.Value)
	}
}

func jsonWriteArray[T any](w *JsonWriter, items []T, item JsonWrite[T]) {
	w.enter()
	w.out.WriteByte('[')
	for i, v := range items {
		if i > 0 {
			w.out.WriteByte(',')
		}
		w.path.index(i)
		item(w, v)
		w.path.leave()
	}
	w.out.WriteByte(']')
}

func JsonWriteList[T any](item JsonWrite[T]) JsonWrite[*List[T]] {
	return func(w *JsonWriter, v *List[T]) { jsonWriteArray(w, v.Items, item) }
}

// JsonWriteSet writes a set as an array in insertion order.
func JsonWriteSet[T comparable](item JsonWrite[T]) JsonWrite[*Set[T]] {
	return func(w *JsonWriter, v *Set[T]) { jsonWriteArray(w, v.Entries, item) }
}

func JsonWriteMap[T any](item JsonWrite[T]) JsonWrite[*Map[string, T]] {
	return func(w *JsonWriter, v *Map[string, T]) {
		w.enter()
		w.out.WriteByte('{')
		for i, entry := range v.Entries {
			if i > 0 {
				w.out.WriteByte(',')
			}
			if !utf8.ValidString(entry.Key) {
				w.fail("map key is not valid UTF-8", "json-type", "String", "invalid UTF-8")
			}
			w.quote(entry.Key)
			w.out.WriteByte(':')
			w.path.key(entry.Key)
			item(w, entry.Value)
			w.path.leave()
		}
		w.out.WriteByte('}')
	}
}

// ---------------------------------------------------------------- parse

// JsonNode is one parsed value; kind is what an error's actual detail says.
type JsonNode struct {
	kind    string
	text    string
	boolean bool
	items   []*JsonNode
	members []jsonMember
	index   map[string]int // members by key, for large objects only
}

type jsonMember struct {
	key string
	val *JsonNode
}

// jsonScan is the object size up to which a member is found by scanning.
const jsonScan = 8

func (n *JsonNode) member(name string) *JsonNode {
	if n.index != nil {
		if i, ok := n.index[name]; ok {
			return n.members[i].val
		}
		return nil
	}
	for _, m := range n.members {
		if m.key == name {
			return m.val
		}
	}
	return nil
}

// under prefixes a failure's path with the step that led to it.
func (e *jsonFailure) under(segment jsonSegment) *jsonFailure {
	e.path = jsonTrail{segment}.String() + e.path
	return e
}

func parseJSONNode(dec *json.Decoder, depth int) (*JsonNode, *jsonFailure) {
	if depth > jsonDepthLimit {
		return nil, &jsonFailure{message: "JSON nesting limit exceeded", code: "json-depth"}
	}
	syntax := func(err error) *jsonFailure { return jsonSyntaxError(dec, "", err).(*jsonFailure) }
	token, err := dec.Token()
	if err != nil {
		return nil, syntax(err)
	}
	switch v := token.(type) {
	case nil:
		return &JsonNode{kind: "null"}, nil
	case bool:
		return &JsonNode{kind: "bool", boolean: v}, nil
	case string:
		return &JsonNode{kind: "string", text: v}, nil
	case json.Number:
		return &JsonNode{kind: "number", text: string(v)}, nil
	case json.Delim:
		if v == '[' {
			n := &JsonNode{kind: "array"}
			for dec.More() {
				child, failed := parseJSONNode(dec, depth+1)
				if failed != nil {
					return nil, failed.under(jsonSegment{index: len(n.items), indexed: true})
				}
				n.items = append(n.items, child)
			}
			if _, err := dec.Token(); err != nil {
				return nil, syntax(err)
			}
			return n, nil
		}
		if v == '{' {
			n := &JsonNode{kind: "object"}
			for dec.More() {
				key, err := dec.Token()
				if err != nil {
					return nil, syntax(err)
				}
				name, ok := key.(string)
				if !ok {
					return nil, &jsonFailure{message: "invalid object key", code: "json-syntax", offset: dec.InputOffset()}
				}
				if n.member(name) != nil {
					f := &jsonFailure{message: "duplicate object key", code: "json-field", reason: "duplicate"}
					return nil, f.under(jsonSegment{key: name})
				}
				child, failed := parseJSONNode(dec, depth+1)
				if failed != nil {
					return nil, failed.under(jsonSegment{key: name})
				}
				n.members = append(n.members, jsonMember{name, child})
				if n.index != nil {
					n.index[name] = len(n.members) - 1
				} else if len(n.members) > jsonScan {
					n.index = make(map[string]int, len(n.members))
					for i, m := range n.members {
						n.index[m.key] = i
					}
				}
			}
			if _, err := dec.Token(); err != nil {
				return nil, syntax(err)
			}
			return n, nil
		}
	}
	return nil, &jsonFailure{message: "invalid JSON value", code: "json-syntax", offset: dec.InputOffset()}
}

// parseJSONDocument is the whole text as one value: it is valid before any
// of it is read as a type.
func parseJSONDocument(raw string) (*JsonNode, error) {
	if !utf8.ValidString(raw) {
		return nil, &jsonFailure{message: "JSON is not valid UTF-8", code: "json-syntax"}
	}
	if err := validateJSONSurrogates(raw); err != nil {
		return nil, err
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	node, failed := parseJSONNode(dec, 0)
	if failed != nil {
		return nil, failed
	}
	if _, err := dec.Token(); err != io.EOF {
		if err == nil {
			err = fmt.Errorf("multiple JSON values")
		}
		return nil, &jsonFailure{message: err.Error(), code: "json-syntax", offset: dec.InputOffset()}
	}
	return node, nil
}

// ---------------------------------------------------------------- decode

// JsonDecoder carries one json.decode. copies keeps what the defaults share
// shared in the result: one copy per list, map, or record.
type JsonDecoder struct {
	path   jsonTrail
	copies map[any]any
}

// JsonRead reads a T from n. def is the default for this value, nil when it
// has none. A nil n asks for a deep copy of def: the text omitted the value.
type JsonRead[T any] func(d *JsonDecoder, n *JsonNode, def *T) T

// JsonDecodeValue is json.decode(raw, defaults).
func JsonDecodeValue[T any](pos Pos, raw string, defaults T, read JsonRead[T]) (result Result[T]) {
	node, err := parseJSONDocument(raw)
	if err != nil {
		return Result[T]{Err: jsonErr(pos, "json.decode", err)}
	}
	defer jsonRecover(pos, "json.decode", &result.Err)
	return Ok(read(&JsonDecoder{}, node, &defaults))
}

func (d *JsonDecoder) fail(f *jsonFailure) {
	f.path = d.path.String()
	panic(f)
}

func (d *JsonDecoder) expect(n *JsonNode, kind, message, typ string) {
	if n.kind != kind {
		d.fail(&jsonFailure{message: message, code: "json-type", expected: typ, actual: n.kind})
	}
}

func (d *JsonDecoder) keep(source, copied any) {
	if d.copies == nil {
		d.copies = map[any]any{}
	}
	d.copies[source] = copied
}

func JsonReadInt(d *JsonDecoder, n *JsonNode, def *Int) Int {
	if n == nil {
		return *def
	}
	d.expect(n, "number", "expected Int", "Int")
	if !strings.ContainsAny(n.text, ".eE") {
		if v, ok := Parse(n.text); ok {
			return v
		}
	}
	d.fail(&jsonFailure{message: "expected an integer-form signed 128-bit number", code: "json-range", expected: "Int", actual: "number"})
	return Int{}
}

func JsonReadBool(d *JsonDecoder, n *JsonNode, def *bool) bool {
	if n == nil {
		return *def
	}
	d.expect(n, "bool", "expected Bool", "Bool")
	return n.boolean
}

func JsonReadString(d *JsonDecoder, n *JsonNode, def *string) string {
	if n == nil {
		return *def
	}
	d.expect(n, "string", "expected String", "String")
	return n.text
}

// JsonReadOption reads null as None and anything else as Some.
func JsonReadOption[T any](item JsonRead[T]) JsonRead[Option[T]] {
	return func(d *JsonDecoder, n *JsonNode, def *Option[T]) Option[T] {
		var inner *T
		if def != nil && def.Some {
			inner = &def.Value
		}
		if n == nil && inner == nil || n != nil && n.kind == "null" {
			return None[T]()
		}
		return Some(item(d, n, inner))
	}
}

// JsonReadList reads an array; typ is the list's Zhex type. Elements have no
// defaults.
func JsonReadList[T any](typ string, item JsonRead[T]) JsonRead[*List[T]] {
	return func(d *JsonDecoder, n *JsonNode, def **List[T]) *List[T] {
		if n == nil {
			source := *def
			if copied, ok := d.copies[source]; ok {
				return copied.(*List[T])
			}
			out := &List[T]{Items: make([]T, len(source.Items))}
			d.keep(source, out)
			for i := range source.Items {
				out.Items[i] = item(d, nil, &source.Items[i])
			}
			return out
		}
		d.expect(n, "array", "expected array", typ)
		if len(n.items) > MaxElements {
			d.fail(&jsonFailure{message: "list exceeds element limit", code: "json-range", reason: "list-limit"})
		}
		out := &List[T]{Items: make([]T, len(n.items))}
		for i, child := range n.items {
			d.path.index(i)
			out.Items[i] = item(d, child, nil)
			d.path.leave()
		}
		return out
	}
}

// JsonReadMap reads an object as a map; typ is the map's Zhex type. Values
// have no defaults.
func JsonReadMap[T any](typ string, item JsonRead[T]) JsonRead[*Map[string, T]] {
	return func(d *JsonDecoder, n *JsonNode, def **Map[string, T]) *Map[string, T] {
		out := NewMap[string, T]()
		if n == nil {
			source := *def
			if copied, ok := d.copies[source]; ok {
				return copied.(*Map[string, T])
			}
			d.keep(source, out)
			for i := range source.Entries {
				out.put(source.Entries[i].Key, item(d, nil, &source.Entries[i].Value))
			}
			return out
		}
		d.expect(n, "object", "expected object", typ)
		if len(n.members) > MaxElements {
			d.fail(&jsonFailure{message: "map exceeds element limit", code: "json-range", reason: "map-limit"})
		}
		for _, m := range n.members {
			d.path.key(m.key)
			out.put(m.key, item(d, m.val, nil))
			d.path.leave()
		}
		return out
	}
}

// JsonRecord is one record being read. Value is the record to fill, unless
// Done says it is already a finished copy. Defaults is the record omitted
// members come from: all zero, and unused, when there is none.
type JsonRecord[R any] struct {
	Value    *R
	Defaults *R
	Done     bool

	d    *JsonDecoder
	node *JsonNode
	has  bool
}

// JsonReadRecord opens a record of Zhex type typ with the given fields,
// refusing anything but an object with no other member.
func JsonReadRecord[R any](d *JsonDecoder, n *JsonNode, def **R, typ string, fields ...string) JsonRecord[R] {
	r := JsonRecord[R]{d: d, node: n, has: def != nil}
	if r.has {
		r.Defaults = *def
	}
	if n == nil {
		if copied, ok := d.copies[r.Defaults]; ok {
			r.Value, r.Done = copied.(*R), true
			return r
		}
		r.Value = new(R)
		d.keep(r.Defaults, r.Value)
		return r
	}
	d.expect(n, "object", "expected object", typ)
next:
	for _, m := range n.members {
		for _, field := range fields {
			if m.key == field {
				continue next
			}
		}
		d.path.key(m.key)
		d.fail(&jsonFailure{message: "unknown field", code: "json-field", reason: "unknown"})
	}
	r.Value = new(R)
	if !r.has {
		// JsonMember takes the address of a default it never reads
		r.Defaults = r.Value
	}
	return r
}

// JsonMember reads one field; def points at it in the record's Defaults.
func JsonMember[R, T any](r *JsonRecord[R], name string, def *T, read JsonRead[T]) T {
	r.d.path.key(name)
	var node *JsonNode
	if r.node != nil {
		node = r.node.member(name)
	}
	if !r.has {
		if node == nil {
			r.d.fail(&jsonFailure{message: "missing required field", code: "json-field", reason: "missing"})
		}
		def = nil
	}
	v := read(r.d, node, def)
	r.d.path.leave()
	return v
}

// ---------------------------------------------------------------- partials

// JsonAtInvoke marks the failure of a partially applied json.encode or
// json.decode: its position is the call that invoked the partial.
func JsonAtInvoke[T any](result Result[T]) Result[T] {
	if result.Err != nil {
		result.Err.atInvoke = true
	}
	return result
}

// Invoked gives such a failure the position of the invocation at.
func Invoked[T any](at Pos, result Result[T]) Result[T] {
	if result.Err != nil && result.Err.atInvoke {
		moved := *result.Err
		moved.Pos, moved.atInvoke = at, false
		result.Err = &moved
	}
	return result
}

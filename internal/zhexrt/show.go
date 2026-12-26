package zhexrt

import (
	"fmt"
	"strconv"
	"strings"
)

// ShowMaxDepth is the nesting limit value.show shares with
// check.equal: the interpreter's rendering budget runs out at this
// depth, so deeper nesting ends in … on every target.
const ShowMaxDepth = 8

func showCut(depth int) bool { return depth >= ShowMaxDepth }

// ShowInt, ShowBool, ShowString, ShowBytes, and the temporal Show*
// words render one scalar in check.equal's form, or … past the depth
// limit.
func ShowInt(v Int, depth int) string {
	if showCut(depth) {
		return "…"
	}
	return Str(v)
}

func ShowBool(v bool, depth int) string {
	if showCut(depth) {
		return "…"
	}
	return BoolString(v)
}

func ShowString(v string, depth int) string {
	if showCut(depth) {
		return "…"
	}
	return Quote(v)
}

func ShowBytes(v Bytes, depth int) string {
	if showCut(depth) {
		return "…"
	}
	return BytesSummary(v)
}

func ShowDuration(v Duration, depth int) string {
	if showCut(depth) {
		return "…"
	}
	return DurationToString(v)
}

func ShowDate(v Date, depth int) string {
	if showCut(depth) {
		return "…"
	}
	return DateToString(v)
}

func ShowTime(v Time, depth int) string {
	if showCut(depth) {
		return "…"
	}
	return TimeToString(v)
}

func ShowInstant(v Instant, depth int) string {
	if showCut(depth) {
		return "…"
	}
	return InstantToString(v)
}

func ShowTimeZone(v TimeZone, depth int) string {
	if showCut(depth) {
		return "…"
	}
	return TimeZoneName(v)
}

func ShowZoned(v ZonedDateTime, depth int) string {
	if showCut(depth) {
		return "…"
	}
	return ZonedToString(v)
}

// ShowNamed renders a kind with no written form: <File>, <word>,
// <Unit>, and the other resource names. No path, handle, or address
// stands in them.
func ShowNamed(depth int, name string) string {
	if showCut(depth) {
		return "…"
	}
	return name
}

// ShowBuffer renders <Buffer, N bytes> with the byte length only.
func ShowBuffer(v *Buffer, depth int) string {
	if showCut(depth) {
		return "…"
	}
	n := 0
	if v != nil {
		n = len(BufferData(v))
	}
	return fmt.Sprintf("<Buffer, %d bytes>", n)
}

// ShowList renders [a, b] in element order.
func ShowList[T any](l *List[T], depth int, show func(T, int) string) string {
	if showCut(depth) {
		return "…"
	}
	if l == nil {
		return "[]"
	}
	var b strings.Builder
	b.WriteByte('[')
	for i, item := range l.Items {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(show(item, depth+1))
	}
	b.WriteByte(']')
	return b.String()
}

// ShowArray renders array[shape][items] in check.equal's shape form
// (space-separated extents, as Go prints the shape slice).
func ShowArray[T any](a *Array[T], depth int, show func(T, int) string) string {
	if showCut(depth) {
		return "…"
	}
	if a == nil {
		return "array[]"
	}
	shape := make([]string, len(a.Shape))
	for i, n := range a.Shape {
		shape[i] = strconv.FormatInt(n, 10)
	}
	var b strings.Builder
	b.WriteString("array[")
	b.WriteString(strings.Join(shape, " "))
	b.WriteString("][")
	for i, item := range a.Items {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(show(item, depth+1))
	}
	b.WriteByte(']')
	return b.String()
}

// ShowMap renders {k: v} in insertion order.
func ShowMap[K comparable, V any](m *Map[K, V], depth int, keyShow func(K, int) string, valShow func(V, int) string) string {
	if showCut(depth) {
		return "…"
	}
	if m == nil {
		return "{}"
	}
	var b strings.Builder
	b.WriteByte('{')
	for i, entry := range m.Rows() {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(keyShow(entry.Key, depth+1))
		b.WriteString(": ")
		b.WriteString(valShow(entry.Value, depth+1))
	}
	b.WriteByte('}')
	return b.String()
}

// ShowSet renders {a, b} in insertion order.
func ShowSet[T comparable](s *Set[T], depth int, show func(T, int) string) string {
	if showCut(depth) {
		return "…"
	}
	if s == nil {
		return "{}"
	}
	var b strings.Builder
	b.WriteByte('{')
	for i, item := range s.Rows() {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(show(item, depth+1))
	}
	b.WriteByte('}')
	return b.String()
}

// ShowOption renders Option.Some(x) or Option.None; the payload shows
// one depth deeper, as a choice payload does.
func ShowOption[T any](o Option[T], depth int, show func(T, int) string) string {
	if showCut(depth) {
		return "…"
	}
	if !o.Some {
		return "Option.None"
	}
	return "Option.Some(" + show(o.Value, depth+1) + ")"
}

// ShowJson renders a Json tree in check.equal's choice form. Each Json
// level costs two depths (the choice and its payload container),
// matching the interpreter's rendering.
func ShowJson(v *Json, depth int) string {
	if showCut(depth) {
		return "…"
	}
	if v == nil {
		return "Json.Null"
	}
	switch v.Kind {
	case 1:
		return "Json.Bool(" + ShowBool(v.Bool, depth+1) + ")"
	case 2:
		return "Json.Text(" + ShowString(v.Text, depth+1) + ")"
	case 3:
		return "Json.Number(" + ShowString(v.Text, depth+1) + ")"
	case 4:
		if showCut(depth + 1) {
			return "Json.List(…)"
		}
		return "Json.List(" + ShowList(v.List, depth+1, ShowJson) + ")"
	case 5:
		if showCut(depth + 1) {
			return "Json.Object(…)"
		}
		return "Json.Object(" + ShowMap(v.Object, depth+1, ShowString, ShowJson) + ")"
	default:
		return "Json.Null"
	}
}

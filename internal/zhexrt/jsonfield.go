package zhexrt

import (
	"fmt"
	"strings"
)

// The json.* field words (#397): each reads one member of a Json object by
// name. The interpreter shares the rules and messages here.

// What a field word wants, as its failure names it.
const (
	JsonWantText   = "a string"
	JsonWantInt    = "an integer in Int range"
	JsonWantBool   = "a boolean"
	JsonWantList   = "a list"
	JsonWantObject = "an object"
)

// jsonKinds names each Json.Kind; the value itself never reaches a message.
var jsonKinds = [...]string{"null", "a boolean", "a string", "a number", "a list", "an object"}

// JsonFieldProblem is a field word's failure as its reason detail and its
// message. root is the read value's Kind; member is the member's Kind, or
// -1 when the object has none.
func JsonFieldProblem(name string, root, member int, want string) (reason, message string) {
	switch {
	case root != 5:
		return "wrong-type", fmt.Sprintf("cannot read JSON field %q: the value is %s, not an object", name, jsonKinds[root])
	case member < 0:
		return "missing", fmt.Sprintf("missing JSON field %q", name)
	}
	return "wrong-type", fmt.Sprintf("JSON field %q is %s, not %s", name, jsonKinds[member], want)
}

// JsonIntLiteral reads a Json.Number literal as an Int by the typed
// decoder's rule: a JSON integer literal (no fraction, no exponent) that
// the Int holds. Nothing is rounded.
func JsonIntLiteral(literal string) (Int, bool) {
	if !jsonNumberLiteral(literal) || strings.ContainsAny(literal, ".eE") {
		return Int{}, false
	}
	return Parse(literal)
}

func (v *Json) member(name string) (*Json, bool) {
	if v.Kind != 5 {
		return nil, false
	}
	found := MapLookup(v.Object, name)
	return found.Value, found.Some
}

// JsonFieldOption is json.field.
func JsonFieldOption(v *Json, name string) Option[*Json] {
	if member, ok := v.member(name); ok {
		return Some(member)
	}
	return None[*Json]()
}

func jsonRead[T any](pos Pos, op, want string, v *Json, name string, read func(*Json) (T, bool)) Result[T] {
	kind := -1
	if member, ok := v.member(name); ok {
		if value, ok := read(member); ok {
			return Ok(value)
		}
		kind = member.Kind
	}
	reason, message := JsonFieldProblem(name, v.Kind, kind, want)
	return Result[T]{Err: &Error{Pos: pos, Code: "json-field", Operation: op, Message: message, Details: map[string]string{"field": name, "reason": reason}}}
}

// JsonText is json.text.
func JsonText(pos Pos, v *Json, name string) Result[string] {
	return jsonRead(pos, "json.text", JsonWantText, v, name, func(m *Json) (string, bool) { return m.Text, m.Kind == 2 })
}

// JsonInt is json.int.
func JsonInt(pos Pos, v *Json, name string) Result[Int] {
	return jsonRead(pos, "json.int", JsonWantInt, v, name, func(m *Json) (Int, bool) {
		if m.Kind != 3 {
			return Int{}, false
		}
		return JsonIntLiteral(m.Text)
	})
}

// JsonBool is json.bool.
func JsonBool(pos Pos, v *Json, name string) Result[bool] {
	return jsonRead(pos, "json.bool", JsonWantBool, v, name, func(m *Json) (bool, bool) { return m.Bool, m.Kind == 1 })
}

// JsonList is json.list: a new list over the member's own elements.
func JsonList(pos Pos, v *Json, name string) Result[*List[*Json]] {
	return jsonRead(pos, "json.list", JsonWantList, v, name, func(m *Json) (*List[*Json], bool) {
		if m.Kind != 4 {
			return nil, false
		}
		return &List[*Json]{Items: append([]*Json(nil), m.List.Items...)}, true
	})
}

// JsonObject is json.object: the member itself.
func JsonObject(pos Pos, v *Json, name string) Result[*Json] {
	return jsonRead(pos, "json.object", JsonWantObject, v, name, func(m *Json) (*Json, bool) { return m, m.Kind == 5 })
}

// JsonPathIndex reads one list place from a path part: 0, a nonzero decimal
// without leading zeros, or a negative one with '-'. Forms such as "01",
// "+1", " 1", and "-0" are not places.
func JsonPathIndex(part string) (int64, bool) {
	if part == "" {
		return 0, false
	}
	i, negative := 0, false
	if part[0] == '-' {
		negative, i = true, 1
	}
	if i >= len(part) {
		return 0, false
	}
	if part[i] == '0' {
		if i+1 != len(part) || negative {
			return 0, false
		}
		return 0, true
	}
	if part[i] < '1' || part[i] > '9' {
		return 0, false
	}
	var n int64
	for ; i < len(part); i++ {
		c := part[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		d := int64(c - '0')
		if n > (9223372036854775807-d)/10 {
			return 0, false
		}
		n = n*10 + d
	}
	if negative {
		n = -n
	}
	return n, true
}

// JsonAt is json.at: follow path parts through objects (field names) and
// lists (places, negative from the end), None when a part finds no value.
func JsonAt(v *Json, path *List[string]) Option[*Json] {
	cur := v
	for _, part := range path.Items {
		switch cur.Kind {
		case 5:
			found := MapLookup(cur.Object, part)
			if !found.Some {
				return None[*Json]()
			}
			cur = found.Value
		case 4:
			idx, ok := JsonPathIndex(part)
			if !ok {
				return None[*Json]()
			}
			n := int64(len(cur.List.Items))
			if idx < 0 {
				idx += n
			}
			if idx < 0 || idx >= n {
				return None[*Json]()
			}
			cur = cur.List.Items[idx]
		default:
			return None[*Json]()
		}
	}
	return Some(cur)
}

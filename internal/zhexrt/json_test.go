package zhexrt

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
)

// The runtime's json.parse reports its failures exactly as the interpreter's
// does: the surrogate message with the escape's own offset, and the map's
// element limit.
func TestJsonParseFailuresMatchTheInterpreter(t *testing.T) {
	pos := At("f.zhex", 1, 1)
	for _, raw := range []string{
		`{"a": "x\udc00y"}`,
		`{"a": "x\ud800y"}`,
		`{"a": "\ud800\u0041"}`,
	} {
		res := JsonParse(pos, raw)
		if res.Err == nil {
			t.Fatalf("%s parsed; want an unpaired surrogate failure", raw)
		}
		want := strconv.Itoa(strings.Index(raw, `\u`) + 1)
		if res.Err.Code != "json-syntax" || res.Err.Message != "unpaired UTF-16 surrogate at \"\"" || res.Err.Details["offset"] != want {
			t.Fatalf("%s: code %q, message %q, offset %q; want json-syntax, the interpreter's message, offset %s",
				raw, res.Err.Code, res.Err.Message, res.Err.Details["offset"], want)
		}
	}
	if res := JsonParse(pos, `"\ud83c\udf89"`); res.Err != nil || res.Value.Text != "\U0001F389" {
		t.Fatalf("a surrogate pair decodes to its code point: %v, %v", res.Value, res.Err)
	}

	object := func(keys int) string {
		var b strings.Builder
		b.WriteString("{")
		for i := 0; i < keys; i++ {
			if i > 0 {
				b.WriteString(",")
			}
			fmt.Fprintf(&b, `"k%d":%d`, i, i)
		}
		b.WriteString("}")
		return b.String()
	}
	if res := JsonParse(pos, object(MaxElements)); res.Err != nil || len(res.Value.Object.Entries) != MaxElements {
		t.Fatalf("a map at the element limit parses: %v", res.Err)
	}
	res := JsonParse(pos, object(MaxElements+1))
	if res.Err == nil || res.Err.Code != "json-range" || res.Err.Message != "map exceeds element limit at \"\"" || res.Err.Details["reason"] != "map-limit" {
		t.Fatalf("a map past the element limit fails json-range with reason map-limit: %v", res.Err)
	}
}

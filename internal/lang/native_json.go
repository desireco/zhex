package lang

import (
	"fmt"
	"strconv"
	"strings"
)

// Typed JSON in native programs (#287): one write and one read function per
// record type that needs one, over the codecs in zhexrt/jsontyped.go. A
// program without typed json.encode or json.decode gets none of it.

// jsonCodec is one record type's write or read function.
type jsonCodec struct {
	schema *jsonSchema
	decode bool
}

// useJSON notes what a typed json.encode or json.decode expression needs.
func (e *nativeEmitter) useJSON(x *expression) {
	if x.jsonSchema == nil || x.text != "json.encode" && x.text != "json.decode" {
		return
	}
	e.addCodec(x.jsonSchema, x.text == "json.decode")
	if x.partial {
		if e.jsonPartials == nil {
			e.jsonPartials = map[valueType]bool{}
		}
		e.jsonPartials[x.typ] = true
	}
}

// addCodec queues the record functions a schema reaches.
func (e *nativeEmitter) addCodec(s *jsonSchema, decode bool) {
	switch s.kind {
	case "record":
		key := jsonCodecKey(s.typ, decode)
		if e.seenCodec[key] {
			return
		}
		if e.seenCodec == nil {
			e.seenCodec = map[string]bool{}
		}
		e.seenCodec[key] = true
		e.codecs = append(e.codecs, jsonCodec{s, decode})
		for _, field := range s.fields {
			e.addCodec(field.schema, decode)
		}
	case "list", "set", "map", "option":
		e.addCodec(s.element, decode)
	}
}

func jsonCodecKey(typ valueType, decode bool) string {
	if decode {
		return "jsonRead:" + string(typ)
	}
	return "jsonWrite:" + string(typ)
}

func (e *nativeEmitter) codecName(typ valueType, decode bool) string {
	verb := "jsonWrite-"
	if decode {
		verb = "jsonRead-"
	}
	return e.packageName(jsonCodecKey(typ, decode), verb+string(typ))
}

// jsonCodecExpr is the Go expression that writes, or reads, a schema's type.
func (e *nativeEmitter) jsonCodecExpr(s *jsonSchema, decode bool) string {
	verb := "zhexrt.JsonWrite"
	if decode {
		verb = "zhexrt.JsonRead"
	}
	switch s.kind {
	case "int":
		return verb + "Int"
	case "bool":
		return verb + "Bool"
	case "string":
		return verb + "String"
	case "record":
		return e.codecName(s.typ, decode)
	}
	kind := strings.ToUpper(s.kind[:1]) + s.kind[1:]
	item := e.jsonCodecExpr(s.element, decode)
	// a failed kind names the collection's Zhex type
	if decode && (s.kind == "list" || s.kind == "map") {
		return fmt.Sprintf("%s%s(%s, %s)", verb, kind, strconv.Quote(string(s.typ)), item)
	}
	return fmt.Sprintf("%s%s(%s)", verb, kind, item)
}

// emitJSONCodecs writes the record functions the program asked for.
func (e *nativeEmitter) emitJSONCodecs() {
	for _, codec := range e.codecs {
		s := codec.schema
		record := e.byID[string(s.typ)]
		goType := e.goType(record.pos, s.typ)
		names := e.recordFieldNames(record)
		name := e.codecName(s.typ, codec.decode)
		e.line("")
		if !codec.decode {
			e.linef("// %s is json.encode of %s.", name, s.typ)
			e.linef("func %s(w *zhexrt.JsonWriter, v %s) {", name, goType)
			e.depth++
			e.line("w.Open()")
			for i, field := range s.fields {
				e.linef("zhexrt.JsonWriteMember(w, %q, v.%s, %s)", field.name, names[i], e.jsonCodecExpr(field.schema, false))
			}
			e.line("w.Close()")
			e.depth--
			e.line("}")
			continue
		}
		e.linef("// %s is json.decode into %s: omitted fields come from def.", name, s.typ)
		e.linef("func %s(d *zhexrt.JsonDecoder, n *zhexrt.JsonNode, def *%s) %s {", name, goType, goType)
		e.depth++
		quoted := []string{"d", "n", "def", strconv.Quote(string(s.typ))}
		for _, field := range s.fields {
			quoted = append(quoted, strconv.Quote(field.name))
		}
		e.linef("r := zhexrt.JsonReadRecord(%s)", strings.Join(quoted, ", "))
		e.line("if !r.Done {")
		e.depth++
		for i, field := range s.fields {
			e.linef("r.Value.%s = zhexrt.JsonMember(&r, %q, &r.Defaults.%s, %s)", names[i], field.name, names[i], e.jsonCodecExpr(field.schema, true))
		}
		e.depth--
		e.line("}")
		e.line("return r.Value")
		e.depth--
		e.line("}")
	}
}

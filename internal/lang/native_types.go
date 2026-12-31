package lang

import (
	"fmt"
	"strconv"
	"strings"
)

// ---------------------------------------------------------------- types

// goType maps a Zhex type to its Go representation. The checker is
// monomorphic, so the mapping is total on the compiled subset: Int is
// the interpreter's two-limb struct, collections are zhexrt generics
// over pointers (sharing semantics, GC-covered cycles), records and
// choices are the generated structs, and Results collapse to one runtime
// repr. Anything unsupported fences.
func (e *nativeEmitter) goType(pos position, t valueType) string {
	switch t {
	case intType:
		return "zhexrt.Int"
	case boolType:
		return "bool"
	case stringType:
		return "string"
	case bytesType:
		return "zhexrt.Bytes"
	case unitType, neverType:
		return "zhexrt.Unit"
	case bufferType:
		return "*zhexrt.Buffer"
	case fileType:
		return "*zhexrt.File"
	case lockType:
		return "*zhexrt.Lock"
	case netResponseType:
		return "*zhexrt.NetResponse"
	case netListenerType:
		return "*zhexrt.NetListener"
	case netRequestType:
		return "*zhexrt.NetRequest"
	case netResponseWriterType:
		return "*zhexrt.NetResponseWriter"
	case netStreamType:
		return "*zhexrt.NetStream"
	case procType:
		return "*zhexrt.Proc"
	case jsonType:
		return "*zhexrt.Json"
	case errorType:
		return "*zhexrt.Error"
	case dateType:
		return "zhexrt.Date"
	case timeType:
		return "zhexrt.Time"
	case durationType:
		return "zhexrt.Duration"
	case instantType:
		return "zhexrt.Instant"
	case timezoneType:
		return "zhexrt.TimeZone"
	case zonedType:
		return "zhexrt.ZonedDateTime"
	}
	if inner, ok := resultInner(t); ok {
		return "zhexrt.Result[" + e.goType(pos, inner) + "]"
	}
	if kind, inner, ok := collectionInner(t); ok {
		if kind == "List" {
			return "*zhexrt.List[" + e.goType(pos, inner) + "]"
		}
		return "*zhexrt.Array[" + e.goType(pos, inner) + "]"
	}
	if base, args, ok := typeApplication(t); ok {
		switch base {
		case "Option":
			return "zhexrt.Option[" + e.goType(pos, args[0]) + "]"
		case "Map":
			return "*zhexrt.Map[" + e.goType(pos, args[0]) + ", " + e.goType(pos, args[1]) + "]"
		case "Set":
			return "*zhexrt.Set[" + e.goType(pos, args[0]) + "]"
		}
	}
	if params, result, ok := functionTypeParts(t); ok {
		if anyResult(params) {
			nativeFence(pos, "fallible function values")
		}
		var ins []string
		for _, param := range params {
			ins = append(ins, e.goType(pos, param))
		}
		// a function value returning a Result carries the Result as its
		// Go return; try and catch unwrap it at the call sites
		return "func(" + strings.Join(ins, ", ") + ") " + e.goType(pos, result)
	}
	if isInlineRecordType(t) {
		return "*" + e.inlineStructName(t)
	}
	if record := e.byID[string(t)]; record != nil && !record.builtin {
		return "*" + e.packageName("t:"+record.id(), record.id())
	}
	nativeFence(pos, fmt.Sprintf("%s values", t))
	return ""
}

// anyResult reports whether any parameter type is a Result.
func anyResult(params []valueType) bool {
	for _, param := range params {
		if isResult(param) {
			return true
		}
	}
	return false
}

// inlineStructName names one canonical inline named record type's Go struct.
func (e *nativeEmitter) inlineStructName(t valueType) string {
	return e.packageName("inline:"+string(t), "inline "+string(t))
}

// inlineRecordFieldNames returns the Go field names for an inline record's
// canonical fields, deduplicated within the struct.
func (e *nativeEmitter) inlineRecordFieldNames(t valueType) []string {
	if got, ok := e.inlineFieldNames[string(t)]; ok {
		return got
	}
	fields, _ := inlineRecordFields(t)
	used := map[string]bool{}
	names := make([]string, len(fields))
	for i, field := range fields {
		name := goMangle(field.name)
		for n := 2; used[name]; n++ {
			name = fmt.Sprintf("%s_%d", goMangle(field.name), n)
		}
		used[name] = true
		names[i] = name
	}
	if e.inlineFieldNames == nil {
		e.inlineFieldNames = map[string][]string{}
	}
	e.inlineFieldNames[string(t)] = names
	return names
}

// emitInlineRecords writes one Go struct per reachable canonical inline named
// record type, deduplicated across words and modules.
func (e *nativeEmitter) emitInlineRecords() {
	for _, t := range e.inlineOrder {
		fields, _ := inlineRecordFields(t)
		name := e.inlineStructName(t)
		e.linef("// inline %s", t)
		e.linef("type %s struct {", name)
		e.depth++
		names := e.inlineRecordFieldNames(t)
		for i, field := range fields {
			e.linef("%s %s", names[i], e.goType(field.pos, field.typ))
		}
		e.depth--
		e.line("}")
		e.line("")
	}
}

// recordFieldNames returns the Go field names for a record's fields, in
// declaration order, deduplicated within the record. Choices flatten
// every variant's payload onto one struct, prefixed by variant name so
// spellings never collide.
func (e *nativeEmitter) recordFieldNames(r *recordType) []string {
	if got, ok := e.recordFields[r.id()]; ok {
		return got
	}
	var fields []parameter
	if r.choice {
		for _, variant := range r.variants {
			for _, field := range variant.fields {
				fields = append(fields, parameter{name: variant.name + "-" + field.name, typ: field.typ})
			}
		}
	} else {
		fields = r.fields
	}
	used := map[string]bool{}
	var names []string
	for _, field := range fields {
		name := goMangle(field.name)
		for i := 2; used[name]; i++ {
			name = fmt.Sprintf("%s_%d", goMangle(field.name), i)
		}
		used[name] = true
		names = append(names, name)
	}
	e.recordFields[r.id()] = names
	return names
}

// emitRecords writes one Go struct per reachable record and choice:
// field-for-field for records, a tag plus prefixed payload fields for
// choices.
func (e *nativeEmitter) emitRecords() {
	for _, r := range e.records {
		name := e.packageName("t:"+r.id(), r.id())
		if r.choice {
			e.linef("// %s: tag values %s", r.id(), e.variantIndexComment(r))
			e.linef("type %s struct {", name)
			e.depth++
			e.line("tag int")
			for i, variant := range r.variants {
				for j, field := range variant.fields {
					e.linef("%s %s", e.recordFieldNames(r)[e.variantFieldBase(r, i)+j], e.goType(field.pos, field.typ))
				}
			}
			e.depth--
			e.line("}")
			e.line("")
			continue
		}
		e.linef("type %s struct {", name)
		e.depth++
		names := e.recordFieldNames(r)
		for i, field := range r.fields {
			e.linef("%s %s", names[i], e.goType(field.pos, field.typ))
		}
		e.depth--
		e.line("}")
		e.line("")
	}
}

func (e *nativeEmitter) variantIndexComment(r *recordType) string {
	var parts []string
	for i, variant := range r.variants {
		parts = append(parts, fmt.Sprintf("%d=%s", i, variant.name))
	}
	return strings.Join(parts, ", ")
}

// variantFieldBase is the first payload field index of a variant on the
// flattened choice struct.
func (e *nativeEmitter) variantFieldBase(r *recordType, variant int) int {
	base := 0
	for i := 0; i < variant; i++ {
		base += len(r.variants[i].fields)
	}
	return base
}

// mapKeyType returns the Map's key type string, or "" when not a map.
func (e *nativeEmitter) mapKeyType(t valueType) string {
	if base, args, ok := typeApplication(t); ok && base == "Map" && len(args) == 2 {
		return string(args[0])
	}
	return ""
}

// indexRead emits m[k] (an Option), and the plain or checked list/array
// indexed read.
// equalityExpr compares two Go values of an equality-capable type. left and
// right are read more than once for a record, so they must be plain names or
// field paths there.
func (e *nativeEmitter) equalityExpr(pos position, left, right string, typ valueType) string {
	if inner, ok := optionInner(typ); ok {
		goInner := e.goType(pos, inner)
		return "zhexrt.OptionEqual(" + left + ", " + right + ", func(a, b " + goInner + ") bool { return " + e.equalityExpr(pos, "a", "b", inner) + " })"
	}
	if fields, ok := inlineRecordFields(typ); ok {
		names := e.inlineRecordFieldNames(typ)
		parts := make([]string, len(fields))
		for i, field := range fields {
			parts[i] = e.equalityExpr(pos, left+"."+names[i], right+"."+names[i], field.typ)
			if isInlineRecordType(field.typ) {
				parts[i] = "(" + parts[i] + ")"
			}
		}
		return strings.Join(parts, " && ")
	}
	if typ == jsonType {
		return "zhexrt.JsonEqual(" + left + ", " + right + ")"
	}
	if kind, inner, ok := collectionInner(typ); ok && (kind == "List" || kind == "Array") {
		word := "zhexrt.ListEqual"
		if kind == "Array" {
			word = "zhexrt.ArrayEqual"
		}
		return word + "(" + left + ", " + right + ", " + e.equalityCallback(pos, inner) + ")"
	}
	if _, ok := setTypes(typ); ok {
		// Set elements are Int, String, or Bool: == compares them directly.
		return "zhexrt.SetEqual(" + left + ", " + right + ")"
	}
	if _, val, ok := mapTypes(typ); ok {
		return "zhexrt.MapEqual(" + left + ", " + right + ", " + e.equalityCallback(pos, val) + ")"
	}
	if rec := e.byID[string(typ)]; rec != nil && !rec.builtin {
		names := e.recordFieldNames(rec)
		if rec.choice {
			var cases []string
			for i := range rec.variants {
				base := e.variantFieldBase(rec, i)
				var parts []string
				for j, field := range rec.variants[i].fields {
					parts = append(parts, e.equalityExpr(pos, "a."+names[base+j], "b."+names[base+j], field.typ))
				}
				body := "return true"
				if len(parts) > 0 {
					body = "return " + strings.Join(parts, " && ")
				}
				cases = append(cases, fmt.Sprintf("case %d: %s", i, body))
			}
			goType := e.goType(pos, typ)
			return "func(a, b " + goType + ") bool { if a.tag != b.tag { return false }; switch a.tag { " +
				strings.Join(cases, "; ") + " }; return true }(" + left + ", " + right + ")"
		}
		var parts []string
		for i, field := range rec.fields {
			parts = append(parts, e.equalityExpr(pos, left+"."+names[i], right+"."+names[i], field.typ))
		}
		if len(parts) == 0 {
			return "true"
		}
		return strings.Join(parts, " && ")
	}
	if typ == bytesType {
		return "zhexrt.BytesEqual(" + left + ", " + right + ")"
	}
	return left + " == " + right
}

// equalityCallback is the equal function one structural comparison hands to
// a zhexrt collection helper.
func (e *nativeEmitter) equalityCallback(pos position, typ valueType) string {
	return "func(a, b " + e.goType(pos, typ) + ") bool { return " + e.equalityExpr(pos, "a", "b", typ) + " }"
}

// structuralEquality reports whether == on typ compiles through the
// generated comparison: Json, collections, maps, sets, named records and
// choices, inline records, and Options.
func (e *nativeEmitter) structuralEquality(typ valueType) bool {
	switch typ {
	case intType, boolType, stringType, bytesType:
		return false
	case jsonType:
		return true
	}
	if isInlineRecordType(typ) {
		return true
	}
	if _, ok := optionInner(typ); ok {
		return true
	}
	if kind, _, ok := collectionInner(typ); ok && (kind == "List" || kind == "Array") {
		return true
	}
	if _, ok := setTypes(typ); ok {
		return true
	}
	if _, _, ok := mapTypes(typ); ok {
		return true
	}
	if rec := e.byID[string(typ)]; rec != nil && !rec.builtin {
		return true
	}
	return false
}

// inlinePrintExpr builds the Go string expression for printing an inline named
// record in canonical order.
func (e *nativeEmitter) inlinePrintExpr(base string, typ valueType) string {
	fields, _ := inlineRecordFields(typ)
	names := e.inlineRecordFieldNames(typ)
	parts := make([]string, len(fields))
	for i, field := range fields {
		access := base + "." + names[i]
		parts[i] = strconv.Quote(field.name+": ") + " + " + e.inlineFieldPrintExpr(access, field.typ)
	}
	return `"(" + ` + strings.Join(parts, ` + ", " + `) + ` + ")"`
}

func (e *nativeEmitter) inlineFieldPrintExpr(access string, typ valueType) string {
	if isInlineRecordType(typ) {
		return e.inlinePrintExpr(access, typ)
	}
	switch typ {
	case intType:
		return "zhexrt.Str(" + access + ")"
	case boolType:
		return "zhexrt.BoolString(" + access + ")"
	case stringType:
		return "zhexrt.Quote(" + access + ")"
	case bytesType:
		return "zhexrt.BytesSummary(" + access + ")"
	}
	if elem, ok := setTypes(typ); ok {
		show := map[valueType]string{intType: "zhexrt.SetStringInt", stringType: "zhexrt.SetStringString", boolType: "zhexrt.SetStringBool"}[elem]
		if show != "" {
			return show + "(" + access + ")"
		}
	}
	return access
}

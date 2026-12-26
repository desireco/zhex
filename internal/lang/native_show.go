package lang

import (
	"fmt"
	"strconv"
	"strings"
)

// value.show in native programs (#530): one generated show function
// per record, choice, and inline record type a value.show call
// reaches, over the generic render helpers in zhexrt/show.go — the
// json codec shape (native_json.go), so the form matches the
// interpreter's check.equal rendering byte for byte.

// useShow notes what a value.show expression needs: the show function
// of its argument type, when that type is a record, choice, or inline
// record.
func (e *nativeEmitter) useShow(x *expression) {
	if x.text != "value.show" || len(x.args) == 0 {
		return
	}
	e.queueShowType(x.args[0].typ)
}

// queueShowType queues the named show functions typ reaches.
func (e *nativeEmitter) queueShowType(t valueType) {
	if fields, ok := inlineRecordFields(t); ok {
		e.queueShowNamed(t)
		for _, field := range fields {
			e.queueShowType(field.typ)
		}
		return
	}
	if _, inner, ok := collectionInner(t); ok {
		e.queueShowType(inner)
		return
	}
	if key, val, ok := mapTypes(t); ok {
		e.queueShowType(key)
		e.queueShowType(val)
		return
	}
	if elem, ok := setTypes(t); ok {
		e.queueShowType(elem)
		return
	}
	if inner, ok := optionInner(t); ok {
		e.queueShowType(inner)
		return
	}
	base, args, applied := typeApplication(t)
	lookup := string(t)
	if applied {
		lookup = base
	}
	rec := e.allRecords[lookup]
	if rec == nil || rec.builtin {
		return
	}
	e.queueShowNamed(t)
	if rec.choice {
		for _, variant := range rec.variants {
			for _, field := range variant.fields {
				ft := field.typ
				if rec.typeParam != "" && len(args) == 1 {
					ft = substituteType(ft, rec.typeParam, args[0])
				}
				e.queueShowType(ft)
			}
		}
		return
	}
	for _, field := range rec.fields {
		e.queueShowType(field.typ)
	}
}

func (e *nativeEmitter) queueShowNamed(t valueType) {
	if e.seenShow == nil {
		e.seenShow = map[string]bool{}
	}
	if e.seenShow[string(t)] {
		return
	}
	e.seenShow[string(t)] = true
	e.shows = append(e.shows, t)
}

// showFuncName names (and queues) the generated show function of t.
func (e *nativeEmitter) showFuncName(t valueType) string {
	e.queueShowNamed(t)
	return e.packageName("show:"+string(t), "show-"+string(t))
}

// showRecordFor finds the record behind a nominal type string.
func (e *nativeEmitter) showRecordFor(t valueType) *recordType {
	if rec := e.byID[string(t)]; rec != nil {
		return rec
	}
	if base, _, ok := typeApplication(t); ok {
		return e.byID[base]
	}
	return nil
}

// showClosure is the func(T, int) string that shows one element at the
// given Go type and Zhex type.
func (e *nativeEmitter) showClosure(pos position, t valueType) string {
	return fmt.Sprintf("func(v %s, depth int) string { return %s }",
		e.goType(pos, t), e.showExpr(pos, "v", t, "depth"))
}

// showExpr builds the Go expression rendering access (of type typ) at
// the given depth expression.
func (e *nativeEmitter) showExpr(pos position, access string, typ valueType, depth string) string {
	switch typ {
	case intType:
		return fmt.Sprintf("zhexrt.ShowInt(%s, %s)", access, depth)
	case boolType:
		return fmt.Sprintf("zhexrt.ShowBool(%s, %s)", access, depth)
	case stringType:
		return fmt.Sprintf("zhexrt.ShowString(%s, %s)", access, depth)
	case bytesType:
		return fmt.Sprintf("zhexrt.ShowBytes(%s, %s)", access, depth)
	case durationType:
		return fmt.Sprintf("zhexrt.ShowDuration(%s, %s)", access, depth)
	case dateType:
		return fmt.Sprintf("zhexrt.ShowDate(%s, %s)", access, depth)
	case timeType:
		return fmt.Sprintf("zhexrt.ShowTime(%s, %s)", access, depth)
	case instantType:
		return fmt.Sprintf("zhexrt.ShowInstant(%s, %s)", access, depth)
	case timezoneType:
		return fmt.Sprintf("zhexrt.ShowTimeZone(%s, %s)", access, depth)
	case zonedType:
		return fmt.Sprintf("zhexrt.ShowZoned(%s, %s)", access, depth)
	case bufferType:
		return fmt.Sprintf("zhexrt.ShowBuffer(%s, %s)", access, depth)
	case fileType:
		return fmt.Sprintf("zhexrt.ShowNamed(%s, \"<File>\")", depth)
	case lockType:
		return fmt.Sprintf("zhexrt.ShowNamed(%s, \"<Lock>\")", depth)
	case procType:
		return fmt.Sprintf("zhexrt.ShowNamed(%s, \"<Proc>\")", depth)
	case netResponseType:
		return fmt.Sprintf("zhexrt.ShowNamed(%s, \"<NetResponse>\")", depth)
	case netStreamType:
		return fmt.Sprintf("zhexrt.ShowNamed(%s, \"<NetStream>\")", depth)
	case netListenerType:
		return fmt.Sprintf("zhexrt.ShowNamed(%s, \"<NetListener>\")", depth)
	case netRequestType:
		return fmt.Sprintf("zhexrt.ShowNamed(%s, \"<NetRequest>\")", depth)
	case netResponseWriterType:
		return fmt.Sprintf("zhexrt.ShowNamed(%s, \"<NetResponseWriter>\")", depth)
	case errorType:
		return fmt.Sprintf("zhexrt.ShowNamed(%s, \"<Error>\")", depth)
	case unitType, neverType:
		return fmt.Sprintf("zhexrt.ShowNamed(%s, \"<Unit>\")", depth)
	case jsonType:
		return fmt.Sprintf("zhexrt.ShowJson(%s, %s)", access, depth)
	}
	if isInlineRecordType(typ) {
		return fmt.Sprintf("%s(%s, %s)", e.showFuncName(typ), access, depth)
	}
	if inner, ok := optionInner(typ); ok {
		return fmt.Sprintf("zhexrt.ShowOption(%s, %s, %s)", access, depth, e.showClosure(pos, inner))
	}
	if kind, inner, ok := collectionInner(typ); ok {
		if kind == "List" {
			return fmt.Sprintf("zhexrt.ShowList(%s, %s, %s)", access, depth, e.showClosure(pos, inner))
		}
		return fmt.Sprintf("zhexrt.ShowArray(%s, %s, %s)", access, depth, e.showClosure(pos, inner))
	}
	if key, val, ok := mapTypes(typ); ok {
		return fmt.Sprintf("zhexrt.ShowMap(%s, %s, %s, %s)", access, depth, e.showClosure(pos, key), e.showClosure(pos, val))
	}
	if elem, ok := setTypes(typ); ok {
		return fmt.Sprintf("zhexrt.ShowSet(%s, %s, %s)", access, depth, e.showClosure(pos, elem))
	}
	if _, _, ok := functionTypeParts(typ); ok {
		return fmt.Sprintf("zhexrt.ShowNamed(%s, \"<word>\")", depth)
	}
	if rec := e.showRecordFor(typ); rec != nil && !rec.builtin {
		return fmt.Sprintf("%s(%s, %s)", e.showFuncName(typ), access, depth)
	}
	nativeFence(pos, "value.show of "+string(typ))
	return ""
}

// emitShowFuncs writes the generated show functions the program
// asked for, in queue order; a function queued while another is
// written is picked up by the same loop.
func (e *nativeEmitter) emitShowFuncs() {
	for i := 0; i < len(e.shows); i++ {
		e.emitShowFunc(e.shows[i])
	}
}

func (e *nativeEmitter) emitShowFunc(t valueType) {
	name := e.showFuncName(t)
	e.line("")
	if fields, ok := inlineRecordFields(t); ok {
		e.linef("// %s is value.show of %s.", name, t)
		e.linef("func %s(v %s, depth int) string {", name, e.goType(position{}, t))
		e.depth++
		e.showGuard()
		names := e.inlineRecordFieldNames(t)
		parts := make([]string, len(fields))
		for i, field := range fields {
			parts[i] = strconv.Quote(field.name+": ") + " + " + e.showExpr(field.pos, "v."+names[i], field.typ, "depth+1")
		}
		e.linef("return \"(\" + %s + \")\"", strings.Join(parts, ` + ", " + `))
		e.depth--
		e.line("}")
		return
	}
	rec := e.showRecordFor(t)
	if rec == nil {
		nativeFence(position{}, "value.show of "+string(t))
	}
	_, typeArgs, applied := typeApplication(t)
	_ = applied
	e.linef("// %s is value.show of %s.", name, t)
	e.linef("func %s(v %s, depth int) string {", name, e.goType(rec.pos, t))
	e.depth++
	e.showGuard()
	if !rec.choice {
		if len(rec.fields) == 0 {
			e.linef("return %s", strconv.Quote(rec.name+"()"))
			e.depth--
			e.line("}")
			return
		}
		names := e.recordFieldNames(rec)
		parts := make([]string, len(rec.fields))
		for i, field := range rec.fields {
			parts[i] = strconv.Quote(field.name+": ") + " + " + e.showExpr(field.pos, "v."+names[i], field.typ, "depth+1")
		}
		e.linef("return %s + %s + \")\"", strconv.Quote(rec.name+"("), strings.Join(parts, ` + ", " + `))
		e.depth--
		e.line("}")
		return
	}
	e.line("switch v.tag {")
	for vi, variant := range rec.variants {
		e.linef("case %d:", vi)
		e.depth++
		display := rec.sourceName() + "." + variant.name
		if len(variant.fields) == 0 {
			e.linef("return %s", strconv.Quote(display))
		} else {
			parts := make([]string, len(variant.fields))
			for j, field := range variant.fields {
				ft := field.typ
				if rec.typeParam != "" && len(typeArgs) == 1 {
					ft = substituteType(ft, rec.typeParam, typeArgs[0])
				}
				goName := e.recordFieldNames(rec)[e.variantFieldBase(rec, vi)+j]
				parts[j] = e.showExpr(field.pos, "v."+goName, ft, "depth+1")
			}
			e.linef("return %s + %s + \")\"", strconv.Quote(display+"("), strings.Join(parts, ` + ", " + `))
		}
		e.depth--
	}
	e.line("}")
	e.linef("return %s", strconv.Quote("…"))
	e.depth--
	e.line("}")
}

// showGuard writes the depth-limit head every generated show
// function opens with.
func (e *nativeEmitter) showGuard() {
	e.line("if depth >= zhexrt.ShowMaxDepth {")
	e.depth++
	e.linef("return %s", strconv.Quote("…"))
	e.depth--
	e.line("}")
}

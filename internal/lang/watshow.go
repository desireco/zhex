package lang

import (
	"fmt"
	"strings"
)

// value.show in compiled WebAssembly (#530): one generated helper per
// type a value.show call reaches, $zf_show_<type>, taking the value
// (in its watLocalType storage form) and a depth, and answering its
// check.equal form as a string. Helpers call each other by name, so
// no callback funcrefs are needed; Json alone recurses through the
// prelude walker ($zhex_show_json, watprelude_show.go), and Unit
// shows inline because it has no stack value. The depth limit is
// showMaxDepth, the interpreter's shared constant.

const watShowJson = "$zhex_show_json"

func watShowName(t valueType) string {
	return "$zf_show_" + watTypeKey(string(t))
}

func watShowConcat(parts ...string) string {
	expr := parts[0]
	for _, part := range parts[1:] {
		expr = "(call " + watStrConcat + " " + expr + " " + part + ")"
	}
	return expr
}

func watShowDepthPlus(depth string, by int) string {
	return fmt.Sprintf("(i32.add %s (i32.const %d))", depth, by)
}

// watShowCallExpr is the folded expression showing access (a pure
// access expression of type t) at depth.
func (e *watEmitter) watShowCallExpr(t valueType, access, depth string) string {
	if t == unitType {
		return fmt.Sprintf("(if (result (ref %s)) (i32.ge_s %s (i32.const %d)) (then %s) (else %s))",
			watTypeString, depth, showMaxDepth, watStringExpr("…"), watStringExpr("<Unit>"))
	}
	if t == jsonType {
		return "(call " + watShowJson + " " + access + " " + depth + ")"
	}
	return "(call " + watShowName(t) + " " + access + " " + depth + ")"
}

// watShowCast casts an eqref access to t's concrete ref type when it
// has one (the read shape of a ref-specialized collection element).
func (e *watEmitter) watShowCast(t valueType, access string) string {
	if target := e.refTarget(t); target != "" {
		return "(ref.cast " + target + " " + access + ")"
	}
	return access
}

// markShowType queues the show helper of t and every type it reaches.
func (e *watEmitter) markShowType(t valueType, pos position) {
	if t == unitType || t == jsonType || t == neverType {
		return
	}
	if e.showTypes == nil {
		e.showTypes = map[string]valueType{}
		e.showPos = map[string]position{}
	}
	if _, seen := e.showTypes[string(t)]; seen {
		return
	}
	e.showTypes[string(t)] = t
	e.showOrder = append(e.showOrder, t)
	e.showPos[string(t)] = pos
	if fields, ok := inlineRecordFields(t); ok {
		for _, field := range fields {
			e.markShowType(field.typ, field.pos)
		}
		return
	}
	if _, inner, ok := collectionInner(t); ok {
		e.markShowType(inner, pos)
		return
	}
	if elem, ok := setTypes(t); ok {
		e.markShowType(elem, pos)
		return
	}
	if key, val, ok := mapTypes(t); ok {
		e.markShowType(key, pos)
		e.markShowType(val, pos)
		return
	}
	if inner, ok := optionInner(t); ok {
		e.markShowType(inner, pos)
		return
	}
	if _, _, ok := functionTypeParts(t); ok {
		return
	}
	base, _, applied := typeApplication(t)
	lookup := string(t)
	if applied {
		lookup = base
	}
	if rec := e.byID[lookup]; rec != nil && !rec.builtin {
		if rec.choice {
			for _, variant := range rec.variants {
				for _, field := range variant.fields {
					e.markShowType(field.typ, field.pos)
				}
			}
			return
		}
		for _, field := range rec.fields {
			e.markShowType(field.typ, field.pos)
		}
	}
}

// emitShowHelpers writes every queued show helper.
func (e *watEmitter) emitShowHelpers(out *strings.Builder) {
	for _, t := range e.showOrder {
		e.emitShowHelper(out, t)
	}
}

func (e *watEmitter) emitShowHelper(out *strings.Builder, t valueType) {
	pos := e.showPos[string(t)]
	e.pos = pos
	name := watShowName(t)
	guard := fmt.Sprintf("(if (i32.ge_s (local.get $depth) (i32.const %d)) (then (return %s)))\n", showMaxDepth, watStringExpr("…"))
	write := func(format string, args ...any) { fmt.Fprintf(out, format, args...) }
	switch t {
	case intType:
		write("(func %s (param $v i64) (param $depth i32) (result (ref %s))\n  %s  (call %s (local.get $v)))\n",
			name, watTypeString, guard, watIntToString)
		return
	case boolType:
		write("(func %s (param $v i32) (param $depth i32) (result (ref %s))\n  %s  (if (result (ref %s)) (local.get $v) (then %s) (else %s)))\n",
			name, watTypeString, guard, watTypeString, watStringExpr("true"), watStringExpr("false"))
		return
	case stringType:
		write("(func %s (param $v %s) (param $depth i32) (result (ref %s))\n  %s  (call $zhex_quote (ref.as_non_null (local.get $v))))\n",
			name, e.watLocalType(t), watTypeString, guard)
		return
	case bytesType:
		write("(func %s (param $v %s) (param $depth i32) (result (ref %s))\n  %s  (call %s (ref.as_non_null (local.get $v))))\n",
			name, e.watLocalType(t), watTypeString, guard, watBytesSummary)
		return
	case durationType:
		write("(func %s (param $v i64) (param $depth i32) (result (ref %s))\n  %s  (call %s (local.get $v)))\n",
			name, watTypeString, guard, watDurationToString)
		return
	case dateType, timeType, instantType, timezoneType, zonedType:
		// The temporal kinds fence in this build, as their to-string
		// words do; a value.show of one fences the same way.
		watFence(pos, "value.show of "+string(t))
		return
	case bufferType:
		body := watShowConcat(watStringExpr("<Buffer, "),
			"(call "+watIntToString+" (call "+watBufferByteLength+" (ref.as_non_null (local.get $v))))",
			watStringExpr(" bytes>"))
		write("(func %s (param $v %s) (param $depth i32) (result (ref %s))\n  %s  %s)\n",
			name, e.watLocalType(t), watTypeString, guard, body)
		return
	case fileType, lockType, procType, netResponseType, netStreamType, netListenerType, netRequestType, netResponseWriterType, errorType:
		write("(func %s (param $v %s) (param $depth i32) (result (ref %s))\n  %s  %s)\n",
			name, e.watLocalType(t), watTypeString, guard, watStringExpr(showOpaqueName(t)))
		return
	}
	if _, _, ok := functionTypeParts(t); ok {
		write("(func %s (param $v %s) (param $depth i32) (result (ref %s))\n  %s  %s)\n",
			name, e.watLocalType(t), watTypeString, guard, watStringExpr("<word>"))
		return
	}
	if fields, ok := inlineRecordFields(t); ok {
		write("(func %s (param $v %s) (param $depth i32) (result (ref %s))\n  %s  %s)\n",
			name, e.watLocalType(t), watTypeString, guard, e.watShowInlineBody(t, fields))
		return
	}
	if _, inner, ok := collectionInner(t); ok {
		e.emitShowCollectionHelper(out, t, inner, pos)
		return
	}
	if elem, ok := setTypes(t); ok {
		e.emitShowSetHelper(out, t, elem, pos)
		return
	}
	if key, val, ok := mapTypes(t); ok {
		e.emitShowMapHelper(out, t, key, val, pos)
		return
	}
	if inner, ok := optionInner(t); ok {
		e.emitShowOptionHelper(out, t, inner, pos)
		return
	}
	base, typeArgs, applied := typeApplication(t)
	lookup := string(t)
	if applied {
		lookup = base
	}
	rec := e.byID[lookup]
	if rec == nil || rec.builtin {
		watFence(pos, "value.show of "+string(t))
	}
	if rec.choice {
		e.emitShowChoiceHelper(out, t, rec, typeArgs, pos)
		return
	}
	e.emitShowRecordHelper(out, t, rec, pos)
}

// showOpaqueName is the <...> name of an opaque kind, shared with the
// interpreter's rule.
func showOpaqueName(t valueType) string {
	switch t {
	case fileType:
		return "<File>"
	case lockType:
		return "<Lock>"
	case procType:
		return "<Proc>"
	case netResponseType:
		return "<NetResponse>"
	case netStreamType:
		return "<NetStream>"
	case netListenerType:
		return "<NetListener>"
	case netRequestType:
		return "<NetRequest>"
	case netResponseWriterType:
		return "<NetResponseWriter>"
	case errorType:
		return "<Error>"
	}
	return "<" + string(t) + ">"
}

func (e *watEmitter) watShowInlineBody(t valueType, fields []parameter) string {
	parts := []string{watStringExpr("(")}
	for i, field := range fields {
		if i > 0 {
			parts = append(parts, watStringExpr(", "))
		}
		parts = append(parts, watStringExpr(field.name+": "))
		access := fmt.Sprintf("(struct.get %s $f%d (ref.as_non_null (local.get $v)))", watInlineName(t), i)
		parts = append(parts, e.watShowCallExpr(field.typ, access, watShowDepthPlus("(local.get $depth)", 1)))
	}
	parts = append(parts, watStringExpr(")"))
	return watShowConcat(parts...)
}

func (e *watEmitter) emitShowRecordHelper(out *strings.Builder, t valueType, rec *recordType, pos position) {
	name := watShowName(t)
	guard := fmt.Sprintf("(if (i32.ge_s (local.get $depth) (i32.const %d)) (then (return %s)))\n", showMaxDepth, watStringExpr("…"))
	parts := []string{watStringExpr(rec.name + "(")}
	for i, field := range rec.fields {
		if i > 0 {
			parts = append(parts, watStringExpr(", "))
		}
		parts = append(parts, watStringExpr(field.name+": "))
		access := fmt.Sprintf("(struct.get %s $f%d (ref.as_non_null (local.get $v)))", watRecordName(rec), i)
		parts = append(parts, e.watShowCallExpr(field.typ, access, watShowDepthPlus("(local.get $depth)", 1)))
	}
	parts = append(parts, watStringExpr(")"))
	fmt.Fprintf(out, "(func %s (param $v %s) (param $depth i32) (result (ref %s))\n  %s  %s)\n",
		name, e.watLocalType(t), watTypeString, guard, watShowConcat(parts...))
}

func (e *watEmitter) emitShowChoiceHelper(out *strings.Builder, t valueType, rec *recordType, typeArgs []valueType, pos position) {
	name := watShowName(t)
	guard := fmt.Sprintf("(if (i32.ge_s (local.get $depth) (i32.const %d)) (then (return %s)))\n", showMaxDepth, watStringExpr("…"))
	var body func(i int) string
	body = func(i int) string {
		variant := rec.variants[i]
		display := rec.sourceName() + "." + variant.name
		var expr string
		if len(variant.fields) == 0 {
			expr = watStringExpr(display)
		} else {
			parts := []string{watStringExpr(display + "(")}
			for j, field := range variant.fields {
				if j > 0 {
					parts = append(parts, watStringExpr(", "))
				}
				ft := field.typ
				if rec.typeParam != "" && len(typeArgs) == 1 {
					ft = substituteType(ft, rec.typeParam, typeArgs[0])
				}
				access := fmt.Sprintf("(struct.get %s $f%d (ref.cast (ref %s) (local.get $v)))", watVariantName(rec, i), j, watVariantName(rec, i))
				parts = append(parts, e.watShowCallExpr(ft, access, watShowDepthPlus("(local.get $depth)", 1)))
			}
			parts = append(parts, watStringExpr(")"))
			expr = watShowConcat(parts...)
		}
		if i == len(rec.variants)-1 {
			return expr
		}
		return fmt.Sprintf("(if (result (ref %s)) (ref.test (ref %s) (local.get $v)) (then %s) (else %s))",
			watTypeString, watVariantName(rec, i), expr, body(i+1))
	}
	fmt.Fprintf(out, "(func %s (param $v %s) (param $depth i32) (result (ref %s))\n  %s  %s)\n",
		name, e.watLocalType(t), watTypeString, guard, body(0))
}

// emitShowCollectionHelper writes the List<T> or Array<T> helper: an
// imperative loop over the items array, collecting pieces into $zjson_sb
// and joining once at the end (linear time, never quadratic concat).
func (e *watEmitter) emitShowCollectionHelper(out *strings.Builder, t valueType, inner valueType, pos position) {
	kind, _, _ := collectionInner(t)
	spec := watSpecOf(inner)
	arrType := watArrType(spec)
	elem := func() string {
		access := fmt.Sprintf("(array.get %s (local.get $items) (local.get $i))", arrType)
		if spec == watSpecRef {
			access = e.watShowCast(inner, access)
		}
		return e.watShowCallExpr(inner, access, watShowDepthPlus("(local.get $depth)", 1))
	}
	sep := watStringExpr(", ")
	var b strings.Builder
	fmt.Fprintf(&b, "(func %s (param $v %s) (param $depth i32) (result (ref %s))\n", watShowName(t), e.watLocalType(t), watTypeString)
	fmt.Fprintf(&b, "  (local $acc (ref null $zhex_refvec)) (local $items (ref null %s)) (local $n i32) (local $i i32)\n", arrType)
	if kind == "Array" {
		fmt.Fprintf(&b, "  (local $shape (ref null %s)) (local $ns i32)\n", watTypeArrI64)
	}
	fmt.Fprintf(&b, "  (if (i32.ge_s (local.get $depth) (i32.const %d)) (then (return %s)))\n", showMaxDepth, watStringExpr("…"))
	if kind == "List" {
		fmt.Fprintf(&b, "  (local.set $items (struct.get %s $items (ref.as_non_null (local.get $v))))\n", watListType(spec))
		fmt.Fprintf(&b, "  (local.set $n (struct.get %s $len (ref.as_non_null (local.get $v))))\n", watListType(spec))
		fmt.Fprintf(&b, "  (local.set $acc (call $zjson_sb %s))\n", watStringExpr("["))
	} else {
		fmt.Fprintf(&b, "  (local.set $shape (struct.get %s $shape (ref.as_non_null (local.get $v))))\n", watArrayType(spec))
		fmt.Fprintf(&b, "  (local.set $items (struct.get %s $items (ref.as_non_null (local.get $v))))\n", watArrayType(spec))
		fmt.Fprintf(&b, "  (local.set $ns (array.len (local.get $shape)))\n")
		fmt.Fprintf(&b, "  (local.set $n (array.len (local.get $items)))\n")
		fmt.Fprintf(&b, "  (local.set $acc (call $zjson_sb %s))\n", watStringExpr("array["))
		fmt.Fprintf(&b, "  (local.set $i (i32.const 0))\n")
		fmt.Fprintf(&b, "  (block $shapedone (loop $shapeloop (br_if $shapedone (i32.ge_u (local.get $i) (local.get $ns))) (if (i32.gt_u (local.get $i) (i32.const 0)) (then (local.set $acc (call $zjson_sb_add (ref.as_non_null (local.get $acc)) %s)))) (local.set $acc (call $zjson_sb_add (ref.as_non_null (local.get $acc)) (call %s (array.get %s (local.get $shape) (local.get $i))))) (local.set $i (i32.add (local.get $i) (i32.const 1))) (br $shapeloop)))\n",
			watStringExpr(" "), watIntToString, watTypeArrI64)
		fmt.Fprintf(&b, "  (local.set $acc (call $zjson_sb_add (ref.as_non_null (local.get $acc)) %s))\n", watStringExpr("]["))
	}
	fmt.Fprintf(&b, "  (local.set $i (i32.const 0))\n")
	fmt.Fprintf(&b, "  (block $done (loop $loop (br_if $done (i32.ge_u (local.get $i) (local.get $n))) (if (i32.gt_u (local.get $i) (i32.const 0)) (then (local.set $acc (call $zjson_sb_add (ref.as_non_null (local.get $acc)) %s)))) (local.set $acc (call $zjson_sb_add (ref.as_non_null (local.get $acc)) %s)) (local.set $i (i32.add (local.get $i) (i32.const 1))) (br $loop)))\n",
		sep, elem())
	fmt.Fprintf(&b, "  (local.set $acc (call $zjson_sb_add (ref.as_non_null (local.get $acc)) %s))\n", watStringExpr("]"))
	fmt.Fprintf(&b, "  (call $zjson_sb_str (ref.as_non_null (local.get $acc))))\n")
	out.WriteString(b.String())
}

// emitShowMapHelper writes the Map<K, V> helper over the map's
// insertion-ordered keys/vals arrays, collecting pieces into $zjson_sb.
func (e *watEmitter) emitShowMapHelper(out *strings.Builder, t, keyType, valType valueType, pos position) {
	k := mapKeySpec(keyType)
	v := watSpecOf(valType)
	mapType := watMapType(k, v)
	keyArr := watShowKeyArrType(keyType)
	valArr := watArrType(v)
	var b strings.Builder
	fmt.Fprintf(&b, "(func %s (param $v %s) (param $depth i32) (result (ref %s))\n", watShowName(t), e.watLocalType(t), watTypeString)
	fmt.Fprintf(&b, "  (local $acc (ref null $zhex_refvec)) (local $keys (ref null %s)) (local $vals (ref null %s)) (local $n i32) (local $i i32)\n", keyArr, valArr)
	fmt.Fprintf(&b, "  (if (i32.ge_s (local.get $depth) (i32.const %d)) (then (return %s)))\n", showMaxDepth, watStringExpr("…"))
	fmt.Fprintf(&b, "  (call %s (ref.as_non_null (local.get $v)))\n", watMapCompact(k, v))
	fmt.Fprintf(&b, "  (local.set $keys (struct.get %s $keys (ref.as_non_null (local.get $v))))\n", mapType)
	fmt.Fprintf(&b, "  (local.set $vals (struct.get %s $vals (ref.as_non_null (local.get $v))))\n", mapType)
	fmt.Fprintf(&b, "  (local.set $n (struct.get %s $len (ref.as_non_null (local.get $v))))\n", mapType)
	fmt.Fprintf(&b, "  (local.set $acc (call $zjson_sb %s))\n", watStringExpr("{"))
	keyExpr := e.watShowCallExpr(keyType, fmt.Sprintf("(array.get %s (local.get $keys) (local.get $i))", keyArr), watShowDepthPlus("(local.get $depth)", 1))
	valAccess := fmt.Sprintf("(array.get %s (local.get $vals) (local.get $i))", valArr)
	if v == watSpecRef {
		valAccess = e.watShowCast(valType, valAccess)
	}
	valExpr := e.watShowCallExpr(valType, valAccess, watShowDepthPlus("(local.get $depth)", 1))
	fmt.Fprintf(&b, "  (local.set $i (i32.const 0))\n")
	fmt.Fprintf(&b, "  (block $done (loop $loop (br_if $done (i32.ge_u (local.get $i) (local.get $n))) (if (i32.gt_u (local.get $i) (i32.const 0)) (then (local.set $acc (call $zjson_sb_add (ref.as_non_null (local.get $acc)) %s)))) (local.set $acc (call $zjson_sb_add (ref.as_non_null (local.get $acc)) %s)) (local.set $acc (call $zjson_sb_add (ref.as_non_null (local.get $acc)) %s)) (local.set $acc (call $zjson_sb_add (ref.as_non_null (local.get $acc)) %s)) (local.set $i (i32.add (local.get $i) (i32.const 1))) (br $loop)))\n",
		watStringExpr(", "), keyExpr, watStringExpr(": "), valExpr)
	fmt.Fprintf(&b, "  (local.set $acc (call $zjson_sb_add (ref.as_non_null (local.get $acc)) %s))\n", watStringExpr("}"))
	fmt.Fprintf(&b, "  (call $zjson_sb_str (ref.as_non_null (local.get $acc))))\n")
	out.WriteString(b.String())
}

// emitShowSetHelper writes the Set<T> helper over the degenerate
// map's keys array, collecting pieces into $zjson_sb.
func (e *watEmitter) emitShowSetHelper(out *strings.Builder, t, elem valueType, pos position) {
	k := mapKeySpec(elem)
	mapType := watMapType(k, watSpecRef)
	keyArr := watShowKeyArrType(elem)
	var b strings.Builder
	fmt.Fprintf(&b, "(func %s (param $v %s) (param $depth i32) (result (ref %s))\n", watShowName(t), e.watLocalType(t), watTypeString)
	fmt.Fprintf(&b, "  (local $acc (ref null $zhex_refvec)) (local $keys (ref null %s)) (local $n i32) (local $i i32)\n", keyArr)
	fmt.Fprintf(&b, "  (if (i32.ge_s (local.get $depth) (i32.const %d)) (then (return %s)))\n", showMaxDepth, watStringExpr("…"))
	fmt.Fprintf(&b, "  (call %s (ref.as_non_null (local.get $v)))\n", watMapCompact(k, watSpecRef))
	fmt.Fprintf(&b, "  (local.set $keys (struct.get %s $keys (ref.as_non_null (local.get $v))))\n", mapType)
	fmt.Fprintf(&b, "  (local.set $n (struct.get %s $len (ref.as_non_null (local.get $v))))\n", mapType)
	fmt.Fprintf(&b, "  (local.set $acc (call $zjson_sb %s))\n", watStringExpr("{"))
	memberExpr := e.watShowCallExpr(elem, fmt.Sprintf("(array.get %s (local.get $keys) (local.get $i))", keyArr), watShowDepthPlus("(local.get $depth)", 1))
	fmt.Fprintf(&b, "  (local.set $i (i32.const 0))\n")
	fmt.Fprintf(&b, "  (block $done (loop $loop (br_if $done (i32.ge_u (local.get $i) (local.get $n))) (if (i32.gt_u (local.get $i) (i32.const 0)) (then (local.set $acc (call $zjson_sb_add (ref.as_non_null (local.get $acc)) %s)))) (local.set $acc (call $zjson_sb_add (ref.as_non_null (local.get $acc)) %s)) (local.set $i (i32.add (local.get $i) (i32.const 1))) (br $loop)))\n",
		watStringExpr(", "), memberExpr)
	fmt.Fprintf(&b, "  (local.set $acc (call $zjson_sb_add (ref.as_non_null (local.get $acc)) %s))\n", watStringExpr("}"))
	fmt.Fprintf(&b, "  (call $zjson_sb_str (ref.as_non_null (local.get $acc))))\n")
	out.WriteString(b.String())
}

func watShowKeyArrType(keyType valueType) string {
	switch mapKeySpec(keyType) {
	case watMapKeyStr:
		return watTypeArrStr
	case watMapKeyI32:
		return watArrType(watSpecI32)
	default:
		return watArrType(watSpecI64)
	}
}

func (e *watEmitter) emitShowOptionHelper(out *strings.Builder, t, inner valueType, pos position) {
	spec := watSpecOf(inner)
	some := watSomeType(spec)
	access := fmt.Sprintf("(struct.get %s $value (ref.cast (ref %s) (local.get $v)))", some, some)
	if spec == watSpecRef {
		access = e.watShowCast(inner, access)
	}
	body := watShowConcat(watStringExpr("Option.Some("),
		e.watShowCallExpr(inner, access, watShowDepthPlus("(local.get $depth)", 1)),
		watStringExpr(")"))
	fmt.Fprintf(out, "(func %s (param $v %s) (param $depth i32) (result (ref %s))\n  (if (i32.ge_s (local.get $depth) (i32.const %d)) (then (return %s)))\n  (if (result (ref %s)) (ref.test (ref %s) (local.get $v)) (then %s) (else %s)))\n",
		watShowName(t), e.watLocalType(t), watTypeString, showMaxDepth, watStringExpr("…"), watTypeString, some, body, watStringExpr("Option.None"))
}

// emitShowCall emits a direct value.show call: evaluate the argument
// once into a temp, then call its helper at depth 0.
func (e *watEmitter) emitShowCall(x *expression) {
	t := x.args[0].typ
	e.expr(x.args[0])
	if t == unitType {
		e.line(e.watShowCallExpr(t, "", "(i32.const 0)"))
		return
	}
	tmp := e.temp("show"+e.nextID(), e.watLocalType(t))
	e.line("local.set " + tmp)
	e.line(e.watShowCallExpr(t, "(local.get "+tmp+")", "(i32.const 0)"))
}

// emitShowCore emits value.show in a thunk body, where the argument
// is already on the stack.
func (e *watEmitter) emitShowCore(x *expression) {
	t := x.args[0].typ
	if t == unitType {
		e.line("drop")
		e.line(e.watShowCallExpr(t, "", "(i32.const 0)"))
		return
	}
	if t == jsonType {
		e.line("(i32.const 0)")
		e.line("call " + watShowJson)
		return
	}
	e.line("(i32.const 0)")
	e.line("call " + watShowName(t))
}

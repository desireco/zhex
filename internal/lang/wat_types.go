package lang

import (
	"fmt"
	"strings"
)

// ------------------------------------------------------- inline records

func watInlineName(t valueType) string {
	return "$zt_inline_" + watTypeKey(string(t))
}

// hasEqualityHelper reports the types == compares through a generated
// function: inline named records, Options, Json, lists, arrays, sets, maps,
// and named records and choices.
func hasEqualityHelper(t valueType) bool {
	switch t {
	case intType, boolType, stringType, bytesType, unitType, neverType, errorType,
		dateType, timeType, durationType, instantType, timezoneType, zonedType,
		bufferType, fileType, lockType, procType,
		netListenerType, netRequestType, netResponseType, netResponseWriterType, netStreamType:
		return false
	case jsonType:
		return true
	}
	if isInlineRecordType(t) {
		return true
	}
	if _, ok := optionInner(t); ok {
		return true
	}
	if kind, _, ok := collectionInner(t); ok && (kind == "List" || kind == "Array") {
		return true
	}
	if _, ok := setTypes(t); ok {
		return true
	}
	if _, _, ok := mapTypes(t); ok {
		return true
	}
	if _, _, ok := functionTypeParts(t); ok {
		return false
	}
	if isResult(t) {
		return false
	}
	// A named record or choice: the checker refuses == on everything else
	// that reaches here.
	return true
}

func watEqName(t valueType) string {
	if isInlineRecordType(t) {
		return "$zf_inline_eq_" + watTypeKey(string(t))
	}
	if _, ok := optionInner(t); ok {
		return "$zf_option_eq_" + watTypeKey(string(t))
	}
	return "$zf_eq_" + watTypeKey(string(t))
}

func watInlinePrintName(t valueType) string {
	return "$zf_inline_print_" + watTypeKey(string(t))
}

func (e *watEmitter) markEqType(t valueType) {
	if !hasEqualityHelper(t) {
		return
	}
	if _, seen := e.inlineEqTypes[string(t)]; seen {
		return
	}
	e.inlineEqTypes[string(t)] = t
	e.inlineEqOrder = append(e.inlineEqOrder, t)
	if inner, ok := optionInner(t); ok {
		e.markEqType(inner)
		return
	}
	if kind, inner, ok := collectionInner(t); ok && (kind == "List" || kind == "Array") {
		e.markEqType(inner)
		return
	}
	if _, ok := setTypes(t); ok {
		return
	}
	if _, val, ok := mapTypes(t); ok {
		e.markEqType(val)
		return
	}
	if isInlineRecordType(t) {
		fields, _ := inlineRecordFields(t)
		for _, field := range fields {
			e.markEqType(field.typ)
		}
		return
	}
	if t == jsonType {
		for _, variant := range builtinJSON.variants {
			for _, field := range variant.fields {
				e.markEqType(field.typ)
			}
		}
		return
	}
	if r := e.byID[string(t)]; r != nil {
		for _, field := range r.fields {
			e.markEqType(field.typ)
		}
		for _, variant := range r.variants {
			for _, field := range variant.fields {
				e.markEqType(field.typ)
			}
		}
	}
}

func (e *watEmitter) markInlinePrintType(t valueType, pos position) {
	if !isInlineRecordType(t) {
		return
	}
	e.addType(t)
	if _, seen := e.inlinePrint[string(t)]; seen {
		return
	}
	e.inlinePrint[string(t)] = t
	e.inlinePrintOrd = append(e.inlinePrintOrd, t)
	e.inlinePrintPos[string(t)] = pos
	fields, _ := inlineRecordFields(t)
	for _, field := range fields {
		if isInlineRecordType(field.typ) {
			e.markInlinePrintType(field.typ, pos)
		}
	}
}

func (e *watEmitter) emitInlineType(out *strings.Builder, t valueType) {
	fields, _ := inlineRecordFields(t)
	fmt.Fprintf(out, "(type %s (struct", watInlineName(t))
	for i, field := range fields {
		fieldType := "(ref null eq)"
		if field.typ != unitType {
			fieldType = e.watLocalType(field.typ)
		}
		fmt.Fprintf(out, " (field $f%d %s)", i, fieldType)
	}
	out.WriteString("))\n")
}

// watEqExpr compares two values of an equality-capable type, each in its
// storage form (a local or a field read).
func (e *watEmitter) watEqExpr(t valueType, a, b string) string {
	switch t {
	case intType:
		return "(i64.eq " + a + " " + b + ")"
	case boolType:
		return "(i32.eq " + a + " " + b + ")"
	case stringType:
		return "(call " + watStrEq + " (ref.as_non_null " + a + ") (ref.as_non_null " + b + "))"
	case bytesType:
		return "(call " + watBytesEq + " (ref.as_non_null " + a + ") (ref.as_non_null " + b + "))"
	}
	if isInlineRecordType(t) {
		return "(call " + watEqName(t) + " (ref.as_non_null " + a + ") (ref.as_non_null " + b + "))"
	}
	if hasEqualityHelper(t) {
		return "(call " + watEqName(t) + " " + a + " " + b + ")"
	}
	watFence(e.pos, "equality on "+string(t))
	return ""
}

// watCastEqRef narrows an eq reference read from a collection or payload to
// the value's concrete storage type when it has one (choices and Options stay
// eq references).
func (e *watEmitter) watCastEqRef(t valueType, expr string) string {
	if target := e.refTarget(t); target != "" {
		return "(ref.cast " + target + " " + expr + ")"
	}
	return expr
}

// watElemEqExpr compares two collection elements of type t in their storage
// form: unboxed i64 or i32, or eq references narrowed to t.
func (e *watEmitter) watElemEqExpr(t valueType, a, b string) string {
	switch watSpecOf(t) {
	case watSpecI64:
		return "(i64.eq " + a + " " + b + ")"
	case watSpecI32:
		return "(i32.eq " + a + " " + b + ")"
	}
	return e.watEqExpr(t, e.watCastEqRef(t, a), e.watCastEqRef(t, b))
}

func foldAnd(parts []string) string {
	if len(parts) == 0 {
		return "(i32.const 1)"
	}
	expr := parts[0]
	for _, part := range parts[1:] {
		expr = "(i32.and " + expr + " " + part + ")"
	}
	return expr
}

func (e *watEmitter) watRecordEqExpr(t valueType) string {
	fields, _ := inlineRecordFields(t)
	name := watInlineName(t)
	var parts []string
	for i, field := range fields {
		get := func(side string) string {
			return fmt.Sprintf("(struct.get %s $f%d (local.get %s))", name, i, side)
		}
		parts = append(parts, e.watEqExpr(field.typ, get("$a"), get("$b")))
	}
	return foldAnd(parts)
}

// emitEqHelper writes the == function of one equality-capable type: inline
// records and Options through their own layouts, and Json, collections,
// maps, sets, named records, and choices through the structural helpers.
func (e *watEmitter) emitEqHelper(out *strings.Builder, t valueType) {
	if inner, option := optionInner(t); option {
		some := watSomeType(watSpecOf(inner))
		get := func(side string) string {
			value := "(struct.get " + some + " $value (ref.cast (ref " + some + ") (local.get " + side + ")))"
			if target := e.refTarget(inner); watSpecOf(inner) == watSpecRef && target != "" {
				value = "(ref.cast " + target + " " + value + ")"
			}
			return value
		}
		fmt.Fprintf(out, `(func %s (param $a (ref null eq)) (param $b (ref null eq)) (result i32)
  (if (result i32) (ref.test (ref %s) (local.get $a))
    (then (ref.test (ref %s) (local.get $b)))
    (else
      (if (result i32) (ref.test (ref %s) (local.get $b))
        (then (i32.const 0))
        (else %s)))))
`, watEqName(t), watTypeNone, watTypeNone, watTypeNone, e.watEqExpr(inner, get("$a"), get("$b")))
		return
	}
	if isInlineRecordType(t) {
		name := watInlineName(t)
		fmt.Fprintf(out, "(func %s (param $a (ref %s)) (param $b (ref %s)) (result i32)\n  %s)\n",
			watEqName(t), name, name, e.watRecordEqExpr(t))
		return
	}
	if kind, inner, ok := collectionInner(t); ok && (kind == "List" || kind == "Array") {
		e.emitSequenceEqHelper(out, t, kind, inner)
		return
	}
	if elem, ok := setTypes(t); ok {
		e.emitMapEqHelper(out, t, elem, "", true)
		return
	}
	if key, val, ok := mapTypes(t); ok {
		e.emitMapEqHelper(out, t, key, val, false)
		return
	}
	if r := e.byID[string(t)]; r != nil {
		if r.choice {
			e.emitChoiceEqHelper(out, t, r)
		} else {
			e.emitNamedRecordEqHelper(out, t, r)
		}
		return
	}
	watFence(e.pos, "equality helper for "+string(t))
}

func (e *watEmitter) emitNamedRecordEqHelper(out *strings.Builder, t valueType, r *recordType) {
	name := watRecordName(r)
	var parts []string
	for i, field := range r.fields {
		get := func(side string) string {
			return fmt.Sprintf("(struct.get %s $f%d (local.get %s))", name, i, side)
		}
		parts = append(parts, e.watEqExpr(field.typ, get("$ra"), get("$rb")))
	}
	fmt.Fprintf(out, `(func %s (param $a (ref null eq)) (param $b (ref null eq)) (result i32)
  (local $ra (ref %s)) (local $rb (ref %s))
  (local.set $ra (ref.cast (ref %s) (local.get $a)))
  (local.set $rb (ref.cast (ref %s) (local.get $b)))
  %s)
`, watEqName(t), name, name, name, name, foldAnd(parts))
}

func (e *watEmitter) emitChoiceEqHelper(out *strings.Builder, t valueType, r *recordType) {
	var chain string
	for i := len(r.variants) - 1; i >= 0; i-- {
		variant := &r.variants[i]
		vname := watVariantName(r, i)
		var parts []string
		for j, field := range variant.fields {
			get := func(side string) string {
				return fmt.Sprintf("(struct.get %s $f%d (ref.cast (ref %s) (local.get %s)))", vname, j, vname, side)
			}
			parts = append(parts, e.watEqExpr(field.typ, get("$a"), get("$b")))
		}
		fieldsExpr := foldAnd(parts)
		thenB := fmt.Sprintf("(if (result i32) (ref.test (ref %s) (local.get $b))\n        (then %s)\n        (else (i32.const 0)))", vname, fieldsExpr)
		if chain == "" {
			chain = fmt.Sprintf("(if (result i32) (ref.test (ref %s) (local.get $a))\n      (then %s)\n      (else (i32.const 0)))", vname, thenB)
		} else {
			chain = fmt.Sprintf("(if (result i32) (ref.test (ref %s) (local.get $a))\n      (then %s)\n      (else %s))", vname, thenB, chain)
		}
	}
	fmt.Fprintf(out, "(func %s (param $a (ref null eq)) (param $b (ref null eq)) (result i32)\n  %s)\n", watEqName(t), chain)
}

func (e *watEmitter) emitSequenceEqHelper(out *strings.Builder, t valueType, kind string, inner valueType) {
	spec := watSpecOf(inner)
	seqType := watListType(spec)
	if kind == "Array" {
		seqType = watArrayType(spec)
	}
	arrType := "$zhex_arr_" + string(spec)
	elem := func(side string) string {
		return "(array.get " + arrType + " (ref.as_non_null (local.get " + side + ")) (local.get $i))"
	}
	elemCmp := e.watElemEqExpr(inner, elem("$ia"), elem("$ib"))
	var b strings.Builder
	fmt.Fprintf(&b, "(func %s (param $a (ref null eq)) (param $b (ref null eq)) (result i32)\n", watEqName(t))
	fmt.Fprintf(&b, "  (local $qa (ref %s)) (local $qb (ref %s))\n", seqType, seqType)
	fmt.Fprintf(&b, "  (local $ia (ref null %s)) (local $ib (ref null %s))\n", arrType, arrType)
	if kind == "Array" {
		b.WriteString("  (local $sa (ref $zhex_arr_i64)) (local $sb (ref $zhex_arr_i64))\n")
	}
	b.WriteString("  (local $n i32) (local $i i32)\n")
	fmt.Fprintf(&b, "  (local.set $qa (ref.cast (ref %s) (local.get $a)))\n", seqType)
	fmt.Fprintf(&b, "  (local.set $qb (ref.cast (ref %s) (local.get $b)))\n", seqType)
	if kind == "Array" {
		// The shape array must match dimension by dimension before values.
		fmt.Fprintf(&b, "  (local.set $sa (struct.get %s $shape (local.get $qa)))\n", seqType)
		fmt.Fprintf(&b, "  (local.set $sb (struct.get %s $shape (local.get $qb)))\n", seqType)
		b.WriteString("  (if (i32.ne (array.len (local.get $sa)) (array.len (local.get $sb)))\n    (then (return (i32.const 0))))\n")
		b.WriteString("  (local.set $n (array.len (local.get $sa)))\n")
		b.WriteString("  (block $shape-done\n    (loop $shape\n      (br_if $shape-done (i32.ge_u (local.get $i) (local.get $n)))\n")
		b.WriteString("      (if (i64.ne (array.get $zhex_arr_i64 (local.get $sa) (local.get $i)) (array.get $zhex_arr_i64 (local.get $sb) (local.get $i)))\n        (then (return (i32.const 0))))\n")
		b.WriteString("      (local.set $i (i32.add (local.get $i) (i32.const 1)))\n      (br $shape)))\n")
		b.WriteString("  (local.set $i (i32.const 0))\n")
		fmt.Fprintf(&b, "  (local.set $ia (struct.get %s $items (local.get $qa)))\n", seqType)
		fmt.Fprintf(&b, "  (local.set $ib (struct.get %s $items (local.get $qb)))\n", seqType)
		b.WriteString("  (if (i32.ne (array.len (ref.as_non_null (local.get $ia))) (array.len (ref.as_non_null (local.get $ib))))\n    (then (return (i32.const 0))))\n")
		b.WriteString("  (local.set $n (array.len (ref.as_non_null (local.get $ia))))\n")
	} else {
		fmt.Fprintf(&b, "  (local.set $n (struct.get %s $len (local.get $qa)))\n", seqType)
		fmt.Fprintf(&b, "  (if (i32.ne (local.get $n) (struct.get %s $len (local.get $qb)))\n    (then (return (i32.const 0))))\n", seqType)
		fmt.Fprintf(&b, "  (local.set $ia (struct.get %s $items (local.get $qa)))\n", seqType)
		fmt.Fprintf(&b, "  (local.set $ib (struct.get %s $items (local.get $qb)))\n", seqType)
	}
	b.WriteString("  (local.set $i (i32.const 0))\n")
	fmt.Fprintf(&b, "  (block $done\n    (loop $each\n      (br_if $done (i32.ge_u (local.get $i) (local.get $n)))\n      (if (i32.eqz %s)\n        (then (return (i32.const 0))))\n", elemCmp)
	b.WriteString("      (local.set $i (i32.add (local.get $i) (i32.const 1)))\n      (br $each)))\n  (i32.const 1))\n")
	out.WriteString(b.String())
}

func (e *watEmitter) emitMapEqHelper(out *strings.Builder, t valueType, key, val valueType, isSet bool) {
	keySpec := mapKeySpec(key)
	valSpec := watSpecRef
	if !isSet {
		valSpec = watSpecOf(val)
	}
	mapType := watMapType(keySpec, valSpec)
	keyArr := "$zhex_arr_" + string(keySpec)
	valArr := "$zhex_arr_" + string(valSpec)
	contains := "$zhex_map_contains_" + string(keySpec) + "_" + string(valSpec)
	lookup := "$zhex_map_lookup_" + string(keySpec) + "_" + string(valSpec)
	keyRead := "(array.get " + keyArr + " (ref.as_non_null (local.get $keys)) (local.get $i))"
	var b strings.Builder
	fmt.Fprintf(&b, "(func %s (param $a (ref null eq)) (param $b (ref null eq)) (result i32)\n", watEqName(t))
	fmt.Fprintf(&b, "  (local $ma (ref %s)) (local $mb (ref %s))\n", mapType, mapType)
	fmt.Fprintf(&b, "  (local $keys (ref null %s)) (local $vals (ref null %s))\n", keyArr, valArr)
	b.WriteString("  (local $n i32) (local $i i32)\n")
	fmt.Fprintf(&b, "  (local.set $ma (ref.cast (ref %s) (local.get $a)))\n", mapType)
	fmt.Fprintf(&b, "  (local.set $mb (ref.cast (ref %s) (local.get $b)))\n", mapType)
	fmt.Fprintf(&b, "  (if (i64.ne (call %s (local.get $ma)) (call %s (local.get $mb)))\n    (then (return (i32.const 0))))\n", watMapLength(keySpec, valSpec), watMapLength(keySpec, valSpec))
	fmt.Fprintf(&b, "  (call %s (local.get $ma))\n", watMapCompact(keySpec, valSpec))
	fmt.Fprintf(&b, "  (local.set $n (struct.get %s $len (local.get $ma)))\n", mapType)
	fmt.Fprintf(&b, "  (local.set $keys (struct.get %s $keys (local.get $ma)))\n", mapType)
	fmt.Fprintf(&b, "  (local.set $vals (struct.get %s $vals (local.get $ma)))\n", mapType)
	b.WriteString("  (local.set $i (i32.const 0))\n")
	b.WriteString("  (block $done\n    (loop $each\n      (br_if $done (i32.ge_u (local.get $i) (local.get $n)))\n")
	fmt.Fprintf(&b, "      (if (i32.eqz (call %s (local.get $mb) %s))\n        (then (return (i32.const 0))))\n", contains, keyRead)
	if !isSet {
		aval := "(array.get " + valArr + " (ref.as_non_null (local.get $vals)) (local.get $i))"
		bval := "(struct.get $zhex_some_" + string(valSpec) + " $value (ref.cast (ref $zhex_some_" + string(valSpec) + ") (call " + lookup + " (local.get $mb) " + keyRead + ")))"
		var cmp string
		switch valSpec {
		case watSpecI64:
			cmp = "(i64.eq " + aval + " " + bval + ")"
		case watSpecI32:
			cmp = "(i32.eq " + aval + " " + bval + ")"
		default:
			cmp = e.watEqExpr(val, e.watCastEqRef(val, aval), e.watCastEqRef(val, bval))
		}
		fmt.Fprintf(&b, "      (if (i32.eqz %s)\n        (then (return (i32.const 0))))\n", cmp)
	}
	b.WriteString("      (local.set $i (i32.add (local.get $i) (i32.const 1)))\n      (br $each)))\n  (i32.const 1))\n")
	out.WriteString(b.String())
}

func watStringExpr(text string) string {
	runes := []rune(text)
	parts := make([]string, len(runes))
	for i, r := range runes {
		parts[i] = fmt.Sprintf("(i32.const %d)", r)
	}
	if len(parts) == 0 {
		return "(array.new_default " + watTypeString + " (i32.const 0))"
	}
	return fmt.Sprintf("(array.new_fixed %s %d %s)", watTypeString, len(runes), strings.Join(parts, " "))
}

func (e *watEmitter) watInlineFieldPrintExpr(access string, typ valueType, pos position) string {
	if isInlineRecordType(typ) {
		return "(call " + watInlinePrintName(typ) + " (ref.as_non_null " + access + "))"
	}
	switch typ {
	case intType:
		return "(call " + watIntToString + " " + access + ")"
	case boolType:
		return "(if (result (ref " + watTypeString + ")) " + access + " (then " + watStringExpr("true") + ") (else " + watStringExpr("false") + "))"
	case stringType:
		return "(call $zhex_quote (ref.as_non_null " + access + "))"
	case bytesType:
		return "(call " + watBytesSummary + " (ref.as_non_null " + access + "))"
	}
	watFence(pos, "print of "+string(typ))
	return ""
}

func (e *watEmitter) watInlinePrintExpr(t valueType, v string) string {
	fields, _ := inlineRecordFields(t)
	name := watInlineName(t)
	pos := e.inlinePrintPos[string(t)]
	parts := []string{watStringExpr("(")}
	for i, field := range fields {
		parts = append(parts, watStringExpr(field.name+": "))
		access := fmt.Sprintf("(struct.get %s $f%d %s)", name, i, v)
		parts = append(parts, e.watInlineFieldPrintExpr(access, field.typ, pos))
		if i < len(fields)-1 {
			parts = append(parts, watStringExpr(", "))
		}
	}
	parts = append(parts, watStringExpr(")"))
	expr := parts[0]
	for _, part := range parts[1:] {
		expr = "(call " + watStrConcat + " " + expr + " " + part + ")"
	}
	return expr
}

func (e *watEmitter) emitInlinePrintHelper(out *strings.Builder, t valueType) {
	name := watInlineName(t)
	fmt.Fprintf(out, "(func %s (param $v (ref %s)) (result (ref %s))\n  %s)\n",
		watInlinePrintName(t), name, watTypeString, e.watInlinePrintExpr(t, "(local.get $v)"))
}

// ------------------------------------------------------------ value types

// watValueType is the WAT type of a Zhex type in params, locals, and block
// results (DESIGN.md §2). Unit has no WAT type; callers treat it specially.
func (e *watEmitter) watValueType(t valueType) string {
	switch t {
	case intType:
		return "i64"
	case boolType:
		return "i32"
	case stringType:
		return "(ref " + watTypeString + ")"
	case bytesType:
		return "(ref " + watTypeBytes + ")"
	case durationType:
		return "i64" // unboxed nanoseconds, Int's repr (DESIGN-M3 §5)
	case bufferType:
		return "(ref " + watTypeBuffer + ")"
	case fileType:
		return "(ref " + watTypeFile + ")"
	case lockType:
		// Never constructed in this build: file.lock fences before any Lock
		// value exists, so the Lock repr shares the File ref struct type and
		// a source that merely annotates Lock still validates.
		return "(ref " + watTypeFile + ")"
	case netListenerType, netRequestType, netResponseWriterType:
		// Never constructed in this build: every net.* word (#341) fences
		// before any of these values exists, so the reprs share the File
		// ref struct type and a source that merely annotates them validates.
		return "(ref " + watTypeFile + ")"
	case procType:
		// Never constructed in this build: the proc words fence before any
		// Proc value exists, so the Proc repr shares the File ref struct
		// type and a source that merely annotates Proc still validates.
		return "(ref " + watTypeFile + ")"
	case errorType:
		// Errors are the caught Result payload, an opaque eq reference in
		// this build (DESIGN-M2 §2d); nothing compiles can read one yet.
		return "(ref null eq)"
	}
	if isResult(t) {
		return "(ref " + watTypeResult + ")"
	}
	if isInlineRecordType(t) {
		return "(ref " + watInlineName(t) + ")"
	}
	if kind, inner, ok := collectionInner(t); ok {
		if kind == "List" {
			return "(ref " + watListType(watSpecOf(inner)) + ")"
		}
		return "(ref " + watArrayType(watSpecOf(inner)) + ")"
	}
	if base, args, applied := typeApplication(t); applied {
		if base == "@function" {
			return "(ref null " + watTypeClosure + ")" // uniform closure repr (§4a)
		}
		if base == "Option" {
			return "(ref null eq)" // Some_X and None share no named supertype
		}
		if base == "Map" && len(args) == 2 {
			return "(ref " + watMapType(mapKeySpec(args[0]), watSpecOf(args[1])) + ")"
		}
		if base == "Set" && len(args) == 1 {
			// The degenerate map: the key machinery, no payload (null eq).
			return "(ref " + watMapType(mapKeySpec(args[0]), watSpecRef) + ")"
		}
		watFence(e.pos, "generic type "+base)
	}
	if r := e.byID[string(t)]; r != nil {
		if r.choice {
			return "(ref null eq)" // struct-per-variant, so the value is the supertype
		}
		return "(ref " + watRecordName(r) + ")"
	}
	watFence(e.pos, string(t))
	return ""
}

// watSpecOf is the element specialization of a collection or Option payload:
// i64 for Int and Duration (unboxed i64 ns), i32 for Bool, ref for everything
// else including Unit.
func watSpecOf(t valueType) watSpec {
	switch t {
	case intType, durationType:
		return watSpecI64
	case boolType:
		return watSpecI32
	}
	return watSpecRef
}

// nullableRef widens a concrete ref type to its nullable storage form; i64,
// i32, and already-nullable types pass through. Every local, param, record
// field, and temp uses the nullable form: V8 rejects non-defaultable locals
// read after a block end even when set on every path, so no local is ever
// non-defaultable. Values are never actually null — the checker guarantees
// a binding is defined before every read.
func nullableRef(typ string) string {
	if strings.HasPrefix(typ, "(ref null ") {
		return typ
	}
	return strings.Replace(typ, "(ref ", "(ref null ", 1)
}

// watLocalType is a value type's storage form (locals, params, fields).
func (e *watEmitter) watLocalType(t valueType) string {
	return nullableRef(e.watValueType(t))
}

// assertNonNull follows a local.get of concrete ref type t with
// ref.as_non_null, restoring the expression invariant that every pushed
// ref is non-null; eqref values pass through (their consumers are nullable),
// and closures assert too — the callback helpers take them non-null.
func (e *watEmitter) assertNonNull(t valueType) {
	if _, _, isFn := functionTypeParts(t); isFn || nullableRef(e.watValueType(t)) != e.watValueType(t) {
		e.line("ref.as_non_null")
	}
}

// refTarget is the non-null ref type to cast to when a value of type t
// arrives as a plain eq reference (collection read, Result payload); ""
// when the value already is one (choices, Error).
func (e *watEmitter) refTarget(t valueType) string {
	switch t {
	case stringType:
		return "(ref " + watTypeString + ")"
	case bytesType:
		return "(ref " + watTypeBytes + ")"
	case bufferType:
		return "(ref " + watTypeBuffer + ")"
	case fileType:
		return "(ref " + watTypeFile + ")"
	case lockType:
		return "(ref " + watTypeFile + ")" // Lock shares the File ref repr; never constructed (see watValueType)
	case procType:
		return "(ref " + watTypeFile + ")" // Proc shares the File ref repr; never constructed (see watValueType)
	}
	if isResult(t) {
		return "(ref " + watTypeResult + ")"
	}
	if isInlineRecordType(t) {
		return "(ref " + watInlineName(t) + ")"
	}
	if kind, inner, ok := collectionInner(t); ok {
		if kind == "List" {
			return "(ref " + watListType(watSpecOf(inner)) + ")"
		}
		return "(ref " + watArrayType(watSpecOf(inner)) + ")"
	}
	if base, args, applied := typeApplication(t); applied {
		if base == "@function" {
			return "(ref " + watTypeClosure + ")"
		}
		if base == "Option" {
			return ""
		}
		if base == "Map" && len(args) == 2 {
			return "(ref " + watMapType(mapKeySpec(args[0]), watSpecOf(args[1])) + ")"
		}
		if base == "Set" && len(args) == 1 {
			return "(ref " + watMapType(mapKeySpec(args[0]), watSpecRef) + ")"
		}
	}
	if r := e.byID[string(t)]; r != nil && !r.choice {
		return "(ref " + watRecordName(r) + ")"
	}
	return ""
}

func (e *watEmitter) castFromEqref(t valueType) {
	if target := e.refTarget(t); target != "" {
		e.line("ref.cast " + target)
	}
}

// wrapSuccess turns a success value on the stack into an ok Result struct
// (§2 as amended: Int payloads box as $zhex_some_i64 because ref.i31 holds
// 31 bits; Bool as i31; Unit is null).
func (e *watEmitter) wrapSuccess(t valueType) {
	if t == unitType {
		e.line("i32.const 0")
		e.line("ref.null eq")
		e.line("struct.new " + watTypeResult)
		return
	}
	typ := e.watLocalType(t)
	if typ == "" {
		// Option and choice success values are erased eq references — the
		// payload local stages them uncast (unboxPayload's default arm).
		typ = "(ref null eq)"
	}
	// The temp key carries the WAT type, not the Zhex type: `Map<String, Int>`
	// and `(Int) -> Int` hold spaces that are not WAT idchars, while the WAT
	// type is identifier-safe and decides the local's declared type anyway.
	tmp := e.temp("wrap_"+watTypeKey(typ), typ)
	e.line("local.set " + tmp)
	e.line("i32.const 0")
	e.line("local.get " + tmp)
	switch t {
	case intType, durationType:
		e.line("struct.new " + watSomeType(watSpecI64))
	case boolType:
		e.line("ref.i31")
	}
	e.line("struct.new " + watTypeResult)
}

// unboxPayload turns a Result payload eq reference on the stack into a value
// of type t (the inverse of wrapSuccess; ref payloads cast back to their
// concrete struct type, choice payloads stay eq references).
func (e *watEmitter) unboxPayload(t valueType) {
	switch t {
	case intType, durationType:
		e.line("ref.cast (ref " + watSomeType(watSpecI64) + ")")
		e.line("struct.get " + watSomeType(watSpecI64) + " $value")
	case boolType:
		e.line("call " + watUnboxI32)
	default:
		e.castFromEqref(t)
	}
}

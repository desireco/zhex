package lang

import (
	encodingbinary "encoding/binary"
	"fmt"
	"strings"
)

// -------------------------------------------------------------- expressions

func (e *watEmitter) expr(x *expression) {
	if e.defaultRoots[x] {
		if e.expandingDefaults[x] {
			watFence(x.pos, "recursive word defaults")
		}
		e.expandingDefaults[x] = true
		defer delete(e.expandingDefaults, x)
	}
	e.pos = x.pos
	switch x.kind {
	case "int":
		if !x.number.Fits64() {
			// The WAT lane carries Ints as i64; the interpreter's 128-bit
			// width fences here rather than truncating the literal.
			watFence(x.pos, "integers beyond the signed 64-bit range")
		}
		e.linef("i64.const %d", x.number.AsInt64())
	case "bool":
		if x.text == "true" {
			e.line("i32.const 1")
		} else {
			e.line("i32.const 0")
		}
	case "string":
		e.stringConst(x.text)
	case "name":
		e.nameExpr(x)
	case "list":
		e.listLiteral(x)
	case "is":
		e.isExpr(x)
	case "binary":
		e.binaryExpr(x)
	case "unary":
		e.unaryExpr(x)
	case "call":
		e.call(x)
	case "index":
		e.indexExpr(x)
	case "slice":
		e.sliceExpr(x)
	case "field":
		e.fieldExpr(x)
	case "inline-record":
		e.inlineRecordConstructor(x)
	case "record-with":
		e.recordWith(x)
	case "index-write":
		e.indexWrite(x)
	case "match":
		e.matchExpr(x)
	case "try":
		e.tryExpr(x)
	case "catch":
		e.catchExpr(x)
	case "statement-value":
		e.statementValue(x.statement)
	case "collect":
		e.collectExpr(x)
	case "flow-value":
		if e.flowCursor != "" {
			e.line("local.get " + e.flowCursor)
			e.assertNonNull(e.flowCursorType)
		}
	case "default":
		if x.left != nil {
			e.expr(x.left)
		} else {
			e.emitBuiltinDefault(x)
		}
	case "wat-local":
		e.line("local.get " + x.text)
		e.assertNonNull(x.typ)
	case "wat-noop":
	case "map":
		e.mapLiteral(x)
	default:
		watFence(x.pos, x.kind)
	}
}

func (e *watEmitter) collectExpr(x *expression) {
	_, inner, _ := collectionInner(x.typ)
	spec := watSpecOf(inner)
	k := e.nextID()
	b := e.temp("collect"+k, nullableRef("(ref "+watListType(spec)+")"))
	e.line("call " + watListNew(spec))
	e.line("local.set " + b)
	e.collectEntries(x.entries, b, inner)
	e.line("local.get " + b)
	e.line("ref.as_non_null")
}

func (e *watEmitter) collectEntries(entries []*collectEntry, b string, inner valueType) {
	spec := watSpecOf(inner)
	for _, entry := range entries {
		switch entry.kind {
		case "expression":
			e.line("local.get " + b)
			e.line("ref.as_non_null")
			e.expr(entry.expr)
			if isUnitValue(inner) {
				e.line("ref.null eq")
			}
			e.line("call " + watListAppend(spec))
			e.line("local.set " + b)
		case "splice":
			e.line("local.get " + b)
			e.line("ref.as_non_null")
			e.expr(entry.expr)
			e.line("call " + watListSplice(spec))
			e.line("local.set " + b)
		case "if":
			e.expr(entry.expr)
			e.line("if")
			e.depth++
			e.collectEntries(entry.body, b, inner)
			e.depth--
			if len(entry.otherwise) > 0 {
				e.line("else")
				e.depth++
				e.collectEntries(entry.otherwise, b, inner)
				e.depth--
			}
			e.line("end")
		case "for":
			if entry.rangeEnd != nil {
				e.forRangeBody(entry.expr, entry.rangeEnd, entry.rangeStep, entry.binding, false, true, func() {
					e.collectEntries(entry.body, b, inner)
				})
				continue
			}
			e.forCollectionBody(entry.expr, entry.pos, entry.name, entry.secondName, entry.binding, entry.secondBinding, false, true, func() {
				e.collectEntries(entry.body, b, inner)
			})
		}
	}
}

func (e *watEmitter) stringConst(text string) {
	runes := []rune(text)
	if len(runes) > watMaxNewFixed {
		// a passive segment of little-endian code points
		data := make([]byte, 0, 4*len(runes))
		for _, r := range runes {
			data = encodingbinary.LittleEndian.AppendUint32(data, uint32(r))
		}
		seg := e.addBytesData(data)
		e.line("i32.const 0")
		e.linef("i32.const %d", len(runes))
		e.linef("array.new_data %s %s", watTypeString, seg)
		return
	}
	for _, r := range runes {
		e.linef("i32.const %d", r)
	}
	e.linef("array.new_fixed %s %d", watTypeString, len(runes))
}

// inlineRecordConstructor evaluates field expressions in source order into
// temporaries, then builds the canonical struct order.
func (e *watEmitter) inlineRecordConstructor(x *expression) {
	fields, _ := inlineRecordFields(x.typ)
	name := watInlineName(x.typ)
	tmps := make([]string, len(fields))
	for i, arg := range x.args {
		index := i
		if i < len(x.argFields) {
			index = x.argFields[i]
		}
		e.expr(arg)
		if index < 0 || index >= len(fields) {
			continue
		}
		if fields[index].typ == unitType {
			continue
		}
		tmps[index] = e.temp(fmt.Sprintf("ictor%s_%d", e.nextID(), index), e.watLocalType(fields[index].typ))
		e.line("local.set " + tmps[index])
	}
	for i, field := range fields {
		if field.typ == unitType {
			e.line("ref.null eq")
			continue
		}
		e.line("local.get " + tmps[i])
	}
	e.line("struct.new " + name)
}

// recordWith copies the receiver struct with the named fields replaced: the
// receiver evaluates once into a temporary, then each new value in source
// order, and the struct builds in field order, reading unnamed fields off
// the receiver.
func (e *watEmitter) recordWith(x *expression) {
	record := x.left.typ
	var fields []parameter
	var name string
	if inlineFields, ok := inlineRecordFields(record); ok {
		fields, name = inlineFields, watInlineName(record)
	} else {
		r := e.byID[string(record)]
		if r == nil || r.choice {
			watFence(x.pos, "record updates on "+string(record))
		}
		fields, name = r.fields, watRecordName(r)
	}
	id := e.nextID()
	recv := e.temp(fmt.Sprintf("withrecv%s", id), e.watLocalType(record))
	e.expr(x.left)
	e.assertNonNull(record)
	e.line("local.set " + recv)
	tmps := make([]string, len(fields))
	for i, arg := range x.args {
		index := x.argFields[i]
		e.expr(arg)
		if fields[index].typ == unitType {
			continue
		}
		tmps[index] = e.temp(fmt.Sprintf("with%s_%d", id, index), e.watLocalType(fields[index].typ))
		e.line("local.set " + tmps[index])
	}
	for i, field := range fields {
		if field.typ == unitType {
			e.line("ref.null eq")
			continue
		}
		if tmps[i] != "" {
			e.line("local.get " + tmps[i])
			continue
		}
		e.line("local.get " + recv)
		e.assertNonNull(record)
		e.linef("struct.get %s $f%d", name, i)
		e.assertNonNull(field.typ)
	}
	e.line("struct.new " + name)
}

// nameExpr reads a binding (with its field path) or builds a payload-less
// choice value (struct-per-variant; Option.None is the shared empty struct).
func (e *watEmitter) nameExpr(x *expression) {
	if x.record != nil && x.record.choice {
		if x.record == builtinOption {
			if x.variant == 0 {
				e.line("struct.new " + watTypeNone)
				return
			}
			watFence(x.pos, x.text) // Some requires a payload
		}
		e.variantPadding(x.variant)
		e.line("struct.new " + watVariantName(x.record, x.variant))
		return
	}
	if x.constDecl != nil {
		if x.shared {
			e.sharedConst(x)
		} else {
			e.emitConstValue(x.pos, x.constDecl.val, x.constDecl.typ)
		}
		t := x.constDecl.typ
		for at, idx := range x.fields {
			var structName string
			var fieldType valueType
			if fields, ok := inlineRecordFields(t); ok {
				structName = watInlineName(t)
				fieldType = fields[idx].typ
			} else {
				r := e.byID[string(t)]
				if r == nil || r.choice {
					watFence(x.pos, string(t))
				}
				structName = watRecordName(r)
				fieldType = r.fields[idx].typ
			}
			if at == len(x.fields)-1 {
				if fieldType == unitType {
					e.line("drop")
					return // a Unit field carries no value
				}
				e.linef("struct.get %s $f%d", structName, idx)
				e.assertNonNull(fieldType)
				return
			}
			e.linef("struct.get %s $f%d", structName, idx)
			t = fieldType
		}
		return
	}
	name := e.local(x.binding)
	if name == "" {
		return // Unit binding
	}
	e.line("local.get " + name)
	e.assertNonNull(x.binding.typ)
	t := x.binding.typ
	for at, idx := range x.fields {
		var structName string
		var fieldType valueType
		if fields, ok := inlineRecordFields(t); ok {
			structName = watInlineName(t)
			fieldType = fields[idx].typ
		} else {
			r := e.byID[string(t)]
			if r == nil || r.choice {
				watFence(x.pos, string(t))
			}
			structName = watRecordName(r)
			fieldType = r.fields[idx].typ
		}
		if at == len(x.fields)-1 {
			if fieldType == unitType {
				e.line("drop")
				return // a Unit field carries no value
			}
			e.linef("struct.get %s $f%d", structName, idx)
			e.assertNonNull(fieldType)
			return
		}
		e.linef("struct.get %s $f%d", structName, idx)
		t = fieldType
	}
}

// emitConstValue pushes a folded compile-time constant value onto the stack.
func (e *watEmitter) emitConstValue(pos position, v value, typ valueType) {
	if v.asFunction() != nil {
		e.expr(v.asFunction().source)
		return
	}
	switch typ {
	case intType:
		if !v.number.Fits64() {
			watFence(pos, "integers beyond the signed 64-bit range")
		}
		e.linef("i64.const %d", v.number.AsInt64())
		return
	case boolType:
		if v.boolean {
			e.line("i32.const 1")
		} else {
			e.line("i32.const 0")
		}
		return
	case stringType:
		e.stringConst(v.text)
		return
	case bytesType:
		if len(v.asBytes()) == 0 {
			e.line("i32.const 0")
			e.line("array.new_default " + watTypeBytes)
			return
		}
		seg := e.addBytesData(v.asBytes())
		e.line("i32.const 0")
		e.linef("i32.const %d", len(v.asBytes()))
		e.linef("array.new_data %s %s", watTypeBytes, seg)
		return
	}
	if base, args, ok := typeApplication(typ); ok && base == "Option" && len(args) == 1 {
		if v.asChoice().variant == 0 {
			e.line("struct.new " + watTypeNone)
			return
		}
		e.emitConstValue(pos, v.asChoice().fields[0], args[0])
		e.line("struct.new " + watSomeType(watSpecOf(args[0])))
		return
	}
	if fields, ok := inlineRecordFields(typ); ok {
		if v.asRecord() == nil {
			watFence(pos, string(typ))
		}
		for i, field := range fields {
			e.emitConstValue(pos, v.asRecord().fields[i], field.typ)
		}
		e.line("struct.new " + watInlineName(typ))
		return
	}
	if v.asList() != nil {
		e.constList(pos, v.asList().items, typ)
		return
	}
	if v.asMap() != nil {
		e.constMap(pos, v.asMap(), typ)
		return
	}
	r := e.byID[string(typ)]
	if r == nil {
		watFence(pos, string(typ))
	}
	if r.choice {
		variant := v.asChoice().variant
		e.variantPadding(variant)
		for i, f := range r.variants[variant].fields {
			e.emitConstValue(pos, v.asChoice().fields[i], f.typ)
		}
		e.line("struct.new " + watVariantName(r, variant))
		return
	}
	for i, f := range r.fields {
		e.emitConstValue(pos, v.asRecord().fields[i], f.typ)
	}
	e.line("struct.new " + watRecordName(r))
}

// variantPadding pushes variant i's leading i64 padding and discriminant.
func (e *watEmitter) variantPadding(i int) {
	for d := 0; d < i; d++ {
		e.line("i64.const 0")
	}
	e.linef("i32.const %d", i)
}

func (e *watEmitter) listLiteral(x *expression) {
	_, inner, _ := collectionInner(x.typ)
	unit := isUnitValue(inner)
	e.listOf(len(x.args), inner, func(i int) {
		e.expr(x.args[i])
		if unit {
			e.line("ref.null eq")
		}
	})
}

// listOf builds a list of count elements, each pushed by element.
func (e *watEmitter) listOf(count int, inner valueType, element func(int)) {
	array := watArrType(watSpecOf(inner))
	if count > watMaxNewFixed {
		// Too many to hold on the stack for array.new_fixed: fill one
		// slot at a time. Every element spec is defaultable.
		items := e.temp("list"+e.nextID(), "(ref null "+array+")")
		e.linef("i32.const %d", count)
		e.linef("array.new_default %s", array)
		e.line("local.set " + items)
		for i := 0; i < count; i++ {
			e.line("local.get " + items)
			e.linef("i32.const %d", i)
			element(i)
			e.linef("array.set %s", array)
		}
		e.line("local.get " + items)
		e.line("ref.as_non_null")
	} else {
		for i := 0; i < count; i++ {
			element(i)
		}
		e.linef("array.new_fixed %s %d", array, count)
	}
	e.linef("i32.const %d", count)
	e.line("i32.const 0")
	e.line("struct.new " + watListType(watSpecOf(inner)))
}

// mapKeySpec is a map key's specialization: Int → i64, Bool → i32,
// String → str (DESIGN-M2 §3a); the checker allows only these key types.
func mapKeySpec(t valueType) watMapKey {
	switch t {
	case intType:
		return watMapKeyI64
	case boolType:
		return watMapKeyI32
	}
	return watMapKeyStr
}

// mapKeyArrType is the keys-array type of one key specialization.
func mapKeyArrType(k watMapKey) string {
	if k == watMapKeyStr {
		return watTypeArrStr
	}
	return watArrType(watSpec(k))
}

// mapSpecs is the repr pair of a map.* call's receiver (params[0]).
func (e *watEmitter) mapSpecs(x *expression) (watMapKey, watSpec) {
	keyType, valType, _ := mapTypes(x.inputType)
	return mapKeySpec(keyType), watSpecOf(valType)
}

// setSpecs is the repr pair of a set.* call's receiver: the degenerate
// map, so the payload spec is always ref with null payloads.
func (e *watEmitter) setSpecs(x *expression) (watMapKey, watSpec) {
	elemType, _ := setTypes(x.inputType)
	return mapKeySpec(elemType), watSpecRef
}

// mapLiteral builds an empty map of the contextually checked repr pair,
// then puts each pair left to right — key first, then value — so duplicate
// constant keys behave as put (overwrite in place, DESIGN-M2 §3c).
func (e *watEmitter) mapLiteral(x *expression) {
	keyType, valType, _ := mapTypes(x.typ)
	k, v := mapKeySpec(keyType), watSpecOf(valType)
	m := e.temp("map"+e.nextID(), nullableRef("(ref "+watMapType(k, v)+")"))
	e.line("call " + watMapNew(k, v))
	e.line("local.set " + m)
	for i := 0; i < len(x.args); i += 2 {
		e.line("local.get " + m)
		e.line("ref.as_non_null")
		e.expr(x.args[i])
		e.expr(x.args[i+1])
		if isUnitValue(valType) {
			e.line("ref.null eq")
		}
		e.line("call " + watMapPut(k, v))
		e.line("local.set " + m) // put passes the same map through
	}
	e.line("local.get " + m)
	e.line("ref.as_non_null")
}

func (e *watEmitter) binaryExpr(x *expression) {
	switch x.text {
	case "and", "or":
		// Short-circuit on a tee'd left operand: false and b → 0,
		// true or b → 1 (Bool values are always 0/1 here).
		t := e.temp("bool", "i32")
		e.expr(x.left)
		e.line("local.tee " + t)
		e.line("if (result i32)")
		e.depth++
		if x.text == "or" {
			e.line("i32.const 1") // true or b → true
		} else {
			e.expr(x.right) // true and b → b
		}
		e.depth--
		e.line("else")
		e.depth++
		if x.text == "or" {
			e.expr(x.right) // false or b → b
		} else {
			e.line("i32.const 0") // false and b → false
		}
		e.depth--
		e.line("end")
	case "==", "!=":
		e.expr(x.left)
		e.expr(x.right)
		if hasEqualityHelper(x.left.typ) {
			e.line("call " + watEqName(x.left.typ))
			if x.text == "!=" {
				e.line("i32.eqz")
			}
			return
		}
		switch x.left.typ {
		case intType:
			if x.text == "==" {
				e.line("i64.eq")
			} else {
				e.line("i64.ne")
			}
		case boolType:
			if x.text == "==" {
				e.line("i32.eq")
			} else {
				e.line("i32.ne")
			}
		case stringType:
			e.line("call " + watStrEq)
			if x.text == "!=" {
				e.line("i32.eqz")
			}
		case bytesType:
			e.line("call " + watBytesEq)
			if x.text == "!=" {
				e.line("i32.eqz")
			}
		}
	case "<", "<=", ">", ">=":
		op := map[string]string{"<": "lt_s", "<=": "le_s", ">": "gt_s", ">=": "ge_s"}[x.text]
		e.expr(x.left)
		e.expr(x.right)
		e.line("i64." + op)
	case "+":
		if x.typ == stringType {
			// The string-context Int exception renders an Int operand the
			// way int.to-string does (eval.binary).
			e.expr(x.left)
			if x.left.typ == intType {
				e.line("call " + watIntToString)
			}
			e.expr(x.right)
			if x.right.typ == intType {
				e.line("call " + watIntToString)
			}
			e.line("call " + watStrConcat)
			return
		}
		e.expr(x.left)
		e.expr(x.right)
		e.line("call " + watAdd)
	case "-":
		e.expr(x.left)
		e.expr(x.right)
		e.line("call " + watSub)
	case "*":
		e.expr(x.left)
		e.expr(x.right)
		e.line("call " + watMul)
	case "/":
		e.expr(x.left)
		e.expr(x.right)
		e.line("call " + watDiv)
	case "%":
		e.expr(x.left)
		e.expr(x.right)
		e.line("call " + watRem)
	default:
		watFence(x.pos, x.text)
	}
}

func (e *watEmitter) unaryExpr(x *expression) {
	e.expr(x.left)
	switch x.text {
	case "not":
		e.line("i32.eqz")
	case "-":
		e.line("call " + watNeg)
	default:
		watFence(x.pos, x.text)
	}
}

// fieldExpr emits the postfix field chain after any postfix receiver —
// xs[0].a.b — walking struct.gets exactly like nameExpr's dotted path.
func (e *watEmitter) fieldExpr(x *expression) {
	e.expr(x.left)
	t := x.left.typ
	for at, idx := range x.fields {
		var structName string
		var fieldType valueType
		if fields, ok := inlineRecordFields(t); ok {
			structName = watInlineName(t)
			fieldType = fields[idx].typ
		} else {
			r := e.byID[string(t)]
			if r == nil || r.choice {
				watFence(x.pos, string(t))
			}
			structName = watRecordName(r)
			fieldType = r.fields[idx].typ
		}
		if at == len(x.fields)-1 {
			if fieldType == unitType {
				e.line("drop")
				return // a Unit field carries no value
			}
			e.linef("struct.get %s $f%d", structName, idx)
			e.assertNonNull(fieldType)
			return
		}
		e.linef("struct.get %s $f%d", structName, idx)
		t = fieldType
	}
}

// indexExpr emits a plain list/array read (or a map lookup returning an
// Option); the checked List read is a Result helper (DESIGN-M4 §4) while
// checked Array reads and all checked writes stay fenced.
func (e *watEmitter) sliceExpr(x *expression) {
	if x.left.typ == bytesType {
		e.expr(x.left)
		if x.args[0] != nil {
			e.expr(x.args[0])
		} else {
			e.line("i64.const 0")
		}
		if x.args[1] != nil {
			e.expr(x.args[1])
		} else {
			e.line("i64.const 9223372036854775807")
		}
		e.line("call " + watBytesSlice)
		return
	}
	_, inner, _ := collectionInner(x.left.typ)
	e.expr(x.left)
	if x.args[0] != nil {
		e.expr(x.args[0])
	} else {
		e.line("i64.const 0")
	}
	if x.args[1] != nil {
		e.expr(x.args[1])
	} else {
		e.line("i64.const 9223372036854775807")
	}
	e.line("call " + watListSlice(watSpecOf(inner)))
}

func (e *watEmitter) indexExpr(x *expression) {
	if x.left.typ == bytesType {
		e.expr(x.left)
		e.expr(x.args[0])
		if x.checkedIndex {
			e.line("call " + watBytesAtChecked)
			e.stamp("bytes.at", x.pos)
		} else {
			e.line("call " + watBytesAtPlain)
		}
		return
	}
	if keyType, valType, isMap := mapTypes(x.left.typ); isMap {
		// a lookup is never checked: a catch behind it takes the Option (#520)
		k, v := mapKeySpec(keyType), watSpecOf(valType)
		e.expr(x.left)
		e.expr(x.args[0])
		e.line("call " + watMapLookup(k, v)) // Option as a plain eq reference
		return
	}
	if x.checkedIndex {
		kind, inner, ok := collectionInner(x.left.typ)
		if !ok {
			watFence(x.pos, string(x.left.typ))
		}
		if kind != "List" {
			watFence(x.pos, "checked index reads") // arrays stay fenced (§4)
		}
		e.expr(x.left)
		e.expr(x.args[0])
		e.line("call " + watListGetChecked(watSpecOf(inner)))
		e.stamp("list.index", x.pos)
		return
	}
	kind, inner, ok := collectionInner(x.left.typ)
	if !ok {
		watFence(x.pos, string(x.left.typ))
	}
	spec := watSpecOf(inner)
	e.expr(x.left)
	if kind == "List" {
		e.expr(x.args[0])
		e.line("call " + watListGet(spec))
	} else {
		for _, a := range x.args {
			e.expr(a)
		}
		e.linef("array.new_fixed %s %d", watTypeArrI64, len(x.args))
		e.line("call " + watArrayGet(spec))
	}
	if spec == watSpecRef && !isUnitValue(inner) {
		e.castFromEqref(inner)
	}
}

// indexWrite emits a plain indexed write (`xs[i] = v` or `m[k] = v`).
func (e *watEmitter) indexWrite(x *expression) {
	idx := x.left
	if keyType, valType, isMap := mapTypes(idx.left.typ); isMap {
		// = put with operation map.set: the helper guards, then overwrites
		// or appends; the write itself is Unit, so put's pass-through map
		// ref is dropped (DESIGN-M2 §3b).
		k, v := mapKeySpec(keyType), watSpecOf(valType)
		e.expr(idx.left)
		e.expr(idx.args[0])
		e.expr(x.right)
		if isUnitValue(valType) {
			e.line("ref.null eq")
		}
		e.line("call " + watMapPut(k, v))
		e.line("drop")
		return
	}
	kind, inner, ok := collectionInner(idx.left.typ)
	if !ok {
		watFence(x.pos, string(idx.left.typ))
	}
	e.expr(idx.left) // receiver, then indices, then the value (eval order)
	if kind == "List" {
		e.expr(idx.args[0])
		e.expr(x.right)
		e.line("call " + watListSet(watSpecOf(inner)))
		return
	}
	for _, a := range idx.args {
		e.expr(a)
	}
	e.linef("array.new_fixed %s %d", watTypeArrI64, len(idx.args))
	e.expr(x.right)
	if isUnitValue(inner) {
		e.line("ref.null eq")
	}
	e.line("call " + watArraySet(watSpecOf(inner)))
}

// addBytesData interns a non-empty const Bytes payload into a passive data
// segment and returns its WAT identifier.
func (e *watEmitter) addBytesData(data []byte) string {
	if e.bytesDataIdx == nil {
		e.bytesDataIdx = map[string]string{}
	}
	key := string(data)
	if name, ok := e.bytesDataIdx[key]; ok {
		return name
	}
	name := fmt.Sprintf("$zbytes_%d", len(e.bytesData))
	e.bytesDataIdx[key] = name
	e.bytesData = append(e.bytesData, watBytesSeg{name: name, data: append([]byte(nil), data...)})
	return name
}

// watQuoteBytes formats raw bytes as a WAT byte string literal.
func watQuoteBytes(data []byte) string {
	const hex = "0123456789abcdef"
	var b strings.Builder
	b.Grow(len(data) + 2)
	b.WriteByte('"')
	for _, c := range data {
		if c >= 0x20 && c <= 0x7e && c != '"' && c != '\\' {
			b.WriteByte(c)
		} else {
			b.WriteByte('\\')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&0x0f])
		}
	}
	b.WriteByte('"')
	return b.String()
}

// isUnitValue reports whether t is Unit (no WAT value).
func isUnitValue(t valueType) bool { return t == unitType }

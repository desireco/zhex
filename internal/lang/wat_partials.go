package lang

import (
	"fmt"
	"slices"
	"strings"
)

// watCarriesChecked lists the checked collection operations compiled
// WebAssembly emits in both forms; the others fence their try/catch form.
func watCarriesChecked(name string) bool {
	switch name {
	case "bytes.at", "bytes.concat", "buffer.line", "buffer.set-line":
		return true
	}
	return false
}

func (e *watEmitter) call(x *expression) {
	e.pos = x.pos
	if x.checkedCollection && !watCarriesChecked(x.text) {
		watFence(x.pos, "checked "+x.text)
	}
	if x.partial {
		e.partialCreation(x)
		return
	}
	if x.binding != nil {
		e.closureInvoke(x)
		return
	}
	if x.normalized && len(x.sourceArgs) > 0 {
		// The same call is written out again wherever a default holds it, so
		// its arguments come back once this one is done.
		placed := x.args
		defer func() { x.args = placed }()
		e.prepareNormalizedCall(x)
	}
	if x.record != nil {
		e.constructorCall(x)
		return
	}
	if x.word != nil {
		e.wordCall(x)
		return
	}
	e.builtinCall(x)
	if isResult(x.typ) || x.checkedCollection {
		e.stamp(x.text, x.pos)
	}
}

// watReprType is the WAT type of one element repr in a closure signature:
// closures are repr-level (DESIGN-M2 §4a), so ref params/results are
// (ref null eq) and the thunk casts to concrete types where types are known.
func watReprType(s watSpec) string {
	switch s {
	case watSpecI64:
		return "i64"
	case watSpecI32:
		return "i32"
	}
	return "(ref null eq)"
}

// boxEnv boxes a captured value for the closure env array: Int as
// $zhex_some_i64, Bool as i31, Unit pushes null (there is no value to box),
// every other repr is the reference itself (DESIGN-M2 §4b, M1 payload boxing).
func (e *watEmitter) boxEnv(t valueType) {
	switch t {
	case intType, durationType:
		e.line("struct.new " + watSomeType(watSpecI64))
	case boolType:
		e.line("ref.i31")
	case unitType:
		e.line("ref.null eq")
	}
}

// envGet pushes env slot i of the closure in $clo and unboxes it to type t.
func (e *watEmitter) envGet(i int, t valueType) {
	e.line("local.get $clo")
	e.line("struct.get " + watTypeClosure + " $env")
	e.line("ref.as_non_null")
	e.linef("i32.const %d", i)
	e.line("array.get " + watTypeArrRef)
	e.unboxPayload(t)
}

func (e *watEmitter) emitBuiltinDefault(arg *expression) {
	d, ok := builtinTrailingDefaults[arg.text]
	if !ok || len(d.values) == 0 {
		watFence(arg.pos, "built-in parameter defaults")
	}
	first := d.arity - len(d.values)
	index := arg.defaultIndex - first
	if index < 0 || index >= len(d.values) {
		watFence(arg.pos, "built-in parameter defaults")
	}
	v := d.values[index]
	switch d.kind {
	case intType:
		if !v.number.Fits64() {
			watFence(arg.pos, "integers beyond the signed 64-bit range")
		}
		e.linef("i64.const %d", v.number.AsInt64())
	case stringType:
		e.stringConst(v.text)
	case errorDetailsType:
		e.line("call $zhex_map_new_str_ref")
	default:
		if v.boolean {
			e.line("i32.const 1")
		} else {
			e.line("i32.const 0")
		}
	}
}

// prepareNormalizedCall evaluates a named call's supplied arguments in
// source order, then its defaults in parameter order, into parameter-order
// locals; the call's arguments are then replaced by loads from those locals so
// every target emitter keeps its parameter-order call shape without changing
// the order of effects.
func (e *watEmitter) prepareNormalizedCall(x *expression) {
	temps := make([]string, len(x.args))
	prefix, ctorID := "narg", ""
	if x.record != nil && !x.record.choice {
		prefix, ctorID = "ctor", e.nextID()
	}
	nextKey := func(i int) string {
		if ctorID != "" {
			return fmt.Sprintf("%s%s_%d", prefix, ctorID, i)
		}
		return fmt.Sprintf("%s%s_%d", prefix, e.nextID(), i)
	}
	for k, src := range x.sourceArgs {
		idx := x.sourceParams[k]
		if src.kind == "hole" {
			continue
		}
		typ := x.args[idx].typ
		if typ == "" {
			typ = src.typ
		}
		e.expr(src)
		if typ == unitType {
			continue
		}
		temp := e.temp(nextKey(idx), e.watLocalType(typ))
		e.line("local.set " + temp)
		temps[idx] = temp
	}
	for i, arg := range x.args {
		if arg.kind != "default" {
			continue
		}
		typ := arg.typ
		if typ == "" {
			typ = x.args[i].typ
		}
		e.expr(arg)
		if typ == unitType {
			continue
		}
		temp := e.temp(nextKey(i), e.watLocalType(typ))
		e.line("local.set " + temp)
		temps[i] = temp
	}
	replaced := make([]*expression, len(x.args))
	for i, arg := range x.args {
		typ := arg.typ
		if temps[i] != "" {
			replaced[i] = &expression{kind: "wat-local", pos: arg.pos, end: arg.end, typ: typ, text: temps[i]}
		} else {
			replaced[i] = &expression{kind: "wat-noop", pos: arg.pos, end: arg.end, typ: typ}
		}
	}
	x.args = replaced
}

// partialCreation emits a closure value at a partial site: the supplied
// arguments evaluate left to right (holes skipped, standing as null slots)
// into an env array of target arity, paired with a site-local thunk
// (DESIGN-M2 §4b). Since M4 the target may be a closure binding
// (re-partial application): the callee evaluates first, the env array gains
// one slot carrying the target closure ref itself, and the thunk
// call_ref's the target through its own signature (DESIGN-M4 §3b). Unit
// results compile — the thunk and the target use the grid's void rows (§3a).
func (e *watEmitter) partialCreation(x *expression) {
	fnParams, fnResult, _ := functionTypeParts(x.typ)
	var paramTypes []valueType
	if x.binding != nil {
		paramTypes, _, _ = functionTypeParts(x.binding.typ)
	} else if x.word != nil {
		// Omitted trailing defaults are not captured in the env: the thunk
		// evaluates them afresh on each invocation (#534).
		for _, p := range x.word.params {
			paramTypes = append(paramTypes, p.typ)
		}
	} else {
		if !watThunkableBuiltin(x.text) {
			watFence(x.pos, x.text)
		}
		for _, a := range x.args {
			paramTypes = append(paramTypes, a.typ)
		}
	}
	id := e.nextID()
	env := e.temp("env"+id, nullableRef("(ref "+watTypeArrRef+")"))
	tgt := ""
	if x.binding != nil {
		// the callee evaluates first; its ref rides the env array's last slot
		tgt = e.temp("envt"+id, nullableRef("(ref "+watTypeClosure+")"))
		clo := e.callee(x)
		e.line("local.get " + clo)
		e.line("ref.as_non_null")
		e.line("local.set " + tgt)
	}
	if x.binding == nil && x.normalized && len(x.sourceArgs) > 0 {
		captured := make([]string, len(x.args))
		for k, src := range x.sourceArgs {
			idx := x.sourceParams[k]
			if src.kind == "hole" || src.kind == "flow-value" {
				continue
			}
			e.expr(src)
			typ := x.args[idx].typ
			if typ == "" {
				typ = src.typ
			}
			if typ == unitType {
				continue
			}
			temp := e.temp(fmt.Sprintf("pcap%s_%d", e.nextID(), idx), e.watLocalType(typ))
			e.line("local.set " + temp)
			captured[idx] = temp
		}
		for i, a := range x.args {
			if a.kind == "hole" || a.kind == "default" || captured[i] == "" {
				e.line("ref.null eq")
				continue
			}
			e.line("local.get " + captured[i])
			e.assertNonNull(a.typ)
			e.boxEnv(a.typ)
		}
	} else {
		for _, a := range x.args {
			if a.kind == "hole" || a.kind == "default" {
				e.line("ref.null eq")
				continue
			}
			e.expr(a)
			e.boxEnv(a.typ)
		}
	}
	if x.binding != nil {
		e.line("local.get " + tgt)
		e.line("ref.as_non_null")
		e.linef("array.new_fixed %s %d", watTypeArrRef, len(x.args)+1)
	} else {
		e.linef("array.new_fixed %s %d", watTypeArrRef, len(x.args))
	}
	e.line("local.set " + env)
	thunk := fmt.Sprintf("$zcthunk%s", id)
	e.line("ref.func " + thunk)
	e.line("local.get " + env)
	e.line("ref.as_non_null")
	e.line("struct.new " + watTypeClosure)
	e.appendThunk(thunk, x, fnParams, fnResult, paramTypes)
}

// appendThunk builds the site-local thunk function: it takes the closure as
// its first parameter plus one parameter per hole, unboxes the captured env
// slots per the static target signature, and calls the target directly.
// Thunks are plain functions — the target word's own enter/leave keeps depth
// parity, and builtins never counted (DESIGN-M2 §4b).
func (e *watEmitter) appendThunk(name string, x *expression, fnParams []valueType, fnResult valueType, paramTypes []valueType) {
	savedB, savedDepth := e.b, e.depth
	savedLocals, savedCount := e.locals, e.localCount
	savedBindings, savedTemps := e.bindings, e.temps
	e.b.Reset()
	e.depth, e.locals, e.localCount = 1, nil, 0
	e.bindings, e.temps = map[*binding]string{}, map[string]string{}
	defer func() {
		e.b, e.depth = savedB, savedDepth
		e.locals, e.localCount = savedLocals, savedCount
		e.bindings, e.temps = savedBindings, savedTemps
	}()

	holeAt := map[int]int{} // arg index → thunk parameter index
	for i, p := range x.holes {
		holeAt[p] = i
	}
	params := []string{"(param $clo (ref " + watTypeClosure + "))"}
	for i, t := range fnParams {
		params = append(params, fmt.Sprintf("(param $a%d %s)", i, watReprType(watSpecOf(t))))
	}
	result := ""
	if !isUnitValue(fnResult) {
		result = watReprType(watSpecOf(fnResult))
	}
	tgt := ""
	if x.binding != nil {
		// the target closure rides env slot n; call_ref wants it as arg 0
		// ahead of the filled params (DESIGN-M4 §3b)
		tgt = e.temp("rp_tgt", nullableRef("(ref "+watTypeClosure+")"))
		e.line("local.get $clo")
		e.line("struct.get " + watTypeClosure + " $env")
		e.line("ref.as_non_null")
		e.linef("i32.const %d", len(paramTypes))
		e.line("array.get " + watTypeArrRef)
		e.line("ref.cast (ref " + watTypeClosure + ")")
		e.line("local.set " + tgt)
		e.line("local.get " + tgt)
		e.line("ref.as_non_null")
	}
	for i, t := range paramTypes {
		if at, isHole := holeAt[i]; isHole {
			if t == unitType {
				if x.word != nil {
					e.line("i32.const 0") // the word's Unit placeholder
					continue
				}
				e.line("ref.null eq") // a builtin's Unit argument
				continue
			}
			e.linef("local.get $a%d", at)
			e.castFromEqref(t)
			continue
		}
		if i < len(x.args) && x.args[i].kind == "default" {
			// A named call's omitted default runs when the partial is invoked.
			e.expr(x.args[i])
			if t == unitType {
				if x.word != nil {
					e.line("i32.const 0")
				} else {
					e.line("ref.null eq")
				}
			}
			continue
		}
		if x.word != nil && i >= len(x.args) {
			// An omitted trailing parameter default runs when the partial is
			// invoked, not when it is created (#534).
			def := x.word.params[i].defaultExpr
			if def == nil {
				watFence(x.pos, "word parameter defaults")
			}
			e.expr(def)
			if t == unitType {
				e.line("i32.const 0")
			}
			continue
		}
		if t == unitType {
			if x.word != nil {
				e.line("i32.const 0")
				continue
			}
			e.line("ref.null eq")
			continue
		}
		e.envGet(i, t)
	}
	if x.word != nil {
		e.line("call " + watWordName(x.word))
	} else if x.binding != nil {
		// re-partial: the filled args and the target (arg 0) are on the
		// stack; call_ref through the target's own signature (§3b)
		targetParams, targetResult, _ := functionTypeParts(x.binding.typ)
		specs := make([]watSpec, len(targetParams))
		for i, p := range targetParams {
			specs[i] = watSpecOf(p)
		}
		cloSpec := watSpecOf(targetResult)
		if isUnitValue(targetResult) {
			cloSpec = watCloVoid
		}
		cloName := e.cloType(specs, cloSpec)
		e.line("local.get " + tgt)
		e.line("ref.as_non_null")
		e.line("struct.get " + watTypeClosure + " $fn")
		e.line("ref.cast (ref " + cloName + ")")
		e.line("call_ref " + cloName)
		if !isUnitValue(targetResult) {
			e.castFromEqref(targetResult)
		}
	} else {
		e.partialThunk = true
		e.builtinCore(x)
		if isResult(fnResult) {
			e.stamp(x.text, x.pos)
		}
		e.partialThunk = false
	}
	e.thunks = append(e.thunks, e.funcText(name, params, result))
	e.thunkNames = append(e.thunkNames, name)
}

// cloType names a function value's signature. The preludes hold those of up to
// two parameters; the program writes out the longer ones it uses (#543).
func (e *watEmitter) cloType(params []watSpec, result watSpec) string {
	name := watCloType(params, result)
	if len(params) > 2 && !slices.ContainsFunc(e.cloTypes, func(row string) bool { return strings.HasPrefix(row, "(type "+name+" ") }) {
		row := "(type " + name + " (func (param (ref " + watTypeClosure + "))"
		for _, p := range params {
			row += " (param " + watReprType(p) + ")"
		}
		if result != watCloVoid {
			row += " (result " + watReprType(result) + ")"
		}
		e.cloTypes = append(e.cloTypes, row+"))")
	}
	return name
}

func (e *watEmitter) emitCloTypes(out *strings.Builder) {
	if len(e.cloTypes) > 0 {
		fmt.Fprintf(out, "\n;; function values of three parameters and more\n%s\n", strings.Join(e.cloTypes, "\n"))
	}
}

// closureInvoke emits a fully-applied call of a bound closure: the closure
// itself is argument 0, the args follow, then the typed funcref and call_ref
// (DESIGN-M2 §4c; stack order — the funcref is call_ref's last operand).
// A Unit result casts to the grid's void row and leaves nothing behind
// (DESIGN-M4 §3a).
func (e *watEmitter) closureInvoke(x *expression) {
	fnParams, fnResult, _ := functionTypeParts(x.binding.typ)
	specs := make([]watSpec, len(fnParams))
	for i, p := range fnParams {
		specs[i] = watSpecOf(p)
	}
	cloSpec := watSpecOf(fnResult)
	if isUnitValue(fnResult) {
		cloSpec = watCloVoid
	}
	cloName := e.cloType(specs, cloSpec)
	clo := e.callee(x)
	e.line("local.get " + clo)
	e.line("ref.as_non_null")
	for _, arg := range x.args {
		e.expr(arg)
		if isUnitValue(arg.typ) {
			e.line("ref.null eq") // Unit has no value; the eq param carries null
		}
	}
	e.markInvocation(x.pos)
	e.line("local.get " + clo)
	e.line("struct.get " + watTypeClosure + " $fn")
	e.line("ref.cast (ref " + cloName + ")")
	e.line("call_ref " + cloName)
	if !isUnitValue(fnResult) {
		e.castFromEqref(fnResult)
	}
}

// watThunkableBuiltin reports whether a builtin partial can be thunked: the
// emitter-supported text family plus int.to-string and print (the §3a
// flagship Unit-closure witness `print _`; others fence by name).
func watThunkableBuiltin(text string) bool {
	switch text {
	case "text.reverse", "text.length", "text.slice", "text.index-of", "text.contains",
		"text.upper", "text.lower", "text.trim", "text.split", "text.lines", "text.join", "text.replace",
		"text.replace-once", "text.between",
		"text.starts-with", "text.ends-with", "text.line-count", "text.word-count", "list.contains",
		"text.to-int", "int.to-string", "int.mod-floor", "print", "console.write", "list.slice",
		"bytes.empty", "bytes.from-list", "bytes.to-list", "bytes.length", "bytes.at",
		"bytes.slice", "bytes.concat", "bytes.from-utf8", "bytes.to-utf8", "bytes.to-utf8-lossy",
		"file.write-bytes", "map.get",
		"json.field", "json.at", "json.text", "json.int", "json.bool", "json.list", "json.object",
		"buffer.add-line", "buffer.append", "buffer.append-bytes", "buffer.clear",
		"buffer.line-count", "buffer.line", "buffer.set-line", "buffer.to-text",
		"buffer.to-bytes", "buffer.to-text-lossy", "buffer.byte-length",
		"error.new", "error.wrap", "error.cause", "error.code", "error.message",
		"error.detail", "error.operation", "error.file", "error.line", "error.column",
		"value.show":
		return true
	}
	return false
}

func (e *watEmitter) wordCall(x *expression) {
	w := x.word
	// Omitted trailing parameters expand their declared defaults inline at
	// the call site, afresh on each call (#534); the checker guarantees
	// every omitted parameter has one.
	for i, p := range w.params {
		if i < len(x.args) {
			e.expr(x.args[i])
		} else {
			if p.defaultExpr == nil {
				watFence(x.pos, "word parameter defaults")
			}
			e.expr(p.defaultExpr)
		}
		if p.typ == unitType {
			e.line("i32.const 0") // Unit parameter placeholder (§2)
		}
	}
	e.line("call " + watWordName(w))
}

// constructorCall builds records (positional or all-named; named arguments
// evaluate in source order, stored in field order) and choice variants.
func (e *watEmitter) constructorCall(x *expression) {
	r := x.record
	if r.choice {
		if r == builtinOption {
			if x.variant == 0 {
				e.line("struct.new " + watTypeNone)
				return
			}
			payload := x.typeArg
			if payload == "" {
				for _, a := range x.args {
					if a.kind != "flow-value" {
						payload = a.typ
						break
					}
				}
			}
			e.expr(x.args[len(x.args)-1])
			if payload == unitType {
				e.line("ref.null eq")
			}
			e.line("struct.new " + watSomeType(watSpecOf(payload)))
			return
		}
		v := &r.variants[x.variant]
		e.variantPadding(x.variant)
		for i := range v.fields {
			e.expr(x.args[i])
			if v.fields[i].typ == unitType {
				e.line("ref.null eq")
			}
		}
		e.line("struct.new " + watVariantName(r, x.variant))
		return
	}
	// Omitted trailing fields expand their declared defaults inline at the
	// constructor call, afresh per record (#534); inside a json/xml def
	// thunk that expansion is still lazy because the thunk itself is.
	if len(x.argNames) == 0 {
		for i := range r.fields {
			if i < len(x.args) {
				e.expr(x.args[i])
			} else {
				e.expr(r.fields[i].defaultExpr)
			}
			if r.fields[i].typ == unitType {
				e.line("ref.null eq")
			}
		}
		e.line("struct.new " + watRecordName(r))
		return
	}
	// All-named: evaluate in source order into per-field temporaries, then
	// build the struct in declaration order (eval evaluates args, then
	// scatters them through argFields).
	at := make([]int, len(r.fields))
	for j, field := range x.argFields {
		at[field] = j
	}
	tmps := make([]string, len(r.fields))
	for j, arg := range x.args {
		field := x.argFields[j]
		e.expr(arg)
		if r.fields[field].typ == unitType {
			continue
		}
		tmps[field] = e.temp(fmt.Sprintf("ctor%s_%d", e.nextID(), field), e.watLocalType(r.fields[field].typ))
		e.line("local.set " + tmps[field])
	}
	for i := range r.fields {
		if r.fields[i].typ == unitType {
			e.line("ref.null eq")
			continue
		}
		if tmps[i] != "" {
			e.line("local.get " + tmps[i])
		} else {
			e.expr(r.fields[i].defaultExpr)
		}
	}
	e.line("struct.new " + watRecordName(r))
}

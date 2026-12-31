package lang

import (
	"fmt"
	"strconv"
	"strings"
)

// isFallibleCall reports whether x is a call to a word with an inferred
// effective Result signature (the (value, error) Go shape).
func isFallibleCall(x *expression) bool {
	return x.kind == "call" && x.word != nil && x.word.inferred && x.binding == nil && !x.partial
}

func (e *nativeEmitter) defaultValueExpr(arg *expression) string {
	if arg.left != nil {
		return e.expr(arg.left)
	}
	d, ok := builtinTrailingDefaults[arg.text]
	if !ok || len(d.values) == 0 {
		nativeFence(arg.pos, "built-in parameter defaults")
	}
	first := d.arity - len(d.values)
	index := arg.defaultIndex - first
	if index < 0 || index >= len(d.values) {
		nativeFence(arg.pos, "built-in parameter defaults")
	}
	v := d.values[index]
	switch d.kind {
	case intType:
		if v.number.Fits64() {
			return fmt.Sprintf("zhexrt.I64(%d)", v.number.AsInt64())
		}
		return fmt.Sprintf("zhexrt.Int{Lo: %d, Hi: %d}", v.number.Lo, v.number.Hi)
	case stringType:
		return strconv.Quote(v.text)
	case boolType:
		if v.boolean {
			return "true"
		}
		return "false"
	case errorDetailsType:
		return "zhexrt.NewMap[string, string]()"
	}
	nativeFence(arg.pos, "built-in parameter defaults")
	return ""
}

// nativeCallArgs evaluates a normalized call's supplied arguments in source
// order, then omitted defaults in parameter order, returning one value per
// parameter. Each value is materialized in a temp so parameter order never
// changes the order of side effects.
func (e *nativeEmitter) nativeCallArgs(x *expression) []string {
	values := make([]string, len(x.args))
	for k, src := range x.sourceArgs {
		idx := x.sourceParams[k]
		if src.kind == "hole" {
			continue
		}
		if src.kind == "flow-value" {
			values[idx] = e.flowFirst
			continue
		}
		temp := e.temp()
		e.pre("%s := %s", temp, e.expr(src))
		values[idx] = temp
	}
	for i, arg := range x.args {
		if arg.kind != "default" {
			continue
		}
		temp := e.temp()
		e.pre("%s := %s", temp, e.defaultValueExpr(arg))
		values[i] = temp
	}
	return values
}

// callValue emits a user-word call: pure words are plain expressions;
// fallible words materialize a (value, error) pair. Word parameter
// defaults evaluate inline at the call site (they are closed
// expressions).
func (e *nativeEmitter) callValue(x *expression) (v, errv string) {
	var args []string
	if len(x.sourceArgs) > 0 {
		args = e.nativeCallArgs(x)
	} else {
		arguments := append([]*expression(nil), x.args...)
		for i := len(arguments); i < len(x.word.params); i++ {
			defaultExpr := x.word.params[i].defaultExpr
			if defaultExpr == nil {
				nativeFence(x.pos, "word parameter defaults")
			}
			arguments = append(arguments, defaultExpr)
		}
		args = e.exprs(arguments)
	}
	args = append(args, e.posVar(x.pos))
	call := fmt.Sprintf("%s(%s)", e.wordAt(x.word, x.pos), strings.Join(args, ", "))
	if !x.word.inferred {
		return call, ""
	}
	v, errv = e.temp(), e.temp()
	e.pre("%s, %s := %s", v, errv, call)
	return v, errv
}

// callArgs emits the argument expressions in order, substituting the flow
// cursor for the synthetic flow-value placeholder.
func (e *nativeEmitter) callArgs(x *expression) []string {
	var arguments []*expression
	for _, arg := range x.args {
		if arg.kind != "hole" {
			arguments = append(arguments, arg)
		}
	}
	return e.exprs(arguments)
}

func (e *nativeEmitter) call(x *expression) string {
	if x.partial {
		return e.partialExpr(x)
	}
	if x.binding != nil {
		// a captured function value invoked with the call's arguments
		callee := e.calleeRef(x)
		args := e.callArgs(x)
		return e.bindingCall(x, callee, args)
	}
	if x.record != nil {
		if x.record.choice {
			return e.choiceConstructor(x.record, x.variant, e.callArgs(x), x)
		}
		return e.recordConstructor(x)
	}
	if x.text == "fail" {
		// fail(code, message) leaves the word with err(error.new(...)):
		// stage the error, then take the same early-error return a
		// propagating try takes. The call text returned here is the
		// unreachable placeholder statement value positions emit.
		var args []string
		if len(x.sourceArgs) > 0 {
			args = e.nativeCallArgs(x)
		} else {
			args = e.callArgs(x)
		}
		call := fmt.Sprintf("zhexrt.ErrorNew(%s, %s, %s, nil)", e.posVar(x.pos), args[0], args[1])
		temp := e.temp()
		e.pre("%s := %s", temp, call)
		e.failReturn(temp)
		return call
	}
	if x.word != nil {
		v, errv := e.callValue(x)
		if errv == "" {
			return v
		}
		// plain context: the call's value is its Result
		return fmt.Sprintf("zhexrt.Result[%s]{Value: %s, Err: %s}", e.goType(x.pos, x.word.success), v, errv)
	}
	return e.builtin(x)
}

// choiceConstructor builds one variant: Option and Json map to zhexrt
// literals, user choices to the generated struct.
func (e *nativeEmitter) choiceConstructor(r *recordType, variant int, args []string, x *expression) string {
	if r == builtinOption {
		if variant == 0 {
			return fmt.Sprintf("zhexrt.None[%s]()", e.goType(x.pos, e.optionInner(x.typ)))
		}
		return fmt.Sprintf("zhexrt.Some(%s)", args[0])
	}
	if r == builtinJSON {
		switch variant {
		case 0:
			return "&zhexrt.Json{Kind: 0}"
		case 1:
			return fmt.Sprintf("&zhexrt.Json{Kind: 1, Bool: %s}", args[0])
		case 2, 3:
			return fmt.Sprintf("&zhexrt.Json{Kind: %d, Text: %s}", variant, args[0])
		case 4:
			return fmt.Sprintf("&zhexrt.Json{Kind: 4, List: %s}", args[0])
		default:
			return fmt.Sprintf("&zhexrt.Json{Kind: 5, Object: %s}", args[0])
		}
	}
	name := e.packageName("t:"+r.id(), r.id())
	if len(r.variants[variant].fields) == 0 {
		return fmt.Sprintf("&%s{tag: %d}", name, variant)
	}
	names := e.recordFieldNames(r)
	base := e.variantFieldBase(r, variant)
	var fields []string
	for i, arg := range args {
		fields = append(fields, fmt.Sprintf("%s: %s", names[base+i], arg))
	}
	return fmt.Sprintf("&%s{tag: %d, %s}", name, variant, strings.Join(fields, ", "))
}

// recordConstructor builds a record literal, positional or all-named,
// filling omitted trailing defaults inline (closed expressions).
func (e *nativeEmitter) recordConstructor(x *expression) string {
	r := x.record
	name := e.packageName("t:"+r.id(), r.id())
	if len(x.sourceArgs) > 0 {
		values := e.nativeCallArgs(x)
		fields := make([]string, 0, len(r.fields))
		for i := range r.fields {
			value := "nil"
			if i < len(values) {
				value = values[i]
			}
			fields = append(fields, e.recordFieldNames(r)[i]+": "+value)
		}
		return fmt.Sprintf("&%s{%s}", name, strings.Join(fields, ", "))
	}
	arguments := append([]*expression(nil), x.args...)
	indices := make([]int, 0, len(r.fields))
	present := make([]bool, len(r.fields))
	for i := range x.args {
		index := i
		if len(x.argNames) != 0 {
			index = x.argFields[i]
		}
		indices = append(indices, index)
		present[index] = true
	}
	for i, field := range r.fields {
		if present[i] {
			continue
		}
		if field.defaultExpr == nil {
			nativeFence(x.pos, "record field defaults")
		}
		arguments = append(arguments, field.defaultExpr)
		indices = append(indices, i)
	}
	values := e.exprs(arguments)
	fields := make([]string, 0, len(r.fields))
	for i, value := range values {
		index := indices[i]
		fields = append(fields, e.recordFieldNames(r)[index]+": "+value)
	}
	return fmt.Sprintf("&%s{%s}", name, strings.Join(fields, ", "))
}

// partialExpr turns a partial application into a Go closure: captured
// arguments evaluate once, in source order, at creation; holes become
// the closure's parameters in order.
func (e *nativeEmitter) partialExpr(x *expression) string {
	params, result, ok := functionTypeParts(x.typ)
	if !ok {
		nativeFence(x.pos, "partials without a function type")
	}
	if anyResult(params) {
		nativeFence(x.pos, "fallible partials")
	}
	if x.record != nil {
		nativeFence(x.pos, "constructor partials")
	}
	target := ""
	if x.binding != nil {
		target = e.temp()
		e.pre("%s := %s", target, e.calleeRef(x))
	}
	// evaluate the captured arguments once, in source order, at
	// creation: each lands in a temp the closure reads, so later
	// reassignment of a captured name never leaks in
	captured := make([]string, len(x.args))
	if len(x.sourceArgs) > 0 {
		for k, src := range x.sourceArgs {
			idx := x.sourceParams[k]
			if src.kind == "hole" || src.kind == "flow-value" {
				continue
			}
			temp := e.temp()
			e.pre("%s := %s", temp, e.expr(src))
			captured[idx] = temp
		}
	} else {
		for i, arg := range x.args {
			if arg.kind == "hole" || arg.kind == "default" {
				continue
			}
			temp := e.temp()
			e.pre("%s := %s", temp, e.expr(arg))
			captured[i] = temp
		}
	}
	// the closure's parameters are the holes in order; params lists the
	// RESULTING function's parameter types, so hole i maps to params[i]
	var paramNames []string
	var paramTypes []string
	for i := range x.holes {
		name := fmt.Sprintf("__a%d", i)
		paramNames = append(paramNames, name)
		paramTypes = append(paramTypes, name+" "+e.goType(x.pos, params[i]))
	}
	// Inside the closure the partial's own position is the invocation's.
	savedKey, savedUsed := e.invokedKey, e.invokedUsed
	e.invokedKey, e.invokedUsed = fmt.Sprintf("%s:%d:%d", x.pos.file, x.pos.line, x.pos.column), false
	defer func() { e.invokedKey, e.invokedUsed = savedKey, savedUsed }()
	savedPre := e.fn.pre
	e.fn.pre = &strings.Builder{}
	// splice holes, captured slots, and deferred defaults back into the call shape
	var callArgs []string
	holeAt := 0
	for i := range x.args {
		arg := x.args[i]
		if arg.kind == "hole" {
			callArgs = append(callArgs, paramNames[holeAt])
			holeAt++
			continue
		}
		if arg.kind == "default" {
			temp := e.temp()
			e.pre("%s := %s", temp, e.defaultValueExpr(arg))
			callArgs = append(callArgs, temp)
			continue
		}
		callArgs = append(callArgs, captured[i])
	}
	var body string
	if x.binding != nil {
		// a partial of a word that is held in a name: what the name holds now
		// is called later, whatever it holds then (#537)
		callPre := e.fn.pre.String()
		e.fn.pre = savedPre
		body = callPre + fmt.Sprintf("return %s(%s)", target, strings.Join(callArgs, ", "))
	} else if x.word != nil {
		name := e.packageName(wordKey(x.word), wordGoName(x.word))
		for i := len(callArgs); i < len(x.word.params); i++ {
			if x.word.params[i].defaultExpr == nil {
				nativeFence(x.pos, "word parameter defaults")
			}
			temp := e.temp()
			e.pre("%s := %s", temp, e.expr(x.word.params[i].defaultExpr))
			callArgs = append(callArgs, temp)
		}
		callArgs = append(callArgs, e.posVar(x.pos))
		defaultPre := e.fn.pre.String()
		e.fn.pre = savedPre
		if x.word.inferred {
			body = defaultPre + fmt.Sprintf("__v, __e := %s(%s)\nreturn zhexrt.Result[%s]{Value: __v, Err: __e}", name, strings.Join(callArgs, ", "), e.goType(x.pos, x.word.success))
		} else {
			body = defaultPre + fmt.Sprintf("return %s(%s)", name, strings.Join(callArgs, ", "))
		}
	} else {
		// Builtin preambles (print over an inline record allocates a temp)
		// reference the closure's hole parameters, so they belong inside
		// the closure body, not in the enclosing function.
		call := e.builtinCall(x, callArgs)
		builtinPre := e.fn.pre.String()
		e.fn.pre = savedPre
		if call == "" {
			nativeFence(x.pos, x.text+" partials")
		}
		if isCheckedCollectionOperation(x.text) && !x.checkedCollection {
			// the plain form of a checked operation: the closure hardens
			// the failure
			body = builtinPre + fmt.Sprintf("__r := %s\nif __r.Err != nil {\n	panic(__r.Err)\n}\nreturn __r.Value", call)
		} else {
			body = builtinPre + "return " + call
		}
	}
	if e.invokedUsed {
		body = "__at := zhexrt.InvokedAt()\n_ = __at\n" + body
	}
	return fmt.Sprintf("func(%s) %s {\n%s\n}", strings.Join(paramTypes, ", "), e.goType(x.pos, result), body)
}

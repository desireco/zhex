package lang

import (
	"fmt"
	"strconv"
	"strings"
)

// stepValue emits one flow step receiving first as its first argument.
func (e *nativeEmitter) stepValue(step *expression, first string) string {
	prev := e.flowFirst
	e.flowFirst = first
	defer func() { e.flowFirst = prev }()
	return e.expr(step)
}

// flowExpr emits a one-line flow standing in expression position into a
// scratch buffer and hoists its statements into the enclosing expression's
// preamble, returning the temporary holding its result.
func (e *nativeEmitter) flowExpr(x *expression) string {
	out := ""
	if x.typ != unitType {
		out = e.temp()
		e.pre("var %s %s", out, e.goType(x.pos, x.typ))
	}
	savedB, savedPre := e.b, e.fn.pre
	e.b, e.fn.pre = strings.Builder{}, &strings.Builder{}
	e.emitFlow(x.statement, out)
	body := e.b.String() + e.fn.pre.String()
	e.b, e.fn.pre = savedB, savedPre
	e.fn.pre.WriteString(body)
	if out == "" {
		return "zhexrt.Unit{}"
	}
	return out
}

// ifExpr emits a one-line if into the enclosing preamble and returns the
// temporary holding the chosen value; the unchosen arm emits no code.
func (e *nativeEmitter) ifExpr(x *expression) string {
	out := ""
	if x.typ != unitType {
		out = e.temp()
		e.pre("var %s %s", out, e.goType(x.pos, x.typ))
	}
	savedB, savedPre := e.b, e.fn.pre
	e.b, e.fn.pre = strings.Builder{}, &strings.Builder{}
	e.emitIf(x.statement, out)
	body := e.b.String() + e.fn.pre.String()
	e.b, e.fn.pre = savedB, savedPre
	e.fn.pre.WriteString(body)
	if out == "" {
		return "zhexrt.Unit{}"
	}
	return out
}

// collectExpr emits a collect block into the enclosing preamble and returns
// the temporary holding the fresh list.
func (e *nativeEmitter) collectExpr(x *expression) string {
	_, inner, _ := collectionInner(x.typ)
	elemType := e.goType(x.pos, inner)
	out := e.temp()
	savedB, savedPre := e.b, e.fn.pre
	e.b, e.fn.pre = strings.Builder{}, &strings.Builder{}
	e.linef("%s := &zhexrt.List[%s]{}", out, elemType)
	e.collectEntries(x.entries, out, inner)
	body := e.b.String() + e.fn.pre.String()
	e.b, e.fn.pre = savedB, savedPre
	e.fn.pre.WriteString(body)
	return out
}

func (e *nativeEmitter) collectEntries(entries []*collectEntry, out string, inner valueType) {
	for _, entry := range entries {
		switch entry.kind {
		case "expression":
			v := e.expr(entry.expr)
			e.flushPre()
			e.linef("%s = zhexrt.CollectAppend(%s, %s, %s)", out, e.posVar(entry.expr.pos), out, v)
		case "splice":
			src := e.expr(entry.expr)
			e.flushPre()
			e.linef("%s = zhexrt.CollectAppendAll(%s, %s, %s)", out, e.posVar(entry.expr.pos), out, src)
		case "if":
			cond := e.expr(entry.expr)
			e.flushPre()
			e.linef("if %s {", cond)
			e.depth++
			e.collectEntries(entry.body, out, inner)
			e.depth--
			if len(entry.otherwise) > 0 {
				e.line("} else {")
				e.depth++
				e.collectEntries(entry.otherwise, out, inner)
				e.depth--
			}
			e.line("}")
		case "for":
			if entry.rangeEnd != nil {
				e.emitRangeLoop(entry.expr, entry.rangeEnd, entry.rangeStep, entry.name, entry.binding, false, true, func() {
					e.collectEntries(entry.body, out, inner)
				})
				continue
			}
			e.emitCollectionLoop(entry.expr, entry.name, entry.secondName, entry.binding, entry.secondBinding, "", true, func() {
				e.collectEntries(entry.body, out, inner)
			})
		}
	}
}

// unwrapStep materializes a step's Result and unwraps it, propagating a
// failure to the current function's error return — the statement-level
// twin of tryExpr's Result branch.
func (e *nativeEmitter) unwrapStep(value string) string {
	temp := e.temp()
	e.pre("%s := %s", temp, value)
	e.pre("if %s.Err != nil {", temp)
	e.failReturn(temp + ".Err")
	e.pre("}")
	return temp + ".Value"
}

// flushPre writes the hoisted expression preamble ahead of the statement
// line being assembled.
func (e *nativeEmitter) flushPre() {
	text := e.fn.pre.String()
	e.fn.pre.Reset()
	if text != "" {
		e.b.WriteString(text)
	}
}

// isCallShaped reports whether the expression is a plain call that may
// stand alone as a Go statement when its value is discarded.
func isCallShaped(x *expression) bool {
	return x != nil && x.kind == "call"
}

// isGoCall reports whether the emitted Go text is a function call, the only
// expression Go accepts as a statement. A record or choice constructor is a
// Zhex call too, but it emits a composite literal (#430).
func isGoCall(text string) bool {
	n := len(text)
	if n < 3 || text[n-1] != ')' {
		return false
	}
	isFuncLit := strings.HasPrefix(text, "func(")
	depth := 0
	lastOpen := -1
	lastBraceClose := -1
	invalidPrefix := false
	for i := 0; i < n; i++ {
		c := text[i]
		switch c {
		case '"':
			i++
			for i < n && text[i] != '"' {
				if text[i] == '\\' {
					i++
				}
				i++
			}
			if i >= n {
				return false
			}
			if depth == 0 {
				invalidPrefix = true
			}
		case '`':
			i++
			for i < n && text[i] != '`' {
				i++
			}
			if i >= n {
				return false
			}
			if depth == 0 {
				invalidPrefix = true
			}
		case '\'':
			i++
			for i < n && text[i] != '\'' {
				if text[i] == '\\' {
					i++
				}
				i++
			}
			if i >= n {
				return false
			}
			if depth == 0 {
				invalidPrefix = true
			}
		case '(', '[', '{':
			if depth == 0 && c == '(' {
				lastOpen = i
			} else if depth == 0 && c == '{' && !isFuncLit {
				invalidPrefix = true
			}
			depth++
		case ')', ']', '}':
			depth--
			if depth < 0 {
				return false
			}
			if depth == 0 && c == '}' {
				lastBraceClose = i
			}
		default:
			if depth == 0 && !isFuncLit {
				if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '.') {
					invalidPrefix = true
				}
			}
		}
	}
	if depth != 0 || lastOpen <= 0 {
		return false
	}
	if isFuncLit {
		return lastBraceClose > 0 && lastOpen == lastBraceClose+1
	}
	return !invalidPrefix
}

// ---------------------------------------------------------------- expressions

// expr emits an expression, hoisting statements it needs into the
// current preamble, and returns its Go expression string.
func (e *nativeEmitter) expr(x *expression) string {
	if e.defaultRoots[x] {
		if e.expandingDefaults[x] {
			nativeFence(x.pos, "recursive word defaults")
		}
		e.expandingDefaults[x] = true
		defer delete(e.expandingDefaults, x)
	}
	switch x.kind {
	case "int":
		if x.number.Fits64() {
			return fmt.Sprintf("zhexrt.I64(%d)", x.number.AsInt64())
		}
		return fmt.Sprintf("zhexrt.Int{Lo: %d, Hi: %d}", x.number.Lo, x.number.Hi)
	case "bool":
		return x.text
	case "string":
		return strconv.Quote(x.text)
	case "name":
		return e.nameExpr(x)
	case "flow-value":
		return e.flowFirst
	case "field":
		return e.fieldExpr(x)
	case "list":
		return e.listLiteral(x)
	case "map":
		return e.mapLiteral(x)
	case "index":
		return e.indexRead(x)
	case "slice":
		return e.sliceExpr(x)
	case "index-write":
		return e.indexWrite(x)
	case "unary":
		v := e.expr(x.left)
		if x.text == "not" {
			return "!(" + v + ")"
		}
		return fmt.Sprintf("zhexrt.Neg(%s, %s)", e.posVar(x.pos), v)
	case "is":
		return e.isExpr(x)
	case "binary":
		return e.binary(x)
	case "call":
		return e.call(x)
	case "inline-record":
		return e.inlineRecordConstructor(x)
	case "record-with":
		return e.recordWith(x)
	case "try":
		return e.tryExpr(x)
	case "catch":
		return e.catchExpr(x)
	case "collect":
		return e.collectExpr(x)
	case "statement-value":
		if x.statement.kind == "flow" {
			return e.flowExpr(x)
		}
		if x.statement.kind == "if" {
			return e.ifExpr(x)
		}
		nativeFence(x.pos, "block values in expression position")
	}
	nativeFence(x.pos, x.kind+" expressions")
	return ""
}

// exprs preserves left-to-right evaluation when a later operand needs
// hoisted statements. Earlier inline operands run before that preamble;
// expressions without preambles keep their ordinary Go expression form.
func (e *nativeEmitter) exprs(expressions []*expression) []string {
	values := make([]string, 0, len(expressions))
	pending := 0
	for _, x := range expressions {
		saved := e.fn.pre
		e.fn.pre = &strings.Builder{}
		value := e.expr(x)
		pre := e.fn.pre.String()
		e.fn.pre = saved
		if pre != "" {
			for i := pending; i < len(values); i++ {
				temp := e.temp()
				e.pre("%s := %s", temp, values[i])
				values[i] = temp
			}
			pending = len(values)
			e.fn.pre.WriteString(pre)
		}
		values = append(values, value)
	}
	return values
}

// bindingRef names a binding's Go local, substituting the defer-time
// snapshot temp while inside a deferred closure's catch handler (#348).
func (e *nativeEmitter) bindingRef(b *binding) string {
	if override, captured := e.deferCaptures[b]; captured {
		// Inside a deferred closure's catch handler an enclosing binding
		// reads its defer-time snapshot temp, not the live variable (#348).
		return override
	}
	return e.bindingName(b)
}

// nameExpr reads a binding (with optional field path) or a bare choice
// constructor such as Option.None. The parser spells a field path as one
// dotted text, so the base local comes from the binding, not x.text.
func (e *nativeEmitter) nameExpr(x *expression) string {
	if x.record != nil && x.record.choice {
		return e.choiceConstructor(x.record, x.variant, nil, x)
	}
	if x.constDecl != nil {
		base := ""
		if x.shared {
			base = e.sharedConst(x)
		} else {
			base = e.emitConstValue(x.pos, x.constDecl.val, x.constDecl.typ)
		}
		if len(x.fields) == 0 {
			return base
		}
		if strings.HasPrefix(base, "&") {
			base = "(" + base + ")"
		}
		return e.fieldChain(x.pos, base, x.constDecl.typ, x.fields)
	}
	if x.binding == nil {
		// A bare word name in expression position carries no binding to emit.
		nativeFence(x.pos, "the word "+x.text+" as a value")
	}
	base := e.bindingRef(x.binding)
	if len(x.fields) == 0 {
		return base
	}
	return e.fieldChain(x.pos, base, x.binding.typ, x.fields)
}

// fieldChain walks a sequence of record or inline-record field accesses off base.
func (e *nativeEmitter) fieldChain(pos position, base string, record valueType, fields []int) string {
	for _, index := range fields {
		var fieldName string
		var next valueType
		if inlineFields, ok := inlineRecordFields(record); ok {
			fieldName, next = e.inlineRecordFieldNames(record)[index], inlineFields[index].typ
		} else {
			r := e.byID[string(record)]
			if r == nil || r.choice {
				nativeFence(pos, "fields on "+string(record))
			}
			fieldName = e.recordFieldNames(r)[index]
			if index < len(r.fields) {
				next = r.fields[index].typ
			}
		}
		base = base + "." + fieldName
		record = next
	}
	return base
}

// inlineRecordConstructor evaluates field expressions once in source order
// and writes the struct literal fields in that same order: Go evaluates
// composite literal elements left to right, while the canonical field order
// would reorder side effects.
func (e *nativeEmitter) inlineRecordConstructor(x *expression) string {
	fields, _ := inlineRecordFields(x.typ)
	names := e.inlineRecordFieldNames(x.typ)
	values := e.exprs(x.args)
	parts := make([]string, 0, len(fields))
	for i, value := range values {
		index := i
		if i < len(x.argFields) {
			index = x.argFields[i]
		}
		if index >= 0 && index < len(fields) {
			parts = append(parts, names[index]+": "+value)
		}
	}
	return "&" + e.inlineStructName(x.typ) + "{" + strings.Join(parts, ", ") + "}"
}

// recordWith copies the receiver with the named fields replaced: the
// receiver evaluates once into a temporary, then each new value in source
// order, and every field not named reads off the receiver unchanged.
func (e *nativeEmitter) recordWith(x *expression) string {
	recv := e.temp()
	e.pre("%s := %s", recv, e.expr(x.left))
	replaced := make(map[int]string, len(x.args))
	for i, arg := range x.args {
		value := e.temp()
		e.pre("%s := %s", value, e.expr(arg))
		replaced[x.argFields[i]] = value
	}
	unchanged := 0
	if fields, ok := inlineRecordFields(x.left.typ); ok {
		names := e.inlineRecordFieldNames(x.left.typ)
		parts := make([]string, 0, len(fields))
		for i := range fields {
			if value, ok := replaced[i]; ok {
				parts = append(parts, names[i]+": "+value)
				continue
			}
			unchanged++
			parts = append(parts, names[i]+": "+recv+"."+names[i])
		}
		if unchanged == 0 {
			e.pre("_ = %s", recv) // every field replaced: the receiver's effects still ran
		}
		return "&" + e.inlineStructName(x.left.typ) + "{" + strings.Join(parts, ", ") + "}"
	}
	r := e.byID[string(x.left.typ)]
	if r == nil || r.choice {
		nativeFence(x.pos, "record updates on "+string(x.left.typ))
	}
	names := e.recordFieldNames(r)
	parts := make([]string, 0, len(r.fields))
	for i := range r.fields {
		if value, ok := replaced[i]; ok {
			parts = append(parts, names[i]+": "+value)
			continue
		}
		unchanged++
		parts = append(parts, names[i]+": "+recv+"."+names[i])
	}
	if unchanged == 0 {
		e.pre("_ = %s", recv)
	}
	name := e.packageName("t:"+r.id(), r.id())
	return fmt.Sprintf("&%s{%s}", name, strings.Join(parts, ", "))
}

// emitConstValue emits a folded compile-time constant value as a Go expression.
func (e *nativeEmitter) emitConstValue(pos position, v value, typ valueType) string {
	if v.asFunction() != nil {
		return e.expr(v.asFunction().source)
	}
	switch typ {
	case intType:
		if v.number.Fits64() {
			return fmt.Sprintf("zhexrt.I64(%d)", v.number.AsInt64())
		}
		return fmt.Sprintf("zhexrt.Int{Lo: %d, Hi: %d}", v.number.Lo, v.number.Hi)
	case boolType:
		if v.boolean {
			return "true"
		}
		return "false"
	case stringType:
		return strconv.Quote(v.text)
	case bytesType:
		parts := make([]string, len(v.asBytes()))
		for i, b := range v.asBytes() {
			parts[i] = strconv.Itoa(int(b))
		}
		return fmt.Sprintf("zhexrt.BytesFromBytes([]byte{%s})", strings.Join(parts, ", "))
	}
	if inner := e.optionInner(typ); inner != "" {
		if v.asChoice().variant == 0 {
			return fmt.Sprintf("zhexrt.None[%s]()", e.goType(pos, inner))
		}
		return fmt.Sprintf("zhexrt.Some(%s)", e.emitConstValue(pos, v.asChoice().fields[0], inner))
	}
	if fields, ok := inlineRecordFields(typ); ok {
		if v.asRecord() == nil {
			nativeFence(pos, "constant of type "+string(typ))
		}
		names := e.inlineRecordFieldNames(typ)
		parts := make([]string, len(fields))
		for i, field := range fields {
			parts[i] = names[i] + ": " + e.emitConstValue(pos, v.asRecord().fields[i], field.typ)
		}
		return "&" + e.inlineStructName(typ) + "{" + strings.Join(parts, ", ") + "}"
	}
	if v.asList() != nil {
		_, inner, _ := collectionInner(typ)
		items := make([]string, len(v.asList().items))
		for i, item := range v.asList().items {
			items[i] = e.emitConstValue(pos, item, inner)
		}
		element := e.goType(pos, inner)
		return fmt.Sprintf("&zhexrt.List[%s]{Items: []%s{%s}}", element, element, strings.Join(items, ", "))
	}
	if v.asMap() != nil {
		keyType, inner, _ := mapTypes(typ)
		var keys, items []string
		for _, row := range v.asMap().rows() {
			keys = append(keys, e.emitConstValue(pos, v.asMap().keyValue(row.key), keyType))
			items = append(items, e.emitConstValue(pos, row.value, inner))
		}
		key, element := e.goType(pos, keyType), e.goType(pos, inner)
		return fmt.Sprintf("zhexrt.MapOf([]%s{%s}, []%s{%s})", key, strings.Join(keys, ", "), element, strings.Join(items, ", "))
	}
	r := e.byID[string(typ)]
	if r == nil {
		nativeFence(pos, "constant of type "+string(typ))
	}
	name := e.packageName("t:"+r.id(), r.id())
	if r.choice {
		variant := v.asChoice().variant
		vFields := r.variants[variant].fields
		if len(vFields) == 0 {
			return fmt.Sprintf("&%s{tag: %d}", name, variant)
		}
		names := e.recordFieldNames(r)
		base := e.variantFieldBase(r, variant)
		fields := make([]string, 0, len(vFields))
		for i, f := range vFields {
			fields = append(fields, fmt.Sprintf("%s: %s", names[base+i], e.emitConstValue(pos, v.asChoice().fields[i], f.typ)))
		}
		return fmt.Sprintf("&%s{tag: %d, %s}", name, variant, strings.Join(fields, ", "))
	}
	names := e.recordFieldNames(r)
	fields := make([]string, 0, len(r.fields))
	for i, f := range r.fields {
		fields = append(fields, fmt.Sprintf("%s: %s", names[i], e.emitConstValue(pos, v.asRecord().fields[i], f.typ)))
	}
	return fmt.Sprintf("&%s{%s}", name, strings.Join(fields, ", "))
}

// sharedConst names the package variable that keeps a constant whose list or
// map this use only reads (#545).
func (e *nativeEmitter) sharedConst(x *expression) string {
	if name := e.sharedConsts[x.constDecl]; name != "" {
		return name
	}
	name := fmt.Sprintf("__zhexConst%d", len(e.sharedConsts)+1)
	e.sharedConsts[x.constDecl] = name
	e.sharedDecls = append(e.sharedDecls, "var "+name+" = "+e.emitConstValue(x.pos, x.constDecl.val, x.constDecl.typ))
	return name
}

// fieldExpr reads record fields off any receiver expression.
func (e *nativeEmitter) fieldExpr(x *expression) string {
	receiver := e.expr(x.left)
	if len(x.fields) > 0 && strings.HasPrefix(receiver, "&") {
		receiver = "(" + receiver + ")"
	}
	return e.fieldChain(x.pos, receiver, x.left.typ, x.fields)
}

func (e *nativeEmitter) listLiteral(x *expression) string {
	_, inner, _ := collectionInner(x.typ)
	elementType := e.goType(x.pos, inner)
	items := e.exprs(x.args)
	return fmt.Sprintf("&zhexrt.List[%s]{Items: []%s{%s}}", elementType, elementType, strings.Join(items, ", "))
}

func (e *nativeEmitter) mapLiteral(x *expression) string {
	base, args, ok := typeApplication(x.typ)
	if !ok || base != "Map" {
		nativeFence(x.pos, "map literals")
	}
	temp := e.temp()
	e.pre("%s := zhexrt.NewMap[%s, %s]()", temp, e.goType(x.pos, args[0]), e.goType(x.pos, args[1]))
	values := e.exprs(x.args)
	for i := 0; i < len(values); i += 2 {
		e.pre("zhexrt.MapPut(%s, %s, %s)", temp, values[i], values[i+1])
	}
	return temp
}

func (e *nativeEmitter) indexRead(x *expression) string {
	values := e.exprs(append([]*expression{x.left}, x.args...))
	receiver, indices := values[0], values[1:]
	if e.mapKeyType(x.left.typ) != "" {
		return fmt.Sprintf("zhexrt.MapLookup(%s, %s)", receiver, indices[0])
	}
	pos := e.posVar(x.pos)
	if x.left.typ == bytesType {
		call := fmt.Sprintf("zhexrt.BytesAt(%s, %s, %s)", pos, receiver, indices[0])
		if x.checkedIndex {
			return call
		}
		return e.hardUnwrap(call)
	}
	if kind, _, ok := collectionInner(x.left.typ); ok && kind == "List" {
		if x.checkedIndex {
			return fmt.Sprintf("zhexrt.ListGet(%s, %s, %s)", pos, receiver, indices[0])
		}
		return fmt.Sprintf("zhexrt.ListGetHard(%s, %s, %s)", pos, receiver, indices[0])
	}
	if x.checkedIndex {
		return fmt.Sprintf("zhexrt.ArrayGet(%s, %s, []zhexrt.Int{%s})", pos, receiver, strings.Join(indices, ", "))
	}
	switch len(indices) {
	case 1:
		return fmt.Sprintf("zhexrt.ArrayGet1Hard(%s, %s, %s)", pos, receiver, indices[0])
	case 2:
		return fmt.Sprintf("zhexrt.ArrayGet2Hard(%s, %s, %s, %s)", pos, receiver, indices[0], indices[1])
	}
	return e.hardUnwrap(fmt.Sprintf("zhexrt.ArrayGet(%s, %s, []zhexrt.Int{%s})", pos, receiver, strings.Join(indices, ", ")))
}

func (e *nativeEmitter) sliceExpr(x *expression) string {
	start, end := x.args[0], x.args[1]
	if x.left.typ == bytesType {
		switch {
		case start != nil && end != nil:
			vals := e.exprs([]*expression{x.left, start, end})
			return fmt.Sprintf("zhexrt.BytesSlice(%s, %s, %s)", vals[0], vals[1], vals[2])
		case start == nil && end != nil:
			vals := e.exprs([]*expression{x.left, end})
			return fmt.Sprintf("zhexrt.BytesSlice(%s, zhexrt.I64(0), %s)", vals[0], vals[1])
		case start != nil && end == nil:
			vals := e.exprs([]*expression{x.left, start})
			return fmt.Sprintf("zhexrt.BytesSliceFrom(%s, %s)", vals[0], vals[1])
		default:
			return fmt.Sprintf("zhexrt.BytesSliceFrom(%s, zhexrt.I64(0))", e.expr(x.left))
		}
	}
	switch {
	case start != nil && end != nil:
		vals := e.exprs([]*expression{x.left, start, end})
		return fmt.Sprintf("zhexrt.ListSlice(%s, %s, %s)", vals[0], vals[1], vals[2])
	case start == nil && end != nil:
		vals := e.exprs([]*expression{x.left, end})
		return fmt.Sprintf("zhexrt.ListSlice(%s, zhexrt.I64(0), %s)", vals[0], vals[1])
	case start != nil && end == nil:
		vals := e.exprs([]*expression{x.left, start})
		return fmt.Sprintf("zhexrt.ListSliceFrom(%s, %s)", vals[0], vals[1])
	default:
		return fmt.Sprintf("zhexrt.ListSliceFrom(%s, zhexrt.I64(0))", e.expr(x.left))
	}
}

// indexWrite emits the plain indexed write.
func (e *nativeEmitter) indexWrite(x *expression) string {
	idx := x.left
	operands := append([]*expression{idx.left}, idx.args...)
	var values []string
	blockRHS := x.right.kind == "statement-value" || x.right.kind == "match"
	if blockRHS {
		// A block right side (#523) emits statements, not a plain expression:
		// the receiver and indices are worked out first, their values held in
		// temps, then the block's value lands in one the write reads.
		values = e.exprs(operands)
		for i := range values {
			tmp := e.temp()
			e.pre("%s := %s", tmp, values[i])
			values[i] = tmp
		}
		e.flushPre()
		tmp := e.temp()
		e.linef("var %s %s", tmp, e.goType(x.right.pos, x.right.typ))
		if x.right.kind == "match" {
			e.emitMatch(x.right, tmp)
		} else {
			e.statement(x.right.statement, tmp)
		}
		values = append(values, tmp)
	} else {
		values = e.exprs(append(operands, x.right))
	}
	receiver, indices := values[0], values[1:len(values)-1]
	value := values[len(values)-1]
	pos := e.posVar(x.pos)
	if idx.left.typ == bytesType {
		nativeFence(x.pos, "indexed write on Bytes")
	}
	if e.mapKeyType(idx.left.typ) != "" {
		e.pre("zhexrt.MapSetHard(%s, %s, %s, %s)", pos, receiver, indices[0], value)
		return "zhexrt.Unit{}"
	}
	if kind, _, ok := collectionInner(idx.left.typ); ok && kind == "List" {
		if blockRHS {
			return e.hardUnwrap(fmt.Sprintf("zhexrt.ListSet(%s, %s, %s, %s)", pos, receiver, indices[0], value))
		}
		e.pre("zhexrt.ListSetHard(%s, %s, %s, %s)", pos, receiver, indices[0], value)
		return "zhexrt.Unit{}"
	}
	if !blockRHS {
		switch len(indices) {
		case 1:
			e.pre("zhexrt.ArraySet1Hard(%s, %s, %s, %s)", pos, receiver, indices[0], value)
			return "zhexrt.Unit{}"
		case 2:
			e.pre("zhexrt.ArraySet2Hard(%s, %s, %s, %s, %s)", pos, receiver, indices[0], indices[1], value)
			return "zhexrt.Unit{}"
		}
	}
	return e.hardUnwrap(fmt.Sprintf("zhexrt.ArraySet(%s, %s, []zhexrt.Int{%s}, %s)", pos, receiver, strings.Join(indices, ", "), value))
}

// hardUnwrap converts a checked Result into its plain form: the value
// when it succeeded, a hard panic when it failed (plainReadResult).
func (e *nativeEmitter) hardUnwrap(resultExpr string) string {
	temp := e.temp()
	e.pre("%s := %s", temp, resultExpr)
	e.pre("if %s.Err != nil {", temp)
	e.pre("	panic(%s.Err)", temp)
	e.pre("}")
	return temp + ".Value"
}

func binaryPrec(op string) int {
	switch op {
	case "or":
		return 1
	case "and":
		return 2
	case "==", "!=", "<", "<=", ">", ">=":
		return 3
	case "+", "-":
		return 4
	default:
		return 5
	}
}

// rightNeedsParen reports whether a binary right operand needs keeping in
// parentheses: lower precedence than its parent, or equal precedence
// under a non-commutative operator (the parser only nests those through
// explicit grouping).
func rightNeedsParen(op string, right *expression) bool {
	if right.kind != "binary" {
		return false
	}
	rp, pp := binaryPrec(right.text), binaryPrec(op)
	return rp < pp || rp == pp && (op == "-" || op == "/" || op == "%")
}

func (e *nativeEmitter) binary(x *expression) string {
	switch x.text {
	case "and", "or":
		left := e.expr(x.left)
		save := e.fn.pre
		e.fn.pre = &strings.Builder{}
		right := e.expr(x.right)
		rightPre := e.fn.pre.String()
		e.fn.pre = save
		op := "&&"
		if x.text == "or" {
			op = "||"
		}
		if rightPre == "" {
			if rightNeedsParen(x.text, x.right) {
				right = "(" + right + ")"
			}
			return fmt.Sprintf("(%s %s %s)", left, op, right)
		}
		// Short-circuit: the right side's preamble must not run when the
		// left side already decides.
		temp := e.temp()
		e.pre("%s := %s", temp, left)
		if op == "&&" {
			e.pre("if %s {", temp)
		} else {
			e.pre("if !%s {", temp)
		}
		e.pre("%s", rightPre)
		e.pre("%s = %s", temp, right)
		e.pre("}")
		return temp
	}
	values := e.exprs([]*expression{x.left, x.right})
	left, right := values[0], values[1]
	if rightNeedsParen(x.text, x.right) {
		right = "(" + right + ")"
	}
	switch x.text {
	case "==", "!=":
		if e.structuralEquality(x.left.typ) {
			leftTemp, rightTemp := e.temp(), e.temp()
			e.pre("%s := %s", leftTemp, left)
			e.pre("%s := %s", rightTemp, right)
			cmp := e.equalityExpr(x.pos, leftTemp, rightTemp, x.left.typ)
			if x.text == "!=" {
				return "(!(" + cmp + "))"
			}
			return "(" + cmp + ")"
		}
		if x.left.typ == bytesType {
			if x.text == "!=" {
				return fmt.Sprintf("!zhexrt.BytesEqual(%s, %s)", left, right)
			}
			return fmt.Sprintf("zhexrt.BytesEqual(%s, %s)", left, right)
		}
		op := x.text
		return fmt.Sprintf("(%s %s %s)", left, op, right)
	case "<", "<=", ">", ">=":
		order := map[string]string{"<": "< 0", "<=": "<= 0", ">": "> 0", ">=": ">= 0"}[x.text]
		return fmt.Sprintf("(zhexrt.Cmp(%s, %s) %s)", left, right, order)
	case "+":
		if x.typ == stringType {
			if x.left.typ == intType {
				left = "zhexrt.Str(" + left + ")"
			}
			if x.right.typ == intType {
				right = "zhexrt.Str(" + right + ")"
			}
			return left + " + " + right
		}
		return fmt.Sprintf("zhexrt.Add(%s, %s, %s)", e.posVar(x.pos), left, right)
	case "-":
		return fmt.Sprintf("zhexrt.Sub(%s, %s, %s)", e.posVar(x.pos), left, right)
	case "*":
		return fmt.Sprintf("zhexrt.Mul(%s, %s, %s)", e.posVar(x.pos), left, right)
	case "/":
		return fmt.Sprintf("zhexrt.Div(%s, %s, %s)", e.posVar(x.pos), left, right)
	case "%":
		return fmt.Sprintf("zhexrt.Rem(%s, %s, %s)", e.posVar(x.pos), left, right)
	}
	nativeFence(x.pos, x.text+" expressions")
	return ""
}

// tryExpr unwraps a Result and propagates its failure to the word
// boundary (or reports it at the top level).
func (e *nativeEmitter) tryExpr(x *expression) string {
	if isFallibleCall(x.left) {
		v, errv := e.callValue(x.left)
		e.pre("if %s != nil {", errv)
		e.failReturn(errv)
		e.pre("}")
		return v
	}
	r := e.expr(x.left)
	temp := e.temp()
	e.pre("%s := %s", temp, r)
	e.pre("if %s.Err != nil {", temp)
	e.failReturn(temp + ".Err")
	e.pre("}")
	return temp + ".Value"
}

// catchExpr handles a failed Result, or an Option without a value (#520),
// with a fallback value or block; the optional binding receives the error.
func (e *nativeEmitter) catchExpr(x *expression) string {
	inner, isResult := resultInner(x.left.typ)
	failed := "%s.Err != nil"
	temp := e.temp()
	if !isResult {
		failed = "!%s.Some"
		e.pre("%s := %s", temp, e.expr(x.left))
	} else if isFallibleCall(x.left) {
		v, errv := e.callValue(x.left)
		e.pre("%s := zhexrt.Result[%s]{Value: %s, Err: %s}", temp, e.goType(x.pos, inner), v, errv)
	} else {
		e.pre("%s := %s", temp, e.expr(x.left))
	}
	out := e.temp()
	e.pre("var %s %s", out, e.goType(x.pos, x.typ))
	e.pre("if "+failed+" {", temp)
	if x.binding != nil && e.fn.refs[x.binding] {
		e.pre("%s := %s.Err", e.localName(x.binding.name), temp)
	}
	// The handler is a block: emit it into a scratch buffer so its
	// statements (and their own preambles) land inside the if.
	savedB, savedPre := e.b, e.fn.pre
	e.b, e.fn.pre = strings.Builder{}, &strings.Builder{}
	e.statements(x.handler, out)
	handler := e.b.String() + e.fn.pre.String()
	e.b, e.fn.pre = savedB, savedPre
	e.fn.pre.WriteString(handler)
	e.pre("} else {")
	e.pre("%s = %s.Value", out, temp)
	e.pre("}")
	return out
}

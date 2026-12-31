package lang

import (
	"fmt"
	"strconv"
	"strings"
)

// statements emits a Zhex block; target is the lvalue receiving the
// block's value ("" discards it).
func (e *nativeEmitter) statements(body []*statement, target string) {
	for i, s := range body {
		last := i == len(body)-1
		if last && target != "" && blockValueKind(s) {
			e.statement(s, target)
		} else {
			e.statement(s, "")
		}
	}
}

// blockValueKind reports whether a statement can carry its block's value.
func blockValueKind(s *statement) bool {
	switch s.kind {
	case "expression", "if", "flow", "return":
		return true
	}
	return false
}

// statement emits one statement; target receives its value when the
// statement is its block's tail ("" discards).
func (e *nativeEmitter) statement(s *statement, target string) {
	switch s.kind {
	case "expression":
		e.emitExprStatement(s.expr, target)
	case "break":
		e.emitLoopControl("break", s.pos)
	case "continue":
		e.emitLoopControl("continue", s.pos)
	case "defer":
		e.emitDefer(s)
	case "pass":
	case "return":
		e.emitReturn(s)
	case "let", "var", "assign":
		e.emitBinding(s)
	case "let-pattern":
		e.emitLetPattern(s)
	case "if":
		e.emitIf(s, target)
	case "match":
		e.emitMatch(s.expr, target)
	case "while":
		e.emitWhile(s)
	case "for":
		e.emitForRange(s)
	case "for-collection":
		e.emitForCollection(s)
	case "for-lines":
		e.emitForLines(s)
	case "for-console":
		e.emitForConsole(s)
	case "flow":
		e.emitFlow(s, target)
	default:
		nativeFence(s.pos, s.kind+" statements")
	}
}

// emitReturn writes an early exit: the value first, while traversal guards
// are still held as in eval, then the cleanups, then the Go return.
func (e *nativeEmitter) emitReturn(s *statement) {
	e.fn.pre = &strings.Builder{}
	v, typ := "zhexrt.Unit{}", unitType
	if s.expr != nil {
		v, typ = e.expr(s.expr), s.expr.typ
	}
	e.flushPre()
	if neverReturns(s.expr) {
		e.linef("%s", v)
		return
	}
	fallible := e.fn.word != nil && e.fn.fallible
	if s.expr != nil && (len(e.fn.cleanups) > 0 || fallible && isResult(typ)) {
		temp := e.temp()
		e.linef("%s := %s", temp, v)
		v = temp
	}
	e.emitCleanups()
	switch {
	case fallible && isResult(typ):
		// An inferred Result word's Go function returns (value, error):
		// `return ok(v)` hands over v, `return err(e)` hands over e (#277).
		e.linef("return %s.Value, %s.Err", v, v)
	case fallible:
		e.linef("return %s, nil", v)
	default:
		e.linef("return %s", v)
	}
}

// neverReturns reports whether the expression is a console.exit,
// console.fail, or fail call: it terminates the statement's path instead
// of producing the fallback value, so a block tail carrying it assigns
// nothing.
func neverReturns(x *expression) bool {
	return x != nil && x.kind == "call" && (x.text == "console.exit" || x.text == "console.fail" || x.text == "fail")
}

// emitExprStatement evaluates an expression for its value or effect.
func (e *nativeEmitter) emitExprStatement(x *expression, target string) {
	if x.kind == "statement-value" {
		e.statement(x.statement, target)
		return
	}
	if x.kind == "match" {
		e.emitMatch(x, target)
		return
	}
	e.fn.pre = &strings.Builder{}
	v := e.expr(x)
	e.flushPre()
	// err(...) standing in an inferred Unit word's tail is that word's
	// result, not a dropped value.
	if w := e.fn.word; target == "" && w != nil && e.fn.fallible && wordReturnsUnit(w) && x.kind == "call" && x.text == "err" {
		temp := e.temp()
		e.linef("%s := %s", temp, v)
		e.emitCleanups()
		e.linef("return __result, %s.Err", temp)
		return
	}
	if target != "" && neverReturns(x) {
		e.linef("%s", v)
		return
	}
	if target != "" && x.typ != unitType {
		e.linef("%s = %s", target, v)
	} else if isCallShaped(x) && isGoCall(v) {
		e.linef("%s", v)
	} else {
		e.linef("_ = %s", v)
	}
}

// emitBinding writes let/var/assign, including block-valued right-hand
// sides; a binding Zhex never reads evaluates for effect only.
func (e *nativeEmitter) emitBinding(s *statement) {
	if s.kind != "assign" && !e.fn.refs[s.binding] {
		e.emitExprStatement(s.expr, "")
		return
	}
	name := e.localName(s.name)
	if s.kind == "assign" && s.binding != nil {
		name = e.bindingRef(s.binding)
	}
	// An assigned-only local still needs its storage for subsequent writes.
	// Go requires a read even when the Zhex program never reads the value.
	markUnread := func() {
		if s.kind == "var" && !e.fn.reads[s.binding] {
			e.linef("_ = %s", name)
		}
	}
	if s.expr != nil && s.expr.typ == neverType {
		if s.kind != "assign" {
			e.linef("var %s %s", name, e.goType(s.pos, s.binding.typ))
			e.linef("_ = %s", name)
		}
		e.emitExprStatement(s.expr, "")
		return
	}
	if s.expr != nil && s.expr.kind == "statement-value" {
		e.emitBlockValue(s, name, markUnread, func(target string) { e.statement(s.expr.statement, target) })
		return
	}
	// the parser hands a let-bound match straight to the expression
	// grammar, unwrapped (statementExpression)
	if s.expr != nil && s.expr.kind == "match" {
		e.emitBlockValue(s, name, markUnread, func(target string) { e.emitMatch(s.expr, target) })
		return
	}
	e.fn.pre = &strings.Builder{}
	v := e.expr(s.expr)
	e.flushPre()
	if s.kind == "let" && s.binding != nil && !s.binding.mutable && s.binding.typ == intType && e.exprFits64(s.expr) {
		if e.fn.knownFits64 == nil {
			e.fn.knownFits64 = map[*binding]bool{}
		}
		e.fn.knownFits64[s.binding] = true
	}
	if s.kind == "assign" {
		e.linef("%s = %s", name, v)
	} else {
		e.linef("%s := %s", name, v)
		markUnread()
	}
}

// emitBlockValue writes a binding whose value a block makes. A name the
// block binds itself, as the pattern in `let n = match o` / `case
// Option.Some(n)`, hides the Go variable of the same name, so the value
// then goes through a temporary (#550).
func (e *nativeEmitter) emitBlockValue(s *statement, name string, markUnread func(), block func(target string)) {
	const hole = "\x00target\x00"
	asked := e.fn.asked[s.name]
	saved := e.b
	e.b = strings.Builder{}
	block(hole)
	body := e.b.String()
	e.b = saved
	typ := e.goType(s.pos, s.expr.typ)
	if e.fn.asked[s.name] > asked {
		temp := e.temp()
		e.linef("var %s %s", temp, typ)
		e.b.WriteString(strings.ReplaceAll(body, hole, temp))
		if s.kind == "assign" {
			e.linef("%s = %s", name, temp)
			return
		}
		e.linef("%s := %s", name, temp)
		markUnread()
		return
	}
	if s.kind != "assign" {
		e.linef("var %s %s", name, e.goType(s.pos, s.binding.typ))
		markUnread()
	}
	e.b.WriteString(strings.ReplaceAll(body, hole, name))
}

// emitLetPattern evaluates a destructuring RHS once, then extracts each
// referenced pattern binding from the inline record's canonical fields.
func (e *nativeEmitter) emitLetPattern(s *statement) {
	needed := false
	for i := range s.pattern {
		if s.pattern[i].binding != nil && e.fn.refs[s.pattern[i].binding] {
			needed = true
			break
		}
	}
	if !needed {
		e.emitExprStatement(s.expr, "")
		return
	}
	temp := e.temp()
	if s.expr != nil && s.expr.kind == "statement-value" {
		e.linef("var %s %s", temp, e.goType(s.pos, s.expr.typ))
		e.statement(s.expr.statement, temp)
	} else if s.expr != nil && s.expr.kind == "match" {
		e.linef("var %s %s", temp, e.goType(s.pos, s.expr.typ))
		e.emitMatch(s.expr, temp)
	} else {
		e.fn.pre = &strings.Builder{}
		v := e.expr(s.expr)
		e.flushPre()
		e.linef("%s := %s", temp, v)
	}
	names := e.inlineRecordFieldNames(s.expr.typ)
	for i := range s.pattern {
		entry := &s.pattern[i]
		if entry.binding == nil || !e.fn.refs[entry.binding] {
			continue
		}
		local := e.localName(entry.name)
		e.linef("%s := %s.%s", local, temp, names[entry.index])
	}
}

func (e *nativeEmitter) emitIf(s *statement, target string) {
	e.fn.pre = &strings.Builder{}
	cond := e.expr(s.expr)
	e.flushPre()
	e.linef("if %s {", cond)
	e.depth++
	e.statements(s.body, target)
	e.depth--
	if len(s.otherwise) != 0 {
		e.line("} else {")
		e.depth++
		e.statements(s.otherwise, target)
		e.depth--
	}
	e.line("}")
}

// emitMatch writes a match as a switch of pattern conditions: literals and
// variant tags per arm, payload patterns folded with && (#531).
func (e *nativeEmitter) emitMatch(x *expression, target string) {
	e.fn.pre = &strings.Builder{}
	subject := e.expr(x.left)
	e.flushPre()
	temp := e.temp()
	e.linef("%s := %s", temp, subject)
	e.line("_ = " + temp)
	e.line("switch {")
	for _, arm := range x.arms {
		conds := make([]string, 0, len(arm.patterns))
		for pi := range arm.patterns {
			if cond := e.patternCond(x.left.typ, &arm.patterns[pi], temp); cond != "" {
				conds = append(conds, cond)
			}
		}
		if len(conds) == 0 {
			e.depth--
			e.line("default:")
			e.depth++
		} else {
			e.depth--
			e.linef("case %s:", strings.Join(conds, " || "))
			e.depth++
		}
		e.depth++
		e.bindPattern(x.left.typ, &arm.patterns[0], temp)
		e.statements(arm.body, target)
		e.depth--
	}
	e.line("}")
}

// patternCond builds the Go boolean one pattern matches: "" for a wildcard or
// a binding, which matches everything.
func (e *nativeEmitter) patternCond(t valueType, p *matchPattern, read string) string {
	switch p.kind {
	case "wildcard", "bind":
		return ""
	case "text":
		return fmt.Sprintf("%s == %s", read, strconv.Quote(p.literal))
	case "number":
		if p.number.Fits64() {
			return fmt.Sprintf("%s == zhexrt.I64(%d)", read, p.number.AsInt64())
		}
		return fmt.Sprintf("%s == zhexrt.Int{Lo: %d, Hi: %d}", read, p.number.Lo, p.number.Hi)
	case "bool":
		return fmt.Sprintf("%s == %t", read, p.boolean)
	}
	if inner := e.optionInner(t); inner != "" {
		if p.variant == 0 {
			return fmt.Sprintf("!%s.Some", read)
		}
		cond := fmt.Sprintf("%s.Some", read)
		if sub := e.patternCond(inner, &p.fields[0], read+".Value"); sub != "" {
			cond += " && " + sub
		}
		return "(" + cond + ")"
	}
	if t == jsonType {
		cond := fmt.Sprintf("%s.Kind == %d", read, p.variant)
		for j := range p.fields {
			if sub := e.patternCond(p.types[j], &p.fields[j], read+"."+jsonPayloadField(p.variant)); sub != "" {
				cond += " && " + sub
			}
		}
		return "(" + cond + ")"
	}
	record := e.byID[string(t)]
	if record == nil {
		nativeFence(p.pos, "pattern of type "+string(t))
	}
	names := e.recordFieldNames(record)
	base := e.variantFieldBase(record, p.variant)
	cond := fmt.Sprintf("%s.tag == %d", read, p.variant)
	for j := range p.fields {
		if sub := e.patternCond(p.types[j], &p.fields[j], read+"."+names[base+j]); sub != "" {
			cond += " && " + sub
		}
	}
	return "(" + cond + ")"
}

// bindPattern assigns the names a matched pattern binds.
func (e *nativeEmitter) bindPattern(t valueType, p *matchPattern, read string) {
	e.patternNames(t, p, read, func(b *binding, read string) { e.linef("%s := %s", e.localName(b.name), read) })
}

// patternNames gives each name a pattern binds, and that is used, to bind.
func (e *nativeEmitter) patternNames(t valueType, p *matchPattern, read string, bind func(*binding, string)) {
	switch p.kind {
	case "bind":
		if p.binding == nil || !e.fn.refs[p.binding] {
			return
		}
		bind(p.binding, read)
	case "variant":
		if !patternBinds(p) {
			return
		}
		if inner := e.optionInner(t); inner != "" {
			if p.variant != 0 {
				e.patternNames(inner, &p.fields[0], read+".Value", bind)
			}
			return
		}
		if t == jsonType {
			for j := range p.fields {
				e.patternNames(p.types[j], &p.fields[j], read+"."+jsonPayloadField(p.variant), bind)
			}
			return
		}
		record := e.byID[string(t)]
		if record == nil {
			nativeFence(p.pos, "pattern of type "+string(t))
		}
		names := e.recordFieldNames(record)
		base := e.variantFieldBase(record, p.variant)
		for j := range p.fields {
			e.patternNames(p.types[j], &p.fields[j], read+"."+names[base+j], bind)
		}
	}
}

// jsonPayloadField is the zhexrt.Json field holding the payload of the
// builtin Json alternative at variant: Bool, Text (Text's value or Number's
// literal), List, or Object.
func jsonPayloadField(variant int) string {
	switch variant {
	case 1:
		return "Bool"
	case 2, 3:
		return "Text"
	case 4:
		return "List"
	case 5:
		return "Object"
	}
	return ""
}

// optionInner returns Option<T>'s inner type, or "".
func (e *nativeEmitter) optionInner(t valueType) valueType {
	if base, args, ok := typeApplication(t); ok && base == "Option" && len(args) == 1 {
		return args[0]
	}
	return ""
}

func (e *nativeEmitter) emitWhile(s *statement) {
	e.fn.pre = &strings.Builder{}
	cond := e.expr(s.expr)
	pre := e.fn.pre.String()
	e.fn.pre.Reset()
	label := e.newLoopLabel(loopNeedsControl(s.body))
	if pre == "" {
		e.emitLoopLabel(label)
		e.linef("for %s {", cond)
		e.depth++
		e.pushLoopLabel(label)
		e.statements(s.body, "")
		e.popLoopLabel()
		e.depth--
		e.line("}")
		return
	}
	// the condition's preamble must re-run each pass
	e.emitLoopLabel(label)
	e.line("for {")
	e.depth++
	e.linef("%s", pre)
	e.linef("if !%s {", cond)
	e.depth++
	e.line("break")
	e.depth--
	e.line("}")
	e.pushLoopLabel(label)
	e.statements(s.body, "")
	e.popLoopLabel()
	e.depth--
	e.line("}")
}

// exprFits64 reports whether an Int expression is statically known to fit
// within signed int64 without runtime inspection.
func (e *nativeEmitter) exprFits64(x *expression) bool {
	if x == nil {
		return false
	}
	if x.kind == "int" {
		return x.number.Fits64()
	}
	if x.kind == "name" && len(x.fields) == 0 {
		if x.constDecl != nil && x.constDecl.typ == intType {
			return x.constDecl.val.number.Fits64()
		}
		if x.binding != nil && e.fn != nil && e.fn.knownFits64[x.binding] {
			return true
		}
	}
	return false
}

// rangeBounds evaluates a range's start and end once in source order into
// temporaries.
func (e *nativeEmitter) rangeBounds(startExpr, endExpr *expression) (string, string) {
	start := e.expr(startExpr)
	e.flushPre()
	startTemp := e.temp()
	e.linef("%s := %s", startTemp, start)
	end := e.expr(endExpr)
	e.flushPre()
	endTemp := e.temp()
	e.linef("%s := %s", endTemp, end)
	return startTemp, endTemp
}

// rangeTemps evaluates a range's start, end, and step once, in source
// order, into temporaries and checks the step is not zero.
func (e *nativeEmitter) rangeTemps(startExpr, endExpr, stepExpr *expression) (string, string, string) {
	startTemp, endTemp := e.rangeBounds(startExpr, endExpr)
	step := e.expr(stepExpr)
	e.flushPre()
	stepTemp := e.temp()
	e.linef("%s := %s", stepTemp, step)
	e.linef("zhexrt.RangeStep(%s, %s)", e.posVar(stepExpr.pos), stepTemp)
	return startTemp, endTemp, stepTemp
}

func rangeCondition(name, end, step string) string {
	return fmt.Sprintf("((zhexrt.Cmp(%s, zhexrt.I64(0)) > 0 && zhexrt.Cmp(%s, %s) < 0) || (zhexrt.Cmp(%s, zhexrt.I64(0)) < 0 && zhexrt.Cmp(%s, %s) > 0))",
		step, name, end, step, name, end)
}

// emitForRange writes `for n in range(start, end[, step])` — exclusive end.
func (e *nativeEmitter) emitForRange(s *statement) {
	e.fn.pre = &strings.Builder{}
	e.emitRangeLoop(s.expr, s.end, s.step, s.name, s.binding, loopNeedsControl(s.body), false, func() {
		e.statements(s.body, "")
	})
}

// emitRangeLoop emits a range loop for both `for n in range(...)` statements
// and `collect` range entries. When stepExpr is nil (constant +1), it skips
// RangeStep and uses a tight int64 induction loop whenever start and end fit
// in int64 (safe from overflow because i < end <= MaxInt64 implies i+1 <= MaxInt64),
// falling back seamlessly to 128-bit with `zhexrt.Cmp(n, end) < 0`.
func (e *nativeEmitter) emitRangeLoop(startExpr, endExpr, stepExpr *expression, name string, b *binding, needsControl, transparent bool, body func()) {
	local := e.localName(name)
	emitBody := func(label string) {
		if !transparent {
			e.pushLoopLabel(label)
		}
		body()
		if !transparent {
			e.popLoopLabel()
		}
	}
	if stepExpr != nil {
		start, end, step := e.rangeTemps(startExpr, endExpr, stepExpr)
		label := e.newLoopLabel(needsControl)
		e.emitLoopLabel(label)
		e.linef("for %s := %s; %s; %s = zhexrt.RangeNext(%s, %s, %s) {", local, start, rangeCondition(local, end, step), local, local, step, end)
		e.depth++
		emitBody(label)
		e.depth--
		e.line("}")
		return
	}
	start, end := e.rangeBounds(startExpr, endExpr)
	emitFast64 := func() {
		idx := e.temp()
		end64 := e.temp()
		e.linef("%s := %s.AsInt64()", end64, end)
		label := e.newLoopLabel(needsControl)
		e.emitLoopLabel(label)
		e.linef("for %s := %s.AsInt64(); %s < %s; %s++ {", idx, start, idx, end64, idx)
		e.depth++
		if b == nil || e.fn.refs[b] {
			e.linef("%s := zhexrt.I64(%s)", local, idx)
		}
		if b != nil && !b.mutable && b.typ == intType {
			if e.fn.knownFits64 == nil {
				e.fn.knownFits64 = map[*binding]bool{}
			}
			e.fn.knownFits64[b] = true
			emitBody(label)
			delete(e.fn.knownFits64, b)
		} else {
			emitBody(label)
		}
		e.depth--
		e.line("}")
	}
	emitWide := func() {
		label := e.newLoopLabel(needsControl)
		e.emitLoopLabel(label)
		e.linef("for %s := %s; zhexrt.Cmp(%s, %s) < 0; %s = zhexrt.RangeNext(%s, zhexrt.I64(1), %s) {", local, start, local, end, local, local, end)
		e.depth++
		emitBody(label)
		e.depth--
		e.line("}")
	}
	if e.exprFits64(startExpr) && e.exprFits64(endExpr) {
		emitFast64()
		return
	}
	// Cap split nesting at 2 levels so deeply nested dynamic range loops
	// cannot grow emitted Go exponentially; deeper loops still use the
	// specialized +1 condition without RangeStep.
	if e.rangeFastDepth < 2 {
		e.rangeFastDepth++
		e.linef("if %s.Fits64() && %s.Fits64() {", start, end)
		e.depth++
		emitFast64()
		e.depth--
		e.line("} else {")
		e.depth++
		emitWide()
		e.depth--
		e.line("}")
		e.rangeFastDepth--
		return
	}
	emitWide()
}

// emitForCollection writes `for v in list|array|map` and the dual-binding
// forms, with the interpreter's traversal guards as cleanups.
func (e *nativeEmitter) emitForCollection(s *statement) {
	label := e.newLoopLabel(loopNeedsControl(s.body))
	e.emitCollectionLoop(s.expr, s.name, s.secondName, s.binding, s.secondBinding, label, false, func() {
		e.statements(s.body, "")
	})
}

// emitCollectionLoop emits one collection traversal. transparent is true for
// a collect entry's for loop: it is a Go loop but not a Zhex loop target, so
// break/continue inside it still reach the enclosing Zhex loop's label.
func (e *nativeEmitter) emitCollectionLoop(expr *expression, name, secondName string, binding, secondBinding *binding, label string, transparent bool, body func()) {
	enter := func() {
		if !transparent {
			e.pushLoopLabel(label)
		}
	}
	leave := func() {
		if !transparent {
			e.popLoopLabel()
		}
	}
	e.fn.pre = &strings.Builder{}
	receiver := e.expr(expr)
	e.flushPre()
	temp := e.temp()
	e.linef("%s := %s", temp, receiver)
	local := e.localName(name)
	second := ""
	if secondName != "" {
		second = e.localName(secondName)
	}
	if kind, _, ok := collectionInner(expr.typ); ok && kind == "List" {
		e.linef("%s.Active++", temp)
		e.pushCleanup(fmt.Sprintf("%s.Active--", temp))
		index, item := "_", "_"
		if second != "" {
			if e.fn.refs[binding] {
				index = "__i"
			}
			if e.fn.refs[secondBinding] {
				item = second
			}
		} else if e.fn.refs[binding] {
			item = local
		}
		e.emitLoopLabel(label)
		if index == "_" && item == "_" {
			e.linef("for range %s.Items {", temp)
		} else {
			e.linef("for %s, %s := range %s.Items {", index, item, temp)
		}
		e.depth++
		if index != "_" {
			e.linef("%s := zhexrt.I64(int64(%s))", local, index)
		}
		enter()
		body()
		leave()
		e.depth--
		e.line("}")
		e.popCleanup()
		return
	}
	if kind, _, ok := collectionInner(expr.typ); ok && kind == "Array" {
		e.linef("%s.Active++", temp)
		e.pushCleanup(fmt.Sprintf("%s.Active--", temp))
		index, item := "_", "_"
		if second != "" {
			if e.fn.refs[binding] {
				index = "__i"
			}
			if e.fn.refs[secondBinding] {
				item = second
			}
		} else if e.fn.refs[binding] {
			item = local
		}
		e.emitLoopLabel(label)
		if index == "_" && item == "_" {
			e.linef("for range %s.Items {", temp)
		} else {
			e.linef("for %s, %s := range %s.Items {", index, item, temp)
		}
		e.depth++
		if index != "_" {
			// Coordinates are a fresh list, matching the interpreter.
			e.linef("__coords := make([]zhexrt.Int, len(%s.Shape))", temp)
			e.linef("__n := int64(%s)", index)
			e.linef("for __axis := len(%s.Shape) - 1; __axis >= 0; __axis-- {", temp)
			e.depth++
			e.linef("__coords[__axis] = zhexrt.I64(__n %% %s.Shape[__axis])", temp)
			e.linef("__n /= %s.Shape[__axis]", temp)
			e.depth--
			e.line("}")
			e.linef("%s := &zhexrt.List[zhexrt.Int]{Items: __coords}", local)
		}
		enter()
		body()
		leave()
		e.depth--
		e.line("}")
		e.popCleanup()
		return
	}
	// map: single binding iterates values, dual binding key then value
	e.linef("%s.Active++", temp)
	e.linef("%s.Rows()", temp)
	e.pushCleanup(fmt.Sprintf("%s.Active--", temp))
	if !e.fn.refs[binding] && (second == "" || !e.fn.refs[secondBinding]) {
		e.emitLoopLabel(label)
		e.linef("for range %s.Rows() {", temp)
		e.depth++
	} else if second != "" {
		e.emitLoopLabel(label)
		e.linef("for _, __entry := range %s.Rows() {", temp)
		e.depth++
		if e.fn.refs[binding] {
			e.linef("%s := __entry.Key", local)
		}
		if e.fn.refs[secondBinding] {
			e.linef("%s := __entry.Value", second)
		}
	} else {
		e.emitLoopLabel(label)
		e.linef("for _, __entry := range %s.Rows() {", temp)
		e.depth++
		if e.fn.refs[binding] {
			e.linef("%s := __entry.Value", local)
		}
	}
	enter()
	body()
	leave()
	e.depth--
	e.line("}")
	e.popCleanup()
}

// emitForLines writes `for line in file.stream(path)` — the stream always
// closes, including on early returns inside the body.
func (e *nativeEmitter) emitForLines(s *statement) {
	e.fn.pre = &strings.Builder{}
	path := e.expr(s.expr)
	e.flushPre()
	file := e.temp()
	e.linef("%s := zhexrt.StreamOpen(%s, %s)", file, e.posVar(s.pos), path)
	e.pushCleanup(fmt.Sprintf("zhexrt.FileClose(%s)", file))
	name := e.localName(s.name)
	linePos := e.posVar(s.pos)
	label := e.newLoopLabel(loopNeedsControl(s.body))
	e.emitLoopLabel(label)
	e.line("for {")
	e.depth++
	next := "_"
	if e.fn.refs[s.binding] {
		next = e.temp()
	}
	e.linef("%s, __ok := zhexrt.StreamLine(%s, %s)", next, linePos, file)
	e.line("if !__ok {")
	e.depth++
	e.line("break")
	e.depth--
	e.line("}")
	if next != "_" {
		e.linef("%s := %s", name, next)
	}
	e.pushLoopLabel(label)
	e.statements(s.body, "")
	e.popLoopLabel()
	e.depth--
	e.line("}")
	e.popCleanup()
}

// emitForConsole writes `for line in console.lines()`, one line of standard
// input per pass.
func (e *nativeEmitter) emitForConsole(s *statement) {
	name := e.localName(s.name)
	linePos := e.posVar(s.pos)
	label := e.newLoopLabel(loopNeedsControl(s.body))
	e.emitLoopLabel(label)
	e.line("for {")
	e.depth++
	next := "_"
	if e.fn.refs[s.binding] {
		next = e.temp()
	}
	e.linef("%s, __ok := zhexrt.ConsoleLine(%s)", next, linePos)
	e.line("if !__ok {")
	e.depth++
	e.line("break")
	e.depth--
	e.line("}")
	if next != "_" {
		e.linef("%s := %s", name, next)
	}
	e.pushLoopLabel(label)
	e.statements(s.body, "")
	e.popLoopLabel()
	e.depth--
	e.line("}")
}

// newLoopLabel reserves a Go label for one Zhex loop when the loop body has
// a break or continue targeting it. Go rejects unused labels, so a loop with
// no loop-control statement stays unlabeled.
func (e *nativeEmitter) newLoopLabel(needed bool) string {
	if !needed {
		return ""
	}
	e.loopCount++
	return fmt.Sprintf("__zhexLoop%d", e.loopCount)
}

func (e *nativeEmitter) emitLoopLabel(label string) {
	if label != "" {
		e.linef("%s:", label)
	}
}

func (e *nativeEmitter) pushLoopLabel(label string) {
	e.loopLabels = append(e.loopLabels, nativeLoopLabel{label: label, cleanupMark: len(e.fn.cleanups)})
}

func (e *nativeEmitter) popLoopLabel() {
	e.loopLabels = e.loopLabels[:len(e.loopLabels)-1]
}

// loopNeedsControl reports whether a loop body contains a break or continue
// targeting that loop. It descends into branches, match arms, catch
// handlers, flow steps, statement-value expressions, and nested loops'
// header expressions, but not into nested loop bodies. A statement-bearing
// AST field added later must extend this scan, the continue-only twin in
// wat.go (loopBodyContinues), and the checker's loopDepth together: a miss
// here means an unlabeled loop, and emitLoopControl fences loudly.
func loopNeedsControl(body []*statement) bool {
	return statementsHaveLoopControl(body)
}

func statementsHaveLoopControl(stmts []*statement) bool {
	for _, s := range stmts {
		if statementHasLoopControl(s) {
			return true
		}
	}
	return false
}

func statementHasLoopControl(s *statement) bool {
	if s == nil {
		return false
	}
	switch s.kind {
	case "break", "continue":
		return true
	case "while", "for", "for-collection", "for-lines", "for-console":
		// A nested loop owns its body's break/continue; its header still
		// evaluates in this loop's body.
		return exprHasLoopControl(s.expr) || exprHasLoopControl(s.end) || exprHasLoopControl(s.step)
	case "defer":
		return false
	}
	if exprHasLoopControl(s.expr) || exprHasLoopControl(s.end) || exprHasLoopControl(s.step) {
		return true
	}
	if statementsHaveLoopControl(s.body) || statementsHaveLoopControl(s.otherwise) {
		return true
	}
	for _, step := range s.steps {
		if exprHasLoopControl(step) {
			return true
		}
	}
	return false
}

func exprHasLoopControl(x *expression) bool {
	if x == nil {
		return false
	}
	if x.kind == "statement-value" && statementHasLoopControl(x.statement) {
		return true
	}
	if exprHasLoopControl(x.left) || exprHasLoopControl(x.right) {
		return true
	}
	for _, arg := range x.args {
		if exprHasLoopControl(arg) {
			return true
		}
	}
	for _, arm := range x.arms {
		if statementsHaveLoopControl(arm.body) {
			return true
		}
	}
	if statementsHaveLoopControl(x.handler) {
		return true
	}
	for _, entry := range x.entries {
		if collectEntryHasLoopControl(entry) {
			return true
		}
	}
	return false
}

func collectEntryHasLoopControl(entry *collectEntry) bool {
	if entry == nil {
		return false
	}
	if exprHasLoopControl(entry.expr) || exprHasLoopControl(entry.rangeEnd) || exprHasLoopControl(entry.rangeStep) {
		return true
	}
	for _, inner := range entry.body {
		if collectEntryHasLoopControl(inner) {
			return true
		}
	}
	for _, inner := range entry.otherwise {
		if collectEntryHasLoopControl(inner) {
			return true
		}
	}
	return false
}

// emitLoopControl emits break and continue (#347) targeting the innermost
// Zhex loop by its Go label: a bare break inside a match arm would break the
// Go switch instead of the loop. Any intervening transparent loops (such as a
// collect entry's for loop) drain their cleanups before branching; the target
// loop's own cleanup runs after its closing brace.
func (e *nativeEmitter) emitLoopControl(kw string, pos position) {
	if len(e.loopLabels) == 0 {
		nativeFence(pos, kw+" statement")
	}
	target := e.loopLabels[len(e.loopLabels)-1]
	if target.label == "" {
		// Unreachable: the checker rejects loop control outside a loop and
		// loopNeedsControl labels every loop its scan finds control in, so
		// an empty label means the scan missed a carrier — fail loudly
		// instead of emitting a bare Go break that would bind to a switch.
		nativeFence(pos, kw+" statement")
	}
	if e.fn.hasDefer && len(e.fn.cleanups) > target.cleanupMark {
		e.linef("__zhexCleanups = __zhexCleanups[:len(__zhexCleanups)-%d]", len(e.fn.cleanups)-target.cleanupMark)
	}
	for i := len(e.fn.cleanups) - 1; i >= target.cleanupMark; i-- {
		e.linef("%s", e.fn.cleanups[i])
	}
	e.linef("%s %s", kw, target.label)
}

// emitDefer lowers one defer statement (#348) to a Go deferred closure:
// arguments, omitted word defaults, a function-value callee, and the catch
// handler's enclosing bindings evaluate eagerly into temps at defer time,
// then the closure invokes the target at function exit. Go's defer gives
// LIFO order, unwinds through console.exit/fail panics, and costs nothing
// when the defer never executes; explicit loop and stream cleanups stay as
// emitted and run before the deferred closures on normal and early returns.
func (e *nativeEmitter) emitDefer(s *statement) {
	call := s.expr
	var catch *expression
	if call != nil && call.kind == "catch" {
		catch = call
		call = call.left
	}
	e.fn.pre = &strings.Builder{}
	// Snapshot the catch handler's enclosing bindings at defer time: Go
	// closures capture variables by reference, so copy them into temps.
	savedCaptures := e.deferCaptures
	if catch != nil && len(s.deferCaptures) > 0 {
		captures := make(map[*binding]string, len(s.deferCaptures))
		for _, b := range s.deferCaptures {
			temp := e.temp()
			e.pre("%s := %s", temp, e.bindingName(b))
			e.pre("_ = %s", temp)
			captures[b] = temp
		}
		e.deferCaptures = captures
	} else {
		e.deferCaptures = nil
	}
	calleeTemp := ""
	if call.binding != nil && call.left != nil {
		calleeTemp = e.calleeRef(call)
	}
	// Eager arguments in source order, including omitted word/built-in defaults.
	var argTemps []string
	if len(call.sourceArgs) > 0 {
		argTemps = e.nativeCallArgs(call)
	} else {
		arguments := append([]*expression(nil), call.args...)
		if call.word != nil {
			for i := len(arguments); i < len(call.word.params); i++ {
				if call.word.params[i].defaultExpr == nil {
					nativeFence(call.pos, "word parameter defaults")
				}
				arguments = append(arguments, call.word.params[i].defaultExpr)
			}
		}
		values := e.exprs(arguments)
		argTemps = make([]string, len(values))
		for i, v := range values {
			temp := e.temp()
			e.pre("%s := %s", temp, v)
			argTemps[i] = temp
		}
	}
	if call.binding != nil && call.left == nil {
		calleeTemp = e.temp()
		e.pre("%s := %s", calleeTemp, e.bindingName(call.binding))
	}
	e.flushPre()
	body := e.deferClosureBody(call, catch, argTemps, calleeTemp)
	e.deferCaptures = savedCaptures
	e.line("__zhexDefers = append(__zhexDefers, func() {")
	for _, line := range strings.Split(strings.TrimSuffix(body, "\n"), "\n") {
		if line == "" {
			continue
		}
		e.line(line)
	}
	e.line("})")
}

// deferClosureBody emits the deferred call and its catch handler into a
// scratch buffer, returning the closure body's lines.
func (e *nativeEmitter) deferClosureBody(call *expression, catch *expression, argTemps []string, calleeTemp string) string {
	savedB, savedPre, savedDepth := e.b, e.fn.pre, e.depth
	savedHasDefer, savedCleanups, savedLabels := e.fn.hasDefer, e.fn.cleanups, e.loopLabels
	e.b, e.fn.pre, e.depth = strings.Builder{}, &strings.Builder{}, 1
	e.fn.hasDefer, e.fn.cleanups, e.loopLabels = false, nil, nil
	defer func() {
		e.b, e.fn.pre, e.depth = savedB, savedPre, savedDepth
		e.fn.hasDefer, e.fn.cleanups, e.loopLabels = savedHasDefer, savedCleanups, savedLabels
	}()

	// emitHandler wraps the catch handler's failure branch around one
	// Result error expression.
	emitHandler := func(errExpr string) {
		e.linef("if %s != nil {", errExpr)
		e.depth++
		if catch.binding != nil && e.fn.refs[catch.binding] {
			e.linef("%s := %s", e.localName(catch.binding.name), errExpr)
		}
		e.statements(catch.handler, "")
		e.depth--
		e.line("}")
	}
	switch {
	case call.binding != nil:
		_, fnResult, _ := functionTypeParts(call.binding.typ)
		callText := e.bindingCall(call, calleeTemp, argTemps)
		if isResult(fnResult) {
			res := e.temp()
			e.linef("%s := %s", res, callText)
			if catch != nil {
				emitHandler(res + ".Err")
			} else {
				e.linef("_ = %s", res)
			}
		} else {
			e.linef("%s", callText)
		}
	case call.word != nil:
		w := call.word
		args := append(append([]string(nil), argTemps...), e.posVar(call.pos))
		callText := fmt.Sprintf("%s(%s)", e.wordAt(w, call.pos), strings.Join(args, ", "))
		if w.inferred {
			errv := e.temp()
			e.linef("_, %s := %s", errv, callText)
			if catch != nil {
				emitHandler(errv)
			} else {
				e.linef("_ = %s", errv)
			}
		} else if _, ok := resultInner(w.result); ok {
			res := e.temp()
			e.linef("%s := %s", res, callText)
			if catch != nil {
				emitHandler(res + ".Err")
			} else {
				e.linef("_ = %s", res)
			}
		} else {
			e.linef("%s", callText)
		}
	default:
		callText := e.builtinCall(call, argTemps)
		if callText == "" {
			nativeFence(call.pos, call.text)
		}
		e.flushPre()
		if isCheckedCollectionOperation(call.text) && !call.checkedCollection {
			res := e.temp()
			e.linef("%s := %s", res, callText)
			e.linef("if %s.Err != nil {", res)
			e.depth++
			e.linef("panic(%s.Err)", res)
			e.depth--
			e.line("}")
		} else if isResult(call.typ) {
			res := e.temp()
			e.linef("%s := %s", res, callText)
			if catch != nil {
				emitHandler(res + ".Err")
			} else {
				e.linef("_ = %s", res)
			}
		} else if call.typ == unitType {
			e.linef("%s", callText)
		} else {
			e.linef("_ = %s", callText)
		}
	}
	return e.b.String()
}

// emitFlow writes a threaded flow or a with block as straight-line calls.
// A with block fixes the seed: every step receives it as the first
// argument instead of the previous step's result.
func (e *nativeEmitter) emitFlow(s *statement, target string) {
	e.fn.pre = &strings.Builder{}
	seed := e.expr(s.expr)
	e.flushPre()
	// materialize the seed once: a with block hands the same value to
	// every step, and a threaded flow starts from it
	seedTemp := e.temp()
	e.linef("%s := %s", seedTemp, seed)
	cursor := seedTemp
	withBlock := s.with != ""
	for index, step := range s.steps {
		e.fn.pre = &strings.Builder{}
		last := index == len(s.steps)-1
		first := cursor
		if withBlock {
			first = seedTemp
		}
		value := e.stepValue(step, first)
		if step.propagate {
			// a step marked try unwraps its Result and propagates the
			// failure to the word boundary exactly as the interpreter does
			// at each step (eval)
			value = e.unwrapStep(value)
		}
		e.flushPre()
		if last && target != "" && step.typ != unitType {
			e.linef("%s = %s", target, value)
			continue
		}
		// with-block steps discard their values (the seed is fixed); a
		// Unit step or the discarded tail runs for its effect
		if last || step.typ == unitType || withBlock {
			e.linef("_ = %s", value)
			cursor = "zhexrt.Unit{}"
			continue
		}
		next := e.temp()
		e.linef("%s := %s", next, value)
		cursor = next
	}
}

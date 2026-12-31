package lang

import (
	"fmt"
	"strings"
)

// --------------------------------------------------------------- statements

// statementValueType is a statement's value type, mirroring the checker:
// expression → its type, if → the matching branch type (neverType when a
// branch only returns), flow → the last step's effective type, everything
// else Unit.
func (e *watEmitter) statementValueType(s *statement) valueType {
	switch s.kind {
	case "expression":
		return s.expr.typ
	case "if":
		left := e.blockValueType(s.body)
		right := unitType
		if s.otherwise != nil {
			right = e.blockValueType(s.otherwise)
		}
		if left == neverType {
			return right
		}
		if right == neverType {
			return left
		}
		return left
	case "flow":
		last := s.steps[len(s.steps)-1]
		if inner, fallible := resultInner(last.typ); fallible && last.propagate {
			return inner
		}
		return last.typ
	case "return", "break", "continue":
		return neverType
	case "while":
		if whileNeverEnds(s) {
			return neverType
		}
	}
	return unitType
}

func (e *watEmitter) blockValueType(body []*statement) valueType {
	if len(body) == 0 {
		return unitType
	}
	return e.statementValueType(body[len(body)-1])
}

// blockValue emits the statements and leaves the last one's value on the
// stack (nothing for Unit), mirroring eval.block.
func (e *watEmitter) blockValue(body []*statement) {
	for i, s := range body {
		if i == len(body)-1 {
			e.statementValue(s)
			return
		}
		e.statementNeutral(s)
	}
}

func (e *watEmitter) statementNeutral(s *statement) {
	// A branch on an ordinary line drops what its arms produce (#226): a
	// plain if or match, each arm dropping its own tail, since the checker
	// lets those arms end with any type.
	if s.kind == "if" {
		e.ifNeutral(s)
		return
	}
	if s.kind == "expression" && s.expr.kind == "match" {
		e.matchExprMode(s.expr, true)
		return
	}
	// err(...) standing in a Unit word's tail is that word's result, not a
	// dropped value (checker: it is only legal in a tail).
	if e.unitTail && s.kind == "expression" && s.expr.kind == "call" && s.expr.text == "err" {
		e.pos = s.pos
		e.expr(s.expr)
		e.line("local.set $r")
		return
	}
	typ := e.statementValueType(s)
	e.statementValue(s)
	if typ != unitType && typ != neverType {
		e.line("drop")
	}
}

// blockNeutral emits every statement for effect, the arm body of a branch
// whose value nothing reads.
func (e *watEmitter) blockNeutral(body []*statement) {
	for _, s := range body {
		e.statementNeutral(s)
	}
}

// ifNeutral emits a statement if with no result type: each arm drops its
// tail value inside the arm, mirroring the checker's ordinary-line rule.
func (e *watEmitter) ifNeutral(s *statement) {
	e.expr(s.expr) // Bool condition
	e.line("if")
	e.depth++
	e.blockNeutral(s.body)
	e.depth--
	if s.otherwise != nil {
		e.line("else")
		e.depth++
		e.blockNeutral(s.otherwise)
		e.depth--
	}
	e.line("end")
}

func (e *watEmitter) statementValue(s *statement) {
	e.pos = s.pos
	switch s.kind {
	case "expression":
		e.expr(s.expr)
	case "return":
		e.returnStatement(s)
	case "pass":
	case "break", "continue":
		e.loopControlStatement(s)
	case "defer":
		e.emitDeferStatement(s)
	case "let", "var", "assign":
		e.expr(s.expr)
		if s.expr.typ != neverType {
			if name := e.local(s.binding); name != "" {
				e.line("local.set " + name)
			}
		}
	case "let-pattern":
		e.emitLetPattern(s)
	case "if":
		e.ifStatement(s)
	case "for":
		e.forRange(s)
	case "for-collection":
		e.forCollection(s)
	case "flow":
		e.flowStatement(s)
	case "for-lines":
		e.forLines(s)
	case "for-console":
		e.forConsole(s)
	case "while":
		e.whileStatement(s)
		if whileNeverEnds(s) {
			// The loop never ends; unreachable satisfies the value a reader
			// expects from this block, as in ifStatement.
			e.line("unreachable")
		}
	default:
		watFence(s.pos, s.kind)
	}
}

// emitLetPattern evaluates the RHS once into a temp and extracts each
// pattern binding's field from the inline record.
func (e *watEmitter) emitLetPattern(s *statement) {
	e.expr(s.expr)
	tmp := e.temp("lp"+e.nextID(), e.watLocalType(s.expr.typ))
	e.line("local.set " + tmp)
	fields, _ := inlineRecordFields(s.expr.typ)
	name := watInlineName(s.expr.typ)
	for i := range s.pattern {
		entry := &s.pattern[i]
		if entry.binding == nil {
			continue
		}
		local := e.local(entry.binding)
		if local == "" || entry.index >= len(fields) {
			continue
		}
		fieldType := fields[entry.index].typ
		e.line("local.get " + tmp)
		e.assertNonNull(s.expr.typ)
		e.linef("struct.get %s $f%d", name, entry.index)
		if fieldType == unitType {
			e.line("drop")
			continue
		}
		e.assertNonNull(fieldType)
		e.line("local.set " + local)
	}
}

// emitExitDrain emits the cleanup every word exit shares: open file.stream
// handles close first (the inner statement defer runs before the outer
// traversal's, LIFO), then each active traversal's counter drops — eval's
// defers run on the return path too, including the failure exit a
// propagating try takes out of the word (emitResultUnwrap's err arm).
func (e *watEmitter) emitExitDrain() {
	// Open file.stream handles close before the traversal counters release —
	// eval's inner statement defer runs before the outer traversal's (LIFO).
	for i := len(e.streams) - 1; i >= 0; i-- {
		e.line("local.get " + e.streams[i])
		e.line("call " + watStreamClose)
	}
	for _, c := range e.cleanups {
		e.bumpActive(c.local, c.structType, -1)
	}
}

// returnStatement stores the value (wrapping it for an inferred word, as
// eval.call does for returnValue), drains the exit path's cleanups
// (emitExitDrain), and exits through the single epilogue.
func (e *watEmitter) returnStatement(s *statement) {
	// The value is evaluated while traversal guards are still held, as in
	// eval, and stored before the exit path releases them.
	typ := unitType
	if s.expr != nil {
		typ = s.expr.typ
		e.expr(s.expr)
	}
	if e.resultLocal != "" {
		if e.wordInferred && !isResult(typ) {
			e.wrapSuccess(typ)
		}
		e.line("local.set $r")
	} else if typ != unitType && typ != neverType {
		e.line("drop")
	}
	e.emitExitDrain()
	e.emitDefers()
	e.line("br $zhex_ret")
}

func (e *watEmitter) ifStatement(s *statement) {
	origTyp := e.statementValueType(s)
	typ := origTyp
	if typ == neverType {
		typ = unitType // both branches diverge; no value crosses
	}
	e.expr(s.expr) // Bool condition
	if typ != unitType {
		e.linef("if (result %s)", e.watValueType(typ))
	} else {
		e.line("if")
	}
	e.depth++
	e.blockValue(s.body)
	e.depth--
	if s.otherwise != nil {
		e.line("else")
		e.depth++
		e.blockValue(s.otherwise)
		e.depth--
	}
	e.line("end")
	if origTyp == neverType {
		// Closing a void if resets the Wasm stack to []; mark unreachable so
		// an enclosing value-producing if/match/catch validates cleanly.
		e.line("unreachable")
	}
}

// nextID mints unique label/temp suffixes.
func (e *watEmitter) nextID() string {
	e.idCount++
	return fmt.Sprintf("%d", e.idCount)
}

// nextIDInt is the numeric mint behind nextID, for the $zjson_schema<N>
// builder and thunk names (watnames_m3).
func (e *watEmitter) nextIDInt() int {
	e.idCount++
	return e.idCount
}

// forRange emits `for n in range(start, end[, step])`: a plain i64 counter
// loop, empty when the step leads away from the end (eval.statement "for").
func (e *watEmitter) forRange(s *statement) {
	e.forRangeBody(s.expr, s.end, s.step, s.binding, loopBodyContinues(s.body), false, func() {
		for _, st := range s.body {
			e.statementNeutral(st)
		}
	})
}

// forRangeBody emits one range loop. transparent is true for a collect
// entry's range loop: it is not a Zhex loop target, so break and continue
// inside it still reach the enclosing Zhex loop.
func (e *watEmitter) forRangeBody(startExpr, endExpr, stepExpr *expression, binding *binding, needsCont, transparent bool, body func()) {
	k := e.nextID()
	n := e.local(binding)
	end := e.temp("end"+k, "i64")
	step := e.temp("step"+k, "i64")
	next := e.temp("next"+k, "i64")
	e.expr(startExpr)
	e.line("local.set " + n)
	e.expr(endExpr)
	e.line("local.set " + end)
	if stepExpr != nil {
		e.expr(stepExpr)
	} else {
		e.line("i64.const 1")
	}
	e.line("local.set " + step)
	e.line("local.get " + step)
	e.line("i64.eqz")
	e.line("if")
	e.depth++
	e.linef("i32.const %d", watFailRangeStep)
	e.line("call " + watFail)
	e.depth--
	e.line("end")
	cont := ""
	if needsCont && !transparent {
		cont = "$cont" + k
	}
	if !transparent {
		e.loopLabels = append(e.loopLabels, watLoopLabel{exit: "$exit" + k, cont: cont, cleanupMark: len(e.cleanups), streamMark: len(e.streams)})
	}
	e.line("block $exit" + k)
	e.depth++
	e.line("loop $loop" + k)
	e.depth++
	// (step > 0 && n < end) || (step < 0 && n > end)
	e.line("local.get " + step)
	e.line("i64.const 0")
	e.line("i64.gt_s")
	e.line("local.get " + n)
	e.line("local.get " + end)
	e.line("i64.lt_s")
	e.line("i32.and")
	e.line("local.get " + step)
	e.line("i64.const 0")
	e.line("i64.lt_s")
	e.line("local.get " + n)
	e.line("local.get " + end)
	e.line("i64.gt_s")
	e.line("i32.and")
	e.line("i32.or")
	e.line("if")
	e.depth++
	if cont != "" {
		e.line("block " + cont)
		e.depth++
	}
	body()
	if cont != "" {
		e.depth--
		e.line("end")
	}
	// Advance by the step; stepping past the edge of Int ends the loop
	// there (n becomes end) instead of wrapping.
	e.line("local.get " + n)
	e.line("local.get " + step)
	e.line("i64.add")
	e.line("local.set " + next)
	e.line("local.get " + step)
	e.line("i64.const 0")
	e.line("i64.gt_s")
	e.line("local.get " + next)
	e.line("local.get " + n)
	e.line("i64.lt_s")
	e.line("i32.and")
	e.line("local.get " + step)
	e.line("i64.const 0")
	e.line("i64.lt_s")
	e.line("local.get " + next)
	e.line("local.get " + n)
	e.line("i64.gt_s")
	e.line("i32.and")
	e.line("i32.or")
	e.line("if")
	e.depth++
	e.line("local.get " + end)
	e.line("local.set " + n)
	e.line("else")
	e.line("local.get " + next)
	e.line("local.set " + n)
	e.depth--
	e.line("end")
	e.line("br $loop" + k)
	e.depth--
	e.line("end")
	e.depth--
	e.line("end")
	e.depth--
	e.line("end")
	if !transparent {
		e.loopLabels = e.loopLabels[:len(e.loopLabels)-1]
	}
}

// whileStatement emits `while cond` — a Unit statement supporting break and
// continue (#347). The condition is evaluated before the first pass and again
// after every pass, and the loop consumes no depth budget: the interpreter's
// while touches neither the counter nor any limit (DESIGN-M2 §5). A return
// inside the body branches to $zhex_ret, crossing the loop labels legally.
func (e *watEmitter) whileStatement(s *statement) {
	k := e.nextID()
	c := e.temp("while"+k, "i32")
	e.expr(s.expr)
	e.line("local.set " + c)
	cont := ""
	if loopBodyContinues(s.body) {
		cont = "$cont" + k
	}
	e.loopLabels = append(e.loopLabels, watLoopLabel{exit: "$exit" + k, cont: cont, cleanupMark: len(e.cleanups), streamMark: len(e.streams)})
	e.line("block $exit" + k)
	e.depth++
	e.line("loop $loop" + k)
	e.depth++
	e.line("local.get " + c)
	e.line("i32.eqz")
	e.line("br_if $exit" + k)
	if cont != "" {
		e.line("block " + cont)
		e.depth++
	}
	for _, st := range s.body {
		e.statementNeutral(st)
	}
	if cont != "" {
		e.depth--
		e.line("end")
	}
	e.expr(s.expr)
	e.line("local.set " + c)
	e.line("br $loop" + k)
	e.depth--
	e.line("end")
	e.depth--
	e.line("end")
	e.loopLabels = e.loopLabels[:len(e.loopLabels)-1]
}

func (e *watEmitter) bumpActive(local, structType string, delta int) {
	e.line("local.get " + local)
	e.line("local.get " + local)
	e.line("struct.get " + structType + " $active")
	e.line("i32.const 1")
	if delta > 0 {
		e.line("i32.add")
	} else {
		e.line("i32.sub")
	}
	e.line("struct.set " + structType + " $active")
}

// forCollection emits `for v in list|array` (dual bindings included): it
// snapshots the items array, increments the wrapper's $active counter, loops,
// then decrements — mirroring eval's defer, with a counter so nested
// traversals of one collection work. Writes and appends during traversal
// fail 10 inside the prelude helpers.
func (e *watEmitter) forCollection(s *statement) {
	e.forCollectionBody(s.expr, s.pos, s.name, s.secondName, s.binding, s.secondBinding, loopBodyContinues(s.body), false, func() {
		for _, st := range s.body {
			e.statementNeutral(st)
		}
	})
}

// forCollectionBody emits one list/array/map traversal. transparent is true
// for a collect entry's for loop: it is not a Zhex loop target, so break and
// continue inside it still reach the enclosing Zhex loop (draining this
// traversal's guard first).
func (e *watEmitter) forCollectionBody(expr *expression, pos position, name, secondName string, binding, secondBinding *binding, needsCont, transparent bool, body func()) {
	if keyType, valType, isMap := mapTypes(expr.typ); isMap {
		e.forMapBody(expr, pos, name, secondName, binding, secondBinding, keyType, valType, needsCont, transparent, body)
		return
	}
	kind, inner, ok := collectionInner(expr.typ)
	if !ok {
		watFence(pos, string(expr.typ))
	}
	k := e.nextID()
	spec := watSpecOf(inner)
	unit := isUnitValue(inner)
	e.expr(expr)
	recvType := watListType(spec)
	if kind == "Array" {
		recvType = watArrayType(spec)
	}
	recv := e.temp("recv"+k, nullableRef("(ref "+recvType+")"))
	items := e.temp("items"+k, "(ref null "+watArrType(spec)+")")
	itemsLen := e.temp("len"+k, "i32")
	i := e.temp("i"+k, "i32")
	e.line("local.set " + recv)
	e.line("local.get " + recv)
	e.line("struct.get " + recvType + " $items")
	e.line("local.set " + items)
	if kind == "List" {
		// a list's logical length is the $len field (#187); the items
		// array may carry capacity slack beyond it
		e.line("local.get " + recv)
		e.line("struct.get " + recvType + " $len")
		e.line("local.set " + itemsLen)
	} else {
		e.line("local.get " + items)
		e.line("array.len")
		e.line("local.set " + itemsLen)
	}
	e.bumpActive(recv, recvType, 1)
	e.cleanups = append(e.cleanups, watCleanup{recv, recvType})
	cont := ""
	if needsCont && !transparent {
		cont = "$cont" + k
	}
	if !transparent {
		e.loopLabels = append(e.loopLabels, watLoopLabel{exit: "$exit" + k, cont: cont, cleanupMark: len(e.cleanups), streamMark: len(e.streams)})
	}
	e.line("i32.const 0")
	e.line("local.set " + i)
	e.line("block $exit" + k)
	e.depth++
	e.line("loop $loop" + k)
	e.depth++
	e.line("local.get " + i)
	e.line("local.get " + itemsLen)
	e.line("i32.lt_u")
	e.line("if")
	e.depth++
	if kind == "List" {
		// List dual binding: the first value is the zero-based index.
		e.readElem(items, i, inner)
		if secondBinding != nil {
			e.line("local.get " + i)
			e.line("i64.extend_i32_u")
			e.line("local.set " + e.local(binding))
		}
	} else if secondBinding != nil {
		// Array dual binding: the first value is the coordinates list,
		// rebuilt from the flat index exactly as eval does (axis
		// remainders, last axis first).
		e.emitCoords(recv, recvType, i, k, e.local(binding))
		e.readElem(items, i, inner)
	} else {
		e.readElem(items, i, inner)
	}
	if !unit {
		if secondBinding != nil {
			e.line("local.set " + e.local(secondBinding))
		} else {
			e.line("local.set " + e.local(binding))
		}
	}
	if cont != "" {
		e.line("block " + cont)
		e.depth++
	}
	body()
	if cont != "" {
		e.depth--
		e.line("end")
	}
	e.line("local.get " + i)
	e.line("i32.const 1")
	e.line("i32.add")
	e.line("local.set " + i)
	e.line("br $loop" + k)
	e.depth--
	e.line("end")
	e.depth--
	e.line("end")
	e.depth--
	e.line("end")
	e.cleanups = e.cleanups[:len(e.cleanups)-1]
	e.bumpActive(recv, recvType, -1)
	if !transparent {
		e.loopLabels = e.loopLabels[:len(e.loopLabels)-1]
	}
}

// forMap emits `for v in m` (values) and `for k, v in m` (key first, value
// second — eval's asymmetric binding order): snapshot the keys/vals arrays
// into locals, raise the guard counter for the traversal, loop, restore
// (DESIGN-M2 §3d). Mutating helpers fail 10 through the guard.
func (e *watEmitter) forMapBody(expr *expression, pos position, name, secondName string, binding, secondBinding *binding, keyType, valType valueType, needsCont, transparent bool, body func()) {
	k := e.nextID()
	kk, v := mapKeySpec(keyType), watSpecOf(valType)
	mapT := watMapType(kk, v)
	recv := e.temp("recv"+k, nullableRef("(ref "+mapT+")"))
	keys := e.temp("items"+k, "(ref null "+mapKeyArrType(kk)+")")
	vals := e.temp("vals"+k, "(ref null "+watArrType(v)+")")
	i := e.temp("i"+k, "i32")
	e.expr(expr)
	e.line("local.set " + recv)
	e.line("local.get " + recv)
	e.line("ref.as_non_null")
	e.line("call " + watMapCompact(kk, v))
	e.line("local.get " + recv)
	e.line("struct.get " + mapT + " $keys")
	e.line("local.set " + keys)
	e.line("local.get " + recv)
	e.line("struct.get " + mapT + " $vals")
	e.line("local.set " + vals)
	e.bumpActive(recv, mapT, 1)
	e.cleanups = append(e.cleanups, watCleanup{recv, mapT})
	cont := ""
	if needsCont && !transparent {
		cont = "$cont" + k
	}
	if !transparent {
		e.loopLabels = append(e.loopLabels, watLoopLabel{exit: "$exit" + k, cont: cont, cleanupMark: len(e.cleanups), streamMark: len(e.streams)})
	}
	e.line("i32.const 0")
	e.line("local.set " + i)
	e.line("block $exit" + k)
	e.depth++
	e.line("loop $loop" + k)
	e.depth++
	e.line("local.get " + i)
	e.line("local.get " + recv)
	e.line("struct.get " + mapT + " $len")
	e.line("i32.lt_u")
	e.line("if")
	e.depth++
	if secondBinding != nil {
		// dual: key first (cast out of the keys array), value second
		e.line("local.get " + keys)
		e.line("local.get " + i)
		e.line("array.get " + mapKeyArrType(kk))
		e.castFromEqref(keyType)
		e.line("local.set " + e.local(binding))
		if !isUnitValue(valType) {
			e.line("local.get " + vals)
			e.line("local.get " + i)
			e.line("array.get " + watArrType(v))
			e.castFromEqref(valType)
			e.line("local.set " + e.local(secondBinding))
		}
	} else if !isUnitValue(valType) {
		// single: values only
		e.line("local.get " + vals)
		e.line("local.get " + i)
		e.line("array.get " + watArrType(v))
		e.castFromEqref(valType)
		e.line("local.set " + e.local(binding))
	}
	if cont != "" {
		e.line("block " + cont)
		e.depth++
	}
	body()
	if cont != "" {
		e.depth--
		e.line("end")
	}
	e.line("local.get " + i)
	e.line("i32.const 1")
	e.line("i32.add")
	e.line("local.set " + i)
	e.line("br $loop" + k)
	e.depth--
	e.line("end")
	e.depth--
	e.line("end")
	e.depth--
	e.line("end")
	e.cleanups = e.cleanups[:len(e.cleanups)-1]
	e.bumpActive(recv, mapT, -1)
	if !transparent {
		e.loopLabels = e.loopLabels[:len(e.loopLabels)-1]
	}
}

// forLines emits `for line in file.stream(path)`: open once, loop
// $zhex_stream_line until its ok-null payload (clean EOF), close on every
// exit — the loop's own and an early word return (the streams list, which
// returnStatement drains). Open, read, and UTF-8 failures are hard staged
// code-17 errors inside the helpers (DESIGN-M3 §3).
func (e *watEmitter) forLines(s *statement) {
	k := e.nextID()
	handle := e.temp("fh"+k, "i32")
	line := e.temp("fl"+k, "(ref null "+watTypeString+")")
	e.expr(s.expr)
	e.line("call " + watStreamOpen)
	e.line("local.set " + handle)
	e.streams = append(e.streams, handle)
	e.loopLabels = append(e.loopLabels, watLoopLabel{exit: "$exit" + k, cont: "$loop" + k, cleanupMark: len(e.cleanups), streamMark: len(e.streams)})
	e.line("block $exit" + k)
	e.depth++
	e.line("loop $loop" + k)
	e.depth++
	e.line("local.get " + handle)
	e.line("call " + watStreamLine)
	e.line("struct.get " + watTypeResult + " $payload") // ok-null = EOF, ok-string = the chomped line
	e.line("ref.cast (ref null " + watTypeString + ")")
	e.line("local.set " + line)
	e.line("local.get " + line)
	e.line("ref.is_null")
	e.line("br_if $exit" + k)
	e.line("local.get " + line)
	e.line("ref.as_non_null")
	e.line("local.set " + e.local(s.binding))
	for _, st := range s.body {
		e.statementNeutral(st)
	}
	e.line("br $loop" + k)
	e.depth--
	e.line("end")
	e.depth--
	e.line("end")
	e.line("local.get " + handle)
	e.line("call " + watStreamClose)
	e.streams = e.streams[:len(e.streams)-1]
	e.loopLabels = e.loopLabels[:len(e.loopLabels)-1]
}

// forConsole emits `for line in console.lines()`: $zhex_console_line until it
// answers null at end of input. There is nothing to close; a failed read or
// invalid UTF-8 is a hard staged code-17 error inside the helper.
func (e *watEmitter) forConsole(s *statement) {
	k := e.nextID()
	line := e.temp("cl"+k, "(ref null "+watTypeString+")")
	e.loopLabels = append(e.loopLabels, watLoopLabel{exit: "$exit" + k, cont: "$loop" + k, cleanupMark: len(e.cleanups), streamMark: len(e.streams)})
	e.line("block $exit" + k)
	e.depth++
	e.line("loop $loop" + k)
	e.depth++
	e.line("call " + watConsoleLine)
	e.line("local.tee " + line)
	e.line("ref.is_null")
	e.line("br_if $exit" + k)
	e.line("local.get " + line)
	e.line("ref.as_non_null")
	e.line("local.set " + e.local(s.binding))
	for _, st := range s.body {
		e.statementNeutral(st)
	}
	e.line("br $loop" + k)
	e.depth--
	e.line("end")
	e.depth--
	e.line("end")
	e.loopLabels = e.loopLabels[:len(e.loopLabels)-1]
}

// loopControlStatement emits break and continue (#347): branch to the
// innermost loop's exit or continue label. Any intervening transparent loops
// (such as a collect entry's for loop) drain their traversal guards and
// streams before branching; the target loop's own epilogue runs after $exit.
func (e *watEmitter) loopControlStatement(s *statement) {
	if len(e.loopLabels) == 0 {
		watFence(s.pos, s.kind) // unreachable: the checker rejects this first
	}
	label := e.loopLabels[len(e.loopLabels)-1]
	for i := len(e.streams) - 1; i >= label.streamMark; i-- {
		e.line("local.get " + e.streams[i])
		e.line("call " + watStreamClose)
	}
	for i := len(e.cleanups) - 1; i >= label.cleanupMark; i-- {
		c := e.cleanups[i]
		e.bumpActive(c.local, c.structType, -1)
	}
	if s.kind == "continue" {
		if label.cont == "" {
			watFence(s.pos, s.kind) // unreachable: the body scan saw the continue
		}
		e.line("br " + label.cont)
		return
	}
	e.line("br " + label.exit)
}

// loopBodyContinues reports whether body contains a continue that targets
// this loop, so the emitter can skip the $cont block when none does. It
// descends into branches, match arms, catch handlers, and statement-values,
// but not into a nested loop's body (its continues target that loop); a
// nested loop's header expressions are still scanned because they are
// evaluated in this loop's scope. Keep it in step with the native scan
// (loopNeedsControl, which also watches break) and the checker's loopDepth;
// a miss here fails loudly in loopControlStatement via watFence.
func loopBodyContinues(body []*statement) bool {
	for _, s := range body {
		if statementContinues(s) {
			return true
		}
	}
	return false
}

func statementContinues(s *statement) bool {
	switch s.kind {
	case "continue":
		return true
	case "for", "for-collection", "for-lines", "for-console", "while":
		return exprContinues(s.expr) || exprContinues(s.end) || exprContinues(s.step)
	case "defer":
		return false
	}
	if exprContinues(s.expr) || exprContinues(s.end) || exprContinues(s.step) ||
		loopBodyContinues(s.body) || loopBodyContinues(s.otherwise) {
		return true
	}
	for _, step := range s.steps {
		if exprContinues(step) {
			return true
		}
	}
	return false
}

func exprContinues(x *expression) bool {
	if x == nil {
		return false
	}
	if exprContinues(x.left) || exprContinues(x.right) {
		return true
	}
	for _, a := range x.args {
		if exprContinues(a) {
			return true
		}
	}
	for i := range x.arms {
		if loopBodyContinues(x.arms[i].body) {
			return true
		}
	}
	if loopBodyContinues(x.handler) {
		return true
	}
	if x.statement != nil && statementContinues(x.statement) {
		return true
	}
	for _, entry := range x.entries {
		if collectEntryContinues(entry) {
			return true
		}
	}
	return false
}

func collectEntryContinues(entry *collectEntry) bool {
	if exprContinues(entry.expr) || exprContinues(entry.rangeEnd) || exprContinues(entry.rangeStep) {
		return true
	}
	for _, e := range entry.body {
		if collectEntryContinues(e) {
			return true
		}
	}
	for _, e := range entry.otherwise {
		if collectEntryContinues(e) {
			return true
		}
	}
	return false
}

// ------------------------------------------------------------------- defer

// emitDefers drains this invocation's defer frame (#348). It is wired into
// every word exit — the normal tail, an explicit return, and the failing
// Result arm of a propagating try — and into $zhex_main's exits, so the
// registered cleanups run exactly once per path. Loop control never lands
// here: break and continue branch inside the loop, and the epilogues below
// keep the defer drain separate from the loop cleanup stack.
func (e *watEmitter) emitDefers() {
	if e.deferFrame == "" {
		return
	}
	e.line("local.get " + e.deferFrame)
	e.line("call " + watDeferRun)
}

// ensureDeferFrame allocates this invocation's defer frame on the first
// executed defer (#348): a hasDefer word whose defer sits in an untaken
// branch or zero-iteration loop allocates nothing.
func (e *watEmitter) ensureDeferFrame() {
	e.line("local.get " + e.deferFrame)
	e.line("ref.is_null")
	e.line("if")
	e.depth++
	e.line("call " + watDeferFrameNew)
	e.line("local.set " + e.deferFrame)
	e.depth--
	e.line("end")
}

// emitDeferStatement registers one executed defer (#348): the arguments
// evaluate eagerly, boxed into a closure env alongside a captured
// function-value callee and the catch handler's enclosing bindings, and the
// resulting closure pushes onto this invocation's frame. The site-local
// thunk unboxes the env and invokes the target when $zhex_defer_run pops
// it, LIFO.
func (e *watEmitter) emitDeferStatement(s *statement) {
	if e.deferFrame == "" {
		watFence(s.pos, "defer") // unreachable: hasDefer guards the frame local
	}
	call := s.expr
	var catch *expression
	if call != nil && call.kind == "catch" {
		catch = call
		call = call.left
	}
	if call.binding == nil && call.word == nil && !watDeferableBuiltin(call.text) {
		watFence(call.pos, call.text)
	}
	if call.normalized && len(call.sourceArgs) > 0 {
		// Evaluate supplied arguments in source order, then omitted defaults
		// in parameter order, into parameter-order locals before boxing into
		// the defer closure env (matching eval and normal calls).
		placed := call.args
		defer func() { call.args = placed }()
		e.prepareNormalizedCall(call)
	}
	var extraDefaults []*expression
	if call.word != nil {
		for i := len(call.args); i < len(call.word.params); i++ {
			if call.word.params[i].defaultExpr == nil {
				watFence(call.pos, "word parameter defaults")
			}
			extraDefaults = append(extraDefaults, call.word.params[i].defaultExpr)
		}
	}
	id := e.nextID()
	env := e.temp("denv"+id, nullableRef("(ref "+watTypeArrRef+")"))
	slots := 0
	if call.binding != nil {
		e.callee(call)
	}
	for _, arg := range call.args {
		e.expr(arg)
		e.boxEnv(arg.typ)
		slots++
	}
	for _, def := range extraDefaults {
		e.expr(def)
		e.boxEnv(def.typ)
		slots++
	}
	calleeSlot := -1
	if call.binding != nil {
		calleeSlot = slots
		e.line("local.get " + e.local(call.binding))
		e.line("ref.as_non_null")
		slots++
	}
	for _, b := range s.deferCaptures {
		if b.typ == unitType {
			e.line("ref.null eq")
		} else {
			e.line("local.get " + e.local(b))
			e.assertNonNull(b.typ)
			e.boxEnv(b.typ)
		}
		slots++
	}
	if slots == 0 {
		e.line("i32.const 0")
		e.linef("array.new_default %s", watTypeArrRef)
	} else {
		e.linef("array.new_fixed %s %d", watTypeArrRef, slots)
	}
	e.line("local.set " + env)
	thunk := fmt.Sprintf("$zdthunk%s", id)
	e.ensureDeferFrame()
	e.line("local.get " + e.deferFrame)
	e.line("ref.as_non_null")
	e.line("ref.func " + thunk)
	e.line("local.get " + env)
	e.line("ref.as_non_null")
	e.line("struct.new " + watTypeClosure)
	e.line("call " + watDeferPush)
	e.appendDeferThunk(thunk, s, call, catch, calleeSlot)
}

// appendDeferThunk builds the site-local deferred-call thunk (#348): it
// takes the closure, unboxes the env slots — the eager args, an optional
// callee closure, the catch handler's captured bindings — into locals,
// invokes the target, and for a catch runs the handler with the error
// binding and the captured locals. The handler's fallback value drops, like
// the call's own result. A trap inside the thunk aborts without unwinding
// (the documented wasm limitation).
func (e *watEmitter) appendDeferThunk(name string, s *statement, call *expression, catch *expression, calleeSlot int) {
	savedB, savedDepth := e.b, e.depth
	savedLocals, savedCount := e.locals, e.localCount
	savedBindings, savedTemps := e.bindings, e.temps
	savedPos := e.pos
	savedResult, savedInferred := e.resultLocal, e.wordInferred
	savedFrame := e.deferFrame
	savedCleanups, savedStreams, savedLabels := e.cleanups, e.streams, e.loopLabels
	savedCursor, savedCursorType := e.flowCursor, e.flowCursorType
	e.b.Reset()
	e.depth, e.locals, e.localCount = 1, nil, 0
	e.bindings, e.temps = map[*binding]string{}, map[string]string{}
	e.resultLocal, e.wordInferred = "", false
	e.deferFrame = ""
	e.cleanups, e.streams, e.loopLabels = nil, nil, nil
	e.flowCursor, e.flowCursorType = "", unitType
	e.pos = call.pos
	defer func() {
		e.b, e.depth = savedB, savedDepth
		e.locals, e.localCount = savedLocals, savedCount
		e.bindings, e.temps = savedBindings, savedTemps
		e.pos = savedPos
		e.resultLocal, e.wordInferred = savedResult, savedInferred
		e.deferFrame = savedFrame
		e.cleanups, e.streams, e.loopLabels = savedCleanups, savedStreams, savedLabels
		e.flowCursor, e.flowCursorType = savedCursor, savedCursorType
	}()

	params := []string{"(param $clo (ref " + watTypeClosure + "))"}
	envBase := len(call.args)
	if call.word != nil && len(call.word.params) > envBase {
		envBase = len(call.word.params)
	}
	if calleeSlot >= 0 {
		envBase++
	}
	// Bind the handler's captured bindings from their env slots.
	for i, b := range s.deferCaptures {
		if b.typ == unitType {
			e.bindings[b] = "" // a Unit binding carries no value
			continue
		}
		local := e.local(b)
		e.envGet(envBase+i, b.typ)
		e.line("local.set " + local)
	}

	resTemp := ""
	// handleResult consumes the call's result: dropped when plain, or — for
	// a catch — staged and its failure arm runs the handler.
	handleResult := func(resultType valueType) {
		if catch == nil {
			if resultType != unitType {
				e.line("drop")
			}
			return
		}
		if resTemp == "" {
			resTemp = e.temp("dres", nullableRef("(ref "+watTypeResult+")"))
		}
		e.line("local.set " + resTemp)
		e.line("local.get " + resTemp)
		e.line("struct.get " + watTypeResult + " $tag")
		e.line("if")
		e.depth++
		if catch.binding != nil {
			// eval's catch binds the err payload — value{fault: ...} — not
			// the Result struct (DESIGN-M2 §2d).
			e.line("local.get " + resTemp)
			e.line("struct.get " + watTypeResult + " $payload")
			e.line("local.set " + e.local(catch.binding))
		}
		e.blockNeutral(catch.handler)
		e.depth--
		e.line("end")
	}
	switch {
	case call.word != nil:
		w := call.word
		for i, p := range w.params {
			if p.typ == unitType {
				e.line("i32.const 0") // Unit parameter placeholder (§2)
				continue
			}
			e.envGet(i, p.typ)
		}
		e.line("call " + watWordName(w))
		handleResult(w.result)
	case call.binding != nil:
		fnParams, fnResult, _ := functionTypeParts(call.binding.typ)
		tgt := e.temp("dtgt", nullableRef("(ref "+watTypeClosure+")"))
		e.line("local.get $clo")
		e.line("struct.get " + watTypeClosure + " $env")
		e.line("ref.as_non_null")
		e.linef("i32.const %d", calleeSlot)
		e.line("array.get " + watTypeArrRef)
		e.line("ref.cast (ref " + watTypeClosure + ")")
		e.line("local.set " + tgt)
		e.line("local.get " + tgt)
		e.line("ref.as_non_null")
		for i, p := range fnParams {
			if isUnitValue(p) {
				e.line("ref.null eq") // Unit has no value; the eq param carries null
				continue
			}
			e.envGet(i, p)
		}
		specs := make([]watSpec, len(fnParams))
		for i, p := range fnParams {
			specs[i] = watSpecOf(p)
		}
		cloSpec := watSpecOf(fnResult)
		if isUnitValue(fnResult) {
			cloSpec = watCloVoid
		}
		cloName := e.cloType(specs, cloSpec)
		e.markInvocation(call.pos)
		e.line("local.get " + tgt)
		e.line("ref.as_non_null")
		e.line("struct.get " + watTypeClosure + " $fn")
		e.line("ref.cast (ref " + cloName + ")")
		e.line("call_ref " + cloName)
		if !isUnitValue(fnResult) {
			e.castFromEqref(fnResult)
		}
		handleResult(fnResult)
	default:
		if !watDeferableBuiltin(call.text) {
			watFence(call.pos, call.text) // unreachable: the statement fenced first
		}
		for i, arg := range call.args {
			if isUnitValue(arg.typ) {
				e.line("ref.null eq")
				continue
			}
			e.envGet(i, arg.typ)
		}
		e.builtinCore(call)
		if isResult(call.typ) {
			e.stamp(call.text, call.pos)
		}
		handleResult(call.typ)
	}
	e.thunks = append(e.thunks, e.funcText(name, params, ""))
	e.thunkNames = append(e.thunkNames, name)
}

// watDeferableBuiltin reports whether a builtin call can run inside a
// deferred thunk (#348): the thunkable builtins (the text family, the
// bytes.* and buffer.* words) plus the cleanup words file.close and
// file.write. Everything else fences by name.
func watDeferableBuiltin(text string) bool {
	if watThunkableBuiltin(text) {
		return true
	}
	switch text {
	case "file.close", "file.write":
		return true
	}
	return false
}

// readElem pushes items[i]; Unit elements push nothing.
func (e *watEmitter) readElem(items, i string, inner valueType) {
	if isUnitValue(inner) {
		return
	}
	e.line("local.get " + items)
	e.line("local.get " + i)
	e.line("array.get " + watArrType(watSpecOf(inner)))
	e.castFromEqref(inner)
}

// emitCoords builds the dual-binding coordinates List<Int> for the flat
// index in local i and stores it into bindingLocal.
func (e *watEmitter) emitCoords(recv, arrayType, i, k, bindingLocal string) {
	coords := e.temp("coords"+k, nullableRef("(ref "+watTypeArrI64+")"))
	n := e.temp("n"+k, "i64")
	axis := e.temp("axis"+k, "i32")
	e.line("local.get " + recv)
	e.line("struct.get " + arrayType + " $shape")
	e.line("array.len")
	e.line("array.new_default " + watTypeArrI64)
	e.line("local.set " + coords)
	e.line("local.get " + i)
	e.line("i64.extend_i32_u")
	e.line("local.set " + n)
	e.line("local.get " + recv)
	e.line("struct.get " + arrayType + " $shape")
	e.line("array.len")
	e.line("i32.const 1")
	e.line("i32.sub")
	e.line("local.set " + axis)
	e.line("block $axexit" + k)
	e.depth++
	e.line("loop $axloop" + k)
	e.depth++
	e.line("local.get " + axis)
	e.line("i32.const 0")
	e.line("i32.lt_s")
	e.line("if")
	e.depth++
	e.line("br $axexit" + k)
	e.depth--
	e.line("end")
	shapeAxis := func() {
		e.line("local.get " + recv)
		e.line("struct.get " + arrayType + " $shape")
		e.line("local.get " + axis)
		e.line("array.get " + watTypeArrI64)
	}
	e.line("local.get " + coords)
	e.line("local.get " + axis)
	e.line("local.get " + n)
	shapeAxis()
	e.line("i64.rem_s")
	e.line("array.set " + watTypeArrI64)
	e.line("local.get " + n)
	shapeAxis()
	e.line("i64.div_s")
	e.line("local.set " + n)
	e.line("local.get " + axis)
	e.line("i32.const 1")
	e.line("i32.sub")
	e.line("local.set " + axis)
	e.line("br $axloop" + k)
	e.depth--
	e.line("end")
	e.depth--
	e.line("end")
	e.line("local.get " + coords)
	e.line("local.get " + coords)
	e.line("array.len")
	e.line("i32.const 0")
	e.line("struct.new " + watListType(watSpecI64))
	e.line("local.set " + bindingLocal)
}

// matchExpr emits the ref.test if-chain in source arm order; the checker
// guarantees exhaustiveness, so the last arm is the final else (§7).
func (e *watEmitter) matchExpr(x *expression) {
	e.matchExprMode(x, false)
}

// matchExprMode emits a match. withValue=true crosses one result type —
// only sound where the checker made every arm agree (a read position).
// withValue=false, each arm drops its own tail, the ordinary-line rule of
// #226 for a match standing as a statement.
func (e *watEmitter) matchExprMode(x *expression, neutral bool) {
	subject := x.left.typ
	m := e.temp("m_"+watTypeKey(e.subjectLocalType(subject)), e.subjectLocalType(subject))
	e.expr(x.left)
	e.line("local.set " + m)
	withValue := !neutral && x.typ != unitType && x.typ != neverType
	vtype := ""
	if withValue {
		vtype = e.watValueType(x.typ)
	}
	for i := 0; i < len(x.arms)-1; i++ {
		arm := &x.arms[i]
		for pi := range arm.patterns {
			e.patternTest(subject, &arm.patterns[pi], "local.get "+m)
			if pi > 0 {
				e.line("i32.or")
			}
		}
		if withValue {
			e.linef("if (result %s)", vtype)
		} else {
			e.line("if")
		}
		e.depth++
		e.armBody(x, arm, m, neutral)
		e.depth--
		e.line("else")
		e.depth++
	}
	e.armBody(x, &x.arms[len(x.arms)-1], m, neutral)
	for i := 0; i < len(x.arms)-1; i++ {
		e.depth--
		e.line("end")
	}
	if x.typ == neverType {
		e.line("unreachable")
	}
}

// subjectLocalType is the local type a match subject of type t is staged in:
// the unboxed spec for numbers, an eq reference for everything else.
func (e *watEmitter) subjectLocalType(t valueType) string {
	switch t {
	case intType:
		return "i64"
	case boolType:
		return "i32"
	}
	return "(ref null eq)"
}

// patternTest emits instructions leaving one i32 on the stack: whether the
// value where read reads it matches the pattern.
func (e *watEmitter) patternTest(t valueType, p *matchPattern, read string) {
	switch p.kind {
	case "wildcard", "bind":
		e.line("i32.const 1")
	case "text":
		e.line(read)
		e.line("ref.cast (ref " + watTypeString + ")")
		e.stringConst(p.literal)
		e.line("call " + watStrEq)
	case "number":
		if !p.number.Fits64() {
			// The WAT lane carries Ints as i64; the interpreter's 128-bit
			// width fences here rather than truncating the literal.
			watFence(p.pos, "integers beyond the signed 64-bit range")
		}
		e.line(read)
		e.linef("i64.const %d", p.number.AsInt64())
		e.line("i64.eq")
	case "bool":
		e.line(read)
		if p.boolean {
			e.line("i32.const 1")
		} else {
			e.line("i32.const 0")
		}
		e.line("i32.eq")
	default:
		v := e.variantStructFor(t, p)
		e.line(read)
		e.linef("ref.test (ref %s)", v)
		if !patternNeedsFields(p) {
			return
		}
		// the payload tests read the struct, so they run only where the
		// ref.test already matched: a cast of the other variants traps
		e.linef("if (result i32)")
		e.depth++
		holder := e.temp("p"+e.nextID(), "(ref null "+v+")")
		e.line(read)
		e.linef("ref.cast (ref %s)", v)
		e.line("local.set " + holder)
		first := true
		for i := range p.fields {
			field := &p.fields[i]
			if field.kind == "wildcard" || field.kind == "bind" {
				continue
			}
			ft := e.watLocalType(p.types[i])
			if v == watTypeSomeRef {
				ft = "(ref null eq)"
			}
			ftemp := e.temp("f"+e.nextID(), ft)
			e.line("local.get " + holder)
			e.linef("struct.get %s %s", v, payloadFieldName(v, i))
			e.line("local.set " + ftemp)
			e.patternTest(p.types[i], field, "local.get "+ftemp)
			if first {
				first = false
			} else {
				e.line("i32.and")
			}
		}
		e.depth--
		e.line("else")
		e.depth++
		e.line("i32.const 0")
		e.depth--
		e.line("end")
	}
}

// payloadFieldName is the struct field holding payload field i: the Option
// prelude structs name it $value, user variants $f0 and up.
func payloadFieldName(structType string, i int) string {
	if strings.HasPrefix(structType, "$zhex_some_") {
		return "$value"
	}
	return fmt.Sprintf("$f%d", i)
}

// patternNeedsFields reports whether a variant pattern tests any payload
// field, so the condition has to read them.
func patternNeedsFields(p *matchPattern) bool {
	for i := range p.fields {
		if p.fields[i].kind != "wildcard" && p.fields[i].kind != "bind" {
			return true
		}
	}
	return false
}

// patternBinds reports whether a pattern binds a name anywhere inside.
func patternBinds(p *matchPattern) bool {
	switch p.kind {
	case "bind":
		return true
	case "variant":
		for i := range p.fields {
			if patternBinds(&p.fields[i]) {
				return true
			}
		}
	}
	return false
}

// armBody binds the arm's pattern names from the matched subject, then emits
// the arm's block value.
func (e *watEmitter) armBody(x *expression, arm *matchArm, m string, neutral bool) {
	e.bindPattern(x.left.typ, &arm.patterns[0], "local.get "+m, false)
	if neutral {
		e.blockNeutral(arm.body)
		return
	}
	e.blockValue(arm.body)
}

// bindPattern stores every name a matched pattern binds. eqref says the read
// yields a plain eq reference (an Option Some payload) that needs narrowing.
func (e *watEmitter) bindPattern(t valueType, p *matchPattern, read string, eqref bool) {
	switch p.kind {
	case "bind":
		if p.binding == nil {
			return
		}
		e.line(read)
		if eqref {
			e.castFromEqref(p.binding.typ)
		}
		if p.binding.typ == unitType {
			e.line("drop")
		} else {
			e.line("local.set " + e.local(p.binding))
		}
	case "variant":
		if !patternBinds(p) {
			return
		}
		v := e.variantStructFor(t, p)
		holder := e.temp("p"+e.nextID(), "(ref null "+v+")")
		e.line(read)
		e.linef("ref.cast (ref %s)", v)
		e.line("local.set " + holder)
		for i := range p.fields {
			field := &p.fields[i]
			if !patternBinds(field) {
				continue
			}
			ft := e.watLocalType(p.types[i])
			if v == watTypeSomeRef {
				ft = "(ref null eq)"
			}
			ftemp := e.temp("f"+e.nextID(), ft)
			e.line("local.get " + holder)
			e.linef("struct.get %s %s", v, payloadFieldName(v, i))
			e.line("local.set " + ftemp)
			e.bindPattern(p.types[i], field, "local.get "+ftemp, v == watTypeSomeRef)
		}
	}
}

// variantStructFor is the wasm struct type of one pattern's variant: user
// choices are struct-per-variant; Option uses the per-repr Some struct and
// the shared None struct (§2).
func (e *watEmitter) variantStructFor(subject valueType, p *matchPattern) string {
	base, args, applied := typeApplication(subject)
	lookup := string(subject)
	if applied {
		lookup = base
	}
	if lookup == "Option" {
		if p.variant == 0 {
			return watTypeNone
		}
		payload := valueType(unitType)
		if len(args) == 1 {
			payload = args[0]
		} else if len(p.types) > 0 {
			payload = p.types[0]
		}
		return watSomeType(watSpecOf(payload))
	}
	r := e.byID[lookup]
	if r == nil {
		watFence(e.pos, string(subject))
	}
	return watVariantName(r, p.variant)
}

// tryExpr unwraps a Result: the success payload on tag 0, else the failure
// exits here — br $zhex_ret with the struct stored (word) or fail 11 (top
// level), mirroring eval's propagation to the boundary.
func (e *watEmitter) tryExpr(x *expression) {
	res := e.temp("res", "(ref null "+watTypeResult+")")
	e.expr(x.left)
	e.line("local.set " + res)
	e.emitResultUnwrap(res, x.typ)
}

func (e *watEmitter) catchExpr(x *expression) {
	if inner, ok := optionInner(x.left.typ); ok {
		// Some holds the value itself, None has a struct of its own (#520)
		some := watSomeType(watSpecOf(inner))
		opt := e.temp("opt", "(ref null eq)")
		e.expr(x.left)
		e.line("local.set " + opt)
		e.line("local.get " + opt)
		e.line("ref.test (ref " + some + ")")
		if x.typ == unitType {
			e.line("if")
		} else {
			e.linef("if (result %s)", e.watValueType(x.typ))
		}
		e.depth++
		if x.typ != unitType {
			e.line("local.get " + opt)
			e.line("ref.cast (ref " + some + ")")
			e.line("struct.get " + some + " $value")
			if some == watTypeSomeRef {
				e.castFromEqref(inner)
			}
		}
		e.depth--
		e.line("else")
		e.depth++
		e.blockValue(x.handler)
		e.depth--
		e.line("end")
		return
	}
	res := e.temp("res", "(ref null "+watTypeResult+")")
	e.expr(x.left)
	e.line("local.set " + res)
	e.line("local.get " + res)
	e.line("struct.get " + watTypeResult + " $tag")
	e.line("i32.eqz")
	if x.typ == unitType {
		e.line("if")
	} else {
		e.linef("if (result %s)", e.watValueType(x.typ))
	}
	e.depth++
	e.line("local.get " + res)
	e.line("struct.get " + watTypeResult + " $payload")
	if x.typ != unitType {
		e.unboxPayload(x.typ)
	} else {
		// the result-less if leaves nothing: discard the Unit payload
		e.line("drop")
	}
	e.depth--
	e.line("else")
	e.depth++
	if x.binding != nil {
		// eval's catch binds the err payload — value{fault: v.result.err} —
		// not the Result struct (DESIGN-M2 §2d); it stays opaque here.
		e.line("local.get " + res)
		e.line("struct.get " + watTypeResult + " $payload")
		e.line("local.set " + e.local(x.binding))
	}
	e.blockValue(x.handler)
	e.depth--
	e.line("end")
}

// emitResultUnwrap leaves the unwrapped success value on the stack, or exits
// on a failure payload; shared by try and fallible flow steps. The word exit
// stages the failing Result in $r, drains streams and traversal counters
// (emitExitDrain — eval's defers run on this path too), then branches to
// the epilogue; the top-level exit traps instead.
func (e *watEmitter) emitResultUnwrap(res string, inner valueType) {
	e.line("local.get " + res)
	e.line("struct.get " + watTypeResult + " $tag")
	e.line("i32.eqz")
	if isUnitValue(inner) {
		e.line("if")
	} else {
		e.linef("if (result %s)", e.watValueType(inner))
	}
	e.depth++
	e.line("local.get " + res)
	e.line("struct.get " + watTypeResult + " $payload")
	if !isUnitValue(inner) {
		e.unboxPayload(inner)
	} else {
		// the result-less if leaves nothing: discard the Unit payload
		e.line("drop")
	}
	e.depth--
	e.line("else")
	e.depth++
	if e.resultLocal != "" {
		e.line("local.get " + res)
		e.line("local.set $r")
		e.emitExitDrain() // streams and counters release on this exit too
		e.emitDefers()    // and word defers run before the failing Result returns
		e.line("br $zhex_ret")
	} else {
		// Top level: a real err value stages its message for the runner
		// (fail 16 since M3 — 12 stays the to-int mint; anything else keeps
		// M1's generic unhandled failure, the defensive err() case,
		// DESIGN-M2 §2d amended by DESIGN-M3 §8).
		e.emitExitDrain() // release active traversal guards and streams before top-level defers run
		e.emitDefers()    // top-level defers drain before the unhandled failure traps
		e.line("local.get " + res)
		e.line("struct.get " + watTypeResult + " $payload")
		e.line("ref.test (ref " + watTypeErr + ")")
		e.line("if")
		e.depth++
		e.linef("i32.const %d", watFailUnhandledResult)
		e.line("local.get " + res)
		e.line("struct.get " + watTypeResult + " $payload")
		e.line("ref.cast (ref " + watTypeErr + ")")
		e.line("struct.get " + watTypeErr + " " + watErrFieldMessage)
		e.line("ref.as_non_null")
		e.line("call " + watFailMsg)
		e.line("unreachable")
		e.depth--
		e.line("else")
		e.depth++
		e.linef("i32.const %d", watFailUnhandled)
		e.line("call " + watFail)
		e.line("unreachable") // the trap never returns; satisfy the result type
		e.depth--
		e.line("end")
		e.line("unreachable") // both inner paths trap; the outer arm never falls through
	}
	e.depth--
	e.line("end")
}

// flowStatement runs the seed into a cursor local, then each call-shaped
// step with the cursor as its first argument (args[0] is the tree's
// incoming-value slot); the last step's value is the flow's value. A with
// block is the same shape with a cursor that never updates: every step
// reads the seed local, and non-final step values drop. A closure binding
// is a legal step — e.call routes it to closureInvoke with the cursor
// already in args[0], and steps whose extra args hold holes route to
// partialCreation (DESIGN-M4 §3c).
func (e *watEmitter) flowStatement(s *statement) {
	prevCursor, prevType := e.flowCursor, e.flowCursorType
	defer func() { e.flowCursor, e.flowCursorType = prevCursor, prevType }()
	fid := e.nextID()
	curType := s.expr.typ
	cur := ""
	e.expr(s.expr)
	if !isUnitValue(curType) {
		cur = e.temp("c"+fid+"_0", e.watLocalType(curType))
		e.line("local.set " + cur)
	}
	for idx, step := range s.steps {
		if step.checkedCollection && !watCarriesChecked(step.text) {
			watFence(step.pos, "checked "+step.text)
		}
		e.flowCursor, e.flowCursorType = cur, curType
		e.call(step)
		nextType := step.typ
		if step.propagate {
			if inner, fallible := resultInner(nextType); fallible {
				res := e.temp("res", "(ref null "+watTypeResult+")")
				e.line("local.set " + res)
				e.emitResultUnwrap(res, inner)
				nextType = inner
			}
		}
		if idx == len(s.steps)-1 {
			return // the last step's value is the flow's value
		}
		if s.with != "" {
			if !isUnitValue(nextType) {
				e.line("drop")
			}
			continue
		}
		if !isUnitValue(nextType) {
			next := e.temp("c"+fid+"_"+fmt.Sprint(idx+1), e.watLocalType(nextType))
			e.line("local.set " + next)
			cur, curType = next, nextType
		} else {
			cur, curType = "", unitType
		}
	}
}

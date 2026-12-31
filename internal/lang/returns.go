package lang

import "fmt"

// checkReturn types an early exit (#406). The last line of a word stays its
// result; return leaves early with a value of the word's success type, or
// bare from a word that returns nothing. A word declaring Result<T, Error>
// still returns ok(...) or err(...), as it always has.
func (c *checker) checkReturn(s *statement, env *scope) (valueType, error) {
	if c.inDefer > 0 {
		return "", withHint(errorAt(s.pos, CodeDeferLocation, "return is not allowed inside a defer"),
			"let the deferred call finish normally")
	}
	w := c.word
	if w == nil {
		return "", withHint(errorAt(s.pos, CodeWordResult, "return is only allowed inside a word"),
			"remove `return`; it leaves a word early")
	}
	if c.inCollect > 0 {
		return "", withHint(errorAt(s.pos, CodeExpectedExpression, "return cannot leave a word from inside collect"),
			"handle the failure with a value here, or move the return out of the collect block")
	}
	success := w.result
	if w.inferred {
		success = w.success
	}
	// declared means the word names Result<T, Error> itself (or infers it
	// from a last line that builds one), so a return builds the Result too.
	declared := !w.inferred && isResult(w.result)
	if s.expr == nil {
		if success == unitType {
			return neverType, nil
		}
		hint := fmt.Sprintf("write `return value` with a value of type %s", success)
		if inner, ok := resultInner(success); ok {
			hint = "write return ok(value) or return err(failure)"
			if inner == unitType {
				hint = "write return ok()"
			}
		}
		return "", withHint(errorAt(s.pos, CodeWordResult, "return needs a value; word %q returns %s", w.name, success), hint)
	}
	expected := success
	if declared {
		expected = w.result
	}
	typ, err := c.expressionExpected(s.expr, env, expected)
	if err != nil {
		return "", err
	}
	// ok(...) and err(...) build the word's whole Result; block() rejects
	// any other Result expression.
	if typ == neverType || isResult(w.result) && typ == w.result {
		return neverType, nil
	}
	if declared {
		err := errorAt(s.pos, CodeWordResult, "return requires the enclosing word's declared Result type")
		if isSuccessOf(typ, w.result) {
			return "", withHint(err, "wrap the value, as in return ok(value)")
		}
		return "", err
	}
	if success == unitType {
		return "", withHint(withSpanRange(errorAt(s.pos, CodeWordResult, "word %q returns nothing; return cannot carry a value", w.name), s.pos, s.expr.end),
			"write a bare `return`, or declare the type of the value as the word's result")
	}
	if typ != success {
		where := ""
		if !w.inferredReturnType {
			where = fmt.Sprintf(" (declared at line %d)", w.pos.line)
		}
		err := withSpanRange(errorAt(s.pos, CodeWordResult, "return gives %s, but word %q returns %s%s", typ, w.name, success, where), s.pos, s.expr.end)
		if isResult(typ) {
			return "", withHint(err, "handle the Result with try or catch")
		}
		return "", err
	}
	if typ == errorType && expressionReturnsConcreteError(s.expr) {
		return "", errorAt(s.pos, CodeWordResult, "convert the concrete error explicitly with error.wrap before returning Error")
	}
	return neverType, nil
}

// endsInPass reports whether a block's value position is a pass, directly or
// through its own branches, so a mismatch can say that pass gives no value.
func endsInPass(body []*statement) bool {
	if len(body) == 0 {
		return false
	}
	last := body[len(body)-1]
	switch last.kind {
	case "pass":
		return true
	case "if":
		return endsInPass(last.body) || endsInPass(last.otherwise)
	}
	return exprEndsInPass(last.expr)
}

func exprEndsInPass(x *expression) bool {
	if x == nil {
		return false
	}
	switch x.kind {
	case "statement-value":
		return endsInPass([]*statement{x.statement})
	case "match":
		for _, arm := range x.arms {
			if endsInPass(arm.body) {
				return true
			}
		}
	case "catch":
		return endsInPass(x.handler)
	}
	return false
}

func passHint(want valueType) string {
	return fmt.Sprintf("`pass` does nothing and gives no value; end this branch with a value of type %s", want)
}

func endsInLoop(s *statement) bool {
	switch s.kind {
	case "while", "for", "for-lines", "for-collection", "for-console":
		return true
	}
	return false
}

// whileNeverEnds reports whether s is `while true` with no break belonging
// to it: the loop never ends, so nothing after it is needed and, as a last
// line, it counts like return (#492). Only the literal `true` counts.
func whileNeverEnds(s *statement) bool {
	return s != nil && s.kind == "while" && s.expr != nil && s.expr.kind == "bool" && s.expr.text == "true" && !loopOwnBreak(s.body)
}

// endsInEndlessLoop reports whether a body's last line is a loop that never
// ends, or an if or match with an arm that ends in one.
func endsInEndlessLoop(body []*statement) bool {
	if len(body) == 0 {
		return false
	}
	last := body[len(body)-1]
	if whileNeverEnds(last) || (last.kind == "if" && (endsInEndlessLoop(last.body) || endsInEndlessLoop(last.otherwise))) {
		return true
	}
	x := last.expr
	if x != nil && x.kind == "statement-value" && x.statement != nil {
		return endsInEndlessLoop([]*statement{x.statement})
	}
	if x != nil && x.kind == "match" {
		for _, arm := range x.arms {
			if endsInEndlessLoop(arm.body) {
				return true
			}
		}
	}
	return false
}

// loopOwnBreak reports whether a break in the loop body belongs to this
// loop. A break inside a nested loop targets that loop, so its body is not
// searched.
func loopOwnBreak(body []*statement) bool {
	for _, s := range body {
		if s == nil {
			continue
		}
		if s.kind == "break" {
			return true
		}
		if endsInLoop(s) {
			if exprHasBreak(s.expr) || exprHasBreak(s.end) || exprHasBreak(s.step) {
				return true
			}
			continue
		}
		if loopOwnBreak(s.body) || loopOwnBreak(s.otherwise) {
			return true
		}
		for _, step := range s.steps {
			if exprHasBreak(step) {
				return true
			}
		}
		if exprHasBreak(s.expr) || exprHasBreak(s.end) || exprHasBreak(s.step) {
			return true
		}
	}
	return false
}

func exprHasBreak(x *expression) bool {
	if x == nil {
		return false
	}
	if x.statement != nil {
		if loopOwnBreak([]*statement{x.statement}) {
			return true
		}
	}
	if exprHasBreak(x.left) || exprHasBreak(x.right) {
		return true
	}
	for _, arg := range x.args {
		if exprHasBreak(arg) {
			return true
		}
	}
	if x.kind == "catch" && loopOwnBreak(x.handler) {
		return true
	}
	for _, arm := range x.arms {
		if loopOwnBreak(arm.body) {
			return true
		}
	}
	return collectEntriesHaveBreak(x.entries)
}

func collectEntriesHaveBreak(entries []*collectEntry) bool {
	for _, e := range entries {
		if e == nil {
			continue
		}
		if exprHasBreak(e.expr) || exprHasBreak(e.rangeEnd) || exprHasBreak(e.rangeStep) {
			return true
		}
		if collectEntriesHaveBreak(e.body) || collectEntriesHaveBreak(e.otherwise) {
			return true
		}
	}
	return false
}

// statementsHaveReturn looks for a return among a body's statements and the
// blocks they nest directly.
func statementsHaveReturn(body []*statement) bool {
	for _, s := range body {
		if s.kind == "return" || statementsHaveReturn(s.body) || statementsHaveReturn(s.otherwise) {
			return true
		}
	}
	return false
}

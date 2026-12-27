package lang

const (
	unusedBindHint   = "bind it with `let`, or remove the line"
	unusedReturnHint = "write `return …` to answer here, or remove the line"
)

// unusedExpressionShape reports whether a statement that computes x throws
// its value away without a call's effect. Calls stay allowed whatever they
// return, including with try or catch behind them and as a flow's last step;
// record and choice constructors and partials do not count as calls here.
func unusedExpressionShape(x *expression) bool {
	if x == nil {
		return false
	}
	switch x.kind {
	case "try", "catch":
		return unusedExpressionShape(x.left)
	case "call":
		return x.partial || x.record != nil
	case "collect":
		return x.comprehension
	case "int", "bool", "string", "name", "field", "index", "slice", "unary", "binary", "is", "inline-record", "record-with", "list", "map":
		return true
	}
	return false
}

// unusedExpressionStart finds the leftmost position of an expression, past
// the operator, dot, bracket, try, or catch that its node records as pos.
func unusedExpressionStart(x *expression) position {
	if x == nil {
		return position{}
	}
	switch x.kind {
	case "binary", "is", "field", "index", "slice", "try", "catch":
		if x.left != nil {
			return unusedExpressionStart(x.left)
		}
	}
	return x.pos
}

// unusedExpressionEnd finds the end of an expression, including a catch's
// handler fallback whose expression node ends at the catch keyword.
func unusedExpressionEnd(x *expression) position {
	if x == nil {
		return position{}
	}
	if x.kind == "catch" && len(x.handler) > 0 {
		return unusedStatementEnd(x.handler[len(x.handler)-1])
	}
	return x.end
}

func unusedStatementEnd(s *statement) position {
	if s == nil {
		return position{}
	}
	switch s.kind {
	case "expression", "return", "let", "var", "let-pattern", "assign", "defer":
		if s.expr != nil {
			return unusedExpressionEnd(s.expr)
		}
	}
	if s.expr != nil {
		return unusedExpressionEnd(s.expr)
	}
	return s.pos
}

// recordUnused queues the checker's unused-value diagnostic for the first
// pass to return after every other error has had its chance.
func (c *checker) recordUnused(start, end position, typ valueType) {
	hint := unusedBindHint
	if c.word != nil {
		success := c.word.result
		if c.word.inferred {
			success = c.word.success
		} else if inner, ok := resultInner(c.word.result); ok {
			success = inner
		}
		if success == typ {
			hint = unusedReturnHint
		}
	}
	err := withHint(errorAt(start, CodeUnusedValue, "this value is not used"), hint)
	c.unused = append(c.unused, withSpanRange(err, start, end))
}

func (c *checker) unusedValueError() error {
	if len(c.unused) == 0 {
		return nil
	}
	return c.unused[0]
}

package lang

// hasPropagation is syntactic: a try always escapes its enclosing word, while
// catch handles its protected Result without propagation.
func hasPropagation(body []*statement) bool {
	for _, stmt := range body {
		if stmt.kind == "return" && stmt.expr != nil && stmt.expr.kind == "call" && stmt.expr.text == "err" {
			return true
		}
		if expressionHasPropagation(stmt.expr) || expressionHasPropagation(stmt.end) || expressionHasPropagation(stmt.step) || hasPropagation(stmt.body) || hasPropagation(stmt.otherwise) {
			return true
		}
		for _, step := range stmt.steps {
			if step.propagate || expressionHasPropagation(step) {
				return true
			}
		}
	}
	return false
}

// expressionHasHole reports whether a call leaves an argument open: a
// partial creation runs nothing yet, so a fail partial propagates nothing.
func expressionHasHole(x *expression) bool {
	if x.passed {
		return true
	}
	for _, arg := range x.args {
		if arg.kind == "hole" {
			return true
		}
	}
	return false
}

func expressionHasPropagation(x *expression) bool {
	if x == nil {
		return false
	}
	if x.kind == "try" {
		return true
	}
	if x.kind == "call" && x.text == "fail" && !expressionHasHole(x) {
		return true
	}
	if x.statement != nil && hasPropagation([]*statement{x.statement}) {
		return true
	}
	if expressionHasPropagation(x.left) || expressionHasPropagation(x.right) || hasPropagation(x.handler) {
		return true
	}
	for _, arg := range x.args {
		if expressionHasPropagation(arg) {
			return true
		}
	}
	for _, arm := range x.arms {
		if hasPropagation(arm.body) {
			return true
		}
	}
	return collectHasPropagation(x.entries)
}
func collectHasPropagation(entries []*collectEntry) bool {
	for _, e := range entries {
		if expressionHasPropagation(e.expr) || expressionHasPropagation(e.rangeEnd) || expressionHasPropagation(e.rangeStep) || collectHasPropagation(e.body) || collectHasPropagation(e.otherwise) {
			return true
		}
	}
	return false
}
func typeHasFunction(typ valueType) bool {
	if fields, ok := inlineRecordFields(typ); ok {
		for _, field := range fields {
			if typeHasFunction(field.typ) {
				return true
			}
		}
		return false
	}
	base, args, ok := typeApplication(typ)
	if !ok {
		return false
	}
	if base == "@function" {
		return true
	}
	for _, arg := range args {
		if typeHasFunction(arg) {
			return true
		}
	}
	return false
}
func expressionHasFunction(x *expression) bool {
	if x == nil {
		return false
	}
	if x.kind == "hole" || x.passed {
		return true
	}
	if x.statement != nil && blockHasFunction([]*statement{x.statement}) {
		return true
	}
	if expressionHasFunction(x.left) || expressionHasFunction(x.right) || blockHasFunction(x.handler) {
		return true
	}
	for _, arg := range x.args {
		if expressionHasFunction(arg) {
			return true
		}
	}
	for _, arm := range x.arms {
		if blockHasFunction(arm.body) {
			return true
		}
	}
	return collectHasFunction(x.entries)
}
func collectHasFunction(entries []*collectEntry) bool {
	for _, e := range entries {
		if expressionHasFunction(e.expr) || expressionHasFunction(e.rangeEnd) || expressionHasFunction(e.rangeStep) || collectHasFunction(e.body) || collectHasFunction(e.otherwise) {
			return true
		}
	}
	return false
}
func blockHasFunction(body []*statement) bool {
	for _, stmt := range body {
		if typeHasFunction(stmt.annotation) || expressionHasFunction(stmt.expr) || expressionHasFunction(stmt.end) || expressionHasFunction(stmt.step) || blockHasFunction(stmt.body) || blockHasFunction(stmt.otherwise) {
			return true
		}
		for _, step := range stmt.steps {
			if expressionHasFunction(step) {
				return true
			}
		}
	}
	return false
}
func (c *checker) needsFunctionInference(words []*word) bool {
	if c.constHasFunction() {
		return true
	}
	for _, w := range words {
		if typeHasFunction(w.result) || blockHasFunction(w.body) {
			return true
		}
		for _, p := range w.params {
			if typeHasFunction(p.typ) {
				return true
			}
		}
	}
	for _, m := range c.modules {
		for _, w := range m.order {
			if typeHasFunction(w.result) {
				return true
			}
			for _, p := range w.params {
				if typeHasFunction(p.typ) {
					return true
				}
			}
		}
	}
	for _, record := range c.types.all {
		for _, field := range record.fields {
			if typeHasFunction(field.typ) {
				return true
			}
		}
		for _, variant := range record.variants {
			for _, field := range variant.fields {
				if typeHasFunction(field.typ) {
					return true
				}
			}
		}
	}
	return false
}

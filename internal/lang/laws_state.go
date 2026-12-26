package lang

import "strings"

// outerAssignedBindings collects bindings already in env that are assigned
// anywhere within stmts, in deterministic first-seen order.
func outerAssignedBindings(stmts []*statement, env map[*binding]string) []*binding {
	var list []*binding
	seen := make(map[*binding]bool)
	var walkExpr func(x *expression)
	var walkBlock func(ss []*statement)
	var walkEntries func(entries []*collectEntry)
	walkEntries = func(entries []*collectEntry) {
		for _, entry := range entries {
			walkExpr(entry.expr)
			walkExpr(entry.rangeEnd)
			walkExpr(entry.rangeStep)
			walkEntries(entry.body)
			walkEntries(entry.otherwise)
		}
	}
	walkExpr = func(x *expression) {
		if x == nil {
			return
		}
		walkExpr(x.left)
		walkExpr(x.right)
		for _, a := range x.args {
			walkExpr(a)
		}
		for _, arm := range x.arms {
			walkBlock(arm.body)
		}
		walkBlock(x.handler)
		if x.statement != nil {
			walkBlock([]*statement{x.statement})
		}
		walkEntries(x.entries)
	}
	walkBlock = func(ss []*statement) {
		for _, s := range ss {
			if s == nil {
				continue
			}
			if s.kind == "assign" && s.binding != nil && env[s.binding] != "" && !seen[s.binding] {
				seen[s.binding] = true
				list = append(list, s.binding)
			}
			walkExpr(s.expr)
			walkExpr(s.end)
			walkExpr(s.step)
			walkBlock(s.body)
			walkBlock(s.otherwise)
			for _, step := range s.steps {
				walkExpr(step)
			}
		}
	}
	walkBlock(stmts)
	return list
}

func stateTupleExpr(mutated []*binding, env map[*binding]string) string {
	switch len(mutated) {
	case 0:
		return "()"
	case 1:
		return env[mutated[0]]
	default:
		parts := make([]string, len(mutated))
		for i, b := range mutated {
			parts[i] = env[b]
		}
		return "(" + strings.Join(parts, ", ") + ")"
	}
}

func stateTuplePat(names []string) string {
	switch len(names) {
	case 0:
		return "_"
	case 1:
		return names[0]
	default:
		return "(" + strings.Join(names, ", ") + ")"
	}
}

func (e *leanLawEmitter) bindStateTuple(computation string, mutated []*binding, env map[*binding]string, next func() (string, error)) (string, error) {
	if len(mutated) == 0 {
		rest, err := next()
		if err != nil {
			return "", err
		}
		return leanBind(computation, "_", rest), nil
	}
	fresh := make([]string, len(mutated))
	saved := make([]string, len(mutated))
	for i, b := range mutated {
		fresh[i] = e.temporary()
		saved[i] = env[b]
		env[b] = fresh[i]
	}
	rest, err := next()
	for i, b := range mutated {
		env[b] = saved[i]
	}
	if err != nil {
		return "", err
	}
	return leanBind(computation, stateTuplePat(fresh), rest), nil
}

// emitStateIf lowers a non-tail `if` statement into a computation returning the
// tuple of mutated outer bindings.
func (e *leanLawEmitter) emitStateIf(s *statement, mutated []*binding, env map[*binding]string) (string, error) {
	cond, err := e.expression(s.expr, env)
	if err != nil {
		return "", err
	}
	yes, err := e.stateBlock(s.body, mutated, env)
	if err != nil {
		return "", err
	}
	no, err := e.stateBlock(s.otherwise, mutated, env)
	if err != nil {
		return "", err
	}
	condVar := e.temporary()
	return leanBind(cond, condVar, "if "+condVar+" then "+yes+" else "+no), nil
}

// emitForRange lowers `for n in range(start, end)` into Laws.forRange threading
// the tuple of mutated outer bindings.
func (e *leanLawEmitter) emitForRange(s *statement, mutated []*binding, env map[*binding]string) (string, error) {
	if s.step != nil {
		return "", lawUnsupported(s.step.pos, "range step")
	}
	startTerm, err := e.expression(s.expr, env)
	if err != nil {
		return "", err
	}
	endTerm, err := e.expression(s.end, env)
	if err != nil {
		return "", err
	}
	startVar := e.temporary()
	endVar := e.temporary()
	initExpr := stateTupleExpr(mutated, env)

	iterVar := e.temporary()
	accVars := make([]string, len(mutated))
	saved := make([]string, len(mutated))
	for i, b := range mutated {
		accVars[i] = e.temporary()
		saved[i] = env[b]
		env[b] = accVars[i]
	}
	prevIter, hadIter := env[s.binding]
	env[s.binding] = iterVar
	stepBody, err := e.stateBlock(s.body, mutated, env)
	if hadIter {
		env[s.binding] = prevIter
	} else {
		delete(env, s.binding)
	}
	for i, b := range mutated {
		env[b] = saved[i]
	}
	if err != nil {
		return "", err
	}
	loopCall := "(Laws.forRange " + startVar + " " + endVar + " " + initExpr + " (fun " + iterVar + " " + stateTuplePat(accVars) + " => " + stepBody + "))"
	return leanBind(startTerm, startVar, leanBind(endTerm, endVar, loopCall)), nil
}

// stateBlock lowers a sequence of imperative statements (inside a loop or
// non-tail branch) to a computation returning the updated tuple of mutated bindings.
func (e *leanLawEmitter) stateBlock(stmts []*statement, mutated []*binding, env map[*binding]string) (string, error) {
	if len(stmts) == 0 {
		return leanOK(stateTupleExpr(mutated, env)), nil
	}
	s := stmts[0]
	rest := stmts[1:]
	switch s.kind {
	case "let", "var", "assign":
		value, err := e.expression(s.expr, env)
		if err != nil {
			return "", err
		}
		name := e.temporary()
		prev, hadPrev := env[s.binding]
		env[s.binding] = name
		body, err := e.stateBlock(rest, mutated, env)
		if hadPrev {
			env[s.binding] = prev
		} else {
			delete(env, s.binding)
		}
		if err != nil {
			return "", err
		}
		return leanBind(value, name, body), nil
	case "if":
		innerMut := outerAssignedBindings([]*statement{s}, env)
		comp, err := e.emitStateIf(s, innerMut, env)
		if err != nil {
			return "", err
		}
		return e.bindStateTuple(comp, innerMut, env, func() (string, error) {
			return e.stateBlock(rest, mutated, env)
		})
	case "for":
		innerMut := outerAssignedBindings(s.body, env)
		comp, err := e.emitForRange(s, innerMut, env)
		if err != nil {
			return "", err
		}
		return e.bindStateTuple(comp, innerMut, env, func() (string, error) {
			return e.stateBlock(rest, mutated, env)
		})
	case "expression":
		value, err := e.expression(s.expr, env)
		if err != nil {
			return "", err
		}
		body, err := e.stateBlock(rest, mutated, env)
		if err != nil {
			return "", err
		}
		return leanBind(value, "_", body), nil
	case "pass":
		return e.stateBlock(rest, mutated, env)
	case "return":
		return "", lawUnsupported(s.pos, "early return inside loop or branch")
	case "defer":
		return "", lawUnsupported(s.pos, "defer statement")
	case "let-pattern":
		if inline, ok := inlineRecordInType(s.expr.typ); ok {
			return "", lawUnsupported(s.pos, "inline named record type %s in destructuring", inline)
		}
		return "", lawUnsupported(s.pos, "statement %q here", s.kind)
	}
	return "", lawUnsupported(s.pos, "statement %q here", s.kind)
}

package lang

import (
	"fmt"
)

func (c *checker) block(body []*statement, env *scope, reads bool) (valueType, error) {
	c.blockDepth++
	defer func() { c.blockDepth-- }()
	typ := unitType
	for i, s := range body {
		previous := c.expected
		if i == len(body)-1 && s.kind == "expression" {
			c.expected = c.blockExpected
		} else {
			c.expected = ""
		}
		previousReads := c.valueReads
		c.valueReads = readsValue(body, i, reads)
		previousFlow := c.flowExpected
		c.flowExpected = ""
		if i == len(body)-1 && s.kind == "flow" {
			c.flowExpected = c.blockExpected
		}
		var err error
		typ, err = c.statement(s, env)
		c.flowExpected = previousFlow
		c.expected = previous
		c.valueReads = previousReads
		if err != nil {
			return "", err
		}
		if s.kind == "return" && s.expr != nil && isResult(s.expr.typ) {
			directConstructor := s.expr.kind == "call" && (s.expr.text == "ok" || s.expr.text == "err")
			flowConstructor := s.expr.kind == "statement-value" && s.expr.statement.kind == "flow" && len(s.expr.statement.steps) > 0 && (s.expr.statement.steps[len(s.expr.statement.steps)-1].text == "ok" || s.expr.statement.steps[len(s.expr.statement.steps)-1].text == "err")
			if !directConstructor && !flowConstructor {
				return "", errorAt(s.pos, CodeUnhandledResult, "return must construct a Result with ok or err")
			}
		}
		if isResult(typ) {
			constructor := s.kind == "expression" && s.expr.kind == "call" && (s.expr.text == "ok" || s.expr.text == "err")
			flowConstructor := s.kind == "flow" && len(s.steps) > 0 && s.steps[len(s.steps)-1].text == "ok"
			matchConstructor := s.kind == "expression" && s.expr.kind == "match"
			if i != len(body)-1 || !isResult(c.wordResult) || !(constructor || flowConstructor || matchConstructor || s.kind == "if") {
				return "", withHint(errorAt(s.pos, CodeUnhandledResult, "Result must be handled or propagated"), "use try or catch")
			}
		}
	}
	return typ, nil
}

// checkDefer types one deferred call (#348): a single call expression,
// optionally wrapped in a catch whose handler may read enclosing bindings —
// recorded on the statement so every target snapshots their values when the
// defer executes. The call's result must be plain (or handled by the catch):
// a Result or a try anywhere inside fails defer-result; non-call shapes,
// partials, and constructors fail defer-location.
func (c *checker) checkDefer(s *statement, env *scope) (valueType, error) {
	if c.inDefer > 0 {
		return "", withHint(errorAt(s.pos, CodeDeferLocation, "defer cannot be nested inside another defer"),
			"give the nested cleanup its own defer line in the enclosing word")
	}
	// Snapshot the bindings visible at the defer: any of them the catch
	// handler reads is captured at defer time, like Go's deferred closure.
	enclosing := map[*binding]bool{}
	for current := env; current != nil; current = current.parent {
		for _, b := range current.bindings {
			enclosing[b] = true
		}
	}
	call := s.expr
	if call != nil && call.kind == "catch" {
		call = call.left
	}
	savedLoopDepth := c.loopDepth
	c.loopDepth = 0
	c.inDefer++
	typ, err := c.expressionExpected(s.expr, env, "")
	c.inDefer--
	c.loopDepth = savedLoopDepth
	if err != nil {
		return "", err
	}
	if call == nil || call.kind != "call" {
		return "", withHint(errorAt(s.pos, CodeDeferLocation, "defer takes one call, such as defer file.close(f)"),
			"write the cleanup as a call; use one defer per cleanup or a helper word")
	}
	if call.partial {
		return "", withHint(errorAt(s.pos, CodeDeferLocation, "defer cannot schedule a partial"),
			"supply every argument in the deferred call")
	}
	if call.record != nil {
		return "", withHint(errorAt(s.pos, CodeDeferLocation, "defer takes a call, not a constructor"),
			"defer a cleanup word or built-in call instead")
	}
	if isResult(typ) {
		return "", withHint(errorAt(s.pos, CodeDeferResult, "deferred call yields %s", typ),
			"handle the failure with catch inside the defer, or call a helper word returning Unit")
	}
	if s.expr.kind == "catch" {
		s.deferCaptures = deferHandlerCaptures(s.expr.handler, enclosing)
	}
	return unitType, nil
}

// deferHandlerCaptures lists the enclosing bindings a defer's catch handler
// reads, in source order. Bindings the handler itself defines sit in inner
// scopes, so they never match the snapshot taken before the defer.
func deferHandlerCaptures(body []*statement, enclosing map[*binding]bool) []*binding {
	var out []*binding
	seen := map[*binding]bool{}
	add := func(b *binding) {
		if b != nil && enclosing[b] && !seen[b] {
			seen[b] = true
			out = append(out, b)
		}
	}
	var walkExpr func(x *expression)
	var walkEntries func(entries []*collectEntry)
	var walkBlock func(stmts []*statement)
	walkBlock = func(stmts []*statement) {
		for _, s := range stmts {
			if s == nil {
				continue
			}
			if s.kind == "assign" {
				add(s.binding)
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
	walkEntries = func(entries []*collectEntry) {
		for _, e := range entries {
			if e == nil {
				continue
			}
			walkExpr(e.expr)
			walkExpr(e.rangeEnd)
			walkExpr(e.rangeStep)
			walkEntries(e.body)
			walkEntries(e.otherwise)
		}
	}
	walkExpr = func(x *expression) {
		if x == nil {
			return
		}
		add(x.binding)
		walkExpr(x.left)
		walkExpr(x.right)
		for _, arg := range x.args {
			walkExpr(arg)
		}
		for i := range x.arms {
			walkBlock(x.arms[i].body)
		}
		walkBlock(x.handler)
		if x.statement != nil {
			walkBlock([]*statement{x.statement})
		}
		walkEntries(x.entries)
	}
	walkBlock(body)
	return out
}

// statementsHaveDefer reports whether any statement in body is a defer,
// descending into branches, match arms, catch handlers, and block-valued
// expressions — the fast-path flag eval and both compilers key on.
func statementsHaveDefer(body []*statement) bool {
	for _, s := range body {
		if statementHasDefer(s) {
			return true
		}
	}
	return false
}

func statementHasDefer(s *statement) bool {
	if s == nil {
		return false
	}
	if s.kind == "defer" {
		return true
	}
	if statementsHaveDefer(s.body) || statementsHaveDefer(s.otherwise) {
		return true
	}
	for _, step := range s.steps {
		if exprHasDefer(step) {
			return true
		}
	}
	return exprHasDefer(s.expr) || exprHasDefer(s.end) || exprHasDefer(s.step)
}

func exprHasDefer(x *expression) bool {
	if x == nil {
		return false
	}
	if x.kind == "statement-value" && statementHasDefer(x.statement) {
		return true
	}
	if x.kind == "catch" && statementsHaveDefer(x.handler) {
		return true
	}
	if exprHasDefer(x.left) || exprHasDefer(x.right) {
		return true
	}
	for _, arg := range x.args {
		if exprHasDefer(arg) {
			return true
		}
	}
	for i := range x.arms {
		if statementsHaveDefer(x.arms[i].body) {
			return true
		}
	}
	for _, entry := range x.entries {
		if collectEntryHasDefer(entry) {
			return true
		}
	}
	return false
}

func collectEntryHasDefer(entry *collectEntry) bool {
	if entry == nil {
		return false
	}
	if exprHasDefer(entry.expr) || exprHasDefer(entry.rangeEnd) || exprHasDefer(entry.rangeStep) {
		return true
	}
	for _, inner := range entry.body {
		if collectEntryHasDefer(inner) {
			return true
		}
	}
	for _, inner := range entry.otherwise {
		if collectEntryHasDefer(inner) {
			return true
		}
	}
	return false
}

// checkLineLoop checks the body of a loop whose source gives one String line
// per pass: file.stream and console.lines.
func (c *checker) checkLineLoop(s *statement, env *scope) (valueType, error) {
	inner := newScope(env)
	var err error
	s.binding, err = c.define(inner, s.pos, s.namePos, s.name, stringType, false)
	if err != nil {
		return "", err
	}
	c.loopDepth++
	bodyType, err := c.block(s.body, inner, false)
	c.loopDepth--
	if err == nil && isResult(bodyType) {
		return "", errorAt(s.pos, CodeUnhandledResult, "loop body cannot discard a Result")
	}
	return unitType, err
}

func (c *checker) statement(s *statement, env *scope) (valueType, error) {
	s.op = stmtOpFor(s.kind)
	if s.annotation != "" {
		typ, ok := c.normalizeType(s.annotation)
		if !ok {
			return "", c.typeError(s.pos, s.annotation)
		}
		s.annotation = typ
	}
	expected := s.annotation
	if expected == "" && s.kind == "assign" {
		if binding := env.find(s.name); binding != nil {
			expected = binding.typ
		}
	}
	if expected == "" && s.kind != "return" {
		expected = c.expected
	}
	if s.kind == "let-pattern" {
		expected = ""
	}
	if s.kind == "defer" {
		return c.checkDefer(s, env)
	}
	if s.kind == "pass" {
		return unitType, nil
	}
	if s.kind == "return" {
		return c.checkReturn(s, env)
	}
	if s.kind == "break" || s.kind == "continue" {
		if c.loopDepth == 0 {
			if c.inDefer > 0 {
				return "", withHint(errorAt(s.pos, CodeDeferLocation, "%s is not allowed inside a defer", s.kind),
					"let the deferred call finish normally; move the loop control out of the catch handler")
			}
			word := "break"
			if s.kind == "continue" {
				word = "continue"
			}
			return "", withHint(errorAt(s.pos, CodeLoopControl, "%s is only allowed inside a while or for loop", word),
				"move it into the loop body, or drop it")
		}
		return neverType, nil
	}
	if s.kind == "for-console" {
		return c.checkLineLoop(s, env)
	}
	holds := env
	if s.kind == "if" || s.kind == "while" {
		holds = newScope(env)
		c.names = holds
	}
	typ, err := c.expressionExpected(s.expr, holds, expected)
	c.names = nil
	if err != nil {
		return "", err
	}
	switch s.kind {
	case "expression":
		if !c.valueReads && typ != unitType && unusedExpressionShape(s.expr) {
			c.recordUnused(unusedExpressionStart(s.expr), unusedExpressionEnd(s.expr), typ)
		}
		return typ, nil
	case "let-pattern":
		if err := c.checkLetPattern(s, typ, env); err != nil {
			return "", err
		}
		return unitType, nil
	case "let", "var":
		if isResult(typ) {
			return "", withHint(withSpan(errorAt(s.pos, CodeUnhandledResult, "binding %s cannot hold a Result", s.name), s.expr),
				"handle it where it is bound: add try or catch to the right side")
		}
		if s.annotation != "" && typ != neverType && s.annotation != typ {
			err := withSpan(errorAt(s.pos, CodeAssignmentType, "binding %s has type %s; declared %s", s.name, typ, s.annotation), s.expr)
			if typ == unitType && exprEndsInPass(s.expr) {
				return "", withHint(err, passHint(s.annotation))
			}
			return "", err
		}
		bindType := typ
		if typ == neverType && s.annotation != "" {
			bindType = s.annotation
		}
		s.binding, err = c.define(env, s.pos, s.namePos, s.name, bindType, s.kind == "var")
		if err == nil {
			s.binding.origin = originOf(s.expr)
			if bindType == errorType && s.expr.binding != nil {
				s.binding.errorFamily = s.expr.binding.errorFamily
			}
			if bindType == errorType && s.kind == "var" {
				return "", errorAt(s.pos, CodeAssignmentType, "Error bindings must be immutable")
			}
		}
		return unitType, err
	case "assign":
		s.binding = env.find(s.name)
		if s.binding == nil {
			if cd, fields, priv := c.resolveConst(s.name); cd != nil {
				if priv != nil {
					return "", withHint(errorAt(s.pos, CodePrivateUse, "%q is private to module %q", cd.name, priv.name), fmt.Sprintf("remove the leading underscore in %s to export it", priv.path))
				}
				if len(fields) == 0 {
					return "", errorAt(s.pos, CodeImmutableName, "cannot assign to constant %q", s.name)
				}
			}
			return "", withHint(errorAt(s.pos, CodeUnknownName, "unknown name %q", s.name), nameHint(s.name, append(append(env.names(), c.constNames()...), c.wordNames()...)))
		}
		if !s.binding.mutable {
			return "", errorAt(s.pos, CodeImmutableName, "cannot assign to immutable name %q", s.name)
		}
		if typ != neverType && typ != s.binding.typ {
			err := errorAt(s.pos, CodeAssignmentType, "%s", narrated(fmt.Sprintf("assignment type %s does not match %s", typ, s.binding.typ), narrate(s.expr)))
			return "", withSpanRange(err, s.pos, s.expr.end)
		}
		// Narration must track the current value, not the defining one.
		s.binding.origin = originOf(s.expr)
		return unitType, nil
	case "if":
		if typ != boolType {
			err := withHint(errorAt(s.expr.pos, CodeConditionType, "%s", narrated(fmt.Sprintf("condition must have type Bool, found %s", typ), narrate(s.expr))), tryHint(typ))
			return "", withSpan(err, s.expr)
		}
		reads := c.valueReads
		if s.oneLine {
			c.inOneLineIf++
		}
		left, err := c.block(s.body, newScope(holds), reads)
		if err != nil {
			if s.oneLine {
				c.inOneLineIf--
			}
			return "", err
		}
		right, err := c.block(s.otherwise, newScope(env), reads)
		if s.oneLine {
			c.inOneLineIf--
		}
		if err != nil {
			return "", err
		}
		if !reads {
			// An ordinary line: the arms' values drop, so they may end
			// with any type (#226). A bare Result still never drops
			// silently — hand its type to the enclosing guards.
			if isResult(left) {
				return left, nil
			}
			if isResult(right) {
				return right, nil
			}
			return unitType, nil
		}
		if left == neverType {
			return right, nil
		}
		if right == neverType {
			return left, nil
		}
		if left != right {
			hint := branchMismatchHint
			if left == unitType && endsInPass(s.body) {
				hint = passHint(right)
			} else if right == unitType && endsInPass(s.otherwise) {
				hint = passHint(left)
			}
			return "", withHint(errorAt(s.pos, CodeBranchType, "branch result types must match: %s and %s", left, right), hint)
		}
		return left, nil
	case "for":
		end, err := c.expression(s.end, env)
		if err != nil {
			return "", err
		}
		step := intType
		if s.step != nil {
			step, err = c.expression(s.step, env)
			if err != nil {
				return "", err
			}
			if literalZeroRangeStep(s.step) {
				return "", rangeStepError(s.step)
			}
		}
		if typ != intType || end != intType || step != intType {
			return "", errorAt(s.pos, CodeRangeType, "range bounds and step must have type Int")
		}
		inner := newScope(env)
		s.binding, err = c.define(inner, s.pos, s.namePos, s.name, intType, false)
		if err != nil {
			return "", err
		}
		c.loopDepth++
		bodyType, err := c.block(s.body, inner, false)
		c.loopDepth--
		if err == nil && isResult(bodyType) {
			return "", errorAt(s.pos, CodeUnhandledResult, "loop body cannot discard a Result")
		}
		return unitType, err
	case "for-collection":
		kind, element, ok := collectionInner(typ)
		mapKey, mapValue, isMap := mapTypes(typ)
		if isMap {
			kind = "Map"
			element = mapValue
			ok = true
		}
		if !ok {
			return "", errorAt(s.pos, CodeRangeType, "collection loop requires a List, Array, or Map")
		}
		readsConstant(s.expr)
		inner := newScope(env)
		first := element
		if s.secondName != "" {
			if kind == "List" {
				first = intType
			} else if kind == "Map" {
				first = mapKey
			} else {
				first = "List<Int>"
			}
		}
		s.binding, err = c.define(inner, s.pos, s.namePos, s.name, first, false)
		if err != nil {
			return "", err
		}
		if s.secondName != "" {
			s.secondBinding, err = c.define(inner, s.pos, s.secondNamePos, s.secondName, element, false)
			if err != nil {
				return "", err
			}
		}
		c.loopDepth++
		bodyType, err := c.block(s.body, inner, false)
		c.loopDepth--
		if err == nil && isResult(bodyType) {
			return "", errorAt(s.pos, CodeUnhandledResult, "loop body cannot discard a Result")
		}
		return unitType, err
	case "for-lines":
		if typ != stringType {
			return "", errorAt(s.pos, CodeRangeType, "file.stream path must have type String")
		}
		return c.checkLineLoop(s, env)
	case "while":
		if typ != boolType {
			err := withHint(errorAt(s.expr.pos, CodeConditionType, "%s", narrated(fmt.Sprintf("condition must have type Bool, found %s", typ), narrate(s.expr))), tryHint(typ))
			return "", withSpan(err, s.expr)
		}
		c.loopDepth++
		bodyType, err := c.block(s.body, newScope(holds), false)
		c.loopDepth--
		if err == nil && isResult(bodyType) {
			return "", errorAt(s.pos, CodeUnhandledResult, "loop body cannot discard a Result")
		}
		if err == nil && whileNeverEnds(s) {
			return neverType, nil
		}
		return unitType, err
	case "flow":
		if isResult(typ) {
			return "", errorAt(s.pos, CodeUnhandledResult, "flow seed Result must be handled with try or catch")
		}
		seed := typ
		if s.with != "" {
			if seed == unitType && len(s.steps) > 0 {
				return "", withHint(errorAt(s.steps[0].pos, CodeWithSeed, "with steps cannot receive a Unit seed"),
					fmt.Sprintf("the seed expression on line %d produces Unit; give with a value-producing line", s.expr.pos.line))
			}
		}
		result := typ
		for index, step := range s.steps {
			if s.with != "" {
				if err := c.checkWithStep(step, s.with, func(name string) bool { return env.find(name) != nil }); err != nil {
					return "", err
				}
			}
			env, err := c.called(step, env)
			if err != nil {
				return "", err
			}
			if err := c.normalizeFlowStep(step, func(name string) bool {
				b := env.find(name)
				if b == nil {
					return false
				}
				_, _, ok := functionTypeParts(b.typ)
				return ok
			}); err != nil {
				return "", err
			}
			if step.propagate && c.inDefer > 0 {
				return "", withHint(errorAt(step.pos, CodeDeferResult, "try cannot escape a deferred call"),
					"handle the failure with catch inside the defer, or call a helper word returning Unit")
			}
			if step.propagate && c.inDefault != "" {
				return "", errorAt(step.pos, CodeTryInput, "%s default cannot propagate a Result", c.inDefault)
			}
			if step.propagate && isCheckedCollectionOperation(step.text) {
				step.checkedCollection = true
			}
			if typ == errorType {
				w, _ := c.resolveWord(step.text)
				choice, _ := c.resolveVariant(step.text)
				callable := false
				if binding := env.find(step.text); binding != nil {
					_, _, callable = functionTypeParts(binding.typ)
				}
				if w != nil || callable || choice != nil || c.types.visible[step.text] != nil {
					return "", errorAt(step.pos, CodeArgumentType, "use a direct user-word call or constructor instead of an Error-valued flow step")
				}
			}
			if step.text == "err" || step.text == "ok" && typ == errorType {
				return "", errorAt(step.pos, CodeArgumentType, "construct Error Results with a direct call")
			}
			if step.normalized && len(step.args) > 0 && step.args[0].kind == "flow-value" {
				step.args[0].typ = typ
			} else {
				step.args = append([]*expression{{kind: "flow-value", pos: step.pos, end: step.end, typ: typ}}, step.args...)
			}
			expected := valueType("")
			if index == len(s.steps)-1 {
				expected = c.flowExpected
			}
			stepTyp, err := c.expressionExpected(step, env, expected)
			if err != nil {
				return "", err
			}
			if index == 0 || s.with != "" {
				if err := constantFlow(s, step); err != nil {
					return "", err
				}
			}
			inner, fallible := resultInner(stepTyp)
			if fallible && step.text == "ok" && index == len(s.steps)-1 && stepTyp == c.wordResult && !step.propagate {
				result = stepTyp
				continue
			}
			if fallible && !step.propagate {
				return "", withHint(errorAt(step.pos, CodeTryInput, "fallible flow step %s requires try", step.text), "add postfix try to propagate the failure")
			}
			if !fallible && step.propagate {
				return "", errorAt(step.pos, CodeTryInput, "try requires a Result, found %s", stepTyp)
			}
			if fallible {
				if c.wordResult != "" && !isResult(c.wordResult) {
					return "", errorAt(step.pos, CodeTryInput, "try propagates an error; enclosing word must return a Result")
				}
				stepTyp = inner
			}
			if s.with == "" {
				typ = stepTyp
			}
			result = stepTyp
		}
		if !c.valueReads && len(s.steps) > 0 {
			last := s.steps[len(s.steps)-1]
			if result != unitType && unusedExpressionShape(last) {
				c.recordUnused(s.pos, unusedExpressionEnd(last), result)
			}
		}
		return result, nil
	}
	return "", errorAt(s.pos, CodeUnsupportedCode, "unsupported statement %q", s.kind)
}

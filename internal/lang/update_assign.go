package lang

import "fmt"

// `count += 1` and `count -= 1` (#544): the parser writes the assignment they
// stand for, so every later pass sees what it knows. The place is read and
// written, so it stands twice in the tree, and may hold nothing whose work
// would be done twice.

func (p *parser) atUpdate() bool { return p.at("+=") || p.at("-=") }

// updatedValue reads the operator and the right side, and gives the value the
// place is to have: what it holds now, and the right side as one operand.
func (p *parser) updatedValue(current *expression) *expression {
	t := p.take()
	next := p.current()
	block := next.kind == "name" && (next.text == "match" || next.text == "collect" || next.text == "flow")
	var right *expression
	if !block {
		right = p.oneLineCatch(p.expression(0))
		if p.at("|>") {
			right = p.inlinePipeFlow(right, false)
		}
		block = p.at("catch")
	}
	if block {
		panic(withHint(errorAt(next.pos, CodeExpectedExpression, "%s takes one value in the same line", t.text),
			fmt.Sprintf("work the value out in a let first, and write %s and its name", t.text)))
	}
	p.require("newline")
	return p.checkDepth(&expression{kind: "binary", text: t.text[:1], pos: t.pos, end: right.end, left: current, right: right, update: true})
}

// placeCopy gives a second copy of an indexed place, or refuses one that holds
// a call or another expression with work of its own.
func placeCopy(x *expression) *expression {
	if x == nil {
		return nil
	}
	switch x.kind {
	case "name", "int", "string", "bool", "index", "field", "binary", "unary":
	default:
		panic(withHint(withSpan(errorAt(x.pos, CodeExpectedExpression, "the place before += and -= is worked out once, and cannot hold this"), x),
			"give the value a name with let, and use the name in the brackets"))
	}
	out := *x
	out.left, out.right = placeCopy(x.left), placeCopy(x.right)
	out.args = make([]*expression, len(x.args))
	for i, arg := range x.args {
		out.args[i] = placeCopy(arg)
	}
	return &out
}

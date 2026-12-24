package lang

import (
	"fmt"
	"strings"
)

// == and != accept Int, Bool, String, Bytes, and the inline named records and
// built-in Options built from them. An operand such as Option.None takes its
// type from the other side, whichever side it stands on.

// optionInner returns T for the built-in Option<T>.
func optionInner(typ valueType) (valueType, bool) {
	if base, args, ok := typeApplication(typ); ok && base == "Option" && len(args) == 1 {
		return args[0], true
	}
	return "", false
}

// mentionsOptionNone reports whether x spells an Option.None whose type only
// the context can give.
func mentionsOptionNone(x *expression) bool {
	if x == nil {
		return false
	}
	if (x.kind == "name" || x.kind == "call") && x.text == "Option.None" {
		return true
	}
	for _, arg := range x.args {
		if mentionsOptionNone(arg) {
			return true
		}
	}
	return false
}

// equalityOperands types the two sides of == or !=, the side that names its
// type first so it can type the other. This is checking order only:
// evaluation stays left to right. visit types one operand under an expected
// type, or under the surrounding one when expected is empty.
func equalityOperands(x *expression, visit func(*expression, valueType) (valueType, error)) (left, right valueType, err error) {
	leftNeeds, rightNeeds := needsExpectedType(x.left), needsExpectedType(x.right)
	switch {
	case leftNeeds && rightNeeds && (mentionsOptionNone(x.left) || mentionsOptionNone(x.right)):
		message := "cannot compare these Option values: neither side gives the Option type"
		if x.left.text == "Option.None" && x.right.text == "Option.None" {
			message = "cannot compare Option.None with Option.None: neither side gives the Option type"
		}
		return "", "", valueError(x.pos, x, CodeCompareType, message, "name the type on one side first: let empty: Option<Int> = Option.None", x.left, x.right)
	case leftNeeds && !rightNeeds:
		if right, err = visit(x.right, ""); err != nil {
			return
		}
		left, err = operandBeside(x, x.left, right, false, visit)
	case rightNeeds && !leftNeeds:
		if left, err = visit(x.left, ""); err != nil {
			return
		}
		right, err = operandBeside(x, x.right, left, true, visit)
	default:
		if left, err = visit(x.left, ""); err != nil {
			return
		}
		right, err = visit(x.right, "")
	}
	return
}

// operandBeside types operand from the other side's type. An Option.None or
// Option.Some beside a value that is no Option is a mismatch of the two
// operands, not a constructor missing its context.
func operandBeside(x, operand *expression, other valueType, otherIsLeft bool, visit func(*expression, valueType) (valueType, error)) (valueType, error) {
	if _, ok := optionInner(other); !ok && operand.kind != "inline-record" && mentionsOptionNone(operand) && other != neverType {
		left, right := valueType("Option"), other
		if otherIsLeft {
			left, right = right, left
		}
		return "", valueError(x.pos, x, CodeOperandTypes, fmt.Sprintf("operator %q has incompatible operand types %s and %s", x.text, left, right), tryHint(other), x.left, x.right)
	}
	return visit(operand, other)
}

// operandHint is the hint for two operand types that differ: for == and !=
// between an Option<T> and a plain T, name the wrapping.
func operandHint(op string, left, right valueType) string {
	if op == "==" || op == "!=" {
		for _, pair := range [2][2]valueType{{left, right}, {right, left}} {
			if inner, ok := optionInner(pair[0]); ok && inner == pair[1] {
				return fmt.Sprintf("wrap the %s side in Option.Some(...) to compare it with an %s", pair[1], pair[0])
			}
		}
	}
	return tryHint(left, right)
}

// someSegment marks an Option payload in an equalityCapable path; no field
// name can spell it.
const someSegment = "\x00Some"

// checkEqualityType rejects == and != on a type that does not support them,
// naming the part that cannot be compared.
func (c *checker) checkEqualityType(x *expression, typ valueType) error {
	path, bad, ok := c.equalityCapable(typ, "")
	if ok {
		return nil
	}
	message := fmt.Sprintf("cannot compare type %s", typ)
	var hint string
	switch {
	case path == "":
		hint = tryHint(typ)
	case strings.Trim(strings.ReplaceAll(path, someSegment, ""), ".") == "":
		hint = fmt.Sprintf("the Option.Some payload has type %s, which is not equality-capable", bad)
	case strings.Contains(path, someSegment):
		hint = fmt.Sprintf("payload %q has type %s, which is not equality-capable", strings.ReplaceAll(path, someSegment, "Some"), bad)
	default:
		hint = fmt.Sprintf("field %q has type %s, which is not equality-capable", path, bad)
	}
	return valueError(x.pos, x, CodeCompareType, message, hint, x.left, x.right)
}

// equalityCapable reports whether == and != accept typ: Int, Bool, String,
// Bytes, or an inline named record or Option built recursively from them. On
// failure it names the offending path and type.
func (c *checker) equalityCapable(typ valueType, path string) (string, valueType, bool) {
	switch typ {
	case intType, boolType, stringType, bytesType:
		return "", "", true
	}
	var parts []parameter
	if fields, ok := inlineRecordFields(typ); ok {
		parts = fields
	} else if inner, ok := optionInner(typ); ok {
		parts = []parameter{{name: someSegment, typ: inner}}
	} else {
		return "", typ, false
	}
	for _, part := range parts {
		next := part.name
		if path != "" {
			next = path + "." + part.name
		}
		if badPath, badType, ok := c.equalityCapable(part.typ, next); !ok {
			if badPath != "" {
				return badPath, badType, false
			}
			return next, part.typ, false
		}
	}
	return "", "", true
}

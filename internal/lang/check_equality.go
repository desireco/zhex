package lang

import (
	"fmt"
	"strings"
)

// == and != accept Int, Bool, String, Bytes, Json, and the records, choices,
// lists, arrays, sets, maps, and built-in Options built from them. An operand
// such as Option.None takes its type from the other side, whichever side it
// stands on.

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
func operandHint(x *expression, left, right valueType) string {
	op := x.text
	if inner, ok := optionInner(left); ok && inner == right && (op == "+" || op == "-") {
		if x.update {
			return fmt.Sprintf("there may be no value yet; give a fallback, as in ages[name] = (ages[name] catch 0) %s 1", op)
		}
		return fmt.Sprintf("there may be no value; give a fallback in parentheses, as in (ages[name] catch 0) %s 1", op)
	}
	if op == "==" || op == "!=" {
		for _, pair := range [2][2]valueType{{left, right}, {right, left}} {
			if inner, ok := optionInner(pair[0]); ok && inner == pair[1] {
				return fmt.Sprintf("wrap the %s side in Option.Some(...) to compare it with an %s", pair[1], pair[0])
			}
		}
	}
	return tryHint(left, right)
}

// someSegment marks an Option payload in a path; no field name can spell it.
const someSegment = "\x00Some"

// eqPart names the part of a type that == and != cannot compare: its kind
// ("field", "payload", "element", "member", "key", or "value"), the rendered
// location of the container above it, and the part's own name.
type eqPart struct {
	kind   string
	parent string
	name   string
}

// checkEqualityType rejects == and != on a type that does not support them,
// naming the part that cannot be compared.
func (c *checker) checkEqualityType(x *expression, typ valueType) error {
	part, bad, ok := c.equalityCapable(typ, "", map[valueType]bool{})
	if ok {
		return nil
	}
	message := fmt.Sprintf("cannot compare type %s", typ)
	var hint string
	switch {
	case part.kind == "":
		hint = tryHint(typ)
	case part.kind == "payload" && part.parent == "":
		hint = fmt.Sprintf("the Option.Some payload has type %s, which is not equality-capable", bad)
	case part.kind == "payload":
		hint = fmt.Sprintf("payload %q has type %s, which is not equality-capable", equalityHintName(joinPart(part.parent, part.name)), bad)
	case part.kind == "field":
		hint = fmt.Sprintf("field %q has type %s, which is not equality-capable", equalityHintName(joinPart(part.parent, part.name)), bad)
	case part.parent == "":
		hint = fmt.Sprintf("the %s have type %s, which is not equality-capable", partNoun(part.kind), bad)
	default:
		hint = fmt.Sprintf("the %s of %q have type %s, which is not equality-capable", partNoun(part.kind), equalityHintName(part.parent), bad)
	}
	return valueError(x.pos, x, CodeCompareType, message, hint, x.left, x.right)
}

func joinPart(parent, name string) string {
	if parent == "" {
		return name
	}
	return parent + "." + name
}

func partNoun(kind string) string {
	switch kind {
	case "element":
		return "elements"
	case "member":
		return "members"
	case "key":
		return "keys"
	case "value":
		return "values"
	}
	return kind
}

// equalityCapable reports whether == and != accept typ: Int, Bool, String,
// Bytes, Json, and records, choices, lists, arrays, sets, maps, and Options
// built recursively from them. On failure it names the offending part and
// type.
func (c *checker) equalityCapable(typ valueType, parent string, seen map[valueType]bool) (eqPart, valueType, bool) {
	if seen[typ] {
		return eqPart{}, "", true
	}
	seen[typ] = true
	switch typ {
	case intType, boolType, stringType, bytesType, jsonType:
		return eqPart{}, "", true
	}
	check := func(kind, name string, part valueType, innerParent string) (eqPart, valueType, bool) {
		if badPart, badType, ok := c.equalityCapable(part, innerParent, seen); !ok {
			if badPart.kind != "" {
				return badPart, badType, false
			}
			return eqPart{kind: kind, parent: parent, name: name}, part, false
		}
		return eqPart{}, "", true
	}
	if fields, ok := inlineRecordFields(typ); ok {
		for _, field := range fields {
			if badPart, badType, ok := check("field", field.name, field.typ, joinPart(parent, field.name)); !ok {
				return badPart, badType, false
			}
		}
		return eqPart{}, "", true
	}
	if kind, inner, ok := collectionInner(typ); ok && (kind == "List" || kind == "Array") {
		return check("element", "", inner, parent)
	}
	if elem, ok := setTypes(typ); ok {
		return check("member", "", elem, parent)
	}
	if key, val, ok := mapTypes(typ); ok {
		if badPart, badType, ok := check("key", "", key, parent); !ok {
			return badPart, badType, false
		}
		return check("value", "", val, parent)
	}
	base, typeArgs, applied := typeApplication(typ)
	lookup := string(typ)
	if applied {
		lookup = base
	}
	if rec := c.types.all[lookup]; rec != nil {
		if rec.choice {
			for i := range rec.variants {
				variant := &rec.variants[i]
				for _, field := range variant.fields {
					ft := field.typ
					if rec.typeParam != "" && len(typeArgs) == 1 {
						ft = substituteType(ft, rec.typeParam, typeArgs[0])
					}
					name := variant.name + "." + field.name
					kind := "field"
					if rec == builtinOption {
						name, kind = someSegment, "payload"
					}
					if badPart, badType, ok := check(kind, name, ft, joinPart(parent, name)); !ok {
						return badPart, badType, false
					}
				}
			}
			return eqPart{}, "", true
		}
		for _, field := range rec.fields {
			if badPart, badType, ok := check("field", field.name, field.typ, joinPart(parent, field.name)); !ok {
				return badPart, badType, false
			}
		}
		return eqPart{}, "", true
	}
	return eqPart{}, typ, false
}

// equalityHintName renders the Option payload marker for diagnostics.
func equalityHintName(name string) string {
	return strings.ReplaceAll(name, someSegment, "Some")
}

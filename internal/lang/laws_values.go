package lang

import (
	"fmt"
	"strings"
)

func leanRecordName(record *recordType) string { return "«record:" + record.id() + "»" }
func leanFieldName(field parameter) string     { return "«field:" + field.name + "»" }

func leanOptionItem(typ valueType) valueType {
	name, args, applied := typeApplication(typ)
	if applied && name == "Option" && len(args) == 1 && leanScalarType(args[0]) != "" {
		return args[0]
	}
	return ""
}

func (e *leanLawEmitter) leanType(typ valueType) string {
	if scalar := leanScalarType(typ); scalar != "" {
		return scalar
	}
	if item := leanOptionItem(typ); item != "" {
		return "(Option " + leanScalarType(item) + ")"
	}
	record := e.records[string(typ)]
	if record == nil || record.alias || record.choice || record.builtin {
		return ""
	}
	for _, field := range record.fields {
		if leanScalarType(field.typ) == "" {
			return ""
		}
	}
	if !e.emitted[record] {
		e.emitted[record] = true
		fmt.Fprintf(&e.decls, "structure %s where\n", leanRecordName(record))
		for _, field := range record.fields {
			fmt.Fprintf(&e.decls, "  %s : %s\n", leanFieldName(field), leanScalarType(field.typ))
		}
		e.decls.WriteString("  deriving DecidableEq, Repr\n\n")
	}
	return leanRecordName(record)
}

func (e *leanLawEmitter) constLiteral(v value, typ valueType, site position) (string, error) {
	if typ == intType {
		return "(" + v.number.String() + " : Int)", nil
	}
	if typ == boolType {
		if v.boolean {
			return "true", nil
		}
		return "false", nil
	}
	if item := leanOptionItem(typ); item != "" && v.choice != nil {
		if v.choice.variant == 0 {
			return "(Option.none : " + e.leanType(typ) + ")", nil
		}
		inner, err := e.constLiteral(v.choice.fields[0], item, site)
		if err != nil {
			return "", err
		}
		return "(Option.some " + inner + ")", nil
	}
	if record := e.records[string(typ)]; record != nil && v.record != nil && e.leanType(typ) != "" {
		parts := make([]string, len(record.fields))
		for i, field := range record.fields {
			lit, err := e.constLiteral(v.record.fields[i], field.typ, site)
			if err != nil {
				return "", err
			}
			parts[i] = lit
		}
		return "(" + strings.Join(append([]string{leanRecordName(record) + ".mk"}, parts...), " ") + ")", nil
	}
	return "", lawUnsupported(site, "constant of type %s", typ)
}

func (e *leanLawEmitter) inputRanges(typ valueType, name string) []string {
	if typ == intType {
		return []string{"Laws.inRange " + name}
	}
	if leanOptionItem(typ) == intType {
		return []string{"(match " + name + " with | .none => True | .some item => Laws.inRange item)"}
	}
	var ranges []string
	if record := e.records[string(typ)]; record != nil {
		for _, field := range record.fields {
			if field.typ == intType {
				ranges = append(ranges, "Laws.inRange "+name+"."+leanFieldName(field))
			}
		}
	}
	return ranges
}

func (e *leanLawEmitter) recordFields(value string, typ valueType, fields []int, site position) (string, error) {
	for _, i := range fields {
		record := e.records[string(typ)]
		if record == nil || e.leanType(typ) == "" || i < 0 || i >= len(record.fields) {
			return "", lawUnsupported(site, "field access on type %s", typ)
		}
		field := record.fields[i]
		value += "." + leanFieldName(field)
		typ = field.typ
	}
	return value, nil
}

func (e *leanLawEmitter) constructor(x *expression, env map[*binding]string) (string, error) {
	if x.record == builtinOption && x.variant == 1 && len(x.args) == 1 {
		return e.operands(x.args, env, func(values []string) string {
			return leanOK("(Option.some " + values[0] + ")")
		})
	}
	if x.record.choice {
		return "", lawUnsupported(x.pos, "choice constructor %s", x.text)
	}
	// Evaluate supplied arguments in source order, then any omitted default
	// fields in declaration order (matching eval.go).
	ordered := make([]*expression, len(x.record.fields))
	evalOrder := make([]*expression, 0, len(x.record.fields))
	slotOrder := make([]int, 0, len(x.record.fields))
	for i, arg := range x.args {
		idx := i
		if len(x.argNames) != 0 {
			idx = x.argFields[i]
		}
		ordered[idx] = arg
		evalOrder = append(evalOrder, arg)
		slotOrder = append(slotOrder, idx)
	}
	for i, field := range x.record.fields {
		if ordered[i] != nil {
			continue
		}
		if field.defaultExpr == nil {
			return "", lawUnsupported(x.pos, "constructor %s missing field %s", x.text, field.name)
		}
		evalOrder = append(evalOrder, field.defaultExpr)
		slotOrder = append(slotOrder, i)
	}
	return e.operands(evalOrder, env, func(values []string) string {
		fields := make([]string, len(x.record.fields))
		for i, slot := range slotOrder {
			fields[slot] = values[i]
		}
		constructor := leanRecordName(x.record) + ".mk"
		return leanOK("(" + strings.Join(append([]string{constructor}, fields...), " ") + ")")
	})
}

func (e *leanLawEmitter) optionMatch(x *expression, env map[*binding]string) (string, error) {
	if leanOptionItem(x.left.typ) == "" || e.leanType(x.typ) == "" {
		return "", lawUnsupported(x.pos, "match on %s returning %s", x.left.typ, x.typ)
	}
	value, err := e.expression(x.left, env)
	if err != nil {
		return "", err
	}
	name := e.temporary()
	var branches strings.Builder
	for _, arm := range x.arms {
		pattern := "_"
		var bound *binding
		switch arm.variant {
		case 0:
			pattern = ".none"
		case 1:
			bound = arm.bindings[0]
			pattern = ".some _"
			if bound != nil {
				binder := e.temporary()
				env[bound] = binder
				pattern = ".some " + binder
			}
		}
		body, err := e.block(arm.body, env, arm.pos)
		if bound != nil {
			delete(env, bound)
		}
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&branches, " | %s => %s", pattern, body)
	}
	return leanBind(value, name, "match "+name+" with"+branches.String()), nil
}

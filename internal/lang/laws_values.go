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
		fmt.Fprintf(&e.out, "structure %s where\n", leanRecordName(record))
		for _, field := range record.fields {
			fmt.Fprintf(&e.out, "  %s : %s\n", leanFieldName(field), leanScalarType(field.typ))
		}
		e.out.WriteByte('\n')
	}
	return leanRecordName(record)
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
	if x.record.choice || len(x.argNames) != 0 || len(x.args) != len(x.record.fields) {
		return "", lawUnsupported(x.pos, "constructor %s; supply all record fields positionally", x.text)
	}
	return e.operands(x.args, env, func(values []string) string {
		constructor := leanRecordName(x.record) + ".mk"
		return leanOK("(" + strings.Join(append([]string{constructor}, values...), " ") + ")")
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

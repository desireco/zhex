package lang

import (
	"fmt"
	"strings"
)

func leanRecordName(record *recordType) string { return "«record:" + record.id() + "»" }
func leanChoiceName(record *recordType) string { return "«choice:" + record.id() + "»" }
func leanFieldName(field parameter) string     { return "«field:" + field.name + "»" }
func leanVariantName(v choiceVariant) string   { return "«variant:" + v.name + "»" }

func optionItemType(typ valueType) valueType {
	name, args, applied := typeApplication(typ)
	if applied && name == "Option" && len(args) == 1 {
		return args[0]
	}
	return ""
}

func leanStringLiteral(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 || r == 0x7f {
				fmt.Fprintf(&b, `\u%04x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

func (e *leanLawEmitter) leanType(typ valueType) string {
	if scalar := leanScalarType(typ); scalar != "" {
		return scalar
	}
	if typ == stringType {
		return "String"
	}
	if typ == errorType {
		return "Laws.ZError"
	}
	if inner, ok := resultInner(typ); ok {
		innerLean := e.leanType(inner)
		if innerLean == "" {
			return ""
		}
		return "(Laws.Result " + innerLean + ")"
	}
	if _, inner, ok := collectionInner(typ); ok {
		innerLean := e.leanType(inner)
		if innerLean == "" {
			return ""
		}
		return "(List " + innerLean + ")"
	}
	if item := optionItemType(typ); item != "" {
		inner := e.leanType(item)
		if inner == "" {
			return ""
		}
		return "(Option " + inner + ")"
	}
	record := e.records[string(typ)]
	if record == nil || record.alias || record.builtin || record.typeParam != "" {
		return ""
	}
	switch e.typeState[record] {
	case 1:
		// Recursive data type: not supported in this subset.
		return ""
	case 2:
		if record.choice {
			return leanChoiceName(record)
		}
		return leanRecordName(record)
	}
	e.typeState[record] = 1
	if record.choice {
		variantTypes := make([][]string, len(record.variants))
		for i, v := range record.variants {
			variantTypes[i] = make([]string, len(v.fields))
			for j, f := range v.fields {
				ft := e.leanType(f.typ)
				if ft == "" {
					delete(e.typeState, record)
					return ""
				}
				variantTypes[i][j] = ft
			}
		}
		e.typeState[record] = 2
		fmt.Fprintf(&e.decls, "inductive %s where\n", leanChoiceName(record))
		for i, v := range record.variants {
			fmt.Fprintf(&e.decls, "  | %s", leanVariantName(v))
			for j, ft := range variantTypes[i] {
				fmt.Fprintf(&e.decls, " (_f%d : %s)", j, ft)
			}
			e.decls.WriteByte('\n')
		}
		e.decls.WriteString("  deriving DecidableEq, Repr\n\n")
		return leanChoiceName(record)
	}
	fieldTypes := make([]string, len(record.fields))
	for i, field := range record.fields {
		ft := e.leanType(field.typ)
		if ft == "" {
			delete(e.typeState, record)
			return ""
		}
		fieldTypes[i] = ft
	}
	e.typeState[record] = 2
	fmt.Fprintf(&e.decls, "structure %s where\n", leanRecordName(record))
	for i, field := range record.fields {
		fmt.Fprintf(&e.decls, "  %s : %s\n", leanFieldName(field), fieldTypes[i])
	}
	e.decls.WriteString("  deriving DecidableEq, Repr\n\n")
	return leanRecordName(record)
}

func (e *leanLawEmitter) constLiteral(v value, typ valueType, site position) (string, error) {
	if inline, ok := inlineRecordInType(typ); ok {
		return "", lawUnsupported(site, "inline named record type %s in constant", inline)
	}
	if typ == intType {
		return "(" + v.number.String() + " : Int)", nil
	}
	if typ == boolType {
		if v.boolean {
			return "true", nil
		}
		return "false", nil
	}
	if typ == stringType {
		return leanStringLiteral(v.text), nil
	}
	if item := optionItemType(typ); item != "" && v.asChoice() != nil && e.leanType(typ) != "" {
		if v.asChoice().variant == 0 {
			return "(Option.none : " + e.leanType(typ) + ")", nil
		}
		inner, err := e.constLiteral(v.asChoice().fields[0], item, site)
		if err != nil {
			return "", err
		}
		return "(Option.some " + inner + ")", nil
	}
	if record := e.records[string(typ)]; record != nil && e.leanType(typ) != "" {
		if record.choice && v.asChoice() != nil {
			variant := record.variants[v.asChoice().variant]
			ctor := leanChoiceName(record) + "." + leanVariantName(variant)
			if len(variant.fields) == 0 {
				return ctor, nil
			}
			parts := make([]string, len(variant.fields))
			for i, f := range variant.fields {
				lit, err := e.constLiteral(v.asChoice().fields[i], f.typ, site)
				if err != nil {
					return "", err
				}
				parts[i] = lit
			}
			return "(" + strings.Join(append([]string{ctor}, parts...), " ") + ")", nil
		}
		if !record.choice && v.asRecord() != nil {
			parts := make([]string, len(record.fields))
			for i, field := range record.fields {
				lit, err := e.constLiteral(v.asRecord().fields[i], field.typ, site)
				if err != nil {
					return "", err
				}
				parts[i] = lit
			}
			return "(" + strings.Join(append([]string{leanRecordName(record) + ".mk"}, parts...), " ") + ")", nil
		}
	}
	return "", lawUnsupported(site, "constant of type %s", typ)
}

func (e *leanLawEmitter) inputRanges(typ valueType, name string) []string {
	if typ == intType {
		return []string{"Laws.inRange " + name}
	}
	if item := optionItemType(typ); item != "" {
		if item == intType {
			return []string{"(match " + name + " with | .none => True | .some item => Laws.inRange item)"}
		}
		binder := e.temporary()
		inner := e.inputRanges(item, binder)
		if len(inner) == 0 {
			return nil
		}
		return []string{"(match " + name + " with | .none => True | .some " + binder + " => " + strings.Join(inner, " ∧ ") + ")"}
	}
	if _, inner, ok := collectionInner(typ); ok {
		binder := e.temporary()
		conds := e.inputRanges(inner, binder)
		if len(conds) == 0 {
			return nil
		}
		return []string{"(∀ " + binder + " ∈ " + name + ", " + strings.Join(conds, " ∧ ") + ")"}
	}
	record := e.records[string(typ)]
	if record == nil {
		return nil
	}
	if record.choice {
		var arms strings.Builder
		hasAny := false
		for _, v := range record.variants {
			var binders []string
			var conds []string
			for _, f := range v.fields {
				b := e.temporary()
				binders = append(binders, b)
				conds = append(conds, e.inputRanges(f.typ, b)...)
			}
			if len(conds) > 0 {
				hasAny = true
			}
			pat := "." + leanVariantName(v)
			if len(binders) > 0 {
				pat += " " + strings.Join(binders, " ")
			}
			rhs := "True"
			if len(conds) > 0 {
				rhs = strings.Join(conds, " ∧ ")
			}
			fmt.Fprintf(&arms, " | %s => %s", pat, rhs)
		}
		if !hasAny {
			return nil
		}
		return []string{"(match " + name + " with" + arms.String() + ")"}
	}
	var ranges []string
	for _, field := range record.fields {
		ranges = append(ranges, e.inputRanges(field.typ, name+"."+leanFieldName(field))...)
	}
	return ranges
}

func (e *leanLawEmitter) recordFields(value string, typ valueType, fields []int, site position) (string, error) {
	for _, i := range fields {
		record := e.records[string(typ)]
		if record == nil || record.choice || e.leanType(typ) == "" || i < 0 || i >= len(record.fields) {
			return "", lawUnsupported(site, "field access on type %s", typ)
		}
		field := record.fields[i]
		value += "." + leanFieldName(field)
		typ = field.typ
	}
	return value, nil
}

func (e *leanLawEmitter) constructor(x *expression, pipedFirst string, env map[*binding]string) (string, error) {
	if x.record == builtinOption && x.variant == 1 && len(x.args) == 1 {
		if pipedFirst != "" {
			return leanOK("(Option.some " + pipedFirst + ")"), nil
		}
		return e.operands(x.args, env, func(values []string) string {
			return leanOK("(Option.some " + values[0] + ")")
		})
	}
	if x.record.choice {
		if x.record.builtin || x.variant < 0 || x.variant >= len(x.record.variants) || e.leanType(x.typ) == "" {
			return "", lawUnsupported(x.pos, "choice constructor %s", x.text)
		}
		variant := x.record.variants[x.variant]
		ctor := leanChoiceName(x.record) + "." + leanVariantName(variant)
		if pipedFirst != "" {
			return e.operands(x.args[1:], env, func(rest []string) string {
				all := append([]string{ctor, pipedFirst}, rest...)
				return leanOK("(" + strings.Join(all, " ") + ")")
			})
		}
		return e.operands(x.args, env, func(values []string) string {
			all := append([]string{ctor}, values...)
			return leanOK("(" + strings.Join(all, " ") + ")")
		})
	}
	// Evaluate supplied arguments in source order, then any omitted default
	// fields in declaration order (matching eval.go).
	ordered := make([]bool, len(x.record.fields))
	evalOrder := make([]*expression, 0, len(x.record.fields))
	slotOrder := make([]int, 0, len(x.record.fields))
	pipedSlot := -1
	for i, arg := range x.args {
		idx := i
		if len(x.argNames) != 0 {
			idx = x.argFields[i]
		}
		ordered[idx] = true
		if i == 0 && pipedFirst != "" {
			pipedSlot = idx
			continue
		}
		evalOrder = append(evalOrder, arg)
		slotOrder = append(slotOrder, idx)
	}
	for i, field := range x.record.fields {
		if ordered[i] {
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
		if pipedSlot >= 0 {
			fields[pipedSlot] = pipedFirst
		}
		for i, slot := range slotOrder {
			fields[slot] = values[i]
		}
		constructor := leanRecordName(x.record) + ".mk"
		return leanOK("(" + strings.Join(append([]string{constructor}, fields...), " ") + ")")
	})
}

func (e *leanLawEmitter) choiceMatch(x *expression, env map[*binding]string) (string, error) {
	isOption := optionItemType(x.left.typ) != ""
	rec := e.records[string(x.left.typ)]
	isUserChoice := !isOption && rec != nil && rec.choice && !rec.builtin
	if (!isOption && !isUserChoice) || e.leanType(x.left.typ) == "" || e.leanType(x.typ) == "" {
		return "", lawUnsupported(x.pos, "match on %s returning %s", x.left.typ, x.typ)
	}
	value, err := e.expression(x.left, env)
	if err != nil {
		return "", err
	}
	name := e.temporary()
	var branches strings.Builder
	for _, arm := range x.arms {
		if len(arm.patterns) > 1 {
			return "", lawUnsupported(arm.patterns[1].pos, "several patterns in a case")
		}
		var bound []*binding
		pattern, err := e.leanPattern(&arm.patterns[0], isOption, rec, env, &bound)
		if err != nil {
			return "", err
		}
		body, err := e.block(arm.body, env, arm.pos)
		for _, b := range bound {
			delete(env, b)
		}
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&branches, " | %s => %s", pattern, body)
	}
	return leanBind(value, name, "match "+name+" with"+branches.String()), nil
}

// leanPattern renders one case pattern as a Lean match pattern, binding its
// names into env. Literal patterns have no Lean counterpart here and fence.
func (e *leanLawEmitter) leanPattern(p *matchPattern, isOption bool, rec *recordType, env map[*binding]string, bound *[]*binding) (string, error) {
	switch p.kind {
	case "wildcard":
		return "_", nil
	case "bind":
		if p.binding == nil {
			return "_", nil
		}
		binder := e.temporary()
		env[p.binding] = binder
		*bound = append(*bound, p.binding)
		return binder, nil
	case "variant":
		if isOption {
			switch p.variant {
			case 0:
				return ".none", nil
			case 1:
				inner, err := e.leanPattern(&p.fields[0], false, nil, env, bound)
				if err != nil {
					return "", err
				}
				return ".some " + inner, nil
			}
		}
		if rec == nil {
			return "", lawUnsupported(p.pos, "a pattern inside a pattern")
		}
		variant := rec.variants[p.variant]
		pattern := "." + leanVariantName(variant)
		for i := range p.fields {
			field, err := e.leanPattern(&p.fields[i], false, nil, env, bound)
			if err != nil {
				return "", err
			}
			pattern += " " + field
		}
		return pattern, nil
	}
	return "", lawUnsupported(p.pos, "literal pattern in a case")
}

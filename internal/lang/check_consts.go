package lang

import (
	"fmt"
	"strings"
	"zhex/internal/zhexrt"
)

func (c *checker) registerConsts(consts []*constDecl) error {
	if c.consts == nil {
		c.consts = make(map[string]*constDecl)
	}
	for _, cd := range consts {
		if strings.Contains(cd.name, ".") {
			return withHint(errorAt(cd.pos, CodeExpectedName, "constant name %q cannot contain dots", cd.name),
				"a dot qualifies a word or constant of a used module; declare the constant under one name")
		}
		if c.consts[cd.name] != nil {
			return errorAt(cd.pos, CodeDuplicateName, "constant %q is already defined", cd.name)
		}
		variant, _ := c.resolveVariant(cd.name)
		if c.words[cd.name] != nil || c.types.visible[cd.name] != nil || variant != nil || HostWord(cd.name) || c.validType(valueType(cd.name)) || isReservedTypeName(cd.name) {
			return errorAt(cd.pos, CodeDuplicateName, "constant %q conflicts with an existing name", cd.name)
		}
		if c.used(cd.name) {
			return errorAt(cd.pos, CodeDuplicateName, "constant %q conflicts with the used module %q", cd.name, cd.name)
		}
		c.consts[cd.name] = cd
	}
	return nil
}

func isReservedTypeName(name string) bool {
	switch name {
	case "Map", "Set", "Option", "List", "Array", "Result", "Error", "Bytes":
		return true
	}
	return false
}

func (c *checker) checkConsts(consts []*constDecl) error {
	for _, cd := range consts {
		if err := c.evalConstDecl(cd); err != nil {
			return err
		}
	}
	return nil
}

func (c *checker) evalConstDecl(cd *constDecl) error {
	if cd.state == 2 {
		return nil
	}
	if cd.state == 1 {
		return errorAt(cd.pos, CodeConstCycle, "constant %q depends on itself", cd.name)
	}
	cd.state = 1
	expected := valueType("")
	if cd.annotation != "" {
		if cd.module != "" && !strings.HasPrefix(cd.name, "_") && c.rawPrivateType(cd.annotation, cd.origin()) {
			cd.state = 0
			return privateTypeLeak(cd.pos, cd.annotation)
		}
		typ, ok := c.normalizeType(cd.annotation)
		if !ok {
			cd.state = 0
			return c.typeError(cd.pos, cd.annotation)
		}
		cd.annotation = typ
		if cd.module != "" && !strings.HasPrefix(cd.name, "_") && privateTypeInModule(typ, cd.origin()) {
			cd.state = 0
			return privateTypeLeak(cd.pos, typ)
		}
		if !c.isConstType(typ) {
			cd.state = 0
			return errorAt(cd.pos, CodeConstType, "constant %q cannot have type %s; constants must be Int, Bool, String, Bytes, words, or deeply immutable records, choices, or inline named records", cd.name, typ)
		}
		expected = typ
	}
	if err := c.bareConst(cd.expr, expected); err != nil {
		cd.state = 0
		return err
	}
	outer := c.constWords
	c.constWords = nil
	defer func() { c.constWords = outer }()
	val, typ, err := c.evalConstExpr(cd.expr, expected, 0)
	if err != nil {
		cd.state = 0
		return err
	}
	if cd.annotation != "" && typ != cd.annotation {
		cd.state = 0
		return withSpan(errorAt(cd.pos, CodeAssignmentType, "constant %s has type %s; declared %s", cd.name, typ, cd.annotation), cd.expr)
	}
	if !c.isConstType(typ) {
		cd.state = 0
		return withSpan(errorAt(cd.pos, CodeConstType, "constant %q cannot have type %s; constants must be Int, Bool, String, Bytes, words, or deeply immutable records, choices, or inline named records", cd.name, typ), cd.expr)
	}
	if cd.module != "" && !strings.HasPrefix(cd.name, "_") && privateTypeInModule(typ, cd.origin()) {
		cd.state = 0
		return privateTypeLeak(cd.pos, typ)
	}
	cd.typ = typ
	cd.val = val
	cd.words = c.constWords
	cd.state = 2
	return nil
}

func (c *checker) isConstType(typ valueType) bool {
	return c.isConstTypeSeen(typ, map[valueType]bool{})
}

func (c *checker) isConstTypeSeen(typ valueType, seen map[valueType]bool) bool {
	switch typ {
	case intType, boolType, stringType, bytesType:
		return true
	}
	if fields, ok := inlineRecordFields(typ); ok {
		if seen[typ] {
			return false
		}
		seen[typ] = true
		defer delete(seen, typ)
		for _, field := range fields {
			if !c.isConstTypeSeen(field.typ, seen) {
				return false
			}
		}
		return true
	}
	if isResult(typ) {
		return false
	}
	if _, _, ok := functionTypeParts(typ); ok {
		return true
	}
	if _, _, ok := collectionInner(typ); ok {
		return false
	}
	if _, _, ok := mapTypes(typ); ok {
		return false
	}
	if _, ok := setTypes(typ); ok {
		return false
	}
	if seen[typ] {
		return false
	}
	base, args, applied := typeApplication(typ)
	name := string(typ)
	if applied {
		name = base
	}
	rec := c.types.all[name]
	if rec == nil || rec.alias {
		return false
	}
	seen[typ] = true
	defer delete(seen, typ)
	if rec.choice {
		for _, v := range rec.variants {
			for _, f := range v.fields {
				ft := f.typ
				if rec.typeParam != "" && applied && len(args) == 1 {
					ft = substituteType(ft, rec.typeParam, args[0])
				}
				if !c.isConstTypeSeen(ft, seen) {
					return false
				}
			}
		}
		return true
	}
	for _, f := range rec.fields {
		if !c.isConstTypeSeen(f.typ, seen) {
			return false
		}
	}
	return true
}

// resolveConst resolves a constant reference (local or imported mod.name),
// optionally followed by record field segments. A private module constant
// returns its owning module as the third result so callers raise private-use.
func (c *checker) resolveConst(name string) (*constDecl, []string, *module) {
	parts := strings.Split(name, ".")
	if cd := c.consts[parts[0]]; cd != nil {
		return cd, parts[1:], nil
	}
	if len(parts) >= 2 && c.used(parts[0]) {
		if m := c.usedModule(parts[0]); m != nil {
			if cd := m.consts[parts[1]]; cd != nil {
				if strings.HasPrefix(cd.name, "_") && cd.origin() != c.module {
					return cd, nil, m
				}
				return cd, parts[2:], nil
			}
		}
	}
	return nil, nil, nil
}

func (c *checker) constNames() []string {
	var names []string
	for name := range c.consts {
		names = append(names, name)
	}
	for _, use := range c.uses {
		if m := c.usedModule(use); m != nil {
			for _, cd := range m.constOrder {
				if !strings.HasPrefix(cd.name, "_") {
					names = append(names, m.name+"."+cd.name)
				}
			}
		}
	}
	return names
}

func (c *checker) evalConstExpr(x *expression, expected valueType, depth int) (value, valueType, error) {
	if depth > 256 {
		return value{}, "", errorAt(x.pos, CodeDepthLimit, "constant evaluation depth limit of 256 exceeded")
	}
	switch x.kind {
	case "int":
		x.typ = intType
		return value{number: x.number}, intType, nil
	case "bool":
		x.typ = boolType
		return value{boolean: x.text == "true"}, boolType, nil
	case "string":
		x.typ = stringType
		return value{text: x.text}, stringType, nil
	case "unary":
		v, inner, err := c.evalConstExpr(x.left, "", depth+1)
		if err != nil {
			return value{}, "", err
		}
		if x.text == "not" {
			if inner != boolType {
				return value{}, "", valueError(x.pos, x, CodeUnaryType, fmt.Sprintf("operator %q requires type Bool, found %s", x.text, inner), tryHint(inner), x.left)
			}
			x.typ = boolType
			return value{boolean: !v.boolean}, boolType, nil
		}
		if inner != intType {
			return value{}, "", valueError(x.pos, x, CodeUnaryType, fmt.Sprintf("operator %q requires type Int, found %s", x.text, inner), tryHint(inner), x.left)
		}
		n, ok := zhexrt.NegOvf(v.number)
		if !ok {
			return value{}, "", withSpan(errorAt(x.pos, CodeIntegerOverflow, "integer overflow"), x)
		}
		x.typ = intType
		return value{number: n}, intType, nil
	case "binary":
		var lv, rv value
		var left, right valueType
		var err error
		operand := func(o *expression, expected valueType) (valueType, error) {
			v, typ, err := c.evalConstExpr(o, expected, depth+1)
			if o == x.left {
				lv = v
			} else {
				rv = v
			}
			return typ, err
		}
		if x.text == "==" || x.text == "!=" {
			left, right, err = equalityOperands(x, operand)
		} else if left, err = operand(x.left, ""); err == nil {
			right, err = operand(x.right, "")
		}
		if err != nil {
			return value{}, "", err
		}
		mixedConcat := x.text == "+" && left != right && (left == intType || left == stringType) && (right == intType || right == stringType)
		if err := textValueError(x, left, right); err != nil {
			return value{}, "", err
		}
		if left != right && !mixedConcat {
			return value{}, "", valueError(x.pos, x, CodeOperandTypes, fmt.Sprintf("operator %q has incompatible operand types %s and %s", x.text, left, right), operandHint(x.text, left, right), x.left, x.right)
		}
		typ := left
		if mixedConcat {
			typ = stringType
		}
		switch x.text {
		case "and", "or":
			if left != boolType {
				return value{}, "", valueError(x.pos, x, CodeBoolOperand, fmt.Sprintf("operator %q requires type Bool", x.text), tryHint(left), x.left, x.right)
			}
			x.typ = boolType
			if x.text == "and" {
				return value{boolean: lv.boolean && rv.boolean}, boolType, nil
			}
			return value{boolean: lv.boolean || rv.boolean}, boolType, nil
		case "==", "!=":
			if err := c.checkEqualityType(x, left); err != nil {
				return value{}, "", err
			}
			typ = boolType
		case "<", "<=", ">", ">=":
			if left != intType {
				return value{}, "", valueError(x.pos, x, CodeOrderingType, "ordering requires type Int", tryHint(left), x.left, x.right)
			}
			typ = boolType
		case "+":
			if left != intType && left != stringType {
				return value{}, "", valueError(x.pos, x, CodeAdditionType, "addition requires type Int or String", tryHint(left), x.left, x.right)
			}
		default:
			if left != intType {
				return value{}, "", valueError(x.pos, x, CodeArithmeticType, "arithmetic requires type Int", tryHint(left), x.left, x.right)
			}
		}
		x.typ = typ
		v, err := binary(x, lv, rv, c.types.all)
		if err != nil {
			return value{}, "", withSpan(err, x)
		}
		return v, typ, nil
	case "name":
		if choice, module := c.privateVariant(x.text); choice != nil {
			return value{}, "", withHint(errorAt(x.pos, CodePrivateUse, "%q is private to module %q", choice.name, module.name), fmt.Sprintf("remove the leading underscore in %s to export it", module.path))
		}
		if choice, variant := c.resolveVariant(x.text); choice != nil {
			if len(choice.variants[variant].fields) != 0 {
				return value{}, "", errorAt(x.pos, CodeArgumentCount, "%s requires payload arguments", x.text)
			}
			x.record, x.variant = choice, variant
			typ := valueType(choice.id())
			if choice.typeParam != "" {
				x.typeArg = choiceTypeArg(choice, expected)
				if x.typeArg == "" {
					return value{}, "", errorAt(x.pos, CodeArgumentType, "%s requires an expected %s type", x.text, choice.name)
				}
				typ = valueType(choice.id() + "<" + string(x.typeArg) + ">")
			}
			if !c.isConstType(typ) {
				return value{}, "", withSpan(errorAt(x.pos, CodeConstType, "constant cannot have type %s; constants must be Int, Bool, String, Bytes, words, or deeply immutable records, choices, or inline named records", typ), x)
			}
			x.typ = typ
			return value{choice: &choiceValue{name: choice.sourceName() + "." + choice.variants[variant].name, variant: variant}}, typ, nil
		}
		if cd, fields, priv := c.resolveConst(x.text); cd != nil {
			if priv != nil {
				return value{}, "", withHint(errorAt(x.pos, CodePrivateUse, "%q is private to module %q", cd.name, priv.name), fmt.Sprintf("remove the leading underscore in %s to export it", priv.path))
			}
			if cd.state == 1 {
				return value{}, "", withSpan(errorAt(x.pos, CodeConstCycle, "constant %q depends on itself", cd.name), x)
			}
			if cd.state == 0 {
				if err := c.evalConstDecl(cd); err != nil {
					return value{}, "", err
				}
			}
			typ := cd.typ
			v := cd.val
			x.constDecl = cd
			x.fields = nil
			for _, part := range fields {
				index, fieldType, names, ok := c.lookupField(typ, part)
				if !ok {
					return value{}, "", unknownFieldError(x.pos, typ, part, names)
				}
				x.fields = append(x.fields, index)
				typ = fieldType
				v = v.record.fields[index]
			}
			x.typ = typ
			return v, typ, nil
		}
		return value{}, "", withSpan(errorAt(x.pos, CodeConstExpr, "constant expression cannot reference non-constant name %q", x.text), x)
	case "field":
		v, typ, err := c.evalConstExpr(x.left, "", depth+1)
		if err != nil {
			return value{}, "", err
		}
		x.fields = nil
		for _, part := range strings.Split(x.text, ".") {
			index, fieldType, names, ok := c.lookupField(typ, part)
			if !ok {
				return value{}, "", unknownFieldError(x.pos, typ, part, names)
			}
			x.fields = append(x.fields, index)
			typ = fieldType
			v = v.record.fields[index]
		}
		x.typ = typ
		return v, typ, nil
	case "inline-record":
		return c.evalConstInlineRecord(x, expected, depth)
	case "call":
		if err := c.normalizeCall(x, nil); err != nil {
			return value{}, "", err
		}
		if expressionHasHole(x) {
			return c.evalConstWord(x, expected, depth)
		}
		if record, module := c.privateRecord(x.text); record != nil {
			return value{}, "", withHint(errorAt(x.pos, CodePrivateUse, "%q is private to module %q", record.name, module.name), fmt.Sprintf("remove the leading underscore in %s to export it", module.path))
		}
		if choice, module := c.privateVariant(x.text); choice != nil {
			return value{}, "", withHint(errorAt(x.pos, CodePrivateUse, "%q is private to module %q", choice.name, module.name), fmt.Sprintf("remove the leading underscore in %s to export it", module.path))
		}
		if choice, variant := c.resolveVariant(x.text); choice != nil {
			return c.evalConstChoiceCall(x, choice, variant, expected, depth)
		}
		if record := c.types.visible[x.text]; record != nil && !record.alias && !record.choice {
			return c.evalConstRecordCall(x, record, depth)
		}
		if x.text == "bytes.empty" || x.text == "bytes.from-utf8" {
			return c.evalConstBytesCall(x, depth)
		}
		return value{}, "", withSpan(errorAt(x.pos, CodeConstExpr, "constant expression cannot call %q", x.text), x)
	default:
		return value{}, "", withSpan(errorAt(x.pos, CodeConstExpr, "constant initializer must be a compile-time constant expression"), x)
	}
}

func (c *checker) evalConstInlineRecord(x *expression, expected valueType, depth int) (value, valueType, error) {
	seen := map[string]bool{}
	for _, name := range x.argNames {
		if seen[name] {
			return value{}, "", errorAt(x.pos, CodeDuplicateName, "field %q is supplied more than once", name)
		}
		seen[name] = true
	}
	expectedFields := map[string]valueType{}
	var expectedNames []string
	if fields, ok := inlineRecordFields(expected); ok {
		for _, field := range fields {
			expectedFields[field.name] = field.typ
			expectedNames = append(expectedNames, field.name)
		}
		for _, name := range x.argNames {
			if _, ok := expectedFields[name]; !ok {
				return value{}, "", withHint(errorAt(x.pos, CodeArgumentType, "inline record has no field %q", name), suggestHint(name, expectedNames))
			}
		}
		for _, field := range fields {
			if !seen[field.name] {
				return value{}, "", withHint(errorAt(x.pos, CodeArgumentType, "inline record is missing field %q", field.name), fmt.Sprintf("inline record requires field %q", field.name))
			}
		}
	}
	fieldVals := make(map[string]value, len(x.args))
	fieldTypes := make(map[string]valueType, len(x.args))
	for i, arg := range x.args {
		name := x.argNames[i]
		if arg.kind == "call" && (arg.text == "ok" || arg.text == "err") {
			return value{}, "", errorAt(arg.pos, CodeUnhandledResult, "a Result cannot be stored in an inline record")
		}
		want := expectedFields[name]
		v, t, err := c.evalConstExpr(arg, want, depth+1)
		if err != nil {
			return value{}, "", err
		}
		if isResult(t) || containsResultType(t) {
			return value{}, "", errorAt(arg.pos, CodeUnhandledResult, "a Result cannot be stored in an inline record")
		}
		if want != "" && t != want {
			return value{}, "", valueError(arg.pos, arg, CodeArgumentType, fmt.Sprintf("field %q requires type %s, found %s", name, want, t), tryHint(t), arg)
		}
		fieldVals[name], fieldTypes[name] = v, t
	}
	fields := make([]parameter, 0, len(x.args))
	for _, name := range x.argNames {
		fields = append(fields, parameter{name: name, typ: fieldTypes[name]})
	}
	canonical := inlineRecordType(fields)
	canonicalFields, _ := inlineRecordFields(canonical)
	vals := make([]value, len(canonicalFields))
	x.argFields = make([]int, len(x.argNames))
	for i, name := range x.argNames {
		index, _ := inlineRecordFieldIndex(canonical, name)
		x.argFields[i] = index
		vals[index] = fieldVals[name]
	}
	x.typ = canonical
	return value{record: &recordValue{name: string(canonical), fields: vals}}, canonical, nil
}

// evalConstBytesCall is the narrow const allowlist for Bytes constructors:
// bytes.empty() and bytes.from-utf8(<const String>). Arbitrary byte constants
// wait for a byte literal or encoding decode; bytes.from-list returns a
// Result and is not a const expression.
func (c *checker) evalConstBytesCall(x *expression, depth int) (value, valueType, error) {
	if len(x.argNames) != 0 {
		return value{}, "", errorAt(x.pos, CodeArgumentType, "named arguments require a record constructor")
	}
	if x.text == "bytes.empty" {
		if len(x.args) != 0 {
			return value{}, "", errorAt(x.pos, CodeArgumentCount, "bytes.empty requires 0 arguments, found %d", len(x.args))
		}
		x.typ = bytesType
		return value{data: nil}, bytesType, nil
	}
	if len(x.args) != 1 {
		return value{}, "", errorAt(x.pos, CodeArgumentCount, "bytes.from-utf8 requires 1 argument, found %d", len(x.args))
	}
	v, t, err := c.evalConstExpr(x.args[0], stringType, depth+1)
	if err != nil {
		return value{}, "", err
	}
	if t != stringType {
		return value{}, "", errorAt(x.args[0].pos, CodeArgumentType, "bytes.from-utf8 argument 1 requires String, found %s", t)
	}
	if len(v.text) > zhexrt.MaxBytes {
		return value{}, "", errorAt(x.pos, CodeBytesLimit, "bytes exceeds 64 MiB limit")
	}
	x.typ = bytesType
	return value{data: []byte(v.text)}, bytesType, nil
}

func (c *checker) evalConstChoiceCall(x *expression, choice *recordType, variant int, expected valueType, depth int) (value, valueType, error) {
	if len(x.argNames) != 0 {
		return value{}, "", errorAt(x.pos, CodeArgumentType, "named arguments require a record constructor")
	}
	fields := choice.variants[variant].fields
	if len(x.args) != len(fields) {
		return value{}, "", errorAt(x.pos, CodeArgumentCount, "%s requires %d arguments, found %d", x.text, len(fields), len(x.args))
	}
	if choice.typeParam != "" {
		x.typeArg = choiceTypeArg(choice, expected)
	}
	vals := make([]value, len(x.args))
	argTypes := make([]valueType, len(x.args))
	for i, arg := range x.args {
		exp := fields[i].typ
		if choice.typeParam != "" {
			if x.typeArg != "" {
				exp = substituteType(exp, choice.typeParam, x.typeArg)
			} else if typeContainsParam(exp, choice.typeParam) {
				exp = ""
			}
		}
		v, t, err := c.evalConstExpr(arg, exp, depth+1)
		if err != nil {
			return value{}, "", err
		}
		vals[i], argTypes[i] = v, t
		if choice.typeParam != "" {
			if !inferTypeArgument(fields[i].typ, t, choice.typeParam, &x.typeArg) {
				return value{}, "", errorAt(arg.pos, CodeArgumentType, "%s argument %d requires %s, found %s", x.text, i+1, substituteType(fields[i].typ, choice.typeParam, x.typeArg), t)
			}
		}
	}
	typ := valueType(choice.id())
	if choice.typeParam != "" {
		if x.typeArg == "" {
			return value{}, "", errorAt(x.pos, CodeArgumentType, "%s requires an expected %s type", x.text, choice.name)
		}
		typ = valueType(choice.id() + "<" + string(x.typeArg) + ">")
	}
	for i, field := range fields {
		want := field.typ
		if choice.typeParam != "" {
			want = substituteType(want, choice.typeParam, x.typeArg)
		}
		if argTypes[i] != want {
			return value{}, "", errorAt(x.args[i].pos, CodeArgumentType, "%s argument %d requires %s, found %s", x.text, i+1, want, argTypes[i])
		}
	}
	if !c.isConstType(typ) {
		return value{}, "", withSpan(errorAt(x.pos, CodeConstType, "constant cannot have type %s; constants must be Int, Bool, String, Bytes, words, or deeply immutable records, choices, or inline named records", typ), x)
	}
	x.record, x.variant, x.typ = choice, variant, typ
	return value{choice: &choiceValue{name: choice.sourceName() + "." + choice.variants[variant].name, variant: variant, fields: vals}}, typ, nil
}

func (c *checker) evalConstRecordCall(x *expression, record *recordType, depth int) (value, valueType, error) {
	recType := valueType(record.id())
	if !c.isConstType(recType) {
		return value{}, "", withSpan(errorAt(x.pos, CodeConstType, "constant cannot have type %s; constants must be Int, Bool, String, Bytes, words, or deeply immutable records, choices, or inline named records", recType), x)
	}
	if len(x.argNames) != 0 {
		if err := c.prepareNamedRecordArguments(x); err != nil {
			return value{}, "", err
		}
	} else {
		required := 0
		for _, f := range record.fields {
			if f.defaultExpr == nil {
				required++
			}
		}
		if len(x.args) < required || len(x.args) > len(record.fields) {
			return value{}, "", errorAt(x.pos, CodeArgumentCount, "%s requires %d arguments, found %d", x.text, len(record.fields), len(x.args))
		}
	}
	fieldVals := make([]value, len(record.fields))
	present := make([]bool, len(record.fields))
	evaluateArg := func(index int, arg *expression) error {
		want := record.fields[index].typ
		v, t, err := c.evalConstExpr(arg, want, depth+1)
		if err != nil {
			return err
		}
		if t != want {
			return errorAt(arg.pos, CodeArgumentType, "%s argument %d requires %s, found %s", x.text, index+1, want, t)
		}
		fieldVals[index], present[index] = v, true
		return nil
	}
	if len(x.sourceArgs) > 0 {
		for k, arg := range x.sourceArgs {
			if arg.kind == "hole" || arg.kind == "default" {
				continue
			}
			if err := evaluateArg(x.sourceParams[k], arg); err != nil {
				return value{}, "", err
			}
		}
	} else {
		for i, arg := range x.args {
			if arg.kind == "default" {
				continue
			}
			index := i
			if len(x.argNames) != 0 {
				index = x.argFields[i]
			}
			if err := evaluateArg(index, arg); err != nil {
				return value{}, "", err
			}
		}
	}
	defaultChecker := c
	if record.module != "" && record.origin() != c.module {
		if m := c.moduleOfRecord(record); m != nil {
			mc := &checker{
				module:      m.key(),
				words:       m.words,
				consts:      m.consts,
				uses:        useNames(m.uses),
				modules:     c.modules,
				moduleScope: moduleScope(c.modules, m.uses),
				types:       namedTypeRegistry{all: c.types.all},
			}
			mc.types.visible = mc.importedRecords(mc.uses)
			mc.types.visible["Option"] = builtinOption
			mc.types.visible["Json"] = builtinJSON
			for _, rec := range m.recordOrder {
				mc.types.visible[rec.name] = rec
				mc.types.visible[rec.sourceName()] = rec
				mc.types.visible[rec.id()] = rec
			}
			defaultChecker = mc
		}
	}
	for i, field := range record.fields {
		if present[i] {
			continue
		}
		if defaultChecker == c {
			if err := c.passExpr(field.defaultExpr, passedScope{}, want(field.typ, false), ""); err != nil {
				return value{}, "", err
			}
		}
		v, t, err := defaultChecker.evalConstExpr(field.defaultExpr, field.typ, depth+1)
		if err != nil {
			return value{}, "", err
		}
		if t != field.typ {
			return value{}, "", errorAt(field.pos, CodeArgumentType, "default for %s requires %s, found %s", field.name, field.typ, t)
		}
		fieldVals[i] = v
	}
	x.record, x.typ = record, recType
	return value{record: &recordValue{name: record.sourceName(), fields: fieldVals}}, recType, nil
}

package lang

import (
	"fmt"
	"strings"
	"zhex/internal/zhexrt"
)

func (c *checker) expressionExpected(x *expression, env *scope, expected valueType) (valueType, error) {
	previous := c.expected
	c.expected = expected
	defer func() { c.expected = previous }()
	typ, err := c.expression(x, env)
	if err == nil && !typeWithinDepth(typ, 256) {
		return "", errorAt(x.pos, CodeNestingLimit, "type nesting limit exceeded")
	}
	return typ, err
}

func (c *checker) expression(x *expression, env *scope) (valueType, error) {
	x.op = exprOpFor(x.kind, x.text)
	names := c.names
	defer func() { c.names = names }()
	switch {
	case x.kind == "is":
		c.names = nil
		typ, err := c.checkIs(x, env, names)
		x.typ = typ
		return typ, err
	case x.kind == "binary" && x.text == "and":
		if names == nil {
			env = newScope(env)
			c.names = env
		}
	default:
		c.names = nil
	}
	typ, err := c.expressionKind(x, env)
	if err == nil && x.kind == "call" {
		if err := constantCall(x); err != nil {
			return "", err
		}
	}
	return typ, err
}

func (c *checker) expressionKind(x *expression, env *scope) (valueType, error) {
	var typ valueType
	switch x.kind {
	case "statement-value":
		oldBlock, oldFlow, oldExpected := c.blockExpected, c.flowExpected, c.expected
		c.blockExpected, c.flowExpected, c.expected = c.expected, c.expected, ""
		oldReads := c.valueReads
		c.valueReads = true // a binding or assignment right-hand side is read
		var err error
		typ, err = c.statement(x.statement, env)
		c.valueReads = oldReads
		c.blockExpected, c.flowExpected, c.expected = oldBlock, oldFlow, oldExpected
		if err != nil {
			return "", err
		}
		if typ == errorType && expressionReturnsConcreteError(x) {
			return "", errorAt(x.pos, CodeBranchType, "convert the concrete error explicitly with error.wrap before using it as Error")
		}
	case "flow-value":
		typ = x.typ
	case "collect":
		collectType, err := c.checkCollect(x, env)
		if err != nil {
			return "", err
		}
		typ = collectType
	case "map":
		keyType, element, contextual := mapTypes(c.expected)
		if !contextual {
			keyType = ""
			element = ""
		}
		if len(x.args) == 0 && !contextual {
			return "", errorAt(x.pos, CodeArgumentType, "empty map requires an expected Map type")
		}
		seen := map[string]bool{}
		for i := 0; i < len(x.args); i += 2 {
			key, item := x.args[i], x.args[i+1]
			if key.kind != "int" && key.kind != "string" && key.kind != "bool" {
				return "", errorAt(key.pos, CodeArgumentType, "map literal keys must be constants")
			}
			kt, err := c.expressionExpected(key, env, keyType)
			if err != nil {
				return "", err
			}
			if kt != intType && kt != stringType && kt != boolType {
				return "", errorAt(key.pos, CodeArgumentType, "map key must be String, Int, or Bool")
			}
			if keyType == "" {
				keyType = kt
			} else if keyType != kt {
				return "", errorAt(key.pos, CodeArgumentType, "map keys must have one type")
			}
			identity := fmt.Sprintf("%s:%s:%s", kt, zhexrt.Str(key.number), key.text)
			if seen[identity] {
				return "", errorAt(key.pos, CodeDuplicateName, "duplicate map key")
			}
			seen[identity] = true
			it, err := c.expressionExpected(item, env, element)
			if err != nil {
				return "", err
			}
			if containsResultType(it) {
				return "", errorAt(item.pos, CodeUnhandledResult, "a Result cannot be stored in a map")
			}
			if it == errorType && item.binding != nil && item.binding.errorFamily != "" && item.binding.errorFamily != "Error" {
				return "", errorAt(item.pos, CodeArgumentType, "convert concrete errors with error.wrap before storing them")
			}
			if element == "" {
				element = it
			} else if element != it {
				return "", errorAt(item.pos, CodeArgumentType, "map values must have one type")
			}
		}
		typ = valueType("Map<" + string(keyType) + ", " + string(element) + ">")
	case "list":
		if len(x.args) > maxCollectionElements {
			return "", errorAt(x.pos, CodeCollectionLimit, "list exceeds %d elements", maxCollectionElements)
		}
		kind, element, contextual := collectionInner(c.expected)
		if !contextual || kind != "List" {
			element = ""
		}
		if len(x.args) == 0 && element == "" {
			return "", errorAt(x.pos, CodeArgumentType, "empty list requires an expected List type")
		}
		for _, item := range x.args {
			itemType, err := c.expressionExpected(item, env, element)
			if err != nil {
				return "", err
			}
			if isResult(itemType) {
				return "", errorAt(item.pos, CodeUnhandledResult, "a Result cannot be stored in a list")
			}
			if itemType == errorType && item.binding != nil && item.binding.errorFamily != "" && item.binding.errorFamily != "Error" {
				return "", errorAt(item.pos, CodeArgumentType, "convert concrete errors with error.wrap before storing them")
			}
			if element == "" {
				element = itemType
			} else if itemType != element {
				return "", errorAt(item.pos, CodeArgumentType, "list element has type %s; expected %s", itemType, element)
			}
		}
		typ = valueType("List<" + string(element) + ">")
	case "index":
		receiver, err := c.expressionExpected(x.left, env, "")
		if err != nil {
			return "", err
		}
		readsConstant(x.left)
		if receiver == bytesType {
			if len(x.args) != 1 {
				return "", errorAt(x.pos, CodeArgumentCount, "Bytes indexing requires one index")
			}
			index, err := c.expressionExpected(x.args[0], env, intType)
			if err != nil {
				return "", err
			}
			if index != intType {
				return "", errorAt(x.args[0].pos, CodeArgumentType, "index must have type Int")
			}
			if x.checkedIndex {
				typ = intResultType
			} else {
				typ = intType
			}
			break
		}
		mapKey, mapValue, isMap := mapTypes(receiver)
		if isMap {
			if len(x.args) != 1 {
				return "", errorAt(x.pos, CodeArgumentCount, "Map indexing requires one key")
			}
			key, err := c.expressionExpected(x.args[0], env, mapKey)
			if err != nil {
				return "", err
			}
			if key != mapKey {
				return "", errorAt(x.args[0].pos, CodeArgumentType, "map key requires %s, found %s", mapKey, key)
			}
			typ = valueType("Option<" + string(mapValue) + ">")
			break
		}
		kind, element, ok := collectionInner(receiver)
		if !ok {
			return "", errorAt(x.pos, CodeArgumentType, "indexing requires a List, Array, or Map")
		}
		if kind == "List" && len(x.args) != 1 {
			return "", errorAt(x.pos, CodeArgumentCount, "List indexing requires one index")
		}
		for _, arg := range x.args {
			index, err := c.expressionExpected(arg, env, intType)
			if err != nil {
				return "", err
			}
			if index != intType {
				return "", errorAt(arg.pos, CodeArgumentType, "index must have type Int")
			}
		}
		if x.checkedIndex {
			typ = valueType("Result<" + string(element) + ", Error>")
		} else {
			typ = element
		}
	case "slice":
		receiver, err := c.expressionExpected(x.left, env, "")
		if err != nil {
			return "", err
		}
		readsConstant(x.left)
		if receiver != bytesType {
			kind, _, ok := collectionInner(receiver)
			if !ok || kind != "List" {
				return "", errorAt(x.pos, CodeArgumentType, "slicing requires a List or Bytes")
			}
		}
		for _, arg := range x.args {
			if arg == nil {
				continue
			}
			bound, err := c.expressionExpected(arg, env, intType)
			if err != nil {
				return "", err
			}
			if bound != intType {
				return "", errorAt(arg.pos, CodeArgumentType, "slice bound must have type Int")
			}
		}
		typ = receiver
	case "field":
		base, err := c.expressionExpected(x.left, env, "")
		if err != nil {
			return "", err
		}
		typ = base
		// The postfix field chain resolves exactly like the dotted-name path:
		// each part walks one record field, checked in declaration order.
		for _, part := range strings.Split(x.text, ".") {
			index, fieldType, names, ok := c.lookupField(typ, part)
			if !ok {
				return "", unknownFieldError(x.pos, typ, part, names)
			}
			x.fields = append(x.fields, index)
			typ = fieldType
		}
	case "record-with":
		receiver, err := c.expressionExpected(x.left, env, "")
		if err != nil {
			return "", err
		}
		_, inline := inlineRecordFields(receiver)
		record := c.types.all[string(receiver)]
		if !inline && (record == nil || record.choice || record.alias) {
			return "", withOnNonRecord(x.left.pos, string(receiver))
		}
		x.argFields = make([]int, 0, len(x.args))
		for i, arg := range x.args {
			name := x.argNames[i]
			index, fieldType, names, ok := c.lookupField(receiver, name)
			if !ok {
				return "", unknownFieldError(x.argNamePos[i], receiver, name, names)
			}
			valueType, err := c.expressionExpected(arg, env, fieldType)
			if err != nil {
				return "", err
			}
			if valueType != fieldType {
				return "", withFieldType(arg, name, fieldType, valueType)
			}
			x.argFields = append(x.argFields, index)
		}
		x.typ = receiver
		typ = receiver
	case "index-write":
		x.left.checkedIndex = true
		indexed, err := c.expressionExpected(x.left, env, "")
		if err != nil {
			return "", err
		}
		if err := constantChange(x.left.left); err != nil {
			return "", err
		}
		if x.left.left.typ == bytesType {
			return "", withHint(errorAt(x.left.pos, CodeArgumentType, "Bytes is immutable and cannot be assigned by index"), "build a new Bytes with bytes.concat or bytes.slice")
		}
		inner, _ := resultInner(indexed)
		_, mapValue, isMap := mapTypes(x.left.left.typ)
		if isMap {
			inner = mapValue
		}
		oldReads := c.valueReads
		c.valueReads = true // an assignment right side is read, a name's too
		valueType, err := c.expressionExpected(x.right, env, inner)
		c.valueReads = oldReads
		if err != nil {
			return "", err
		}
		if valueType != inner {
			return "", errorAt(x.right.pos, CodeArgumentType, "list write requires %s, found %s", inner, valueType)
		}
		if valueType == errorType && x.right.binding != nil && x.right.binding.errorFamily != "" && x.right.binding.errorFamily != "Error" {
			return "", errorAt(x.right.pos, CodeArgumentType, "convert concrete errors with error.wrap before storing them")
		}
		typ = unitType
	case "inline-record":
		inlineType, err := c.checkInlineRecordLiteral(x, env)
		if err != nil {
			return "", err
		}
		typ = inlineType
	case "int":
		typ = intType
	case "bool":
		typ = boolType
	case "string":
		typ = stringType
	case "name":
		if choice, module := c.privateVariant(x.text); choice != nil {
			return "", errorAt(x.pos, CodePrivateUse, "%q is private to module %q", choice.name, module.name)
		}
		if choice, variant := c.resolveVariant(x.text); choice != nil {
			if len(choice.variants[variant].fields) != 0 {
				return "", errorAt(x.pos, CodeArgumentCount, "%s requires payload arguments", x.text)
			}
			x.record, x.variant = choice, variant
			typ = valueType(choice.id())
			if choice.typeParam != "" {
				x.typeArg = choiceTypeArg(choice, c.expected)
				if x.typeArg == "" {
					return "", errorAt(x.pos, CodeArgumentType, "%s requires an expected %s type", x.text, choice.name)
				}
				typ = valueType(choice.id() + "<" + string(x.typeArg) + ">")
			}
			break
		}
		x.binding = env.find(x.text)
		if x.binding == nil {
			parts := strings.Split(x.text, ".")
			if len(parts) > 1 {
				x.binding = env.find(parts[0])
				if x.binding != nil {
					typ := x.binding.typ
					for _, part := range parts[1:] {
						index, fieldType, names, ok := c.lookupField(typ, part)
						if !ok {
							return "", c.hiddenWordHint(unknownFieldError(x.pos, typ, part, names), x.text)
						}
						x.fields = append(x.fields, index)
						typ = fieldType
					}
					x.typ = typ
					return typ, nil
				}
			}
		}
		if x.binding == nil {
			if cd, fields, priv := c.resolveConst(x.text); cd != nil {
				if priv != nil {
					return "", withHint(errorAt(x.pos, CodePrivateUse, "%q is private to module %q", cd.name, priv.name), fmt.Sprintf("remove the leading underscore in %s to export it", priv.path))
				}
				typ := cd.typ
				x.constDecl = cd
				x.fields = nil
				for _, part := range fields {
					index, fieldType, names, ok := c.lookupField(typ, part)
					if !ok {
						return "", unknownFieldError(x.pos, typ, part, names)
					}
					x.fields = append(x.fields, index)
					typ = fieldType
				}
				x.typ = typ
				return typ, nil
			}
		}
		if x.binding == nil {
			hint := c.unknownNameHint(x.text, env.names())
			return "", withSpan(withHint(errorAt(x.pos, CodeUnknownName, "unknown name %q", x.text), hint), x)
		}
		typ = x.binding.typ
	case "call":
		env, err := c.called(x, env)
		if err != nil {
			return "", err
		}
		if err := c.normalizeCall(x, func(name string) bool {
			b := env.find(name)
			if b == nil {
				return false
			}
			_, _, ok := functionTypeParts(b.typ)
			return ok
		}); err != nil {
			return "", err
		}
		if typ, handled, err := c.checkFunctionCall(x, env); handled {
			return typ, err
		}
		if typ, handled, err := c.checkBuiltinPartial(x, env); handled {
			return typ, err
		}
		if len(x.argNames) != 0 {
			if err := c.prepareNamedRecordArguments(x); err != nil {
				return "", err
			}
		}
		var params []valueType
		if w, _ := c.resolveWord(x.text); w != nil {
			for _, param := range w.params {
				params = append(params, param.typ)
			}
		}
		if choice, variant := c.resolveVariant(x.text); choice != nil {
			for _, field := range choice.variants[variant].fields {
				params = append(params, field.typ)
			}
		}
		if record := c.types.visible[x.text]; record != nil {
			if len(x.argNames) != 0 {
				for _, index := range x.argFields {
					params = append(params, record.fields[index].typ)
				}
			} else {
				for _, field := range record.fields {
					params = append(params, field.typ)
				}
			}
		}
		if x.text == "ok" {
			if inner, ok := resultInner(c.wordResult); ok {
				params = []valueType{inner}
			}
		}
		genericChoice, genericVariant := c.resolveVariant(x.text)
		if genericChoice != nil && genericChoice.typeParam != "" {
			x.typeArg = choiceTypeArg(genericChoice, c.expected)
		}
		args := make([]valueType, len(x.args))
		for i, arg := range x.args {
			expected := valueType("")
			if i < len(params) {
				expected = params[i]
			}
			if genericChoice != nil && genericChoice.typeParam != "" && i < len(genericChoice.variants[genericVariant].fields) {
				pattern := genericChoice.variants[genericVariant].fields[i].typ
				if x.typeArg != "" {
					expected = substituteType(pattern, genericChoice.typeParam, x.typeArg)
				} else if typeContainsParam(pattern, genericChoice.typeParam) {
					expected = ""
				}
			}
			if (x.text == "json.decode" || x.text == "xml.decode") && i == 1 {
				expected = c.expected
				if inner, ok := resultInner(expected); ok {
					expected = inner
				}
			}
			if x.text == "console.options" && i == 0 {
				expected = listOfStrings
			}
			if (x.text == "set.add" || x.text == "set.contains" || x.text == "set.remove") && i == 1 && len(args) > 0 {
				if elem, ok := setTypes(args[0]); ok {
					expected = elem
				}
			}
			if (x.text == "map.put" || x.text == "map.get" || x.text == "map.contains" || x.text == "map.remove") && i > 0 && len(args) > 0 {
				key, val, ok := mapTypes(args[0])
				if ok {
					if i == 1 {
						expected = key
					} else if i == 2 {
						expected = val
					}
				}
			}
			if x.text == "json.at" && i == 1 {
				expected = "List<String>"
			}
			if x.text == "map.merge" && i == 1 && len(args) > 0 {
				if _, _, ok := mapTypes(args[0]); ok {
					expected = args[0]
				}
			}
			if x.text == "map.merge" && i == 0 && len(x.args) > 1 && x.args[1].kind == "name" {
				if b := env.find(x.args[1].text); b != nil {
					if _, _, ok := mapTypes(b.typ); ok {
						expected = b.typ
					}
				}
			}
			if (x.text == "array.new" && i == 0) || (x.text == "array.resize" && i == 1) {
				expected = "List<Int>"
			}
			if x.text == "array.resize" && i == 2 && len(args) > 0 {
				_, expected, _ = collectionInner(args[0])
			}
			if x.text == "array.new" && i == 1 {
				kind, inner, ok := collectionInner(c.expected)
				if ok && kind == "Array" {
					expected = inner
				}
			}
			if x.text == "list.append" && i == 1 && len(args) > 0 {
				_, expected, _ = collectionInner(args[0])
			}
			if x.text == "list.insert" && i == 2 && len(args) > 0 {
				_, expected, _ = collectionInner(args[0])
			}
			if (x.text == "list.filter" || x.text == "list.find" || x.text == "list.any" || x.text == "list.all") && i == 1 && len(args) > 0 {
				if _, inner, ok := collectionInner(args[0]); ok {
					expected = functionType([]valueType{inner}, boolType)
				}
			}
			if x.text == "list.concat" && i == 0 {
				if kind, _, ok := collectionInner(c.expected); ok && kind == "List" {
					expected = valueType("List<" + string(c.expected) + ">")
				}
			}
			if x.text == "list.append-all" && i == 1 && len(args) > 0 {
				expected = args[0]
			}
			if x.text == "list.sort-with" && i == 1 && len(args) > 0 {
				if _, inner, ok := collectionInner(args[0]); ok {
					expected = functionType([]valueType{inner, inner}, intType)
				}
			}
			if x.text == "array.select" && i == 1 && len(args) > 0 {
				if _, inner, ok := collectionInner(args[0]); ok {
					expected = functionType([]valueType{valueType("List<" + string(inner) + ">")}, boolType)
				}
			}
			if x.text == "list.fold" && i == 2 && len(args) > 1 {
				if _, inner, ok := collectionInner(args[0]); ok {
					expected = functionType([]valueType{args[1], inner}, args[1])
				}
			}
			if x.text == "text.join" && i == 0 {
				expected = "List<String>"
			}
			if x.text == "text.from-code-points" && i == 0 {
				expected = "List<Int>"
			}
			if x.text == "file.write-bytes" && i == 0 {
				expected = bytesType
			}
			if (x.text == "net.respond" || x.text == "net.respond-stream") && i == 3 {
				expected = netHeadersType // {} needs the header-map type
			}
			if x.text == "error.new" && i == 2 || x.text == "error.wrap" && i == 3 {
				expected = errorDetailsType
			}
			if x.text == "bytes.from-list" && i == 0 {
				expected = "List<Int>"
			}
			if x.text == "bytes.concat" && i == 0 {
				expected = "List<Bytes>"
			}
			if (x.text == "check.equal" || x.text == "check.not-equal") && len(x.args) >= 2 {
				if i == 0 && needsExpectedType(arg) && !needsExpectedType(x.args[1]) {
					t1, err := c.expressionExpected(x.args[1], env, "")
					if err != nil {
						return "", err
					}
					args[1] = t1
					expected = t1
				} else if i == 1 && args[1] != "" {
					continue
				} else if i == 1 && args[0] != "" {
					expected = args[0]
				}
			}
			if arg.kind == "default" {
				typ := arg.typ
				if typ == "" {
					typ = expected
				}
				if typ == "" && i < len(params) {
					typ = params[i]
				}
				if typ == "" {
					if x.word != nil && i < len(x.word.params) {
						typ = x.word.params[i].typ
					} else if record := c.types.visible[x.text]; record != nil && i < len(record.fields) {
						typ = record.fields[i].typ
					}
				}
				arg.typ = typ
				args[i] = typ
				continue
			}
			var err error
			args[i], err = c.expressionExpected(arg, env, expected)
			if err != nil {
				return "", err
			}
			if genericChoice != nil && genericChoice.typeParam != "" && i < len(genericChoice.variants[genericVariant].fields) {
				if !inferTypeArgument(genericChoice.variants[genericVariant].fields[i].typ, args[i], genericChoice.typeParam, &x.typeArg) {
					return "", errorAt(arg.pos, CodeArgumentType, "inconsistent choice payload type")
				}
			}
		}
		return c.call(x, args, env)
	case "match":
		matchReads := c.valueReads
		armResult := valueType("")
		subject, err := c.expressionExpected(x.left, env, "")
		if err != nil {
			return "", err
		}
		baseType, typeArgs, applied := typeApplication(subject)
		lookup := string(subject)
		if applied {
			lookup = baseType
		}
		choice := c.types.all[lookup]
		mode := ""
		switch {
		case subject == stringType:
			mode = "text"
		case subject == intType:
			mode = "number"
		case subject == boolType:
			mode = "bool"
		case choice != nil && choice.choice:
			mode = "choice"
		default:
			return "", errorAt(x.pos, CodeArgumentType, "match requires a choice, String, Int, or Bool value")
		}
		covered := make([]matchPattern, 0, 4)
		hasDefault := false
		branchType := valueType("")
		passArm := false
		for i := range x.arms {
			arm := &x.arms[i]
			scope := newScope(env)
			arm.variant = -1
			arm.bindings = nil
			for pi := range arm.patterns {
				pattern := &arm.patterns[pi]
				if pattern.kind == "wildcard" {
					if _, open := c.missingForm(subject, covered); !open || len(arm.patterns) > 1 || hasDefault || i != len(x.arms)-1 {
						return "", withHint(errorAt(pattern.pos, CodeArgumentType, "default case must be last and reachable"), "remove the default case")
					}
					hasDefault = true
					continue
				}
				if err := c.checkPattern(pattern, subject, typeArgs, scope, len(arm.patterns) > 1, arm); err != nil {
					return "", err
				}
				if !c.adds([]valueType{subject}, coveredRows(covered), []matchPattern{*pattern}) {
					if q := subsumingPattern(pattern, covered); q != nil && q.equal(pattern) {
						return "", errorAt(pattern.pos, CodeDuplicateName, "duplicate case %s", pattern.spelling())
					}
					return "", withHint(errorAt(pattern.pos, CodeArgumentType, "case can never be reached: the cases before it already match these values"), "remove this case, or move it up")
				}
				if pattern.variant >= 0 && arm.variant < 0 {
					arm.variant = pattern.variant
				}
				covered = append(covered, *pattern)
			}
			passArm = passArm || endsInPass(arm.body)
			previousExpected := c.blockExpected
			c.blockExpected = c.expected
			result, err := c.block(arm.body, scope, matchReads)
			c.blockExpected = previousExpected
			if err != nil {
				return "", err
			}
			if result == errorType && blockReturnsConcreteError(arm.body) {
				return "", errorAt(arm.pos, CodeArgumentType, "convert concrete errors with error.wrap before returning them from match")
			}
			if result != neverType && matchReads {
				if branchType == "" {
					branchType = result
				} else if branchType != result {
					hint := branchMismatchHint
					if result == unitType && endsInPass(arm.body) {
						hint = passHint(branchType)
					} else if branchType == unitType && passArm {
						hint = passHint(result)
					}
					return "", withHint(errorAt(arm.pos, CodeBranchType, "match case result types must match: %s and %s", branchType, result), hint)
				}
			}
			if result != neverType && isResult(result) {
				armResult = result
			}
		}
		if !hasDefault {
			switch mode {
			case "text":
				return "", errorAt(x.pos, CodeArgumentType, "match on String must have a default case")
			case "number":
				return "", errorAt(x.pos, CodeArgumentType, "match on Int must have a default case")
			case "bool":
				if form, ok := c.missingForm(subject, covered); ok {
					return "", errorAt(x.pos, CodeArgumentType, "match on Bool must have a default case: no case matches %s", form)
				}
			case "choice":
				if form, ok := c.missingForm(subject, covered); ok {
					return "", errorAt(x.pos, CodeArgumentType, "match must cover every variant or have a default case: no case matches %s", form)
				}
			}
		}
		if !matchReads {
			// An ordinary line: the arms' values drop, so they may end
			// with any type (#226). A bare Result still never drops
			// silently — hand its type to the enclosing guards.
			if armResult != "" {
				typ = armResult
			} else {
				typ = unitType
			}
			break
		}
		if branchType == "" {
			branchType = neverType
		}
		typ = branchType
	case "try":
		if c.inDefer > 0 {
			return "", withHint(errorAt(x.pos, CodeDeferResult, "try cannot escape a deferred call"),
				"handle the failure with catch inside the defer, or call a helper word returning Unit")
		}
		if c.inDefault != "" {
			return "", errorAt(x.pos, CodeTryInput, "%s default cannot propagate a Result", c.inDefault)
		}
		if x.left.kind == "index" {
			x.left.checkedIndex = true
		}
		if x.left.kind == "call" && isCheckedCollectionOperation(x.left.text) {
			x.left.checkedCollection = true
		}
		inner, err := c.expression(x.left, env)
		if err != nil {
			return "", err
		}
		unwrapped, ok := resultInner(inner)
		if !ok {
			return "", withSpan(tryInputError(x.pos, "try", inner), x)
		}
		if c.wordResult != "" && (!isResult(c.wordResult) || resultFamily(inner) != resultFamily(c.wordResult)) {
			return "", withSpan(errorAt(x.pos, CodeTryInput, "try propagates %s; enclosing word must return the same error type", resultFamily(inner)), x)
		}
		typ = unwrapped
	case "catch":
		if x.left.kind == "index" {
			x.left.checkedIndex = true
		}
		if x.left.kind == "call" && isCheckedCollectionOperation(x.left.text) {
			x.left.checkedCollection = true
		}
		result, err := c.expression(x.left, env)
		if err != nil {
			return "", err
		}
		inner, isOption := optionInner(result)
		if !isOption {
			var ok bool
			if inner, ok = resultInner(result); !ok {
				return "", withSpan(tryInputError(x.pos, "catch", result), x)
			}
		}
		handler := newScope(env)
		if x.text != "" {
			if isOption {
				return "", withHint(errorAt(x.pos, CodeTryInput, "an Option has no error to name, only nothing"),
					fmt.Sprintf("leave %s out; for a fallback on the same line write catch (%s)", x.text, x.text))
			}
			x.binding, err = c.define(handler, x.pos, x.namePos, x.text, errorType, false)
			if err != nil {
				return "", err
			}
			x.binding.errorFamily = resultFamily(result)
		}
		oldExpected := c.blockExpected
		c.blockExpected = inner
		// A handler for a Unit Result gives no value: its last line is an
		// ordinary line like the rest of its body.
		fallback, err := c.block(x.handler, handler, inner != unitType)
		c.blockExpected = oldExpected
		if err != nil {
			return "", err
		}
		if inner != unitType {
			if fallback == errorType && blockReturnsConcreteError(x.handler) {
				return "", errorAt(x.pos, CodeBranchType, "convert the concrete error explicitly with error.wrap before using it as Error")
			}
			if fallback != inner && fallback != neverType {
				err := errorAt(x.pos, CodeBranchType, "catch fallback must have type %s, found %s", inner, fallback)
				if fallback == unitType && endsInPass(x.handler) {
					return "", withHint(err, passHint(inner))
				}
				return "", err
			}
		}
		typ = inner
	case "unary":
		inner, err := c.expression(x.left, env)
		if err != nil {
			return "", err
		}
		typ = intType
		if x.text == "not" {
			typ = boolType
		}
		if inner != typ {
			return "", valueError(x.pos, x, CodeUnaryType, fmt.Sprintf("operator %q requires type %s, found %s", x.text, typ, inner), tryHint(inner), x.left)
		}
	case "binary":
		var left, right valueType
		var err error
		if x.text == "==" || x.text == "!=" {
			left, right, err = equalityOperands(x, func(operand *expression, expected valueType) (valueType, error) {
				if expected == "" {
					return c.expression(operand, env)
				}
				return c.expressionExpected(operand, env, expected)
			})
		} else if left, err = c.expression(x.left, env); err == nil {
			right, err = c.expression(x.right, env)
		}
		if err != nil {
			return "", err
		}
		// The string-context Int exception: "+" concatenates when exactly one
		// operand is Int and the other is String; Int + Int stays numeric.
		mixedConcat := x.text == "+" && left != right && (left == intType || left == stringType) && (right == intType || right == stringType)
		if err := textValueError(x, left, right); err != nil {
			return "", err
		}
		if left != right && !mixedConcat {
			// Narrate the result-typed operand first: it is the surprising one.
			nLeft, nRight := x.left, x.right
			if isResult(right) && !isResult(left) {
				nLeft, nRight = x.right, x.left
			}
			return "", valueError(x.pos, x, CodeOperandTypes, fmt.Sprintf("operator %q has incompatible operand types %s and %s", x.text, left, right), operandHint(x, left, right), nLeft, nRight)
		}
		typ = left
		if mixedConcat {
			typ = stringType
		}
		switch x.text {
		case "and", "or":
			if left != boolType {
				return "", valueError(x.pos, x, CodeBoolOperand, fmt.Sprintf("operator %q requires type Bool", x.text), tryHint(left), x.left, x.right)
			}
		case "==", "!=":
			if err := c.checkEqualityType(x, left); err != nil {
				return "", err
			}
			readsConstant(x.left)
			readsConstant(x.right)
			typ = boolType
		case "<", "<=", ">", ">=":
			if left != intType {
				return "", valueError(x.pos, x, CodeOrderingType, "ordering requires type Int", tryHint(left), x.left, x.right)
			}
			typ = boolType
		case "+":
			if left != intType && left != stringType {
				hint := tryHint(left)
				if hint == "" && strings.HasPrefix(string(left), "List<") {
					hint = "lists are joined with list.concat([a, b])"
				}
				return "", valueError(x.pos, x, CodeAdditionType, "addition requires type Int or String", hint, x.left, x.right)
			}
		default:
			if left != intType {
				return "", valueError(x.pos, x, CodeArithmeticType, "arithmetic requires type Int", tryHint(left), x.left, x.right)
			}
		}
	default:
		return "", errorAt(x.pos, CodeUnsupportedCode, "unsupported expression %q", x.kind)
	}
	x.typ = typ
	if x.kind == "binary" {
		x.bop = binOpFor(x)
	}
	return typ, nil
}

func (c *checker) checkCollect(x *expression, env *scope) (valueType, error) {
	element := valueType("")
	if kind, inner, ok := collectionInner(c.expected); ok && kind == "List" {
		element = inner
	}
	c.inCollect++
	err := c.checkCollectEntries(x.entries, env, &element)
	c.inCollect--
	if err != nil {
		return "", err
	}
	if element == "" {
		return "", errorAt(x.pos, CodeArgumentType, "collect requires an expected List type")
	}
	return valueType("List<" + string(element) + ">"), nil
}

func (c *checker) checkCollectEntries(entries []*collectEntry, env *scope, element *valueType) error {
	for _, e := range entries {
		switch e.kind {
		case "expression":
			expected := *element
			typ, err := c.expressionExpected(e.expr, env, expected)
			if err != nil {
				return err
			}
			if isResult(typ) {
				return errorAt(e.expr.pos, CodeUnhandledResult, "a Result cannot be an entry in collect")
			}
			if typ == neverType {
				continue
			}
			if typ == errorType && e.expr.binding != nil && e.expr.binding.errorFamily != "" && e.expr.binding.errorFamily != "Error" {
				return errorAt(e.expr.pos, CodeArgumentType, "convert concrete errors with error.wrap before storing them")
			}
			if *element == "" {
				*element = typ
			} else if typ != *element {
				return errorAt(e.expr.pos, CodeArgumentType, "collect entry has type %s; expected %s", typ, *element)
			}
		case "splice":
			expected := valueType("")
			if *element != "" && needsExpectedType(e.expr) {
				expected = valueType("List<" + string(*element) + ">")
			}
			typ, err := c.expressionExpected(e.expr, env, expected)
			if err != nil {
				return err
			}
			if isResult(typ) {
				return errorAt(e.expr.pos, CodeUnhandledResult, "a Result cannot be an entry in collect")
			}
			if typ == neverType {
				continue
			}
			readsConstant(e.expr)
			kind, inner, ok := collectionInner(typ)
			if !ok || kind != "List" {
				if *element != "" {
					return errorAt(e.expr.pos, CodeArgumentType, "collect splice requires List<%s>, found %s", *element, typ)
				}
				return errorAt(e.expr.pos, CodeArgumentType, "collect splice requires a List, found %s", typ)
			}
			if *element == "" {
				*element = inner
			} else if inner != *element {
				return errorAt(e.expr.pos, CodeArgumentType, "collect splice has element type %s; expected %s", inner, *element)
			}
		case "if":
			holds := newScope(env)
			c.names = holds
			cond, err := c.expressionExpected(e.expr, holds, "")
			c.names = nil
			if err != nil {
				return err
			}
			if cond != boolType {
				err := withHint(errorAt(e.expr.pos, CodeConditionType, "%s", narrated(fmt.Sprintf("condition must have type Bool, found %s", cond), narrate(e.expr))), tryHint(cond))
				return withSpan(err, e.expr)
			}
			if err := c.checkCollectEntries(e.body, newScope(holds), element); err != nil {
				return err
			}
			if len(e.otherwise) > 0 {
				if err := c.checkCollectEntries(e.otherwise, newScope(env), element); err != nil {
					return err
				}
			}
		case "for":
			source, err := c.expressionExpected(e.expr, env, "")
			if err != nil {
				return err
			}
			if e.rangeEnd != nil {
				end, err := c.expressionExpected(e.rangeEnd, env, "")
				if err != nil {
					return err
				}
				step := intType
				if e.rangeStep != nil {
					step, err = c.expressionExpected(e.rangeStep, env, "")
					if err != nil {
						return err
					}
					if literalZeroRangeStep(e.rangeStep) {
						return rangeStepError(e.rangeStep)
					}
				}
				if source != intType || end != intType || step != intType {
					return errorAt(e.pos, CodeRangeType, "range bounds and step must have type Int")
				}
				innerScope := newScope(env)
				e.binding, err = c.define(innerScope, e.pos, e.namePos, e.name, intType, false)
				if err != nil {
					return err
				}
				if err := c.checkCollectEntries(e.body, innerScope, element); err != nil {
					return err
				}
				continue
			}
			readsConstant(e.expr)
			kind, inner, ok := collectionInner(source)
			mapKey, mapValue, isMap := mapTypes(source)
			if isMap {
				kind, inner, ok = "Map", mapValue, true
			}
			if !ok {
				return errorAt(e.pos, CodeRangeType, "collection loop requires a List, Array, or Map")
			}
			innerScope := newScope(env)
			first := inner
			if e.secondName != "" {
				switch kind {
				case "List":
					first = intType
				case "Map":
					first = mapKey
				default:
					first = "List<Int>"
				}
			}
			e.binding, err = c.define(innerScope, e.pos, e.namePos, e.name, first, false)
			if err != nil {
				return err
			}
			if e.secondName != "" {
				e.secondBinding, err = c.define(innerScope, e.pos, e.secondNamePos, e.secondName, inner, false)
				if err != nil {
					return err
				}
			}
			if err := c.checkCollectEntries(e.body, innerScope, element); err != nil {
				return err
			}
		default:
			return errorAt(e.pos, CodeUnsupportedCode, "unsupported collect entry %q", e.kind)
		}
	}
	return nil
}

// literalZeroRangeStep reports a step written as the literal 0 (or -0):
// it fails at check time, before anything runs. Any other zero step is a
// runtime range-step diagnostic.
func literalZeroRangeStep(x *expression) bool {
	if x == nil {
		return false
	}
	switch x.kind {
	case "int":
		return zhexrt.Cmp(x.number, zhexrt.I64(0)) == 0
	case "unary":
		return x.text == "-" && literalZeroRangeStep(x.left)
	}
	return false
}

func rangeStepError(step *expression) error {
	return withHint(withSpan(errorAt(step.pos, CodeRangeStep, "range step must not be 0"), step),
		"give range a non-zero step, such as range(0, 3, 1) or range(3, 0, -1)")
}

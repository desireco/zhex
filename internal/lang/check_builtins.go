package lang

import (
	"fmt"
	"strings"
)

// call types a call of a word or built-in; env names the values in scope at
// the call, for the unknown-word hint.
func (c *checker) call(x *expression, args []valueType, env *scope) (valueType, error) {
	var params []valueType
	var result valueType
	if choice, module := c.privateVariant(x.text); choice != nil {
		return "", errorAt(x.pos, CodePrivateUse, "%q is private to module %q", choice.name, module.name)
	}
	if record, module := c.privateRecord(x.text); record != nil {
		return "", withHint(errorAt(x.pos, CodePrivateUse, "%q is private to module %q", record.name, module.name), fmt.Sprintf("remove the leading underscore in %s to export it", module.path))
	}
	if choice, index := c.resolveVariant(x.text); choice != nil {
		fields := choice.variants[index].fields
		if len(fields) == 0 {
			return "", errorAt(x.pos, CodeArgumentCount, "nullary variant %s is a value, not a call", x.text)
		}
		x.record, x.variant = choice, index
		result = valueType(choice.id())
		if choice.typeParam != "" {
			if x.typeArg == "" {
				return "", errorAt(x.pos, CodeArgumentType, "cannot infer type argument for %s", x.text)
			}
			if containsResultType(x.typeArg) {
				return "", errorAt(x.pos, CodeUnhandledResult, "a Result cannot be stored in a choice")
			}
			result = valueType(choice.id() + "<" + string(x.typeArg) + ">")
		}
		for i, field := range fields {
			if choice.typeParam != "" {
				field.typ = substituteType(field.typ, choice.typeParam, x.typeArg)
			}
			params = append(params, field.typ)
			if i < len(x.args) && field.typ == errorType && x.args[i].binding != nil && x.args[i].binding.errorFamily != "" && x.args[i].binding.errorFamily != "Error" {
				return "", errorAt(x.pos, CodeArgumentType, "convert concrete errors with error.wrap before storing them")
			}
		}
	} else if record := c.types.visible[x.text]; record != nil {
		if record.alias {
			return "", errorAt(x.pos, CodeArgumentType, "type alias %s is not a constructor", x.text)
		}
		if record.choice {
			return "", errorAt(x.pos, CodeArgumentType, "construct a variant of %s", x.text)
		}
		for i, arg := range x.args {
			field := i
			if len(x.argNames) != 0 {
				field = x.argFields[i]
			}
			if field < len(record.fields) && record.fields[field].typ == errorType && arg.binding != nil && arg.binding.errorFamily != "" && arg.binding.errorFamily != "Error" {
				return "", errorAt(arg.pos, CodeArgumentType, "convert %s explicitly with error.wrap before storing it as Error", arg.binding.errorFamily)
			}
		}
		x.record = record
		result = valueType(record.id())
		if len(x.argNames) != 0 {
			for _, index := range x.argFields {
				params = append(params, record.fields[index].typ)
			}
		} else {
			for _, field := range record.fields {
				params = append(params, field.typ)
			}
		}
	} else if w, m := c.resolveWord(x.text); w != nil {
		if m != nil {
			return "", withHint(withSpan(errorAt(x.pos, CodePrivateUse, "%q is private to module %q", w.name, m.name), x),
				fmt.Sprintf("remove the leading underscore in %s to export it", m.path))
		}
		x.word = w
		result = w.result
		for _, p := range w.params {
			params = append(params, p.typ)
		}
	} else {
		switch x.text {
		case "json.field":
			params = []valueType{jsonType, stringType}
			result = valueType("Option<Json>")
		case "json.at":
			params = []valueType{jsonType, "List<String>"}
			result = valueType("Option<Json>")
		case "json.text", "json.int", "json.bool", "json.list", "json.object":
			params = []valueType{jsonType, stringType}
			result = jsonFieldWords[x.text].result
		case "json.parse":
			params = []valueType{stringType}
			result = valueType("Result<Json, Error>")
		case "json.decode", "json.encode", "xml.decode":
			count := 1
			if x.text != "json.encode" {
				count = 2
			}
			if len(args) != count {
				return "", argumentCountError(x, count, count, len(args), false)
			}
			target := args[0]
			if count == 2 {
				label := "JSON"
				if x.text == "xml.decode" {
					label = "XML"
				}
				if args[0] != stringType {
					return "", errorAt(x.pos, CodeArgumentType, "%s requires %s text as its first argument", x.text, label)
				}
				target = args[1]
			}
			if x.text == "json.encode" && target == jsonType {
				params = args
				result = valueType("Result<String, Error>")
				break
			}
			schema, err := c.makeJSONSchema(target, map[valueType]bool{}, x.text != "json.encode")
			if err != nil {
				return "", withSpan(errorAt(x.pos, CodeArgumentType, "%s does not support type %s", x.text, target), x)
			}
			x.jsonSchema = schema
			params = args
			if x.text != "json.encode" {
				result = valueType("Result<" + string(target) + ", Error>")
			} else {
				result = valueType("Result<String, Error>")
			}
		case "map.length", "map.contains", "map.get", "map.remove", "map.put", "map.merge", "map.keys", "map.values":
			count := 1
			if x.text == "map.contains" || x.text == "map.remove" || x.text == "map.merge" {
				count = 2
			}
			if x.text == "map.put" || x.text == "map.get" {
				count = 3
			}
			if len(args) != count {
				return "", argumentCountError(x, count, count, len(args), false)
			}
			key, element, ok := mapTypes(args[0])
			if !ok {
				return "", errorAt(x.pos, CodeArgumentType, "%s requires a Map", x.text)
			}
			switch x.text {
			case "map.length":
				result = intType
			case "map.contains":
				if args[1] != key {
					return "", errorAt(x.pos, CodeArgumentType, "map.contains key requires %s", key)
				}
				result = boolType
			case "map.get":
				if args[1] != key {
					return "", errorAt(x.pos, CodeArgumentType, "map.get key requires %s", key)
				}
				if args[2] != element {
					return "", errorAt(x.pos, CodeArgumentType, "map.get requires a matching key and fallback")
				}
				result = element
			case "map.remove":
				if args[1] != key {
					return "", errorAt(x.pos, CodeArgumentType, "map.remove key requires %s", key)
				}
				result = args[0]
			case "map.put":
				if args[1] != key || args[2] != element {
					return "", errorAt(x.pos, CodeArgumentType, "map.put requires a matching key and value")
				}
				if element == errorType && x.args[2].binding != nil && x.args[2].binding.errorFamily != "" && x.args[2].binding.errorFamily != "Error" {
					return "", errorAt(x.pos, CodeArgumentType, "convert concrete errors with error.wrap before storing them")
				}
				result = args[0]
			case "map.merge":
				if args[1] != args[0] {
					return "", errorAt(x.pos, CodeArgumentType, "map.merge requires matching maps")
				}
				result = args[0]
			case "map.keys":
				result = valueType("List<" + string(key) + ">")
			case "map.values":
				result = valueType("List<" + string(element) + ">")
			}
			params = args
		case "set.new", "set.add", "set.remove", "set.contains", "set.length", "set.values":
			if x.text == "set.new" {
				if len(args) != 0 {
					return "", errorAt(x.pos, CodeArgumentCount, "set.new requires 0 arguments")
				}
				_, ok := setTypes(c.expected)
				if !ok {
					return "", errorAt(x.pos, CodeArgumentType, "set.new requires an expected Set type")
				}
				result = c.expected
				params = nil
				break
			}
			count := 1
			if x.text == "set.add" || x.text == "set.remove" || x.text == "set.contains" {
				count = 2
			}
			if len(args) != count {
				return "", argumentCountError(x, count, count, len(args), false)
			}
			elem, ok := setTypes(args[0])
			if !ok {
				return "", errorAt(x.pos, CodeArgumentType, "%s requires a Set", x.text)
			}
			if (x.text == "set.add" || x.text == "set.remove" || x.text == "set.contains") && args[1] != elem {
				return "", errorAt(x.pos, CodeArgumentType, "%s item requires %s", x.text, elem)
			}
			params = args
			switch x.text {
			case "set.add", "set.remove":
				result = args[0]
			case "set.contains":
				result = boolType
			case "set.length":
				result = intType
			case "set.values":
				result = valueType("List<" + string(elem) + ">")
			}
		case "date.new", "time.new":
			params = []valueType{intType, intType, intType}
			result = dateType
			if x.text == "time.new" {
				result = timeType
			}
		case "date.parse", "time.parse", "duration.parse":
			params = []valueType{stringType}
			result = "Result<Date, Error>"
			if x.text == "time.parse" {
				result = "Result<Time, Error>"
			}
			if x.text == "duration.parse" {
				result = "Result<Duration, Error>"
			}
		case "date.to-string", "time.to-string", "duration.to-string":
			params, result = []valueType{dateType}, stringType
			if x.text == "time.to-string" {
				params[0] = timeType
			}
			if x.text == "duration.to-string" {
				params[0] = durationType
			}
		case "date.add-days":
			params, result = []valueType{dateType, intType}, dateType
		case "date.today":
			params, result = []valueType{timezoneType}, dateType
		case "duration.new", "duration.from-milliseconds":
			params, result = []valueType{intType}, durationType
		case "duration.between":
			params, result = []valueType{instantType, instantType}, durationType
		case "duration.to-milliseconds":
			params, result = []valueType{durationType}, intType
		case "duration.sleep":
			params, result = []valueType{durationType}, valueTypeResultUnitError
		case "instant.now":
			params, result = nil, instantType
		case "instant.parse":
			params, result = []valueType{stringType}, "Result<Instant, Error>"
		case "timezone.load":
			params, result = []valueType{stringType}, "Result<TimeZone, Error>"
		case "timezone.system":
			params, result = nil, "Result<TimeZone, Error>"
		case "instant.to-string":
			params, result = []valueType{instantType}, stringType
		case "instant.add-duration":
			params, result = []valueType{instantType, durationType}, instantType
		case "timezone.name":
			params, result = []valueType{timezoneType}, stringType
		case "zoned.new":
			params, result = []valueType{dateType, timeType, timezoneType}, zonedType
		case "zoned.to-string":
			params, result = []valueType{zonedType}, stringType
		case "zoned.instant":
			params, result = []valueType{zonedType}, instantType
		case "zoned.in-zone":
			params, result = []valueType{zonedType, timezoneType}, zonedType
		case "zoned.add-days":
			params, result = []valueType{zonedType, intType}, zonedType
		case "zoned.add-duration":
			params, result = []valueType{zonedType, durationType}, zonedType
		case "array.new", "array.resize", "array.shape", "array.rank", "array.length":
			count := 1
			if x.text == "array.new" {
				count = 2
			}
			if x.text == "array.resize" {
				count = 3
			}
			if len(args) != count {
				return "", argumentCountError(x, count, count, len(args), false)
			}
			if x.text == "array.new" {
				if args[0] != "List<Int>" || isResult(args[1]) {
					return "", errorAt(x.pos, CodeArgumentType, "array.new requires dimensions and a value")
				}
				if args[1] == errorType && x.args[1].binding != nil && x.args[1].binding.errorFamily != "" && x.args[1].binding.errorFamily != "Error" {
					return "", errorAt(x.pos, CodeArgumentType, "convert concrete errors with error.wrap before storing them")
				}
				result = valueType("Result<Array<" + string(args[1]) + ">, Error>")
			} else {
				kind, inner, ok := collectionInner(args[0])
				if !ok || kind != "Array" {
					return "", errorAt(x.pos, CodeArgumentType, "%s requires an Array", x.text)
				}
				switch x.text {
				case "array.resize":
					if args[1] != "List<Int>" || args[2] != inner {
						return "", errorAt(x.pos, CodeArgumentType, "array.resize requires dimensions and matching fill")
					}
					if args[2] == errorType && x.args[2].binding != nil && x.args[2].binding.errorFamily != "" && x.args[2].binding.errorFamily != "Error" {
						return "", errorAt(x.pos, CodeArgumentType, "convert concrete errors with error.wrap before storing them")
					}
					result = valueType("Result<" + string(args[0]) + ", Error>")
				case "array.shape":
					result = "List<Int>"
				default:
					result = intType
				}
			}
			params = args
		case "array.select":
			if len(args) != 2 {
				return "", errorAt(x.pos, CodeArgumentCount, "array.select requires 2 arguments, found %d", len(args))
			}
			kind, inner, ok := collectionInner(args[0])
			if !ok || kind != "Array" {
				return "", errorAt(x.pos, CodeArgumentType, "array.select requires an Array")
			}
			predicate := functionType([]valueType{valueType("List<" + string(inner) + ">")}, boolType)
			params, result = []valueType{args[0], predicate}, args[0]
		case "list.new":
			kind, _, ok := collectionInner(c.expected)
			if !ok || kind != "List" {
				return "", errorAt(x.pos, CodeArgumentType, "list.new requires an expected List type")
			}
			result = c.expected
		case "list.append":
			if len(args) != 2 {
				return "", errorAt(x.pos, CodeArgumentCount, "list.append requires 2 arguments, found %d", len(args))
			}
			kind, inner, ok := collectionInner(args[0])
			if !ok || kind != "List" || args[1] != inner {
				return "", errorAt(x.pos, CodeArgumentType, "list.append requires a List and a matching element")
			}
			if args[1] == errorType && x.args[1].binding != nil && x.args[1].binding.errorFamily != "" && x.args[1].binding.errorFamily != "Error" {
				return "", errorAt(x.pos, CodeArgumentType, "convert concrete errors with error.wrap before storing them")
			}
			params, result = args, valueType("Result<"+string(args[0])+", Error>")
		case "list.length":
			if len(args) != 1 {
				return "", errorAt(x.pos, CodeArgumentCount, "list.length requires 1 argument, found %d", len(args))
			}
			kind, _, ok := collectionInner(args[0])
			if !ok || kind != "List" {
				return "", errorAt(x.pos, CodeArgumentType, "list.length requires a List")
			}
			params, result = args, intType
		case "list.is-empty":
			if len(args) != 1 {
				return "", errorAt(x.pos, CodeArgumentCount, "list.is-empty requires 1 argument, found %d", len(args))
			}
			kind, _, ok := collectionInner(args[0])
			if !ok || kind != "List" {
				return "", errorAt(x.pos, CodeArgumentType, "list.is-empty requires a List")
			}
			params, result = args, boolType
		case "list.concat":
			if len(args) != 1 {
				return "", withHint(errorAt(x.pos, CodeArgumentCount, "list.concat requires 1 argument, found %d", len(args)),
					"list.concat takes one list of lists, as in list.concat([a, b])")
			}
			kind, outer, ok := collectionInner(args[0])
			if !ok || kind != "List" {
				return "", withHint(errorAt(x.pos, CodeArgumentType, "list.concat requires a List of Lists"),
					"list.concat takes one list of lists, as in list.concat([a, b])")
			}
			innerKind, element, ok := collectionInner(outer)
			if !ok || innerKind != "List" {
				return "", withHint(errorAt(x.pos, CodeArgumentType, "list.concat requires a List of Lists"),
					"list.concat takes one list of lists, as in list.concat([a, b])")
			}
			params, result = args, valueType("Result<List<"+string(element)+">, Error>")
		case "list.append-all":
			if len(args) != 2 {
				return "", errorAt(x.pos, CodeArgumentCount, "list.append-all requires 2 arguments, found %d", len(args))
			}
			kind, inner, ok := collectionInner(args[0])
			kind2, inner2, ok2 := collectionInner(args[1])
			if !ok || kind != "List" || !ok2 || kind2 != "List" || inner != inner2 {
				return "", errorAt(x.pos, CodeArgumentType, "list.append-all requires two Lists with the same element type")
			}
			if inner == errorType && x.args[1].binding != nil && x.args[1].binding.errorFamily != "" && x.args[1].binding.errorFamily != "Error" {
				return "", errorAt(x.pos, CodeArgumentType, "convert concrete errors with error.wrap before storing them")
			}
			params, result = args, valueType("Result<"+string(args[0])+", Error>")
		case "list.reverse":
			if len(args) != 1 {
				return "", errorAt(x.pos, CodeArgumentCount, "list.reverse requires 1 argument, found %d", len(args))
			}
			kind, _, ok := collectionInner(args[0])
			if !ok || kind != "List" {
				return "", errorAt(x.pos, CodeArgumentType, "list.reverse requires a List")
			}
			params, result = args, args[0]
		case "list.remove-at":
			if len(args) != 2 {
				return "", errorAt(x.pos, CodeArgumentCount, "list.remove-at requires 2 arguments, found %d", len(args))
			}
			kind, _, ok := collectionInner(args[0])
			if !ok || kind != "List" || args[1] != intType {
				return "", errorAt(x.pos, CodeArgumentType, "list.remove-at requires a List and an Int index")
			}
			params, result = args, valueType("Result<"+string(args[0])+", Error>")
		case "list.unique":
			if len(args) != 1 {
				return "", errorAt(x.pos, CodeArgumentCount, "list.unique requires 1 argument, found %d", len(args))
			}
			kind, inner, ok := collectionInner(args[0])
			if !ok || kind != "List" || (inner != intType && inner != stringType) {
				return "", valueError(x.pos, x.args[0], CodeArgumentType, fmt.Sprintf("list.unique requires a List<Int> or List<String>, found %s", args[0]), "test other element types with list.any and a predicate, or use a set", x.args[0])
			}
			params, result = args, args[0]
		case "list.map", "list.filter", "list.fold", "list.find", "list.any", "list.all":
			count := 2
			if x.text == "list.fold" {
				count = 3
			}
			if len(args) != count {
				return "", errorAt(x.pos, CodeArgumentCount, "%s requires %d arguments, found %d", x.text, count, len(args))
			}
			kind, inner, ok := collectionInner(args[0])
			if !ok || kind != "List" {
				return "", errorAt(x.pos, CodeArgumentType, "%s requires a List", x.text)
			}
			switch x.text {
			case "list.map":
				// The transform's result U is unknown before checking, so it
				// gets no contextual function type; only its parameter is fixed.
				callbackArgs, callbackResult, callable := functionTypeParts(args[1])
				if !callable || len(callbackArgs) != 1 || callbackArgs[0] != inner {
					return "", valueError(x.pos, x.args[1], CodeArgumentType, fmt.Sprintf("argument 2 of list.map requires a transform from %s, found %s", inner, args[1]), "", x.args[1])
				}
				if isResult(callbackResult) {
					return "", errorAt(x.pos, CodeUnhandledResult, "a Result cannot be returned from a callback")
				}
				params, result = args, valueType("List<"+string(callbackResult)+">")
			case "list.filter", "list.find", "list.any", "list.all":
				predicate := functionType([]valueType{inner}, boolType)
				params = []valueType{args[0], predicate}
				switch x.text {
				case "list.filter":
					result = args[0]
				case "list.find":
					result = valueType("Option<" + string(inner) + ">")
				default:
					result = boolType
				}
			default:
				if isResult(args[1]) {
					return "", errorAt(x.pos, CodeUnhandledResult, "a Result cannot be returned from a callback")
				}
				params = []valueType{args[0], args[1], functionType([]valueType{args[1], inner}, args[1])}
				result = args[1]
			}
		case "list.map-indexed":
			if len(args) != 2 {
				return "", errorAt(x.pos, CodeArgumentCount, "list.map-indexed requires 2 arguments, found %d", len(args))
			}
			kind, inner, ok := collectionInner(args[0])
			if !ok || kind != "List" {
				return "", errorAt(x.pos, CodeArgumentType, "list.map-indexed requires a List")
			}
			callbackArgs, callbackResult, callable := functionTypeParts(args[1])
			if !callable || len(callbackArgs) != 2 || callbackArgs[0] != intType || callbackArgs[1] != inner {
				return "", valueError(x.pos, x.args[1], CodeArgumentType, fmt.Sprintf("argument 2 of list.map-indexed requires a transform from (Int, %s), found %s", inner, args[1]), "", x.args[1])
			}
			if isResult(callbackResult) {
				return "", errorAt(x.pos, CodeUnhandledResult, "a Result cannot be returned from a callback")
			}
			params, result = args, valueType("List<"+string(callbackResult)+">")
		case "list.zip-with":
			if len(args) != 3 {
				return "", errorAt(x.pos, CodeArgumentCount, "list.zip-with requires 3 arguments, found %d", len(args))
			}
			kindA, innerA, okA := collectionInner(args[0])
			kindB, innerB, okB := collectionInner(args[1])
			if !okA || kindA != "List" || !okB || kindB != "List" {
				return "", errorAt(x.pos, CodeArgumentType, "list.zip-with requires two Lists and a combiner")
			}
			callbackArgs, callbackResult, callable := functionTypeParts(args[2])
			if !callable || len(callbackArgs) != 2 || callbackArgs[0] != innerA || callbackArgs[1] != innerB {
				return "", valueError(x.pos, x.args[2], CodeArgumentType, fmt.Sprintf("argument 3 of list.zip-with requires a combiner from (%s, %s), found %s", innerA, innerB, args[2]), "", x.args[2])
			}
			if isResult(callbackResult) {
				return "", errorAt(x.pos, CodeUnhandledResult, "a Result cannot be returned from a callback")
			}
			params, result = args, valueType("List<"+string(callbackResult)+">")
		case "list.try-map":
			if len(args) != 2 {
				return "", errorAt(x.pos, CodeArgumentCount, "list.try-map requires 2 arguments, found %d", len(args))
			}
			kind, inner, ok := collectionInner(args[0])
			if !ok || kind != "List" {
				return "", errorAt(x.pos, CodeArgumentType, "list.try-map requires a List")
			}
			callbackArgs, callbackResult, callable := functionTypeParts(args[1])
			if !callable || len(callbackArgs) != 1 || callbackArgs[0] != inner {
				return "", valueError(x.pos, x.args[1], CodeArgumentType, fmt.Sprintf("argument 2 of list.try-map requires a transform from %s, found %s", inner, args[1]), "", x.args[1])
			}
			mapped, family, isRes := resultParts(callbackResult)
			if !isRes || family != "Error" {
				return "", errorAt(x.pos, CodeArgumentType, "list.try-map requires a transform returning Result<U, Error>, found %s", callbackResult)
			}
			params, result = args, valueType("Result<List<"+string(mapped)+">, Error>")
		case "list.contains":
			if len(args) != 2 {
				return "", errorAt(x.pos, CodeArgumentCount, "list.contains requires 2 arguments, found %d", len(args))
			}
			kind, inner, ok := collectionInner(args[0])
			if !ok || kind != "List" || (inner != intType && inner != stringType) {
				return "", valueError(x.pos, x.args[0], CodeArgumentType, fmt.Sprintf("list.contains requires a List<Int> or List<String>, found %s", args[0]), "test other element types with list.any and a predicate", x.args[0])
			}
			params, result = []valueType{args[0], inner}, boolType
		case "list.insert":
			if len(args) != 3 {
				return "", errorAt(x.pos, CodeArgumentCount, "list.insert requires 3 arguments, found %d", len(args))
			}
			kind, inner, ok := collectionInner(args[0])
			if !ok || kind != "List" || args[1] != intType || args[2] != inner {
				return "", errorAt(x.pos, CodeArgumentType, "list.insert requires a List, an Int index, and a matching element")
			}
			if args[2] == errorType && x.args[2].binding != nil && x.args[2].binding.errorFamily != "" && x.args[2].binding.errorFamily != "Error" {
				return "", errorAt(x.pos, CodeArgumentType, "convert concrete errors with error.wrap before storing them")
			}
			params, result = args, valueType("Result<"+string(args[0])+", Error>")
		case "list.first", "list.last":
			if len(args) != 1 {
				return "", errorAt(x.pos, CodeArgumentCount, "%s requires 1 argument, found %d", x.text, len(args))
			}
			kind, inner, ok := collectionInner(args[0])
			if !ok || kind != "List" {
				return "", errorAt(x.pos, CodeArgumentType, "%s requires a List", x.text)
			}
			// plain reads of the ends; both stay checked collection
			// operations, so the plain call unwraps to the element and
			// try/catch select Result<element, Error>.
			params, result = args, valueType("Result<"+string(inner)+", Error>")
		case "list.slice":
			if len(args) != 2 && len(args) != 3 {
				return "", errorAt(x.pos, CodeArgumentCount, "list.slice requires 2 or 3 arguments, found %d", len(args))
			}
			kind, _, ok := collectionInner(args[0])
			if !ok || kind != "List" {
				return "", errorAt(x.pos, CodeArgumentType, "list.slice requires a List")
			}
			if args[1] != intType || (len(args) == 3 && args[2] != intType) {
				return "", errorAt(x.pos, CodeArgumentType, "list.slice bounds must have type Int")
			}
			params, result = args, args[0]
		case "list.sort":
			if len(args) != 1 {
				return "", errorAt(x.pos, CodeArgumentCount, "list.sort requires 1 argument, found %d", len(args))
			}
			kind, inner, ok := collectionInner(args[0])
			if !ok || kind != "List" || (inner != intType && inner != stringType) {
				return "", valueError(x.pos, x.args[0], CodeArgumentType, fmt.Sprintf("list.sort requires a List<Int> or List<String>, found %s", args[0]), "sort Int or String values, or rank other values with list.sort-by and a key", x.args[0])
			}
			params, result = args, args[0]
		case "list.sort-by":
			if len(args) != 2 {
				return "", errorAt(x.pos, CodeArgumentCount, "list.sort-by requires 2 arguments, found %d", len(args))
			}
			kind, inner, ok := collectionInner(args[0])
			if !ok || kind != "List" {
				return "", errorAt(x.pos, CodeArgumentType, "%s requires a List", x.text)
			}
			// The key's result is open between Int and String before checking,
			// so it gets no contextual function type; only its parameter is fixed.
			callbackArgs, callbackResult, callable := functionTypeParts(args[1])
			if !callable || len(callbackArgs) != 1 || callbackArgs[0] != inner {
				return "", valueError(x.pos, x.args[1], CodeArgumentType, fmt.Sprintf("list.sort-by requires a key function, found %s", args[1]), "", x.args[1])
			}
			if isResult(callbackResult) {
				return "", errorAt(x.pos, CodeUnhandledResult, "a Result cannot be returned from a callback")
			}
			if callbackResult != intType && callbackResult != stringType {
				return "", errorAt(x.pos, CodeArgumentType, "list.sort-by key must return Int or String, found %s", callbackResult)
			}
			params, result = args, args[0]
		case "list.sort-with":
			if len(args) != 2 {
				return "", errorAt(x.pos, CodeArgumentCount, "list.sort-with requires 2 arguments, found %d", len(args))
			}
			kind, inner, ok := collectionInner(args[0])
			if !ok || kind != "List" {
				return "", errorAt(x.pos, CodeArgumentType, "list.sort-with requires a List")
			}
			callbackArgs, callbackResult, callable := functionTypeParts(args[1])
			if !callable || len(callbackArgs) != 2 || callbackArgs[0] != inner || callbackArgs[1] != inner {
				return "", valueError(x.pos, x.args[1], CodeArgumentType, fmt.Sprintf("list.sort-with requires a comparator from (%s, %s), found %s", inner, inner, args[1]), "", x.args[1])
			}
			if isResult(callbackResult) {
				return "", errorAt(x.pos, CodeUnhandledResult, "a Result cannot be returned from a callback")
			}
			if callbackResult != intType {
				return "", errorAt(x.pos, CodeArgumentType, "list.sort-with comparator must return Int, found %s", callbackResult)
			}
			params, result = args, args[0]
		case "fail":
			// fail(code, message) is return err(error.new(code, message)):
			// it leaves the enclosing word, so it cannot stand in a defer
			// or a collect, exactly as return cannot (#521).
			if c.inDefer > 0 {
				return "", withHint(errorAt(x.pos, CodeDeferLocation, "fail is not allowed inside a defer"),
					"let the deferred call finish normally")
			}
			if c.inDefault != "" {
				return "", errorAt(x.pos, CodeTryInput, "%s default cannot propagate a Result", c.inDefault)
			}
			if c.inCollect > 0 {
				return "", withHint(errorAt(x.pos, CodeExpectedExpression, "fail cannot leave a word from inside collect"),
					"handle the failure with a value here, or move the fail out of the collect block")
			}
			if c.inOneLineIf > 0 {
				return "", withHint(errorAt(x.pos, CodeIfLocation, "fail cannot leave a word from a one-line if value"),
					"write the block form to leave the word, or handle the failure with a value here")
			}
			params = []valueType{stringType, stringType}
			result = neverType
		case "ok":
			inner, ok := resultInner(c.wordResult)
			if !ok {
				return "", errorAt(x.pos, CodeWordResult, "ok requires a Result-returning word")
			}
			params = []valueType{inner}
			result = c.wordResult
			// ok() is success without a value, for Result<Unit, Error> only.
			if len(x.args) == 0 {
				if inner != unitType {
					name := ""
					if c.word != nil {
						name = c.word.name
					}
					return "", withHint(errorAt(x.pos, CodeArgumentCount, "ok() has no value; word %q returns %s", name, c.wordResult),
						fmt.Sprintf("pass the success value, as in ok(value) with a value of type %s", inner))
				}
				params = nil
			}
			if inner == errorType && len(x.args) == 1 && x.args[0].binding != nil && x.args[0].binding.errorFamily != "" && x.args[0].binding.errorFamily != "Error" {
				return "", errorAt(x.pos, CodeArgumentType, "convert %s explicitly with error.wrap before returning it as Error", x.args[0].binding.errorFamily)
			}
		case "err":
			if !isResult(c.wordResult) {
				return "", errorAt(x.pos, CodeWordResult, "err requires a Result-returning word")
			}
			params = []valueType{errorType}
			result = c.wordResult
			if len(x.args) == 1 && len(args) == 1 && args[0] == errorType {
				family := "Error"
				if x.args[0].binding != nil && x.args[0].binding.errorFamily != "" {
					family = x.args[0].binding.errorFamily
				}
				if family != resultFamily(result) {
					return "", errorAt(x.pos, CodeWordResult, "err carries %s; declared error type is %s", family, resultFamily(result))
				}
			}
		case "error.new":
			params = []valueType{stringType, stringType, errorDetailsType}
			result = errorType
		case "error.wrap":
			params = []valueType{stringType, stringType, errorType, errorDetailsType}
			result = errorType
		case "error.cause":
			params = []valueType{errorType}
			result = valueType("Option<Error>")
		case "error.code", "error.message", "error.operation", "error.file":
			params = []valueType{errorType}
			result = stringType
		case "error.line", "error.column":
			params = []valueType{errorType}
			result = intType
		case "error.detail":
			params = []valueType{errorType, stringType}
			result = stringType
		case "print":
			if len(args) != 1 {
				return "", withSpan(errorAt(x.pos, CodeArgumentCount, "print requires 1 argument, found %d", len(args)), x)
			}
			if path, bad, ok := c.printable(args[0], ""); !ok {
				var span *expression
				if len(x.args) > 0 {
					span = x.args[0]
				}
				hint := printHint(args[0])
				if open, _, ok := functionTypeParts(args[0]); ok && span != nil && span.kind == "name" {
					hint = "to print what it gives, call it: " + strings.TrimPrefix(callHint(span.text, len(open)), "call ")
				}
				if path != "" {
					hint = fmt.Sprintf("field %q has type %s; convert it to text with value.show first", path, bad)
				}
				return "", valueError(x.pos, span, CodePrintType, fmt.Sprintf("print does not support type %s", args[0]), hint, x.args...)
			}
			params = args
			result = unitType
		case "value.show":
			if len(args) != 1 {
				return "", argumentCountError(x, 1, 1, len(args), false)
			}
			if args[0] == neverType {
				return "", errorAt(x.pos, CodeArgumentType, "value.show does not support type %s", args[0])
			}
			if isResult(args[0]) {
				return "", valueError(x.pos, x.args[0], CodeArgumentType, fmt.Sprintf("value.show does not support Result type %s", args[0]), "handle the Result with try or catch first", x.args[0])
			}
			params = args
			result = stringType
		case "int.to-string":
			params = []valueType{intType}
			result = stringType
		case "int.mod-floor":
			params = []valueType{intType, intType}
			result = intType
		case "int.and", "int.or", "int.xor", "int.shift-left", "int.shift-right":
			params = []valueType{intType, intType}
			result = intType
		case "int.popcount", "int.count-trailing-zeros":
			params = []valueType{intType}
			result = intType
		case "text.reverse":
			params = []valueType{stringType}
			result = stringType
		case "text.to-int":
			params = []valueType{stringType}
			result = intParseResultType
		case "text.length", "text.line-count", "text.word-count":
			params = []valueType{stringType}
			result = intType
		case "text.lines":
			params, result = []valueType{stringType}, "List<String>"
		case "text.upper", "text.lower", "text.trim":
			params = []valueType{stringType}
			result = stringType
		case "text.contains":
			params = []valueType{stringType, stringType}
			result = boolType
		case "text.index-of":
			params = []valueType{stringType, stringType}
			result = intType
		case "text.code-at":
			params = []valueType{stringType, intType}
			result = intType
		case "text.slice":
			if len(args) != 2 && len(args) != 3 {
				return "", errorAt(x.pos, CodeArgumentCount, "text.slice requires 2 or 3 arguments, found %d", len(args))
			}
			params = []valueType{stringType, intType, intType}[:len(args)]
			result = stringType
		case "text.replace":
			params = []valueType{stringType, stringType, stringType}
			result = stringType
		case "text.replace-once":
			params = []valueType{stringType, stringType, stringType}
			result = stringResultType
		case "text.between":
			params = []valueType{stringType, stringType, stringType}
			result = valueType("Option<String>")
		case "text.split":
			params = []valueType{stringType, stringType}
			result = "List<String>"
		case "text.join":
			params = []valueType{"List<String>", stringType}
			result = stringType
		case "text.to-code-points":
			params = []valueType{stringType}
			result = "List<Int>"
		case "text.from-code-points":
			params = []valueType{"List<Int>"}
			result = stringType
		case "text.starts-with", "text.ends-with":
			params = []valueType{stringType, stringType}
			result = boolType
		case "text.repeat":
			params = []valueType{stringType, intType}
			result = stringType
		case "text.pad-left", "text.pad-right":
			params = []valueType{stringType, intType, stringType}
			result = stringType
		case "text.wrap":
			params = []valueType{stringType, intType}
			result = "List<String>"
		case "text.insert":
			params = []valueType{stringType, intType, stringType}
			result = stringType
		case "text.remove":
			params = []valueType{stringType, intType, intType}
			result = stringType
		case "text.sentences":
			params = []valueType{stringType}
			result = "List<String>"
		case "bytes.empty":
			result = bytesType
		case "bytes.from-list":
			params = []valueType{"List<Int>"}
			result = bytesResultType
		case "bytes.to-list":
			params = []valueType{bytesType}
			result = "List<Int>"
		case "bytes.length":
			params = []valueType{bytesType}
			result = intType
		case "bytes.at":
			params = []valueType{bytesType, intType}
			result = intResultType
		case "bytes.slice":
			params = []valueType{bytesType, intType, intType}
			result = bytesType
		case "bytes.concat":
			params = []valueType{"List<Bytes>"}
			result = bytesResultType
		case "bytes.from-utf8":
			params = []valueType{stringType}
			result = bytesType
		case "bytes.to-utf8":
			params = []valueType{bytesType}
			result = bytesStringResultType
		case "bytes.to-utf8-lossy":
			params = []valueType{bytesType}
			result = stringType
		case "encoding.base64-encode", "encoding.base64url-encode", "encoding.hex-encode":
			params = []valueType{bytesType}
			result = stringType
		case "encoding.base64-decode", "encoding.base64url-decode", "encoding.hex-decode":
			params = []valueType{stringType}
			result = bytesResultType
		case "encoding.url-encode", "encoding.form-encode":
			params = []valueType{stringType}
			result = stringType
		case "encoding.url-decode", "encoding.form-decode":
			params = []valueType{stringType}
			result = stringResultType
		case "hash.sha256":
			params = []valueType{bytesType}
			result = bytesType
		case "hash.hmac-sha256":
			params = []valueType{bytesType, bytesType}
			result = bytesType
		case "random.secure-bytes":
			params = []valueType{intType}
			result = bytesResultType
		case "random.secure-int":
			params = []valueType{intType, intType}
			result = intResultType
		case "random.uuid":
			params, result = nil, stringResultType
		case "buffer.new":
			result = bufferType
		case "buffer.add-line":
			params = []valueType{bufferType, stringType}
			result = bufferType
		case "buffer.line-count":
			params = []valueType{bufferType}
			result = intType
		case "buffer.line":
			params = []valueType{bufferType, intType}
			result = stringBufferResultType
		case "buffer.set-line":
			params = []valueType{bufferType, intType, stringType}
			result = bufferBufferResultType
		case "buffer.to-text":
			params = []valueType{bufferType}
			result = stringBufferResultType
		case "buffer.append":
			params = []valueType{bufferType, stringType}
			result = bufferType
		case "buffer.append-bytes":
			params = []valueType{bufferType, bytesType}
			result = bufferType
		case "buffer.clear":
			params = []valueType{bufferType}
			result = bufferType
		case "buffer.byte-length":
			params = []valueType{bufferType}
			result = intType
		case "buffer.to-bytes":
			params = []valueType{bufferType}
			result = bytesType
		case "buffer.to-text-lossy":
			params = []valueType{bufferType}
			result = stringType
		case "file.read":
			params = []valueType{stringType}
			result = stringFileResultType
		case "file.read-bytes":
			params = []valueType{stringType, intType}
			result = bytesResultType
		case "file.read-lossy":
			params = []valueType{stringType}
			result = stringFileResultType
		case "file.read-line":
			params = []valueType{fileType}
			result = terminalReadKeyResultType
		case "file.read-chunk":
			params = []valueType{fileType, intType}
			result = optionBytesFileResultType
		case "file.open":
			params = []valueType{stringType}
			result = fileResultType
		case "file.open-bytes":
			params = []valueType{stringType}
			result = fileResultType
		case "file.close":
			params = []valueType{fileType}
			result = unitType
		case "file.write":
			params = []valueType{stringType, stringType, boolType}
			result = unitFileResultType
		case "file.write-bytes":
			params = []valueType{bytesType, stringType, boolType}
			result = unitFileResultType
		case "file.list":
			params = []valueType{stringType}
			result = stringListFileResultType
		case "file.exists":
			params = []valueType{stringType}
			result = boolFileResultType
		case "file.size", "file.free-space":
			params = []valueType{stringType}
			result = intFileResultType
		case "file.modified":
			params = []valueType{stringType}
			result = instantFileResultType
		case "file.join":
			params = []valueType{stringType, stringType}
			result = stringType
		case "file.base", "file.extension", "file.directory-of":
			params = []valueType{stringType}
			result = stringType
		case "file.delete", "file.delete-tree":
			params = []valueType{stringType}
			result = unitFileResultType
		case "file.make-folder":
			params = []valueType{stringType, boolType}
			result = unitFileResultType
		case "file.make-temp-folder":
			params = []valueType{stringType}
			result = stringFileResultType
		case "file.move":
			params = []valueType{stringType, stringType, boolType}
			result = unitFileResultType
		case "file.sync":
			params = []valueType{stringType}
			result = unitFileResultType
		case "file.set-mode":
			params = []valueType{stringType, intType}
			result = unitFileResultType
		case "file.write-private":
			params = []valueType{stringType, stringType}
			result = unitFileResultType
		case "file.make-folder-private":
			params = []valueType{stringType, boolType}
			result = unitFileResultType
		case "file.lock":
			params = []valueType{stringType, boolType, boolType}
			result = lockFileResultType
		case "file.unlock":
			params = []valueType{lockType}
			result = unitType
		case "console.exit":
			params = []valueType{intType}
			result = neverType
		case "console.fail":
			params = []valueType{stringType}
			result = neverType
		case "console.err":
			params = []valueType{stringType}
			result = unitType
		case "console.write", "console.err-write":
			params = []valueType{stringType}
			result = unitType
		case "terminal.stdin-is-tty", "terminal.stdout-is-tty", "terminal.stderr-is-tty":
			result = boolType
		case "terminal.enter-raw":
			result = valueTypeResultUnitError
		case "terminal.leave-raw":
			result = unitType
		case "terminal.read-key":
			params = []valueType{intType}
			result = terminalReadKeyResultType
		case "terminal.size":
			result = terminalSizeResultType
		case "net.fetch":
			params = []valueType{stringType, stringType, netHeadersType, bytesType, intType}
			result = netResponseResultType
		case "net.status":
			params = []valueType{netResponseType}
			result = intType
		case "net.status-text", "net.url":
			params = []valueType{netResponseType}
			result = stringType
		case "net.headers":
			params = []valueType{netResponseType}
			result = netHeadersType
		case "net.response-stream":
			params = []valueType{netResponseType}
			result = netStreamType
		case "net.close-response":
			params = []valueType{netResponseType}
			result = unitType
		case "net.read-line":
			params = []valueType{netStreamType, intType, intType}
			result = terminalReadKeyResultType
		case "net.read-chunk":
			params = []valueType{netStreamType, intType, intType}
			result = optionBytesFileResultType
		case "net.used":
			params = []valueType{netStreamType}
			result = boolType
		case "net.close":
			params = []valueType{netStreamType}
			result = unitType
		case "console.arg":
			params = []valueType{intType}
			result = stringResultType
		case "console.read-all":
			result = stringResultType
		case "console.args-count":
			result = intType
		case "console.args":
			result = listOfStrings
		case "console.options", "console.usage":
			found, err := c.checkOptions(x, args)
			if err != nil {
				return "", err
			}
			params, result = args, found
		case "env.get":
			params = []valueType{stringType}
			result = valueType("Option<String>")
		case "env.load":
			params = []valueType{stringType}
			result = valueTypeResultUnitError
		case "env.all":
			result = valueType("Map<String, String>")
		case "proc.open-url":
			params = []valueType{stringType}
			result = valueTypeResultUnitError
		case "proc.run":
			params = []valueType{valueType("List<String>"), stringType, intType, stringType, intType, boolType, boolType, valueType("Map<String, String>")}
			result = valueType("Result<Json, Error>")
		case "net.listen":
			params = []valueType{stringType, intType}
			result = netListenerResultType
		case "net.port":
			params = []valueType{netListenerType}
			result = intType
		case "net.accept":
			params = []valueType{netListenerType, intType}
			result = netRequestOptionResultType
		case "net.method":
			params = []valueType{netRequestType}
			result = stringType
		case "net.request-url":
			params = []valueType{netRequestType}
			result = stringType
		case "net.request-headers":
			params = []valueType{netRequestType}
			result = netHeadersType
		case "net.request-stream":
			params = []valueType{netRequestType}
			result = netStreamType
		case "net.respond":
			params = []valueType{netRequestType, intType, stringType, netHeadersType, bytesType}
			result = valueTypeResultUnitError
		case "net.respond-stream":
			params = []valueType{netRequestType, intType, stringType, netHeadersType}
			result = netWriterResultType
		case "net.write-chunk":
			params = []valueType{netResponseWriterType, bytesType}
			result = valueTypeResultUnitError
		case "net.finish-response":
			params = []valueType{netResponseWriterType}
			result = valueTypeResultUnitError
		case "net.close-request":
			params = []valueType{netRequestType}
			result = unitType
		case "net.close-listener":
			params = []valueType{netListenerType}
			result = unitType
		case "proc.spawn":
			params = []valueType{valueType("List<String>"), stringType, boolType, valueType("Map<String, String>"), stringType}
			result = procResultType
		case "proc.write-line":
			params = []valueType{procType, stringType}
			result = valueTypeResultUnitError
		case "proc.write-bytes":
			params = []valueType{procType, bytesType}
			result = valueTypeResultUnitError
		case "proc.close-stdin", "proc.kill":
			params = []valueType{procType}
			result = unitType
		case "proc.read-line":
			params = []valueType{procType, intType, intType}
			result = terminalReadKeyResultType
		case "proc.wait":
			params = []valueType{procType, intType}
			result = intResultType
		case "proc.ended":
			params = []valueType{procType}
			result = valueType("Option<Int>")
		case "check.equal", "check.not-equal":
			if len(args) < 2 || len(args) > 3 {
				return "", withSpan(errorAt(x.pos, CodeArgumentCount, "%s requires 2 to 3 arguments, found %d", x.text, len(args)), x)
			}
			if err := c.checkComparable(x.pos, x.args[0], x.text, args[0], map[valueType]bool{}); err != nil {
				return "", err
			}
			params = []valueType{args[0], args[0], stringType}
			result = unitType
		case "check.true", "check.false":
			params = []valueType{boolType, stringType}
			result = unitType
		case "check.fail":
			params = []valueType{stringType}
			result = unitType
		case "check.clock":
			// Only a test may set the time, so no program can hold a word that does.
			if len(args) == 1 && !strings.HasSuffix(x.pos.file, ".test.zhex") {
				return "", withHint(withSpan(errorAt(x.pos, CodeCheckClock, "check.clock stands only in a *.test.zhex file"), x),
					"set the clock in a word test-...() of a *.test.zhex file and run it with zhex test")
			}
			params = []valueType{instantType}
			result = unitType
		case "check.files":
			if len(args) == 0 && !strings.HasSuffix(x.pos.file, ".test.zhex") {
				return "", withHint(withSpan(errorAt(x.pos, CodeCheckFiles, "check.files stands only in a *.test.zhex file"), x),
					"enable in-memory files in a word test-...() of a *.test.zhex file and run it with zhex test")
			}
			params = []valueType{}
			result = unitType
		case "check.fail-next-write":
			if len(args) <= 1 && !strings.HasSuffix(x.pos.file, ".test.zhex") {
				return "", withHint(withSpan(errorAt(x.pos, CodeCheckFiles, "check.fail-next-write stands only in a *.test.zhex file"), x),
					"inject write failures in a word test-...() of a *.test.zhex file and run it with zhex test")
			}
			params = []valueType{stringType}
			result = unitType
		case "read-line":
			params = []valueType{stringType}
			result = stringResultType
		case "range":
			return "", withHint(errorAt(x.pos, CodeRangeContext, "%s is only available in a for loop", x.text),
				"use range in a for loop or a comprehension: for n in range(0, 3) or [n for n in range(0, 3)]")
		case "file.stream", "console.lines":
			return "", errorAt(x.pos, CodeRangeContext, "%s is only available in a for loop", x.text)
		default:
			return "", withSpan(withHint(errorAt(x.pos, CodeUnknownWord, "unknown word %q", x.text), c.unknownWordHint(x.text, env.has)), x)
		}
	}
	minimum := len(params)
	if d := builtinTrailingDefaults[x.text]; len(d.values) > 0 {
		minimum -= len(d.values)
	}
	if x.word != nil {
		for minimum > 0 && x.word.params[minimum-1].defaultExpr != nil {
			minimum--
		}
	}
	if x.record != nil && !x.record.choice && len(x.argNames) == 0 {
		for minimum > 0 && x.record.fields[minimum-1].defaultExpr != nil {
			minimum--
		}
	}
	if len(args) < minimum || len(args) > len(params) {
		return "", argumentCountError(x, minimum, len(params), len(args), false)
	}
	if isCheckedCollectionOperation(x.text) && !x.checkedCollection {
		result, _ = resultInner(result)
	}
	for i, typ := range args {
		if typ != params[i] {
			var span *expression
			var operands []*expression
			if i < len(x.args) {
				span = x.args[i]
				operands = x.args[i : i+1]
			}
			// ok around a call that itself returns a Result names the call
			// and the missing try, not a plain type mismatch (#490).
			if x.text == "ok" && i == 0 && callsFallible(span) && isResult(typ) && !isResult(params[i]) {
				return "", okOfFallibleCall(x, span)
			}
			msg := fmt.Sprintf("%s of %s requires type %s, found %s", argumentLabel(x, i), x.text, params[i], typ)
			return "", valueError(x.pos, span, CodeArgumentType, msg, argumentHint(x.text, params[i], typ), operands...)
		}
	}
	if x.word != nil {
		for i, arg := range x.args {
			if args[i] == errorType && arg.binding != nil && arg.binding.errorFamily != "" && arg.binding.errorFamily != "Error" {
				return "", errorAt(x.pos, CodeArgumentType, "convert %s explicitly with error.wrap before passing it to a user word", arg.binding.errorFamily)
			}
		}
	}
	x.typ = result
	if len(args) > 0 {
		x.inputType = args[0]
	}
	if x.word == nil && x.record == nil {
		resolveBuiltinExpr(x)
	} else if x.word != nil {
		fast := x.word.host == nil && x.binding == nil && x.left == nil && !x.partial && len(x.sourceArgs) == 0 && len(x.args) == len(x.word.params)
		if fast {
			for _, arg := range x.args {
				if arg.kind == "hole" || arg.kind == "default" || arg.kind == "flow-value" {
					fast = false
					break
				}
			}
		}
		x.callFast = fast
	}
	return result, nil
}

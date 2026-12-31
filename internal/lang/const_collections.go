package lang

import (
	"fmt"
	"slices"

	"zhex/internal/zhexrt"
)

// A constant can hold a list or a map (#545). Lists and maps can be changed,
// so every use of the constant gives a copy of its own and the constant stays
// as it is written. Where the code only reads, a use is marked shared and no
// copy is made. A change of the constant itself would be lost with its copy,
// so it is refused.

// constTypeError refuses a type that no constant can have.
func constTypeError(pos position, subject string, typ valueType) error {
	return errorAt(pos, CodeConstType, "%s cannot have type %s; a constant holds Int, Bool, String, Bytes, words, and lists, maps, records or choices of those", subject, typ)
}

func (c *checker) evalConstList(x *expression, expected valueType, depth int) (value, valueType, error) {
	if len(x.args) > maxCollectionElements {
		return value{}, "", errorAt(x.pos, CodeCollectionLimit, "list exceeds %d elements", maxCollectionElements)
	}
	kind, element, contextual := collectionInner(expected)
	if !contextual || kind != "List" {
		element = ""
	}
	if len(x.args) == 0 && element == "" {
		return value{}, "", withSpan(withHint(errorAt(x.pos, CodeArgumentType, "empty list requires an expected List type"),
			"declare the constant's type, as in const names: List<String> = []"), x)
	}
	items := make([]value, len(x.args))
	for i, arg := range x.args {
		v, typ, err := c.evalConstExpr(arg, element, depth+1)
		if err != nil {
			return value{}, "", err
		}
		if element == "" {
			element = typ
		} else if typ != element {
			return value{}, "", errorAt(arg.pos, CodeArgumentType, "list element has type %s; expected %s", typ, element)
		}
		items[i] = v
	}
	x.typ = valueType("List<" + string(element) + ">")
	return listVal(&listValue{items: items}), x.typ, nil
}

func (c *checker) evalConstMap(x *expression, expected valueType, depth int) (value, valueType, error) {
	keyType, element, contextual := mapTypes(expected)
	if !contextual {
		keyType, element = "", ""
	}
	if len(x.args) == 0 && !contextual {
		return value{}, "", withSpan(withHint(errorAt(x.pos, CodeArgumentType, "empty map requires an expected Map type"),
			"declare the constant's type, as in const ages: Map<String, Int> = {}"), x)
	}
	m := &mapValue{index: make(map[mapKey]int)}
	seen := map[string]bool{}
	for i := 0; i < len(x.args); i += 2 {
		key, item := x.args[i], x.args[i+1]
		if key.kind != "int" && key.kind != "string" && key.kind != "bool" {
			return value{}, "", errorAt(key.pos, CodeArgumentType, "map literal keys must be constants")
		}
		k, typ, err := c.evalConstExpr(key, keyType, depth+1)
		if err != nil {
			return value{}, "", err
		}
		if keyType == "" {
			keyType = typ
		} else if keyType != typ {
			return value{}, "", errorAt(key.pos, CodeArgumentType, "map keys must have one type")
		}
		identity := fmt.Sprintf("%s:%s", zhexrt.Str(key.number), key.text)
		if seen[identity] {
			return value{}, "", errorAt(key.pos, CodeDuplicateName, "duplicate map key")
		}
		seen[identity] = true
		v, typ, err := c.evalConstExpr(item, element, depth+1)
		if err != nil {
			return value{}, "", err
		}
		if element == "" {
			element = typ
		} else if element != typ {
			return value{}, "", errorAt(item.pos, CodeArgumentType, "map values must have one type")
		}
		m.keyType = keyType
		m.put(k, v)
	}
	m.keyType = keyType
	x.typ = valueType("Map<" + string(keyType) + ", " + string(element) + ">")
	return mapVal(m), x.typ, nil
}

// constHeld calls visit for each value that v holds.
func constHeld(v value, visit func(value)) {
	switch {
	case v.asFunction() != nil:
		for _, held := range v.asFunction().values {
			visit(held)
		}
	case v.asRecord() != nil:
		for _, field := range v.asRecord().fields {
			visit(field)
		}
	case v.asChoice() != nil:
		for _, field := range v.asChoice().fields {
			visit(field)
		}
	case v.asList() != nil:
		for _, item := range v.asList().items {
			visit(item)
		}
	case v.asMap() != nil:
		for _, row := range v.asMap().rows() {
			visit(row.value)
		}
	}
}

// constHas reports whether v is, or holds, a value that found accepts.
func constHas(v value, found func(value) bool) bool {
	if found(v) {
		return true
	}
	has := false
	constHeld(v, func(held value) { has = has || constHas(held, found) })
	return has
}

func isCollectionValue(v value) bool { return v.asList() != nil || v.asMap() != nil }

func isFunctionValue(v value) bool { return v.asFunction() != nil }

// ownCopy is a value that shares no list or map with the constant v.
func ownCopy(v value) value {
	copied := func(values []value) []value {
		out := make([]value, len(values))
		for i, held := range values {
			out[i] = ownCopy(held)
		}
		return out
	}
	switch obj := v.obj.(type) {
	case *partialValue:
		held := *obj
		held.values = copied(held.values)
		return functionVal(&held)
	case *recordValue:
		return recordVal(&recordValue{name: obj.name, fields: copied(obj.fields)})
	case *choiceValue:
		return choiceVal(&choiceValue{name: obj.name, variant: obj.variant, fields: copied(obj.fields)})
	case *listValue:
		return listVal(&listValue{items: copied(obj.items)})
	case *mapValue:
		m := &mapValue{keyType: obj.keyType, index: make(map[mapKey]int)}
		for _, row := range obj.rows() {
			m.put(obj.keyValue(row.key), ownCopy(row.value))
		}
		return mapVal(m)
	}
	return v
}

// constUse is the value a use of a constant gives.
func constUse(x *expression) value {
	v := x.constDecl.val
	for _, index := range x.fields {
		v = v.asRecord().fields[index]
	}
	if x.constDecl.copies && !x.shared {
		return ownCopy(v)
	}
	return v
}

// changesFirst names the words that change their first argument.
var changesFirst = map[string]bool{
	"list.append": true, "list.append-all": true, "list.insert": true, "list.remove-at": true,
	"map.put": true, "map.remove": true, "map.merge": true,
}

// readOnlyArgs lists which argument positions a built-in only reads without
// mutating or returning them to the caller, so a non-nested constant passed
// there needs no copy. Escaping positions — such as map.get's fallback (arg 2)
// and list.fold's initial accumulator (arg 1) — are excluded so mutating the
// returned value cannot corrupt the constant.
var readOnlyArgs = map[string][]int{
	"list.length": {0}, "list.is-empty": {0}, "list.contains": {0}, "list.first": {0}, "list.last": {0},
	"list.reverse": {0}, "list.unique": {0}, "list.slice": {0}, "list.sort": {0}, "list.sort-by": {0}, "list.sort-with": {0},
	"list.map": {0}, "list.map-indexed": {0}, "list.try-map": {0}, "list.filter": {0}, "list.fold": {0},
	"list.find": {0}, "list.any": {0}, "list.all": {0}, "list.zip-with": {0, 1},
	"list.append-all": {1}, "map.merge": {1},
	"map.get": {0}, "map.contains": {0}, "map.keys": {0}, "map.values": {0}, "map.length": {0},
	"text.join": {0},
}

// readsConstant marks a use of a constant that needs no copy: a list or map
// that is only read, whose elements hold nothing that can be changed.
func readsConstant(x *expression) {
	if x == nil || x.kind != "name" || x.constDecl == nil || !x.constDecl.copies || constHas(x.constDecl.val, isFunctionValue) {
		return
	}
	v := x.constDecl.val
	for _, index := range x.fields {
		v = v.asRecord().fields[index]
	}
	if !isCollectionValue(v) {
		return
	}
	nested := false
	constHeld(v, func(held value) { nested = nested || constHas(held, isCollectionValue) })
	x.shared = !nested
}

// constantBehind is the use of a constant whose list or map a place names:
// the constant itself, a field of it, or an element.
func constantBehind(x *expression) *expression {
	for x != nil {
		switch x.kind {
		case "name":
			if x.constDecl != nil {
				return x
			}
			return nil
		case "index", "field":
			x = x.left
		default:
			return nil
		}
	}
	return nil
}

// constantCall refuses a built-in that changes a constant, and marks the
// constants a built-in only reads.
func constantCall(x *expression) error {
	if x.word != nil || x.binding != nil || x.left != nil || len(x.args) == 0 {
		return nil
	}
	if changesFirst[x.text] {
		if err := constantChange(x.args[0]); err != nil {
			return err
		}
	}
	for _, i := range readOnlyArgs[x.text] {
		if i < len(x.args) {
			readsConstant(x.args[i])
		}
	}
	return nil
}

func constantChange(place *expression) error {
	used := constantBehind(place)
	if used == nil {
		return nil
	}
	return withSpan(withHint(errorAt(used.pos, CodeImmutableName, "cannot change constant %q", used.constDecl.name),
		fmt.Sprintf("make a copy first, as in let mine = %s, and change that", used.text)), used)
}

// constantFlow does for the first step of a flow what constantCall does for a
// call: the flow's value is the step's first argument.
func constantFlow(s *statement, step *expression) error {
	if step.word != nil || step.binding != nil || len(step.args) == 0 || step.args[0].kind != "flow-value" {
		return nil
	}
	if changesFirst[step.text] {
		return constantChange(s.expr)
	}
	if s.with == "" && slices.Contains(readOnlyArgs[step.text], 0) {
		readsConstant(s.expr)
	}
	return nil
}

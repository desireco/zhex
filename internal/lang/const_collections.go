package lang

import (
	"fmt"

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
	return value{list: &listValue{items: items}}, x.typ, nil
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
	return value{mapping: m}, x.typ, nil
}

// constHeld calls visit for each value that v holds.
func constHeld(v value, visit func(value)) {
	switch {
	case v.function != nil:
		for _, held := range v.function.values {
			visit(held)
		}
	case v.record != nil:
		for _, field := range v.record.fields {
			visit(field)
		}
	case v.choice != nil:
		for _, field := range v.choice.fields {
			visit(field)
		}
	case v.list != nil:
		for _, item := range v.list.items {
			visit(item)
		}
	case v.mapping != nil:
		for _, row := range v.mapping.rows() {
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

func isCollectionValue(v value) bool { return v.list != nil || v.mapping != nil }

func isFunctionValue(v value) bool { return v.function != nil }

// ownCopy is a value that shares no list or map with the constant v.
func ownCopy(v value) value {
	copied := func(values []value) []value {
		out := make([]value, len(values))
		for i, held := range values {
			out[i] = ownCopy(held)
		}
		return out
	}
	switch {
	case v.function != nil:
		held := *v.function
		held.values = copied(held.values)
		v.function = &held
	case v.record != nil:
		v.record = &recordValue{name: v.record.name, fields: copied(v.record.fields)}
	case v.choice != nil:
		v.choice = &choiceValue{name: v.choice.name, variant: v.choice.variant, fields: copied(v.choice.fields)}
	case v.list != nil:
		v.list = &listValue{items: copied(v.list.items)}
	case v.mapping != nil:
		m := &mapValue{keyType: v.mapping.keyType, index: make(map[mapKey]int)}
		for _, row := range v.mapping.rows() {
			m.put(v.mapping.keyValue(row.key), ownCopy(row.value))
		}
		v.mapping = m
	}
	return v
}

// constUse is the value a use of a constant gives.
func constUse(x *expression) value {
	v := x.constDecl.val
	for _, index := range x.fields {
		v = v.record.fields[index]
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

// onlyReads names the words that keep and give away none of the lists and
// maps they receive. Their elements may come back, so readsConstant asks for
// elements that nothing can change.
var onlyReads = map[string]bool{
	"list.length": true, "list.is-empty": true, "list.contains": true, "list.first": true, "list.last": true,
	"list.reverse": true, "list.unique": true, "list.slice": true, "list.sort": true, "list.sort-by": true, "list.sort-with": true,
	"list.map": true, "list.map-indexed": true, "list.try-map": true, "list.filter": true, "list.fold": true,
	"list.find": true, "list.any": true, "list.all": true, "list.zip-with": true,
	"list.append-all": true, "map.merge": true,
	"map.get": true, "map.contains": true, "map.keys": true, "map.values": true, "map.length": true,
	"text.join": true,
}

// readsConstant marks a use of a constant that needs no copy: a list or map
// that is only read, whose elements hold nothing that can be changed.
func readsConstant(x *expression) {
	if x == nil || x.kind != "name" || x.constDecl == nil || !x.constDecl.copies || constHas(x.constDecl.val, isFunctionValue) {
		return
	}
	v := x.constDecl.val
	for _, index := range x.fields {
		v = v.record.fields[index]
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
	if onlyReads[x.text] {
		for _, arg := range x.args {
			readsConstant(arg)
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
	if onlyReads[step.text] && s.with == "" {
		readsConstant(s.expr)
	}
	return nil
}

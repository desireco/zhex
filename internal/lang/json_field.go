package lang

import "zhex/internal/zhexrt"

// jsonFieldWords are json.text and its siblings (#397): what each wants of
// the member, as its failure says it, and its Result type. The rules and
// messages are zhexrt's, shared with the native target.
var jsonFieldWords = map[string]struct {
	want   string
	result valueType
}{
	"json.text":   {zhexrt.JsonWantText, "Result<String, Error>"},
	"json.int":    {zhexrt.JsonWantInt, "Result<Int, Error>"},
	"json.bool":   {zhexrt.JsonWantBool, "Result<Bool, Error>"},
	"json.list":   {zhexrt.JsonWantList, "Result<List<Json>, Error>"},
	"json.object": {zhexrt.JsonWantObject, "Result<Json, Error>"},
}

// jsonFieldValue is the named member of a Json object value; a Json choice's
// variant is zhexrt's Kind.
func jsonFieldValue(v value, name string) (value, bool) {
	if v.asChoice().variant != 5 {
		return value{}, false
	}
	m := v.asChoice().fields[0].asMap()
	i, ok := m.index[mapKey{text: name}]
	if !ok {
		return value{}, false
	}
	return m.entries[i].value, true
}

func jsonFieldOption(v value, name string) value {
	member, ok := jsonFieldValue(v, name)
	if !ok {
		return choiceVal(&choiceValue{name: "Option.None", variant: 0})
	}
	return choiceVal(&choiceValue{name: "Option.Some", variant: 1, fields: []value{member}})
}

func jsonNoneOption() value {
	return choiceVal(&choiceValue{name: "Option.None", variant: 0})
}

func jsonSomeOption(item value) value {
	return choiceVal(&choiceValue{name: "Option.Some", variant: 1, fields: []value{item}})
}

// jsonAtValue is json.at over the interpreter's Json choice values.
func jsonAtValue(v value, path *listValue) value {
	cur := v
	for _, item := range path.items {
		switch cur.asChoice().variant {
		case 5:
			m := cur.asChoice().fields[0].asMap()
			i, ok := m.index[mapKey{text: item.text}]
			if !ok {
				return jsonNoneOption()
			}
			cur = m.entries[i].value
		case 4:
			idx, ok := zhexrt.JsonPathIndex(item.text)
			if !ok {
				return jsonNoneOption()
			}
			items := cur.asChoice().fields[0].asList().items
			n := int64(len(items))
			if idx < 0 {
				idx += n
			}
			if idx < 0 || idx >= n {
				return jsonNoneOption()
			}
			cur = items[idx]
		default:
			return jsonNoneOption()
		}
	}
	return jsonSomeOption(cur)
}

// readJSONMember is the member as the wanted type, when it is one.
func readJSONMember(op string, member value) (value, bool) {
	payload := member.asChoice().fields
	switch kind := member.asChoice().variant; {
	case op == "json.text" && kind == 2, op == "json.bool" && kind == 1:
		return payload[0], true
	case op == "json.int" && kind == 3:
		n, ok := zhexrt.JsonIntLiteral(payload[0].text)
		return value{number: n}, ok
	case op == "json.list" && kind == 4:
		return listVal(&listValue{items: append([]value(nil), payload[0].asList().items...)}), true
	case op == "json.object" && kind == 5:
		return member, true
	}
	return value{}, false
}

func readJSONField(pos position, op string, v value, name string) value {
	kind := -1
	if member, ok := jsonFieldValue(v, name); ok {
		if read, ok := readJSONMember(op, member); ok {
			return resultVal(&inputResult{value: read})
		}
		kind = member.asChoice().variant
	}
	reason, message := zhexrt.JsonFieldProblem(name, v.asChoice().variant, kind, jsonFieldWords[op].want)
	return failedCollection(pos, CodeJSONField, op, message, map[string]string{"field": name, "reason": reason})
}

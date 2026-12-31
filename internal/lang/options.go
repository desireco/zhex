package lang

import (
	"fmt"
	"slices"

	"zhex/internal/zhexrt"
)

// console.options and console.usage: command-line options from a record
// (#548). The checker describes the record's fields; zhexrt reads the
// arguments and writes the help for both targets.

const listOfStrings = valueType("List<String>")

// checkOptions types the two calls and keeps the fields' descriptions.
func (c *checker) checkOptions(x *expression, args []valueType) (valueType, error) {
	if len(args) != 2 {
		return "", argumentCountError(x, 2, 2, len(args), false)
	}
	first := stringType
	if x.text == "console.options" {
		first = listOfStrings
	}
	if args[0] != first {
		return "", errorAt(x.args[0].pos, CodeArgumentType, "%s requires type %s as its first argument, found %s", x.text, first, args[0])
	}
	record := c.types.all[string(args[1])]
	if record == nil || record.choice || record.builtin {
		return "", withHint(errorAt(x.args[1].pos, CodeArgumentType, "%s requires a record as its second argument, found %s", x.text, args[1]), "declare the options as a type, as in type Options = record, and pass Options()")
	}
	fields := make([]zhexrt.OptionField, len(record.fields))
	for i, field := range record.fields {
		kind, many := field.typ, field.typ == listOfStrings
		if many {
			kind = stringType
		} else if base, inner, ok := typeApplication(field.typ); ok && base == "Option" && len(inner) == 1 && inner[0] != boolType {
			kind = inner[0]
		}
		if kind != stringType && kind != intType && kind != boolType {
			return "", withHint(errorAt(x.args[1].pos, CodeArgumentType, "field %q of %s has type %s, which cannot be a command-line option", field.name, args[1], field.typ), "use String, Int, Bool, Option<String>, Option<Int> or List<String>")
		}
		fields[i] = zhexrt.OptionField{Name: field.name, Kind: string(kind), Many: many, Doc: field.doc}
	}
	x.optionFields = fields
	if x.text == "console.usage" {
		return stringType, nil
	}
	return valueType("Result<" + string(optionsPair(args[1])) + ", Error>"), nil
}

// optionsPair is the type console.options gives inside its Result.
func optionsPair(record valueType) valueType {
	return inlineRecordType([]parameter{{name: "options", typ: record}, {name: "rest", typ: listOfStrings}})
}

func textList(texts []string) value {
	items := make([]value, len(texts))
	for i, text := range texts {
		items[i] = value{text: text}
	}
	return listVal(&listValue{items: items})
}

func listTexts(list *listValue) []string {
	texts := make([]string, len(list.items))
	for i, item := range list.items {
		texts[i] = item.text
	}
	return texts
}

func readOptions(x *expression, args []string, defaults value) value {
	given, err := zhexrt.ParseOptions(rtPos(x.pos), args, x.optionFields)
	if err != nil {
		return resultVal(&inputResult{err: fromRT(err)})
	}
	record := &recordValue{name: defaults.asRecord().name, fields: slices.Clone(defaults.asRecord().fields)}
	for i, field := range x.optionFields {
		texts, old := given.Values[i], record.fields[i]
		if field.Many && texts == nil {
			texts = listTexts(old.asList())
		}
		switch {
		case field.Many:
			record.fields[i] = textList(texts)
		case texts == nil:
		case old.asChoice() != nil:
			record.fields[i] = choiceVal(&choiceValue{name: "Option.Some", variant: 1, fields: []value{optionValue(field.Kind, texts)}})
		default:
			record.fields[i] = optionValue(field.Kind, texts)
		}
	}
	pair := &recordValue{name: string(optionsPair(x.args[1].typ)), fields: []value{recordVal(record), textList(given.Rest)}}
	return resultVal(&inputResult{value: recordVal(pair)})
}

func optionValue(kind string, texts []string) value {
	switch kind {
	case "Int":
		return value{number: zhexrt.OptionInt(texts, i128{})}
	case "Bool":
		return value{boolean: zhexrt.OptionBool(texts, false)}
	}
	return value{text: texts[0]}
}

func optionsUsage(x *expression, name string, defaults value) value {
	shown := make([]string, len(x.optionFields))
	for i, field := range x.optionFields {
		v := defaults.asRecord().fields[i]
		if v.asChoice() != nil {
			if v.asChoice().name != "Option.Some" {
				continue
			}
			v = v.asChoice().fields[0]
		}
		switch {
		case field.Many:
			shown[i] = zhexrt.OptionDefault(&zhexrt.List[string]{Items: listTexts(v.asList())})
		case field.Kind == "Int":
			shown[i] = zhexrt.OptionDefault(v.number)
		case field.Kind == "Bool":
			shown[i] = zhexrt.OptionDefault(v.boolean)
		default:
			shown[i] = zhexrt.OptionDefault(v.text)
		}
	}
	return value{text: zhexrt.OptionsUsage(name, x.optionFields, shown)}
}

// optionsCall writes console.options or console.usage for a native program.
func (e *nativeEmitter) optionsCall(x *expression, pos string, args []string) string {
	record := e.byID[string(x.args[1].typ)]
	names := e.recordFieldNames(record)
	fields := "[]zhexrt.OptionField{"
	for _, f := range x.optionFields {
		fields += fmt.Sprintf("{Name: %q, Kind: %q, Many: %t, Doc: %q}, ", f.Name, f.Kind, f.Many, f.Doc)
	}
	fields += "}"
	typ := e.goType(record.pos, x.args[1].typ)
	if x.text == "console.usage" {
		shown := ""
		for _, name := range names {
			shown += "zhexrt.OptionDefault(r." + name + "), "
		}
		return fmt.Sprintf("func(name string, r %s) string { return zhexrt.OptionsUsage(name, %s, []string{%s}) }(%s, %s)", typ, fields, shown, args[0], args[1])
	}
	pair := optionsPair(x.args[1].typ)
	fill := ""
	for i, field := range record.fields {
		read := map[valueType]string{stringType: "OptionText", intType: "OptionInt", boolType: "OptionBool", listOfStrings: "OptionTexts", "Option<String>": "OptionMaybeText", "Option<Int>": "OptionMaybeInt"}[field.typ]
		fill += fmt.Sprintf("r.%s = zhexrt.%s(given[%d], r.%s); ", names[i], read, i, names[i])
	}
	pairNames := e.inlineRecordFieldNames(pair)
	pairType := e.goType(record.pos, pair)
	return fmt.Sprintf("zhexrt.ReadOptions(%s, %s, %s, %s, func(r %s, given [][]string, rest *zhexrt.List[string]) %s { %sreturn &%s{%s: r, %s: rest} })",
		pos, args[0], args[1], fields, typ, pairType, fill, e.inlineStructName(pair), pairNames[0], pairNames[1])
}

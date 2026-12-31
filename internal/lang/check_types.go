package lang

import (
	"fmt"
	"slices"
	"strings"
)

// namedTypeRegistry separates the declarations visible in the current file
// from the full graph needed to check imported field types and cycles.
var builtinOption = &recordType{name: "Option", choice: true, typeParam: "T", variants: []choiceVariant{{name: "None"}, {name: "Some", fields: []parameter{{name: "value", typ: "T"}}}}}

// builtinJSON is the host-owned tree type for heterogeneous JSON documents;
// recursion is host-only, so it is never visited for user cycles.
var builtinJSON = &recordType{name: "Json", choice: true, builtin: true, variants: []choiceVariant{
	{name: "Null"},
	{name: "Bool", fields: []parameter{{name: "value", typ: "Bool"}}},
	{name: "Text", fields: []parameter{{name: "value", typ: "String"}}},
	{name: "Number", fields: []parameter{{name: "literal", typ: "String"}}},
	{name: "List", fields: []parameter{{name: "values", typ: "List<Json>"}}},
	{name: "Object", fields: []parameter{{name: "fields", typ: "Map<String, Json>"}}},
}}

type namedTypeRegistry struct {
	visible map[string]*recordType
	all     map[string]*recordType
}

func collectRecords(modules map[string]*module) map[string]*recordType {
	all := make(map[string]*recordType)
	for _, module := range modules {
		for _, record := range module.recordOrder {
			all[record.id()] = record
		}
	}
	return all
}

func (c *checker) importedRecords(uses []string) map[string]*recordType {
	records := make(map[string]*recordType)
	for _, name := range uses {
		if module := c.usedModule(name); module != nil {
			for _, record := range module.recordOrder {
				if !strings.HasPrefix(record.name, "_") {
					records[name+"."+record.name] = record
					records[record.id()] = record
				}
			}
		}
	}
	return records
}

func (c *checker) privateRecord(name string) (*recordType, *module) {
	prefix, local, ok := strings.Cut(name, ".")
	if !ok || !strings.HasPrefix(local, "_") || !c.used(prefix) {
		return nil, nil
	}
	module := c.usedModule(prefix)
	if module != nil {
		for _, record := range module.recordOrder {
			if record.name == local {
				return record, module
			}
		}
	}
	return nil, nil
}

func (c *checker) typeError(pos position, typ valueType) error {
	var findPrivate func(valueType) (*recordType, *module)
	findPrivate = func(t valueType) (*recordType, *module) {
		if fields, ok := inlineRecordFields(t); ok {
			for _, field := range fields {
				if record, module := findPrivate(field.typ); record != nil {
					return record, module
				}
			}
			return nil, nil
		}
		base, args, ok := typeApplication(t)
		if ok {
			if record, module := c.privateRecord(base); record != nil {
				return record, module
			}
			for _, arg := range args {
				if record, module := findPrivate(arg); record != nil {
					return record, module
				}
			}
			return nil, nil
		}
		return c.privateRecord(string(t))
	}
	if c.typeHasResultInInline(typ, map[*recordType]bool{}) {
		return errorAt(pos, CodeUnhandledResult, "a Result cannot be stored in an inline record")
	}
	if record, module := findPrivate(typ); record != nil {
		return withHint(errorAt(pos, CodePrivateUse, "%q is private to module %q", record.name, module.name), fmt.Sprintf("remove the leading underscore in %s to export it", module.path))
	}
	if base, args, ok := typeApplication(typ); ok && base == "Set" {
		if len(args) == 1 {
			return errorAt(pos, CodeUnknownType, "Set elements must be Int, String, or Bool, found %s", typ)
		}
		return errorAt(pos, CodeUnknownType, "a Set takes exactly one element type, found %s", typ)
	}
	err := errorAt(pos, CodeUnknownType, "unknown type %q", typ)
	for _, name := range findDottedNames(string(typ)) {
		if hint := c.stdUseHint(name, nil); hint != "" {
			return withHint(err, hint)
		}
	}
	return err
}

func isDottedIdentByte(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || b == '_' || b == '-'
}

// findDottedNames finds every non-overlapping [A-Za-z0-9_-]+\.[A-Za-z0-9_-]+
// span inside a written type.
func findDottedNames(s string) []string {
	var out []string
	i := 0
	for i < len(s) {
		if !isDottedIdentByte(s[i]) {
			i++
			continue
		}
		start := i
		for i < len(s) && isDottedIdentByte(s[i]) {
			i++
		}
		if i < len(s) && s[i] == '.' && i+1 < len(s) && isDottedIdentByte(s[i+1]) {
			i++
			for i < len(s) && isDottedIdentByte(s[i]) {
				i++
			}
			out = append(out, s[start:i])
		}
	}
	return out
}

// builtinScalarTypes are the built-in types that take no type argument and
// resolve to themselves.
var builtinScalarTypes = []valueType{
	intType, boolType, stringType, bytesType, unitType, errorType,
	bufferType, fileType, lockType, procType,
	netResponseType, netStreamType, netListenerType, netRequestType, netResponseWriterType,
	dateType, timeType, durationType, instantType, timezoneType, zonedType,
}

func (c *checker) normalizeType(typ valueType) (valueType, bool) {
	return c.normalizeTypeSeen(typ, map[*recordType]bool{})
}

// Inferred signatures can contain canonical public types from their callers;
// source-written names still resolve only in their declaring module's view.
func (c *checker) normalizeInferredType(typ valueType) (valueType, bool) {
	copy := *c
	visible := make(map[string]*recordType, len(c.types.visible)+len(c.types.all))
	for name, record := range c.types.visible {
		visible[name] = record
	}
	for name, record := range c.types.all {
		visible[name] = record
	}
	copy.types.visible = visible
	return copy.normalizeType(typ)
}

func (c *checker) normalizeTypeSeen(typ valueType, seen map[*recordType]bool) (valueType, bool) {
	if params, result, ok := functionTypeParts(typ); ok {
		for i, param := range params {
			var valid bool
			params[i], valid = c.normalizeTypeSeen(param, seen)
			if !valid || containsResultType(params[i]) {
				return "", false
			}
		}
		result, ok = c.normalizeTypeSeen(result, seen)
		if !ok {
			return "", false
		}
		return functionType(params, result), true
	}
	if fields, ok := inlineRecordFields(typ); ok {
		for i := range fields {
			normalized, valid := c.normalizeTypeSeen(fields[i].typ, seen)
			if !valid || containsResultType(normalized) {
				return "", false
			}
			fields[i].typ = normalized
		}
		return inlineRecordType(fields), true
	}
	if base, args, ok := typeApplication(typ); ok && base == "Map" {
		if len(args) != 2 {
			return "", false
		}
		key, kok := c.normalizeTypeSeen(args[0], seen)
		val, vok := c.normalizeTypeSeen(args[1], seen)
		if !kok || !vok || (key != stringType && key != intType && key != boolType) || containsResultType(val) {
			return "", false
		}
		return valueType("Map<" + string(key) + ", " + string(val) + ">"), true
	}
	if base, args, ok := typeApplication(typ); ok && base == "Set" {
		if len(args) != 1 {
			return "", false
		}
		elem, eok := c.normalizeTypeSeen(args[0], seen)
		if !eok || (elem != stringType && elem != intType && elem != boolType) {
			return "", false
		}
		return valueType("Set<" + string(elem) + ">"), true
	}
	if base, args, ok := typeApplication(typ); ok && base != "Result" && base != "List" && base != "Array" {
		if record := c.types.visible[base]; record != nil && record.typeParam != "" && len(args) == 1 {
			inner, ok := c.normalizeTypeSeen(args[0], seen)
			if !ok || isResult(inner) {
				return "", false
			}
			return valueType(record.id() + "<" + string(inner) + ">"), true
		}
		return "", false
	}
	if kind, inner, ok := collectionInner(typ); ok {
		normalized, found := c.normalizeTypeSeen(inner, seen)
		if !found || isResult(normalized) {
			return "", false
		}
		return valueType(kind + "<" + string(normalized) + ">"), true
	}
	if inner, ok := resultInner(typ); ok {
		switch resultFamily(typ) {
		case "Error":
		default:
			return "", false
		}
		normalized, found := c.normalizeTypeSeen(inner, seen)
		if !found || containsResultType(normalized) {
			return "", false
		}
		return valueType("Result<" + string(normalized) + ", " + resultFamily(typ) + ">"), true
	}
	if slices.Contains(builtinScalarTypes, typ) {
		return typ, true
	}
	if record := c.types.visible[string(typ)]; record != nil && record.typeParam == "" {
		if record.alias {
			if record.aliasResolved {
				return record.aliasTarget, true
			}
			if seen[record] || len(seen) >= 256 {
				return "", false
			}
			seen[record] = true
			target, ok := c.normalizeTypeSeen(record.aliasTarget, seen)
			delete(seen, record)
			if !ok {
				return "", false
			}
			record.aliasTarget, record.aliasResolved = target, true
			return target, true
		}
		return valueType(record.id()), true
	}
	return "", false
}
func (c *checker) validType(typ valueType) bool { _, ok := c.normalizeType(typ); return ok }

func privateInferredType(typ valueType, records map[string]*recordType) bool {
	if fields, ok := inlineRecordFields(typ); ok {
		for _, field := range fields {
			if privateInferredType(field.typ, records) {
				return true
			}
		}
		return false
	}
	base, args, applied := typeApplication(typ)
	name := string(typ)
	if applied {
		name = base
	}
	if record := records[name]; record != nil && strings.HasPrefix(record.name, "_") {
		return true
	}
	for _, arg := range args {
		if privateInferredType(arg, records) {
			return true
		}
	}
	return false
}

func privateTypeInModule(typ valueType, module string) bool {
	if fields, ok := inlineRecordFields(typ); ok {
		for _, field := range fields {
			if privateTypeInModule(field.typ, module) {
				return true
			}
		}
		return false
	}
	if base, args, ok := typeApplication(typ); ok {
		if module != "" && strings.HasPrefix(base, module+"._") {
			return true
		}
		for _, arg := range args {
			if privateTypeInModule(arg, module) {
				return true
			}
		}
		return false
	}
	return module != "" && strings.HasPrefix(string(typ), module+"._")
}
func privateTypeLeak(pos position, typ valueType) error {
	return withHint(errorAt(pos, CodePrivateUse, "public declaration exposes private type %s", typ), "make this declaration private or use a public type")
}

func (c *checker) registerRecords(records []*recordType) error {
	if c.types.visible == nil {
		c.types.visible = make(map[string]*recordType)
	}
	if c.types.all == nil {
		c.types.all = make(map[string]*recordType)
	}
	c.types.visible["Option"] = builtinOption
	c.types.all["Option"] = builtinOption
	c.types.visible["Json"] = builtinJSON
	c.types.all["Json"] = builtinJSON
	for _, builtin := range []*recordType{builtinOption, builtinJSON} {
		if c.used(builtin.name) {
			if module := c.usedModule(builtin.name); module != nil {
				for _, variant := range builtin.variants {
					if module.words[variant.name] != nil {
						return errorAt(module.words[variant.name].pos, CodeDuplicateName, "imported word conflicts with %s.%s", builtin.name, variant.name)
					}
					if module.consts[variant.name] != nil {
						return errorAt(module.consts[variant.name].pos, CodeDuplicateName, "imported constant conflicts with %s.%s", builtin.name, variant.name)
					}
					for _, record := range module.recordOrder {
						if record.name == variant.name {
							return errorAt(record.pos, CodeDuplicateName, "imported type conflicts with %s.%s", builtin.name, variant.name)
						}
					}
				}
			}
		}
	}
	for _, record := range records {
		if record.name == "Map" || record.name == "Set" || record.name == "Option" || record.name == "List" || record.name == "Array" || record.name == "Result" || record.name == "Error" || record.name == "Bytes" || strings.Contains(record.name, ".") || c.types.visible[record.name] != nil || c.words[record.name] != nil || c.consts[record.name] != nil || c.validType(valueType(record.name)) || HostWord(record.name) {
			return errorAt(record.pos, CodeDuplicateName, "type %q is invalid or already defined", record.name)
		}
		c.types.visible[record.name], c.types.visible[record.sourceName()], c.types.visible[record.id()], c.types.all[record.id()] = record, record, record, record
	}
	if err := c.validateAliases(records); err != nil {
		return err
	}
	for _, record := range records {
		if record.alias {
			if record.module != "" && !strings.HasPrefix(record.name, "_") && c.rawPrivateType(record.aliasSource, record.origin()) {
				return privateTypeLeak(record.pos, record.aliasSource)
			}
			if _, ok := c.normalizeType(valueType(record.id())); !ok {
				if c.typeHasResultInInline(record.aliasSource, map[*recordType]bool{}) {
					return errorAt(record.pos, CodeUnhandledResult, "a Result cannot be stored in an inline record")
				}
				return errorAt(record.pos, CodeUnknownType, "alias %q has an unknown or recursive target", record.name)
			}
		}
	}
	for _, record := range records {
		if record.typeParam != "" && (record.typeParam == "_" || strings.Contains(record.typeParam, ".") || record.typeParam == record.name || c.types.visible[record.typeParam] != nil || c.validType(valueType(record.typeParam)) || record.typeParam == "Map" || record.typeParam == "Set" || record.typeParam == "List" || record.typeParam == "Array" || record.typeParam == "Result" || record.typeParam == "Error" || record.typeParam == "Bytes") {
			return errorAt(record.pos, CodeDuplicateName, "invalid type parameter %q", record.typeParam)
		}
		variants := make(map[string]bool)
		for i := range record.variants {
			variant := &record.variants[i]
			if strings.Contains(variant.name, ".") || variants[variant.name] {
				return errorAt(variant.pos, CodeDuplicateName, "variant %q is invalid or already defined", variant.name)
			}
			variants[variant.name] = true
			if c.used(record.name) && !strings.HasPrefix(variant.name, "_") {
				if module := c.usedModule(record.name); module != nil {
					if module.words[variant.name] != nil {
						return errorAt(variant.pos, CodeDuplicateName, "variant %q conflicts with an imported word", variant.name)
					}
					if module.consts[variant.name] != nil {
						return errorAt(variant.pos, CodeDuplicateName, "variant %q conflicts with an imported constant", variant.name)
					}
					for _, imported := range module.recordOrder {
						if imported.name == variant.name {
							return errorAt(variant.pos, CodeDuplicateName, "variant %q conflicts with an imported type", variant.name)
						}
					}
				}
			}
			if c.words[record.name+"."+variant.name] != nil || HostWord(record.name+"."+variant.name) {
				return errorAt(variant.pos, CodeDuplicateName, "variant %q conflicts with a word", variant.name)
			}
			names := make(map[string]bool)
			for j := range variant.fields {
				field := &variant.fields[j]
				if strings.Contains(field.name, ".") || names[field.name] {
					return errorAt(field.pos, CodeDuplicateName, "payload %q is invalid or already defined", field.name)
				}
				names[field.name] = true
				if record.module != "" && !strings.HasPrefix(record.name, "_") && c.rawPrivateType(field.typ, record.origin()) {
					return privateTypeLeak(field.pos, field.typ)
				}
				typ, ok := c.normalizeTemplate(field.typ, record.typeParam)
				if !ok || isResult(typ) {
					return c.typeError(field.pos, field.typ)
				}
				field.typ = typ
				if record.module != "" && !strings.HasPrefix(record.name, "_") && privateTypeInModule(typ, record.origin()) {
					return privateTypeLeak(field.pos, typ)
				}
			}
		}
		fields := make(map[string]bool)
		for i := range record.fields {
			field := &record.fields[i]
			if strings.Contains(field.name, ".") || fields[field.name] {
				return errorAt(field.pos, CodeDuplicateName, "field %q is invalid or already defined", field.name)
			}
			fields[field.name] = true
			if record.module != "" && !strings.HasPrefix(record.name, "_") && c.rawPrivateType(field.typ, record.origin()) {
				return privateTypeLeak(field.pos, field.typ)
			}
			typ, ok := c.normalizeType(field.typ)
			if !ok {
				return c.typeError(field.pos, field.typ)
			}
			if containsResultType(typ) {
				return errorAt(field.pos, CodeUnhandledResult, "a Result cannot be stored in a record")
			}
			field.typ = typ
			if record.module != "" && !strings.HasPrefix(record.name, "_") && privateTypeInModule(typ, record.origin()) {
				return privateTypeLeak(field.pos, typ)
			}
		}
	}
	active, done := map[string]bool{}, map[string]int{}
	var visit func(*recordType, int) error
	visit = func(record *recordType, depth int) error {
		if depth > 256 {
			return errorAt(record.pos, CodeNestingLimit, "type nesting limit exceeded")
		}
		if record.builtin {
			// Host choices such as Json recurse by design; the visit rejects
			// only cycles the user declares.
			return nil
		}
		if active[record.id()] {
			return errorAt(record.pos, CodeUnknownType, "recursive named type %q is not supported", record.id())
		}
		if height := done[record.id()]; height > 0 {
			if depth+height-1 > 256 {
				return errorAt(record.pos, CodeNestingLimit, "type nesting limit exceeded")
			}
			return nil
		}
		active[record.id()] = true
		height := 1
		fields := append([]parameter(nil), record.fields...)
		for _, variant := range record.variants {
			fields = append(fields, variant.fields...)
		}
		var visitType func(valueType) error
		visitType = func(typ valueType) error {
			if fields, ok := inlineRecordFields(typ); ok {
				if depth+1 > 256 {
					return errorAt(record.pos, CodeNestingLimit, "type nesting limit exceeded")
				}
				if height < 2 {
					height = 2
				}
				for _, field := range fields {
					if err := visitType(field.typ); err != nil {
						return err
					}
				}
				return nil
			}
			base, args, applied := typeApplication(typ)
			name := string(typ)
			if applied {
				name = base
			}
			if dep := c.types.all[name]; dep != nil {
				if err := visit(dep, depth+1); err != nil {
					return err
				}
				if candidate := 1 + done[dep.id()]; candidate > height {
					height = candidate
				}
			}
			if applied {
				for _, arg := range args {
					if err := visitType(arg); err != nil {
						return err
					}
				}
			}
			return nil
		}
		for _, field := range fields {
			if err := visitType(field.typ); err != nil {
				return err
			}
		}
		delete(active, record.id())
		done[record.id()] = height
		return nil
	}
	for _, record := range records {
		if err := visit(record, 1); err != nil {
			return err
		}
	}
	return nil
}

// resolveVariant finds a visible nominal choice constructor by its full name.
func (c *checker) resolveVariant(name string) (*recordType, int) {
	i := strings.LastIndex(name, ".")
	if i < 0 {
		return nil, -1
	}
	choice := c.types.visible[name[:i]]
	if choice == nil || !choice.choice {
		return nil, -1
	}
	for n, variant := range choice.variants {
		if variant.name == name[i+1:] {
			return choice, n
		}
	}
	return nil, -1
}

// privateVariant identifies an inaccessible choice without exposing it to lookup.
func (c *checker) privateVariant(name string) (*recordType, *module) {
	i := strings.LastIndex(name, ".")
	if i < 0 {
		return nil, nil
	}
	choice, module := c.privateRecord(name[:i])
	if choice == nil || !choice.choice {
		return nil, nil
	}
	for _, variant := range choice.variants {
		if variant.name == name[i+1:] {
			return choice, module
		}
	}
	return nil, nil
}

// typeApplication splits nested type arguments without confusing inner commas.
func typeApplication(typ valueType) (string, []valueType, bool) {
	if params, result, ok := functionTypeParts(typ); ok {
		return "@function", append(params, result), true
	}
	text := string(typ)
	i := strings.IndexByte(text, '<')
	if i <= 0 || !strings.HasSuffix(text, ">") || strings.ContainsAny(text[:i], "() ") {
		return "", nil, false
	}
	args, ok := splitTypeList(text[i+1 : len(text)-1])
	if !ok || len(args) == 0 {
		return "", nil, false
	}
	return text[:i], args, true
}

func substituteType(typ valueType, param string, arg valueType) valueType {
	if params, result, ok := functionTypeParts(typ); ok {
		for i := range params {
			params[i] = substituteType(params[i], param, arg)
		}
		return functionType(params, substituteType(result, param, arg))
	}
	if string(typ) == param {
		return arg
	}
	if fields, ok := inlineRecordFields(typ); ok {
		for i := range fields {
			fields[i].typ = substituteType(fields[i].typ, param, arg)
		}
		return inlineRecordType(fields)
	}
	base, args, ok := typeApplication(typ)
	if !ok {
		return typ
	}
	parts := make([]string, len(args))
	for i, a := range args {
		parts[i] = string(substituteType(a, param, arg))
	}
	return valueType(base + "<" + strings.Join(parts, ", ") + ">")
}
func inferTypeArgument(pattern, actual valueType, param string, found *valueType) bool {
	if string(pattern) == param {
		if *found == "" {
			*found = actual
			return true
		}
		return *found == actual
	}
	if pfields, ok := inlineRecordFields(pattern); ok {
		afields, aok := inlineRecordFields(actual)
		if !aok || len(pfields) != len(afields) {
			return false
		}
		for i := range pfields {
			if pfields[i].name != afields[i].name {
				return false
			}
			if !inferTypeArgument(pfields[i].typ, afields[i].typ, param, found) {
				return false
			}
		}
		return true
	}
	pbase, pargs, pok := typeApplication(pattern)
	abase, aargs, aok := typeApplication(actual)
	if !pok || !aok {
		return pattern == actual
	}
	if pbase != abase || len(pargs) != len(aargs) {
		return false
	}
	for i := range pargs {
		if !inferTypeArgument(pargs[i], aargs[i], param, found) {
			return false
		}
	}
	return true
}
func (c *checker) normalizeTemplate(typ valueType, param string) (valueType, bool) {
	if params, result, ok := functionTypeParts(typ); ok {
		for i := range params {
			var valid bool
			params[i], valid = c.normalizeTemplate(params[i], param)
			if !valid || containsResultType(params[i]) {
				return "", false
			}
		}
		result, ok = c.normalizeTemplate(result, param)
		if !ok {
			return "", false
		}
		return functionType(params, result), true
	}
	if string(typ) == param && param != "" {
		return typ, true
	}
	if fields, ok := inlineRecordFields(typ); ok {
		for i := range fields {
			v, valid := c.normalizeTemplate(fields[i].typ, param)
			if !valid || containsResultType(v) {
				return "", false
			}
			fields[i].typ = v
		}
		return inlineRecordType(fields), true
	}
	base, args, ok := typeApplication(typ)
	if !ok {
		return c.normalizeType(typ)
	}
	if base == "Result" && len(args) == 2 {
		switch args[1] {
		case "Error":
		default:
			return "", false
		}
		inner, valid := c.normalizeTemplate(args[0], param)
		if !valid || containsResultType(inner) {
			return "", false
		}
		return valueType("Result<" + string(inner) + ", " + string(args[1]) + ">"), true
	}
	normalized := make([]string, len(args))
	for i, arg := range args {
		v, ok := c.normalizeTemplate(arg, param)
		if !ok || isResult(v) {
			return "", false
		}
		normalized[i] = string(v)
	}
	if (base == "List" || base == "Array") && len(args) == 1 {
		return valueType(base + "<" + normalized[0] + ">"), true
	}
	if base == "Set" && len(args) == 1 && (normalized[0] == string(stringType) || normalized[0] == string(intType) || normalized[0] == string(boolType)) {
		return valueType("Set<" + normalized[0] + ">"), true
	}
	if base == "Map" && len(args) == 2 && (normalized[0] == string(stringType) || normalized[0] == string(intType) || normalized[0] == string(boolType)) {
		return valueType("Map<" + normalized[0] + ", " + normalized[1] + ">"), true
	}
	if record := c.types.visible[base]; record != nil && record.typeParam != "" && len(args) == 1 {
		return valueType(record.id() + "<" + normalized[0] + ">"), true
	}
	return "", false
}

func typeContainsParam(typ valueType, param string) bool {
	if string(typ) == param {
		return true
	}
	if fields, ok := inlineRecordFields(typ); ok {
		for _, field := range fields {
			if typeContainsParam(field.typ, param) {
				return true
			}
		}
		return false
	}
	_, args, ok := typeApplication(typ)
	if !ok {
		return false
	}
	for _, arg := range args {
		if typeContainsParam(arg, param) {
			return true
		}
	}
	return false
}
func choiceTypeArg(choice *recordType, typ valueType) valueType {
	base, args, ok := typeApplication(typ)
	if ok && base == choice.id() && len(args) == 1 {
		return args[0]
	}
	return ""
}

// containsResultResolved reports whether typ is a Result, contains one, or
// resolves through a transparent alias to one.
func (c *checker) containsResultResolved(typ valueType, seen map[*recordType]bool) bool {
	if containsResultType(typ) {
		return true
	}
	if params, _, ok := functionTypeParts(typ); ok {
		// A function type may legally return a Result; only its parameters
		// cannot carry one.
		for _, param := range params {
			if c.containsResultResolved(param, seen) {
				return true
			}
		}
		return false
	}
	if fields, ok := inlineRecordFields(typ); ok {
		for _, field := range fields {
			if c.containsResultResolved(field.typ, seen) {
				return true
			}
		}
		return false
	}
	if base, args, ok := typeApplication(typ); ok {
		_ = base
		for _, arg := range args {
			if c.containsResultResolved(arg, seen) {
				return true
			}
		}
		return false
	}
	if rec := c.types.visible[string(typ)]; rec != nil && rec.alias && !seen[rec] {
		seen[rec] = true
		defer delete(seen, rec)
		target := rec.aliasTarget
		if target == "" {
			target = rec.aliasSource
		}
		return c.containsResultResolved(target, seen)
	}
	return false
}

// typeHasResultInInline reports whether an inline named record reachable from
// typ (resolving transparent aliases) stores a Result in any field.
func (c *checker) typeHasResultInInline(typ valueType, seen map[*recordType]bool) bool {
	if params, result, ok := functionTypeParts(typ); ok {
		for _, p := range params {
			if c.typeHasResultInInline(p, seen) {
				return true
			}
		}
		return c.typeHasResultInInline(result, seen)
	}
	if fields, ok := inlineRecordFields(typ); ok {
		for _, field := range fields {
			if c.containsResultResolved(field.typ, seen) || c.typeHasResultInInline(field.typ, seen) {
				return true
			}
		}
		return false
	}
	if _, args, ok := typeApplication(typ); ok {
		for _, arg := range args {
			if c.typeHasResultInInline(arg, seen) {
				return true
			}
		}
		return false
	}
	if rec := c.types.visible[string(typ)]; rec != nil && rec.alias && !seen[rec] {
		seen[rec] = true
		defer delete(seen, rec)
		target := rec.aliasTarget
		if target == "" {
			target = rec.aliasSource
		}
		return c.typeHasResultInInline(target, seen)
	}
	return false
}

func containsResultType(typ valueType) bool {
	if params, _, ok := functionTypeParts(typ); ok {
		for _, param := range params {
			if containsResultType(param) {
				return true
			}
		}
		return false
	}
	if isResult(typ) {
		return true
	}
	if fields, ok := inlineRecordFields(typ); ok {
		for _, field := range fields {
			if containsResultType(field.typ) {
				return true
			}
		}
		return false
	}
	_, args, ok := typeApplication(typ)
	if !ok {
		return false
	}
	for _, arg := range args {
		if containsResultType(arg) {
			return true
		}
	}
	return false
}

func setTypes(typ valueType) (valueType, bool) {
	base, args, ok := typeApplication(typ)
	if !ok || base != "Set" || len(args) != 1 {
		return "", false
	}
	return args[0], true
}

func mapTypes(typ valueType) (valueType, valueType, bool) {
	base, args, ok := typeApplication(typ)
	if !ok || base != "Map" || len(args) != 2 {
		return "", "", false
	}
	return args[0], args[1], true
}

// rawPrivateType catches private aliases before transparent normalization erases their names.
func (c *checker) rawPrivateType(typ valueType, module string) bool {
	if fields, ok := inlineRecordFields(typ); ok {
		for _, field := range fields {
			if c.rawPrivateType(field.typ, module) {
				return true
			}
		}
		return false
	}
	base, args, applied := typeApplication(typ)
	name := string(typ)
	if applied {
		name = base
	}
	if record := c.types.visible[name]; record != nil && record.origin() == module && strings.HasPrefix(record.name, "_") {
		return true
	}
	if applied {
		for _, arg := range args {
			if c.rawPrivateType(arg, module) {
				return true
			}
		}
	}
	return false
}

func (c *checker) validateAliases(records []*recordType) error {
	active := map[*recordType]bool{}
	done := map[*recordType]int{}
	var visit func(*recordType, int) error
	visit = func(alias *recordType, depth int) error {
		if depth > 256 {
			return errorAt(alias.pos, CodeNestingLimit, "type nesting limit exceeded")
		}
		if active[alias] {
			return errorAt(alias.pos, CodeUnknownType, "recursive alias %q is not supported", alias.name)
		}
		if height := done[alias]; height > 0 {
			if depth+height-1 > 256 {
				return errorAt(alias.pos, CodeNestingLimit, "type nesting limit exceeded")
			}
			return nil
		}
		active[alias] = true
		height := 1
		var walk func(valueType, int) error
		walk = func(t valueType, nesting int) error {
			if depth+nesting > 256 {
				return errorAt(alias.pos, CodeNestingLimit, "type nesting limit exceeded")
			}
			if fields, ok := inlineRecordFields(t); ok {
				if nesting+1 > height {
					height = nesting + 1
				}
				for _, field := range fields {
					if err := walk(field.typ, nesting+1); err != nil {
						return err
					}
				}
				return nil
			}
			base, args, applied := typeApplication(t)
			name := string(t)
			if applied {
				name = base
			}
			if dep := c.types.visible[name]; dep != nil && dep.alias {
				if err := visit(dep, depth+nesting+1); err != nil {
					return err
				}
				if candidate := nesting + 1 + done[dep]; candidate > height {
					height = candidate
				}
			}
			if applied {
				if nesting+2 > height {
					height = nesting + 2
				}
				for _, arg := range args {
					if err := walk(arg, nesting+1); err != nil {
						return err
					}
				}
			}
			return nil
		}
		target := alias.aliasSource
		// Imported aliases have already been resolved in their defining module;
		// their original names need not be visible from this module.
		if alias.aliasResolved {
			target = alias.aliasTarget
		}
		if err := walk(target, 0); err != nil {
			return err
		}
		delete(active, alias)
		done[alias] = height
		return nil
	}
	for _, record := range records {
		if record.alias {
			if err := visit(record, 1); err != nil {
				return err
			}
		}
	}
	return nil
}

// Record defaults execute in the declaration's module and cannot see caller bindings.
func (c *checker) checkRecordDefaults(records []*recordType) error {
	previousResult, previousExpected, previousDefault := c.wordResult, c.blockExpected, c.inDefault
	c.wordResult, c.blockExpected, c.inDefault = "", "", "record"
	defer func() { c.wordResult, c.blockExpected, c.inDefault = previousResult, previousExpected, previousDefault }()
	for _, record := range records {
		for _, field := range record.fields {
			if field.defaultExpr == nil {
				continue
			}
			if err := c.passExpr(field.defaultExpr, passedScope{}, want(field.typ, false), ""); err != nil {
				return err
			}
			effects := map[string]bool{}
			c.effectExpr(field.defaultExpr, map[string]string{}, nil, effects)
			if len(effects) != 0 {
				return errorAt(field.pos, CodeTryInput, "record default cannot propagate a Result")
			}
			typ, err := c.expressionExpected(field.defaultExpr, newScope(nil), field.typ)
			if err != nil {
				return err
			}
			if typ != field.typ && typ != neverType {
				return errorAt(field.pos, CodeArgumentType, "default for %s requires %s, found %s", field.name, field.typ, typ)
			}
		}
	}
	return nil
}

func (c *checker) prepareNamedRecordArguments(x *expression) error {
	if record, module := c.privateRecord(x.text); record != nil {
		return withHint(errorAt(x.pos, CodePrivateUse, "%q is private to module %q", record.name, module.name), fmt.Sprintf("remove the leading underscore in %s to export it", module.path))
	}
	record := c.types.visible[x.text]
	if record == nil || record.alias || record.choice {
		err := errorAt(x.pos, CodeArgumentType, "named arguments require a record constructor")
		if record == nil && len(x.argNames) >= 2 {
			allNamed := true
			for _, name := range x.argNames {
				if name == "" {
					allNamed = false
					break
				}
			}
			if allNamed {
				err = withHint(err, "parenthesize an inline named record literal: f((a: 1, b: 2))")
			}
		}
		return err
	}
	used := make([]bool, len(record.fields))
	x.argFields = make([]int, 0, len(x.argNames))
	for _, name := range x.argNames {
		if name == "" {
			return errorAt(x.pos, CodeArgumentType, "named and positional arguments cannot be mixed")
		}
		index := -1
		for i, field := range record.fields {
			if field.name == name {
				index = i
				break
			}
		}
		if index < 0 {
			return errorAt(x.pos, CodeArgumentType, "record %s has no field %q", x.text, name)
		}
		if used[index] {
			return errorAt(x.pos, CodeDuplicateName, "field %q is supplied more than once", name)
		}
		used[index] = true
		x.argFields = append(x.argFields, index)
	}
	for i, field := range record.fields {
		if !used[i] && field.defaultExpr == nil {
			return errorAt(x.pos, CodeArgumentCount, "record %s requires field %q", x.text, field.name)
		}
	}
	return nil
}

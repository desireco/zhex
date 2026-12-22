package lang

import (
	"sort"
	"strings"
)

// inlineRecordFields parses a canonical or source inline named record type
// string into its fields. Function types and malformed strings return false.
func inlineRecordFields(typ valueType) ([]parameter, bool) {
	text := string(typ)
	if len(text) < 2 || text[0] != '(' || text[len(text)-1] != ')' {
		return nil, false
	}
	if _, _, ok := functionTypeParts(typ); ok {
		return nil, false
	}
	parts, ok := splitTypeList(text[1 : len(text)-1])
	if !ok || len(parts) == 0 {
		return nil, false
	}
	fields := make([]parameter, 0, len(parts))
	for _, part := range parts {
		s := string(part)
		colon := topLevelColon(s)
		if colon <= 0 {
			return nil, false
		}
		name := strings.TrimSpace(s[:colon])
		fieldType := strings.TrimSpace(s[colon+1:])
		if !validInlineFieldName(name) || fieldType == "" {
			return nil, false
		}
		fields = append(fields, parameter{name: name, typ: valueType(fieldType)})
	}
	return fields, true
}

func validInlineFieldName(name string) bool {
	if name == "" || strings.Contains(name, ".") || Reserved(name) {
		return false
	}
	for i, r := range name {
		if i == 0 {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '_') {
				return false
			}
			continue
		}
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

func topLevelColon(s string) int {
	angle, paren, bracket := 0, 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '<':
			angle++
		case '>':
			if i > 0 && s[i-1] == '-' {
				continue
			}
			if angle > 0 {
				angle--
			}
		case '(':
			paren++
		case ')':
			if paren > 0 {
				paren--
			}
		case '[':
			bracket++
		case ']':
			if bracket > 0 {
				bracket--
			}
		case ':':
			if angle == 0 && paren == 0 && bracket == 0 {
				return i
			}
		}
	}
	return -1
}

// inlineRecordType canonicalizes fields by sorting names in byte order and
// renders the canonical valueType spelling.
func inlineRecordType(fields []parameter) valueType {
	sorted := append([]parameter(nil), fields...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].name < sorted[j].name })
	parts := make([]string, len(sorted))
	for i, field := range sorted {
		parts[i] = field.name + ": " + string(field.typ)
	}
	return valueType("(" + strings.Join(parts, ", ") + ")")
}

func isInlineRecordType(typ valueType) bool {
	_, ok := inlineRecordFields(typ)
	return ok
}

func inlineRecordField(typ valueType, name string) (parameter, bool) {
	fields, ok := inlineRecordFields(typ)
	if !ok {
		return parameter{}, false
	}
	for _, field := range fields {
		if field.name == name {
			return field, true
		}
	}
	return parameter{}, false
}

func inlineRecordFieldNames(typ valueType) []string {
	fields, ok := inlineRecordFields(typ)
	if !ok {
		return nil
	}
	names := make([]string, len(fields))
	for i, field := range fields {
		names[i] = field.name
	}
	return names
}

func inlineRecordFieldIndex(typ valueType, name string) (int, bool) {
	fields, ok := inlineRecordFields(typ)
	if !ok {
		return -1, false
	}
	for i, field := range fields {
		if field.name == name {
			return i, true
		}
	}
	return -1, false
}

// inlineRecordCanonicalIndex maps a source-order field name to its index in
// the canonical sorted field order.
func inlineRecordCanonicalIndex(names []string, name string) int {
	sorted := append([]string(nil), names...)
	sort.Strings(sorted)
	for i, n := range sorted {
		if n == name {
			return i
		}
	}
	return -1
}

// typeContainsInlineRecord reports whether typ mentions an inline named record
// anywhere (directly, in generic arguments, or in function parameters/results).
func typeContainsInlineRecord(typ valueType) bool {
	if _, ok := inlineRecordFields(typ); ok {
		return true
	}
	if params, result, ok := functionTypeParts(typ); ok {
		for _, param := range params {
			if typeContainsInlineRecord(param) {
				return true
			}
		}
		return typeContainsInlineRecord(result)
	}
	if _, args, ok := typeApplication(typ); ok {
		for _, arg := range args {
			if typeContainsInlineRecord(arg) {
				return true
			}
		}
	}
	return false
}

// inlineRecordInType returns the first inline named record type mentioned in
// typ, recursing through function and generic types.
func inlineRecordInType(typ valueType) (valueType, bool) {
	if _, ok := inlineRecordFields(typ); ok {
		return typ, true
	}
	if params, result, ok := functionTypeParts(typ); ok {
		for _, param := range params {
			if found, ok := inlineRecordInType(param); ok {
				return found, true
			}
		}
		return inlineRecordInType(result)
	}
	if _, args, ok := typeApplication(typ); ok {
		for _, arg := range args {
			if found, ok := inlineRecordInType(arg); ok {
				return found, true
			}
		}
	}
	return "", false
}

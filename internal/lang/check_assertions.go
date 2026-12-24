package lang

import (
	"fmt"
	"strconv"
	"strings"
	"zhex/internal/zhexrt"
)

const checkMaxValueChars = 160

// needsExpectedType reports whether an argument expression cannot determine
// its own concrete type without a contextual expected type — used for
// bidirectional inference in check.equal and check.not-equal.
func needsExpectedType(x *expression) bool {
	if x == nil {
		return false
	}
	switch x.kind {
	case "list", "map":
		return len(x.args) == 0
	case "inline-record":
		for _, arg := range x.args {
			if needsExpectedType(arg) {
				return true
			}
		}
		return false
	case "name":
		return x.text == "Option.None"
	case "call":
		if x.text == "Option.Some" && len(x.args) == 1 {
			return needsExpectedType(x.args[0])
		}
		return x.text == "list.new" || x.text == "set.new" || x.text == "Option.None"
	}
	return false
}

// checkComparable validates that typ (and every element/field type inside it)
// supports structural comparison in check.equal / check.not-equal.
func (c *checker) checkComparable(pos position, span *expression, op string, typ valueType, seen map[valueType]bool) error {
	if seen[typ] {
		return nil
	}
	seen[typ] = true
	switch typ {
	case intType, boolType, stringType, bytesType,
		dateType, timeType, durationType, instantType, timezoneType, zonedType, jsonType:
		return nil
	case unitType, fileType, bufferType, lockType, procType, netResponseType, netStreamType, errorType,
		netListenerType, netRequestType, netResponseWriterType:
		return valueError(pos, span, CodeArgumentType, fmt.Sprintf("%s does not support type %s", op, typ), "compare comparable value types instead", span)
	}
	if _, _, ok := functionTypeParts(typ); ok {
		return valueError(pos, span, CodeArgumentType, fmt.Sprintf("%s does not support function type %s", op, typ), "compare values produced by calling the function instead", span)
	}
	if isResult(typ) {
		return valueError(pos, span, CodeArgumentType, fmt.Sprintf("%s does not support Result type %s", op, typ), "handle the Result with try or catch before comparing", span)
	}
	if fields, ok := inlineRecordFields(typ); ok {
		for _, field := range fields {
			if err := c.checkComparable(pos, span, op, field.typ, seen); err != nil {
				return err
			}
		}
		return nil
	}
	if kind, inner, ok := collectionInner(typ); ok && (kind == "List" || kind == "Array") {
		return c.checkComparable(pos, span, op, inner, seen)
	}
	if base, typeArgs, ok := typeApplication(typ); ok && len(typeArgs) == 1 && base == "Set" {
		return c.checkComparable(pos, span, op, typeArgs[0], seen)
	}
	if key, val, ok := mapTypes(typ); ok {
		if err := c.checkComparable(pos, span, op, key, seen); err != nil {
			return err
		}
		return c.checkComparable(pos, span, op, val, seen)
	}
	base, typeArgs, applied := typeApplication(typ)
	lookup := string(typ)
	if applied {
		lookup = base
	}
	if rec := c.types.all[lookup]; rec != nil {
		if rec.choice {
			for _, v := range rec.variants {
				for _, f := range v.fields {
					ft := f.typ
					if rec.typeParam != "" && len(typeArgs) == 1 {
						ft = substituteType(ft, rec.typeParam, typeArgs[0])
					}
					if err := c.checkComparable(pos, span, op, ft, seen); err != nil {
						return err
					}
				}
			}
			return nil
		}
		for _, f := range rec.fields {
			if err := c.checkComparable(pos, span, op, f.typ, seen); err != nil {
				return err
			}
		}
		return nil
	}
	return valueError(pos, span, CodeArgumentType, fmt.Sprintf("%s does not support type %s", op, typ), "", span)
}

// programRecords builds the runtime lookup table of every record and choice
// type in p (including predeclared Option and Json) for structural checks.
func programRecords(p *Program) map[string]*recordType {
	out := collectRecords(p.modules)
	for _, r := range p.records {
		out[r.id()] = r
	}
	out[builtinOption.id()] = builtinOption
	out[builtinJSON.id()] = builtinJSON
	return out
}

func (r *runtime) evalCheckEqual(x *expression, actual, expected value, label string, wantEqual bool) error {
	typ := x.args[0].typ
	equal, diff := deepDiff(actual, expected, typ, r.records, "")
	if equal == wantEqual {
		return nil
	}
	prefix := "check.equal failed"
	code := CodeCheckEqual
	if !wantEqual {
		prefix = "check.not-equal failed"
		code = CodeCheckNotEqual
	}
	if label != "" {
		prefix += " (" + label + ")"
	}
	if !wantEqual {
		rendered := renderCheckValue(actual, typ, r.records, checkMaxValueChars)
		return withSpan(errorAt(x.pos, code, "%s: values are equal (%s)", prefix, rendered), x)
	}
	gotSummary := renderCheckValue(actual, typ, r.records, checkMaxValueChars)
	wantSummary := renderCheckValue(expected, typ, r.records, checkMaxValueChars)
	if diff != "" {
		hint := fmt.Sprintf("got: %s; expected: %s", gotSummary, wantSummary)
		return withHint(withSpan(errorAt(x.pos, code, "%s: %s", prefix, diff), x), hint)
	}
	return withSpan(errorAt(x.pos, code, "%s: got %s, expected %s", prefix, gotSummary, wantSummary), x)
}

func (r *runtime) evalCheckBool(x *expression, actual, want bool, label string) error {
	if actual == want {
		return nil
	}
	name, code := "check.true", CodeCheckTrue
	if !want {
		name, code = "check.false", CodeCheckFalse
	}
	prefix := name + " failed"
	if label != "" {
		prefix += " (" + label + ")"
	}
	return withSpan(errorAt(x.pos, code, "%s: expected %t, got %t", prefix, want, actual), x)
}

func (r *runtime) evalCheckFail(x *expression, message string) error {
	if message == "" {
		return withSpan(errorAt(x.pos, CodeCheckFail, "check.fail"), x)
	}
	return withSpan(errorAt(x.pos, CodeCheckFail, "check.fail: %s", message), x)
}

// deepDiff compares a and b structurally according to typ. When they differ,
// diff describes the first differing location (empty for top-level scalars so
// the caller formats a direct "got X, expected Y" message).
func deepDiff(a, b value, typ valueType, records map[string]*recordType, path string) (bool, string) {
	switch typ {
	case intType:
		if zhexrt.Cmp(a.number, b.number) == 0 {
			return true, ""
		}
		return false, diffAt(path, zhexrt.Str(a.number), zhexrt.Str(b.number))
	case boolType:
		if a.boolean == b.boolean {
			return true, ""
		}
		return false, diffAt(path, strconv.FormatBool(a.boolean), strconv.FormatBool(b.boolean))
	case stringType:
		if a.text == b.text {
			return true, ""
		}
		return false, diffAt(path, truncateQuote(a.text, checkMaxValueChars), truncateQuote(b.text, checkMaxValueChars))
	case bytesType:
		shared := len(a.data)
		if len(b.data) < shared {
			shared = len(b.data)
		}
		for i := 0; i < shared; i++ {
			if a.data[i] != b.data[i] {
				label := fmt.Sprintf("byte %d", i)
				if path != "" {
					label = fmt.Sprintf("%s[%d]", path, i)
				}
				return false, fmt.Sprintf("first difference at %s: got %d, expected %d", label, a.data[i], b.data[i])
			}
		}
		if len(a.data) != len(b.data) {
			msg := fmt.Sprintf("length mismatch: got %d bytes, expected %d bytes", len(a.data), len(b.data))
			return false, prependPath(path, msg)
		}
		return true, ""
	case dateType:
		ay, am, ad := a.moment.Date()
		by, bm, bd := b.moment.Date()
		if ay == by && am == bm && ad == bd {
			return true, ""
		}
		return false, diffAt(path, formatValue(a, typ), formatValue(b, typ))
	case timeType:
		ah, am, as := a.moment.Clock()
		bh, bm, bs := b.moment.Clock()
		if ah == bh && am == bm && as == bs && a.moment.Nanosecond() == b.moment.Nanosecond() {
			return true, ""
		}
		return false, diffAt(path, formatValue(a, typ), formatValue(b, typ))
	case durationType:
		if zhexrt.Cmp(a.number, b.number) == 0 {
			return true, ""
		}
		return false, diffAt(path, formatValue(a, typ), formatValue(b, typ))
	case instantType:
		if a.moment.Equal(b.moment) {
			return true, ""
		}
		return false, diffAt(path, formatValue(a, typ), formatValue(b, typ))
	case timezoneType:
		if zhexrt.TimeZoneName(zhexrt.TimeZoneAt(a.zone)) == zhexrt.TimeZoneName(zhexrt.TimeZoneAt(b.zone)) {
			return true, ""
		}
		return false, diffAt(path, zhexrt.TimeZoneName(zhexrt.TimeZoneAt(a.zone)), zhexrt.TimeZoneName(zhexrt.TimeZoneAt(b.zone)))
	case zonedType:
		if a.moment.Equal(b.moment) && a.moment.Location().String() == b.moment.Location().String() {
			return true, ""
		}
		return false, diffAt(path, formatValue(a, typ), formatValue(b, typ))
	}

	if fields, ok := inlineRecordFields(typ); ok {
		if a.record == nil || b.record == nil {
			return false, diffAt(path, formatValue(a, typ), formatValue(b, typ))
		}
		for i, field := range fields {
			fieldPath := "." + field.name
			if path != "" {
				fieldPath = path + "." + field.name
			}
			if eq, diff := deepDiff(a.record.fields[i], b.record.fields[i], field.typ, records, fieldPath); !eq {
				return false, diff
			}
		}
		return true, ""
	}
	if kind, inner, ok := collectionInner(typ); ok {
		switch kind {
		case "List":
			return diffSequence(a.list.items, b.list.items, inner, records, path)
		case "Array":
			if !sameShape(a.array.shape, b.array.shape) {
				msg := fmt.Sprintf("shape mismatch: got %v, expected %v", a.array.shape, b.array.shape)
				return false, prependPath(path, msg)
			}
			return diffSequence(a.array.items, b.array.items, inner, records, path)
		}
	}
	if base, typeArgs, ok := typeApplication(typ); ok && len(typeArgs) == 1 {
		switch base {
		case "Set":
			return diffSet(a.set, b.set, typeArgs[0], path)
		}
	}

	if keyType, valType, ok := mapTypes(typ); ok {
		return diffMap(a.mapping, b.mapping, keyType, valType, records, path)
	}

	base, typeArgs, applied := typeApplication(typ)
	lookup := string(typ)
	if applied {
		lookup = base
	}
	if rec := records[lookup]; rec != nil {
		if rec.choice {
			return diffChoice(a.choice, b.choice, rec, typeArgs, records, path)
		}
		return diffRecord(a.record, b.record, rec, records, path)
	}

	return false, diffAt(path, formatValue(a, typ), formatValue(b, typ))
}

func diffSequence(a, b []value, elemType valueType, records map[string]*recordType, path string) (bool, string) {
	shared := len(a)
	if len(b) < shared {
		shared = len(b)
	}
	for i := 0; i < shared; i++ {
		elemPath := fmt.Sprintf("index %d", i)
		if path != "" {
			elemPath = fmt.Sprintf("%s[%d]", path, i)
		}
		if eq, diff := deepDiff(a[i], b[i], elemType, records, elemPath); !eq {
			return false, diff
		}
	}
	if len(a) != len(b) {
		msg := fmt.Sprintf("length mismatch: got %d elements, expected %d", len(a), len(b))
		return false, prependPath(path, msg)
	}
	return true, ""
}

func sameShape(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func diffSet(a, b *setValue, elemType valueType, path string) (bool, string) {
	for _, k := range b.entries {
		if _, ok := a.index[k]; !ok {
			msg := fmt.Sprintf("missing set member %s", renderMapKey(k, elemType))
			return false, prependPath(path, msg)
		}
	}
	for _, k := range a.entries {
		if _, ok := b.index[k]; !ok {
			msg := fmt.Sprintf("unexpected set member %s", renderMapKey(k, elemType))
			return false, prependPath(path, msg)
		}
	}
	return true, ""
}

func diffMap(a, b *mapValue, keyType, valType valueType, records map[string]*recordType, path string) (bool, string) {
	for _, entry := range b.entries {
		idx, ok := a.index[entry.key]
		if !ok {
			msg := fmt.Sprintf("missing key %s", renderMapKey(entry.key, keyType))
			return false, prependPath(path, msg)
		}
		keyLabel := "key " + renderMapKey(entry.key, keyType)
		if path != "" {
			keyLabel = path + "[" + renderMapKey(entry.key, keyType) + "]"
		}
		if eq, diff := deepDiff(a.entries[idx].value, entry.value, valType, records, keyLabel); !eq {
			return false, diff
		}
	}
	for _, entry := range a.entries {
		if _, ok := b.index[entry.key]; !ok {
			msg := fmt.Sprintf("unexpected key %s", renderMapKey(entry.key, keyType))
			return false, prependPath(path, msg)
		}
	}
	return true, ""
}

func diffRecord(a, b *recordValue, rec *recordType, records map[string]*recordType, path string) (bool, string) {
	for i, field := range rec.fields {
		fieldPath := "." + field.name
		if path != "" {
			fieldPath = path + "." + field.name
		}
		if eq, diff := deepDiff(a.fields[i], b.fields[i], field.typ, records, fieldPath); !eq {
			return false, diff
		}
	}
	return true, ""
}

func diffChoice(a, b *choiceValue, rec *recordType, typeArgs []valueType, records map[string]*recordType, path string) (bool, string) {
	if a.variant != b.variant {
		gotName := renderChoice(a, rec, typeArgs, records, checkMaxValueChars)
		wantName := renderChoice(b, rec, typeArgs, records, checkMaxValueChars)
		if path == "" {
			return false, fmt.Sprintf("variant mismatch: got %s, expected %s", gotName, wantName)
		}
		return false, diffAt(path, gotName, wantName)
	}
	variant := rec.variants[a.variant]
	for i, field := range variant.fields {
		ft := field.typ
		if rec.typeParam != "" && len(typeArgs) == 1 {
			ft = substituteType(ft, rec.typeParam, typeArgs[0])
		}
		fieldPath := fmt.Sprintf("%s.%s", a.name, field.name)
		if path != "" {
			fieldPath = path + "." + field.name
		}
		if eq, diff := deepDiff(a.fields[i], b.fields[i], ft, records, fieldPath); !eq {
			return false, diff
		}
	}
	return true, ""
}

func diffAt(path, got, want string) string {
	if path == "" {
		return ""
	}
	return fmt.Sprintf("first difference at %s: got %s, expected %s", path, got, want)
}

func prependPath(path, msg string) string {
	if path == "" {
		return msg
	}
	return fmt.Sprintf("at %s: %s", path, msg)
}

func renderMapKey(k mapKey, typ valueType) string {
	switch typ {
	case stringType:
		return strconv.Quote(k.text)
	case boolType:
		return strconv.FormatBool(k.boolean)
	default:
		return zhexrt.Str(k.number)
	}
}

func truncateQuote(s string, maxLen int) string {
	q := strconv.Quote(s)
	return truncateString(q, maxLen)
}

func truncateString(s string, maxLen int) string {
	if maxLen <= 0 || len(s) <= maxLen {
		return s
	}
	if maxLen <= 3 {
		return s[:maxLen]
	}
	return s[:maxLen-3] + "..."
}

func renderCheckValue(v value, typ valueType, records map[string]*recordType, maxLen int) string {
	return truncateString(renderCheckValueFull(v, typ, records, maxLen), maxLen)
}

func renderCheckValueFull(v value, typ valueType, records map[string]*recordType, maxLen int) string {
	switch typ {
	case intType:
		return zhexrt.Str(v.number)
	case boolType:
		return strconv.FormatBool(v.boolean)
	case stringType:
		return truncateQuote(v.text, maxLen)
	case bytesType:
		return zhexrt.BytesSummary(zhexrt.BytesFromBytes(v.data))
	case dateType:
		return zhexrt.DateToString(zhexrt.Date(v.moment))
	case timeType:
		return zhexrt.TimeToString(zhexrt.Time(v.moment))
	case durationType:
		return zhexrt.DurationToString(zhexrt.Duration(v.number.AsInt64()))
	case instantType:
		return zhexrt.InstantToString(zhexrt.Instant(v.moment))
	case timezoneType:
		return zhexrt.TimeZoneName(zhexrt.TimeZoneAt(v.zone))
	case zonedType:
		return zhexrt.ZonedToString(zhexrt.ZonedDateTime(v.moment))
	}
	if fields, ok := inlineRecordFields(typ); ok {
		if v.record == nil {
			return formatValue(v, typ)
		}
		var b strings.Builder
		b.WriteByte('(')
		for i, field := range fields {
			if i > 0 {
				b.WriteString(", ")
			}
			if b.Len() >= maxLen {
				b.WriteString("...")
				break
			}
			b.WriteString(field.name)
			b.WriteString(": ")
			b.WriteString(renderCheckValueFull(v.record.fields[i], field.typ, records, maxLen/2))
		}
		b.WriteByte(')')
		return b.String()
	}
	if kind, inner, ok := collectionInner(typ); ok {
		switch kind {
		case "List":
			return renderSequence(v.list.items, inner, records, maxLen)
		case "Array":
			return fmt.Sprintf("array%v%s", v.array.shape, renderSequence(v.array.items, inner, records, maxLen))
		}
	}
	if base, typeArgs, ok := typeApplication(typ); ok && len(typeArgs) == 1 {
		switch base {
		case "Set":
			var b strings.Builder
			b.WriteByte('{')
			for i, k := range v.set.entries {
				if i > 0 {
					b.WriteString(", ")
				}
				if b.Len() >= maxLen {
					b.WriteString("...")
					break
				}
				b.WriteString(renderMapKey(k, typeArgs[0]))
			}
			b.WriteByte('}')
			return b.String()
		}
	}
	if keyType, valType, ok := mapTypes(typ); ok {
		var b strings.Builder
		b.WriteByte('{')
		for i, entry := range v.mapping.entries {
			if i > 0 {
				b.WriteString(", ")
			}
			if b.Len() >= maxLen {
				b.WriteString("...")
				break
			}
			b.WriteString(renderMapKey(entry.key, keyType))
			b.WriteString(": ")
			b.WriteString(renderCheckValueFull(entry.value, valType, records, maxLen/2))
		}
		b.WriteByte('}')
		return b.String()
	}
	base, typeArgs, applied := typeApplication(typ)
	lookup := string(typ)
	if applied {
		lookup = base
	}
	if rec := records[lookup]; rec != nil {
		if rec.choice {
			return renderChoice(v.choice, rec, typeArgs, records, maxLen)
		}
		var b strings.Builder
		b.WriteString(rec.name)
		b.WriteByte('(')
		for i, field := range rec.fields {
			if i > 0 {
				b.WriteString(", ")
			}
			if b.Len() >= maxLen {
				b.WriteString("...")
				break
			}
			b.WriteString(field.name)
			b.WriteString(": ")
			b.WriteString(renderCheckValueFull(v.record.fields[i], field.typ, records, maxLen/2))
		}
		b.WriteByte(')')
		return b.String()
	}
	return formatValue(v, typ)
}

func renderSequence(items []value, elemType valueType, records map[string]*recordType, maxLen int) string {
	var b strings.Builder
	b.WriteByte('[')
	for i, item := range items {
		if i > 0 {
			b.WriteString(", ")
		}
		if b.Len() >= maxLen {
			b.WriteString("...")
			break
		}
		b.WriteString(renderCheckValueFull(item, elemType, records, maxLen/2))
	}
	b.WriteByte(']')
	return b.String()
}

func renderChoice(c *choiceValue, rec *recordType, typeArgs []valueType, records map[string]*recordType, maxLen int) string {
	variant := rec.variants[c.variant]
	if len(variant.fields) == 0 {
		return c.name
	}
	var b strings.Builder
	b.WriteString(c.name)
	b.WriteByte('(')
	for i, field := range variant.fields {
		if i > 0 {
			b.WriteString(", ")
		}
		ft := field.typ
		if rec.typeParam != "" && len(typeArgs) == 1 {
			ft = substituteType(ft, rec.typeParam, typeArgs[0])
		}
		b.WriteString(renderCheckValueFull(c.fields[i], ft, records, maxLen/2))
	}
	b.WriteByte(')')
	return b.String()
}

package lang

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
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

// now is the time the program sees: the one check.clock set, or the real one.
func (r *runtime) now() zhexrt.Instant {
	if r.clock != nil {
		return zhexrt.Instant(*r.clock)
	}
	return zhexrt.InstantNow()
}

// sleepOnTestClock is duration.sleep after check.clock: it moves the test's
// clock on and does not wait. A pending cancellation still ends it.
func (r *runtime) sleepOnTestClock(x *expression, d zhexrt.Duration) (value, error) {
	if res := zhexrt.DurationSleep(rtPos(x.pos), 0, r.cancel); res.Err != nil {
		return resultVal(&inputResult{err: fromRT(res.Err)}), nil
	}
	if d > 0 {
		now, err := rtFail(func() zhexrt.Instant {
			return zhexrt.InstantAddDuration(rtPos(x.pos), zhexrt.Instant(*r.clock), d)
		})
		if err != nil {
			return value{}, err
		}
		*r.clock = time.Time(now)
	}
	return resultVal(&inputResult{value: value{}}), nil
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
		shared := len(a.asBytes())
		if len(b.asBytes()) < shared {
			shared = len(b.asBytes())
		}
		for i := 0; i < shared; i++ {
			if a.asBytes()[i] != b.asBytes()[i] {
				label := fmt.Sprintf("byte %d", i)
				if path != "" {
					label = fmt.Sprintf("%s[%d]", path, i)
				}
				return false, fmt.Sprintf("first difference at %s: got %d, expected %d", label, a.asBytes()[i], b.asBytes()[i])
			}
		}
		if len(a.asBytes()) != len(b.asBytes()) {
			msg := fmt.Sprintf("length mismatch: got %d bytes, expected %d bytes", len(a.asBytes()), len(b.asBytes()))
			return false, prependPath(path, msg)
		}
		return true, ""
	case dateType:
		ay, am, ad := a.asMoment().Date()
		by, bm, bd := b.asMoment().Date()
		if ay == by && am == bm && ad == bd {
			return true, ""
		}
		return false, diffAt(path, formatValue(a, typ), formatValue(b, typ))
	case timeType:
		ah, am, as := a.asMoment().Clock()
		bh, bm, bs := b.asMoment().Clock()
		if ah == bh && am == bm && as == bs && a.asMoment().Nanosecond() == b.asMoment().Nanosecond() {
			return true, ""
		}
		return false, diffAt(path, formatValue(a, typ), formatValue(b, typ))
	case durationType:
		if zhexrt.Cmp(a.number, b.number) == 0 {
			return true, ""
		}
		return false, diffAt(path, formatValue(a, typ), formatValue(b, typ))
	case instantType:
		if a.asMoment().Equal(b.asMoment()) {
			return true, ""
		}
		return false, diffAt(path, formatValue(a, typ), formatValue(b, typ))
	case timezoneType:
		if zhexrt.TimeZoneName(zhexrt.TimeZoneAt(a.asZone())) == zhexrt.TimeZoneName(zhexrt.TimeZoneAt(b.asZone())) {
			return true, ""
		}
		return false, diffAt(path, zhexrt.TimeZoneName(zhexrt.TimeZoneAt(a.asZone())), zhexrt.TimeZoneName(zhexrt.TimeZoneAt(b.asZone())))
	case zonedType:
		if a.asMoment().Equal(b.asMoment()) && a.asMoment().Location().String() == b.asMoment().Location().String() {
			return true, ""
		}
		return false, diffAt(path, formatValue(a, typ), formatValue(b, typ))
	}

	if fields, ok := inlineRecordFields(typ); ok {
		if a.asRecord() == nil || b.asRecord() == nil {
			return false, diffAt(path, formatValue(a, typ), formatValue(b, typ))
		}
		for i, field := range fields {
			fieldPath := "." + field.name
			if path != "" {
				fieldPath = path + "." + field.name
			}
			if eq, diff := deepDiff(a.asRecord().fields[i], b.asRecord().fields[i], field.typ, records, fieldPath); !eq {
				return false, diff
			}
		}
		return true, ""
	}
	if kind, inner, ok := collectionInner(typ); ok {
		switch kind {
		case "List":
			return diffSequence(a.asList().items, b.asList().items, inner, records, path)
		case "Array":
			if !sameShape(a.asArray().shape, b.asArray().shape) {
				msg := fmt.Sprintf("shape mismatch: got %v, expected %v", a.asArray().shape, b.asArray().shape)
				return false, prependPath(path, msg)
			}
			return diffSequence(a.asArray().items, b.asArray().items, inner, records, path)
		}
	}
	if base, typeArgs, ok := typeApplication(typ); ok && len(typeArgs) == 1 {
		switch base {
		case "Set":
			return diffSet(a.asSet(), b.asSet(), typeArgs[0], path)
		}
	}

	if keyType, valType, ok := mapTypes(typ); ok {
		return diffMap(a.asMap(), b.asMap(), keyType, valType, records, path)
	}

	base, typeArgs, applied := typeApplication(typ)
	lookup := string(typ)
	if applied {
		lookup = base
	}
	if rec := records[lookup]; rec != nil {
		if rec.choice {
			return diffChoice(a.asChoice(), b.asChoice(), rec, typeArgs, records, path)
		}
		return diffRecord(a.asRecord(), b.asRecord(), rec, records, path)
	}

	return false, diffAt(path, formatValue(a, typ), formatValue(b, typ))
}

// plainEqual compares two values of a plain type; plain is false for any
// other type.
func plainEqual(a, b value, typ valueType) (equal, plain bool) {
	switch typ {
	case intType:
		return a.number == b.number, true
	case boolType:
		return a.boolean == b.boolean, true
	case stringType:
		return a.text == b.text, true
	}
	return false, false
}

func diffSequence(a, b []value, elemType valueType, records map[string]*recordType, path string) (bool, string) {
	shared := len(a)
	if len(b) < shared {
		shared = len(b)
	}
	for i := 0; i < shared; i++ {
		// Only a difference needs its place in words.
		if equal, _ := plainEqual(a[i], b[i], elemType); equal {
			continue
		}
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
	for _, k := range b.rows() {
		if _, ok := a.index[k]; !ok {
			msg := fmt.Sprintf("missing set member %s", renderMapKey(k, elemType))
			return false, prependPath(path, msg)
		}
	}
	for _, k := range a.rows() {
		if _, ok := b.index[k]; !ok {
			msg := fmt.Sprintf("unexpected set member %s", renderMapKey(k, elemType))
			return false, prependPath(path, msg)
		}
	}
	return true, ""
}

func diffMap(a, b *mapValue, keyType, valType valueType, records map[string]*recordType, path string) (bool, string) {
	for _, entry := range b.rows() {
		idx, ok := a.index[entry.key]
		if !ok {
			msg := fmt.Sprintf("missing key %s", renderMapKey(entry.key, keyType))
			return false, prependPath(path, msg)
		}
		if equal, _ := plainEqual(a.entries[idx].value, entry.value, valType); equal {
			continue
		}
		keyLabel := "key " + renderMapKey(entry.key, keyType)
		if path != "" {
			keyLabel = path + "[" + renderMapKey(entry.key, keyType) + "]"
		}
		if eq, diff := deepDiff(a.entries[idx].value, entry.value, valType, records, keyLabel); !eq {
			return false, diff
		}
	}
	for _, entry := range a.rows() {
		if _, ok := b.index[entry.key]; !ok {
			msg := fmt.Sprintf("unexpected key %s", renderMapKey(entry.key, keyType))
			return false, prependPath(path, msg)
		}
	}
	return true, ""
}

func diffRecord(a, b *recordValue, rec *recordType, records map[string]*recordType, path string) (bool, string) {
	for i, field := range rec.fields {
		if equal, _ := plainEqual(a.fields[i], b.fields[i], field.typ); equal {
			continue
		}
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
		gotName := renderChoice(a, rec, typeArgs, records, checkMaxValueChars, 0, false)
		wantName := renderChoice(b, rec, typeArgs, records, checkMaxValueChars, 0, false)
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
		return trimUTF8Bytes(s, maxLen)
	}
	return trimUTF8Bytes(s, maxLen-3) + "..."
}

// trimUTF8Bytes returns the longest valid UTF-8 prefix of s whose byte length
// is at most limit, so truncation never splits a multi-byte rune.
func trimUTF8Bytes(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if len(s) <= limit {
		return s
	}
	cut := 0
	for i, r := range s {
		next := i + utf8.RuneLen(r)
		if next > limit {
			break
		}
		cut = next
	}
	return s[:cut]
}

// showMaxDepth is the nesting limit both renderings share.
// check.equal's halving budget (160 -> 80 -> ... -> 1) runs out at
// depth 8, so its summaries end there in "..."; value.show ends the
// same nesting in … and cuts nothing else off.
const showMaxDepth = 8

func renderCheckValue(v value, typ valueType, records map[string]*recordType, maxLen int) string {
	return truncateString(renderValue(v, typ, records, maxLen, 0, false), maxLen)
}

// renderShowValue renders v as value.show does: the check.equal form
// with no length truncation, nesting past showMaxDepth ending in …, and
// the kinds with no written form named in <...>.
func renderShowValue(v value, typ valueType, records map[string]*recordType) string {
	return renderValue(v, typ, records, 0, 0, true)
}

// renderValue is the one rendering behind check.equal summaries and
// value.show, so the two cannot differ in form. show=false is
// check.equal's budgeted form (maxLen halves per nesting level);
// show=true drops the budget, caps nesting at showMaxDepth, and names
// the opaque kinds (see showOpaque).
func renderValue(v value, typ valueType, records map[string]*recordType, maxLen, depth int, show bool) string {
	if show {
		if depth >= showMaxDepth {
			return "…"
		}
		if named, ok := showOpaque(v, typ, records, depth); ok {
			return named
		}
	}
	switch typ {
	case intType:
		return zhexrt.Str(v.number)
	case boolType:
		return strconv.FormatBool(v.boolean)
	case stringType:
		if show {
			return strconv.Quote(v.text)
		}
		return truncateQuote(v.text, maxLen)
	case bytesType:
		return zhexrt.BytesSummary(zhexrt.BytesFromBytes(v.asBytes()))
	case dateType:
		return zhexrt.DateToString(zhexrt.Date(v.asMoment()))
	case timeType:
		return zhexrt.TimeToString(zhexrt.Time(v.asMoment()))
	case durationType:
		return zhexrt.DurationToString(zhexrt.Duration(v.number.AsInt64()))
	case instantType:
		return zhexrt.InstantToString(zhexrt.Instant(v.asMoment()))
	case timezoneType:
		return zhexrt.TimeZoneName(zhexrt.TimeZoneAt(v.asZone()))
	case zonedType:
		return zhexrt.ZonedToString(zhexrt.ZonedDateTime(v.asMoment()))
	}
	if fields, ok := inlineRecordFields(typ); ok {
		if v.asRecord() == nil {
			return formatValue(v, typ)
		}
		var b strings.Builder
		b.WriteByte('(')
		for i, field := range fields {
			if i > 0 {
				b.WriteString(", ")
			}
			if !show && b.Len() >= maxLen {
				b.WriteString("...")
				break
			}
			b.WriteString(field.name)
			b.WriteString(": ")
			b.WriteString(renderValue(v.asRecord().fields[i], field.typ, records, maxLen/2, depth+1, show))
		}
		b.WriteByte(')')
		return b.String()
	}
	if kind, inner, ok := collectionInner(typ); ok {
		switch kind {
		case "List":
			return renderSequence(v.asList().items, inner, records, maxLen, depth, show)
		case "Array":
			return fmt.Sprintf("array%v%s", v.asArray().shape, renderSequence(v.asArray().items, inner, records, maxLen, depth, show))
		}
	}
	if base, typeArgs, ok := typeApplication(typ); ok && len(typeArgs) == 1 {
		switch base {
		case "Set":
			var b strings.Builder
			b.WriteByte('{')
			for i, k := range v.asSet().rows() {
				if i > 0 {
					b.WriteString(", ")
				}
				if !show && b.Len() >= maxLen {
					b.WriteString("...")
					break
				}
				b.WriteString(showMapKey(k, typeArgs[0], depth+1, show))
			}
			b.WriteByte('}')
			return b.String()
		}
	}
	if keyType, valType, ok := mapTypes(typ); ok {
		var b strings.Builder
		b.WriteByte('{')
		for i, entry := range v.asMap().rows() {
			if i > 0 {
				b.WriteString(", ")
			}
			if !show && b.Len() >= maxLen {
				b.WriteString("...")
				break
			}
			b.WriteString(showMapKey(entry.key, keyType, depth+1, show))
			b.WriteString(": ")
			b.WriteString(renderValue(entry.value, valType, records, maxLen/2, depth+1, show))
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
			return renderChoice(v.asChoice(), rec, typeArgs, records, maxLen, depth, show)
		}
		var b strings.Builder
		b.WriteString(rec.name)
		b.WriteByte('(')
		for i, field := range rec.fields {
			if i > 0 {
				b.WriteString(", ")
			}
			if !show && b.Len() >= maxLen {
				b.WriteString("...")
				break
			}
			b.WriteString(field.name)
			b.WriteString(": ")
			b.WriteString(renderValue(v.asRecord().fields[i], field.typ, records, maxLen/2, depth+1, show))
		}
		b.WriteByte(')')
		return b.String()
	}
	if show {
		return "<" + string(typ) + ">"
	}
	return formatValue(v, typ)
}

// showOpaque names the kinds value.show renders without a written
// form: resources, errors, functions, and Unit. No path, handle, or
// address stands in any of them.
func showOpaque(v value, typ valueType, records map[string]*recordType, depth int) (string, bool) {
	switch typ {
	case bufferType:
		n := 0
		if v.asBuffer() != nil {
			n = len(zhexrt.BufferData(&v.asBuffer().Buffer))
		}
		return fmt.Sprintf("<Buffer, %d bytes>", n), true
	case fileType:
		return "<File>", true
	case lockType:
		return "<Lock>", true
	case procType:
		return "<Proc>", true
	case netResponseType:
		return "<NetResponse>", true
	case netStreamType:
		return "<NetStream>", true
	case netListenerType:
		return "<NetListener>", true
	case netRequestType:
		return "<NetRequest>", true
	case netResponseWriterType:
		return "<NetResponseWriter>", true
	case errorType:
		return "<Error>", true
	case unitType:
		return "<Unit>", true
	}
	if _, _, ok := functionTypeParts(typ); ok {
		return "<word>", true
	}
	return "", false
}

// showMapKey renders a map key or set member: in check.equal's form
// verbatim, and in value.show's at the child's depth, so a member
// past the nesting limit ends in … like any other nested value.
func showMapKey(k mapKey, typ valueType, depth int, show bool) string {
	if show && depth >= showMaxDepth {
		return "…"
	}
	return renderMapKey(k, typ)
}

func renderSequence(items []value, elemType valueType, records map[string]*recordType, maxLen, depth int, show bool) string {
	var b strings.Builder
	b.WriteByte('[')
	for i, item := range items {
		if i > 0 {
			b.WriteString(", ")
		}
		if !show && b.Len() >= maxLen {
			b.WriteString("...")
			break
		}
		b.WriteString(renderValue(item, elemType, records, maxLen/2, depth+1, show))
	}
	b.WriteByte(']')
	return b.String()
}

func renderChoice(c *choiceValue, rec *recordType, typeArgs []valueType, records map[string]*recordType, maxLen, depth int, show bool) string {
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
		b.WriteString(renderValue(c.fields[i], ft, records, maxLen/2, depth+1, show))
	}
	b.WriteByte(')')
	return b.String()
}

package lang

import (
	"sort"
	"strconv"
	"strings"
	"time"
	"zhex/internal/zhexrt"
)

// exportFormat is the header of every Session.Export file.
const exportFormat = "# zhex session v1"

// exportSkipReason names the binding classes that cannot cross a process
// boundary: open files, function values, Errors, and Unit values.
const exportSkipReason = "not serializable (File, function, Error, or Unit value)"

// Export reconstructs the session's adopted state as one Zhex source file:
// use lines, type declarations and word definitions by their original source
// slices, and annotated bindings as literals. It is
// engine-side serialization for the #65 prototype's repl.save/repl.load: a
// fresh session Enters the file and resumes with the same words and values.
// Buffers reconstruct losslessly: valid UTF-8 through buffer.new plus one
// buffer.add-line per \n-delimited segment (the empty-line marker included),
// binary bytes through chunked buffer.append-bytes over bytes.from-list;
// arrays rebuild through array.new plus indexed writes; a Buffer or Array
// nested inside another value skips the whole binding. In-flight entry scopes
// and per-run host words are not adopted state and never export.
func (s *Session) Export() (string, error) {
	var out strings.Builder
	out.WriteString(exportFormat + "\n")
	for _, u := range s.uses {
		line := "use " + u.target()
		if u.name != u.baseName() {
			line += " as " + u.name
		}
		if u.needs != nil {
			line += " " + u.needs.line
		}
		out.WriteString(line + "\n")
	}
	for _, name := range s.recordOrder {
		if record := s.records[name]; record != nil && !record.builtin && record.source != "" {
			out.WriteString(record.source)
		}
	}
	for _, name := range s.constOrder {
		if cd := s.consts[name]; cd != nil && cd.source != "" {
			out.WriteString(cd.source)
		}
	}
	for _, name := range s.wordOrder {
		if w := s.words[name]; w != nil && w.host == nil && w.source != "" {
			out.WriteString(w.source)
		}
	}
	names := make([]string, 0, len(s.scope.bindings))
	for name := range s.scope.bindings {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		binding := s.scope.bindings[name]
		v, retained := s.frame[binding]
		if !retained {
			out.WriteString("# note: skipped " + name + ": no retained value\n")
			continue
		}
		statements, ok := s.exportBinding(name, binding, v)
		if !ok {
			out.WriteString("# note: skipped " + name + ": " + exportSkipReason + "\n")
			continue
		}
		for _, statement := range statements {
			out.WriteString(statement + "\n")
		}
	}

	return out.String(), nil
}

// exportBinding renders one binding's reconstruction: a let/var statement
// plus any follow-up statements, in order. Buffers and arrays rebuild through
// follow-up statements, so they reconstruct only as named top-level bindings.
func (s *Session) exportBinding(name string, b *binding, v value) ([]string, bool) {
	keyword := "let"
	if b.mutable {
		keyword = "var"
	}
	switch b.typ {
	case bufferType:
		if v.asBuffer() == nil {
			return nil, false
		}
		return exportBufferStatements(name, keyword, &v.asBuffer().Buffer), true
	}
	if kind, inner, ok := collectionInner(b.typ); ok && kind == "Array" {
		return s.exportArray(name, keyword, b.typ, inner, v)
	}
	if elemType, ok := setTypes(b.typ); ok {
		return s.exportSet(name, keyword, b.typ, elemType, v)
	}
	literal, ok := s.literal(v, b.typ)
	if !ok {
		return nil, false
	}
	return []string{keyword + " " + name + ": " + exportTypeName(b.typ) + " = " + literal}, true
}

// exportBufferChunk bounds one bytes.from-list literal in a binary buffer's
// reconstruction, keeping each statement's list small.
const exportBufferChunk = 4096

// exportBufferStatements reconstructs a Buffer losslessly: text buffers stay
// readable as one buffer.add-line per \n-delimited segment (a trailing
// newline keeps its empty last segment, the empty-line marker is one empty
// add-line, and an untouched buffer emits nothing); bytes that are not
// valid UTF-8 append in chunks through buffer.append-bytes.
func exportBufferStatements(name, keyword string, b *zhexrt.Buffer) []string {
	statements := []string{keyword + " " + name + ": Buffer = buffer.new()"}
	data := zhexrt.BufferData(b)
	text, valid := zhexrt.UTF8DecodeStrict(data)
	if valid {
		if len(data) == 0 && !zhexrt.BufferEmptyLine(b) {
			return statements
		}
		for _, line := range strings.Split(text, "\n") {
			statements = append(statements, "buffer.add-line("+name+", "+strconv.Quote(line)+")")
		}
		return statements
	}
	for start := 0; start < len(data); start += exportBufferChunk {
		end := start + exportBufferChunk
		if end > len(data) {
			end = len(data)
		}
		parts := make([]string, 0, end-start)
		for _, by := range data[start:end] {
			parts = append(parts, strconv.Itoa(int(by)))
		}
		statements = append(statements, "buffer.append-bytes("+name+", bytes.from-list(["+strings.Join(parts, ", ")+"]) try)")
	}
	return statements
}

// exportArray renders an array binding as array.new with the first element as
// fill, then one indexed write per differing element, reproducing the flat
// row-major contents exactly.
func (s *Session) exportArray(name, keyword string, typ, inner valueType, v value) ([]string, bool) {
	if v.asArray() == nil {
		return nil, false
	}
	var fill string
	if len(v.asArray().items) == 0 {
		switch inner {
		case intType:
			fill = "0"
		case boolType:
			fill = "false"
		case stringType:
			fill = `""`
		case bytesType:
			fill = "bytes.empty()"
		default:
			return nil, false
		}
	} else {
		literal, ok := s.literal(v.asArray().items[0], inner)
		if !ok {
			return nil, false
		}
		fill = literal
	}
	dims := make([]string, len(v.asArray().shape))
	for i, n := range v.asArray().shape {
		dims[i] = strconv.FormatInt(n, 10)
	}
	statements := []string{keyword + " " + name + ": " + exportTypeName(typ) + " = array.new([" + strings.Join(dims, ", ") + "], " + fill + ") try"}
	for i, item := range v.asArray().items {
		literal, ok := s.literal(item, inner)
		if !ok {
			return nil, false
		}
		if literal == fill {
			continue
		}
		coords := make([]string, len(v.asArray().shape))
		n := int64(i)
		for axis := len(coords) - 1; axis >= 0; axis-- {
			coords[axis] = strconv.FormatInt(n%v.asArray().shape[axis], 10)
			n /= v.asArray().shape[axis]
		}
		statements = append(statements, name+"["+strings.Join(coords, ", ")+"] = "+literal)
	}
	return statements, true
}

// exportSet renders a Set<T> binding as set.new() followed by one set.add per
// member in insertion order.
func (s *Session) exportSet(name, keyword string, typ, elemType valueType, v value) ([]string, bool) {
	if v.asSet() == nil {
		return nil, false
	}
	statements := []string{keyword + " " + name + ": " + exportTypeName(typ) + " = set.new()"}
	for _, k := range v.asSet().rows() {
		literal, ok := s.literal(v.asSet().keyValue(k), elemType)
		if !ok {
			return nil, false
		}
		statements = append(statements, "set.add("+name+", "+literal+")")
	}
	return statements, true
}

// exportBytesChunk renders up to maxCollectionElements bytes as one lossless
// bytes.from-list expression.
func exportBytesChunk(data []byte) string {
	var b strings.Builder
	b.Grow(len("bytes.from-list([]) try") + len(data)*4)
	b.WriteString("bytes.from-list([")
	for i, c := range data {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(strconv.Itoa(int(c)))
	}
	b.WriteString("]) try")
	return b.String()
}

// literal renders a value as a Zhex expression of the given type; a Buffer
// or Array nested inside another value has no reconstruction path and rejects.
func (s *Session) literal(v value, typ valueType) (string, bool) {
	if v.asFunction() != nil {
		return "", false
	}
	switch typ {
	case intType:
		return zhexrt.Str(v.number), true
	case boolType:
		return strconv.FormatBool(v.boolean), true
	case stringType:
		return strconv.Quote(v.text), true
	case bytesType:
		if len(v.asBytes()) <= maxCollectionElements {
			return exportBytesChunk(v.asBytes()), true
		}
		var chunks []string
		for off := 0; off < len(v.asBytes()); off += maxCollectionElements {
			end := off + maxCollectionElements
			if end > len(v.asBytes()) {
				end = len(v.asBytes())
			}
			chunks = append(chunks, exportBytesChunk(v.asBytes()[off:end]))
		}
		return "bytes.concat([" + strings.Join(chunks, ", ") + "]) try", true
	case unitType, errorType, fileType, bufferType, lockType, procType, netResponseType, netStreamType:
		return "", false
	case dateType:
		return `date.parse("` + v.asMoment().Format("2006-01-02") + `") try`, true
	case timeType:
		return `time.parse("` + v.asMoment().Format("15:04:05.999999999") + `") try`, true
	case durationType:
		return "duration.new(" + zhexrt.Str(v.number) + ")", true
	case instantType:
		return `instant.parse("` + v.asMoment().UTC().Format(time.RFC3339Nano) + `") try`, true
	case timezoneType:
		if v.asZone() == nil || v.asZone().String() == "" || v.asZone().String() == "Local" {
			return "", false
		}
		return `timezone.load(` + strconv.Quote(v.asZone().String()) + `) try`, true
	case zonedType:
		civil := v.asMoment()
		if civil.Location() == nil || civil.Location().String() == "" || civil.Location().String() == "Local" {
			return "", false
		}
		return `zoned.new(date.parse("` + civil.Format("2006-01-02") + `") try, time.parse("` +
			civil.Format("15:04:05.999999999") + `") try, timezone.load(` + strconv.Quote(civil.Location().String()) + `) try)`, true
	}
	if isResult(typ) {
		return "", false
	}
	if fields, ok := inlineRecordFields(typ); ok {
		if v.asRecord() == nil {
			return "", false
		}
		parts := make([]string, len(fields))
		for i, field := range fields {
			literal, ok := s.literal(v.asRecord().fields[i], field.typ)
			if !ok {
				return "", false
			}
			parts[i] = field.name + ": " + literal
		}
		return "(" + strings.Join(parts, ", ") + ")", true
	}
	base, args, applied := typeApplication(typ)
	name := base
	if !applied {
		name = string(typ)
	}
	if kind, inner, ok := collectionInner(typ); ok && kind == "List" {
		if v.asList() == nil {
			return "", false
		}
		items := make([]string, len(v.asList().items))
		for i, item := range v.asList().items {
			literal, ok := s.literal(item, inner)
			if !ok {
				return "", false
			}
			items[i] = literal
		}
		return "[" + strings.Join(items, ", ") + "]", true
	}
	if keyType, elementType, ok := mapTypes(typ); ok {
		if v.asMap() == nil {
			return "", false
		}
		rows := v.asMap().rows()
		entries := make([]string, 0, len(rows))
		for _, entry := range rows {
			key, okKey := s.literal(v.asMap().keyValue(entry.key), keyType)
			element, okValue := s.literal(entry.value, elementType)
			if !okKey || !okValue {
				return "", false
			}
			entries = append(entries, key+": "+element)
		}
		return "{" + strings.Join(entries, ", ") + "}", true
	}
	record := s.choiceOrRecord(name)
	if record == nil {
		return "", false
	}
	if record.alias {
		return s.literal(v, record.aliasTarget)
	}
	if record.choice {
		return s.literalChoice(v, record, args, applied)
	}
	if v.asRecord() == nil || len(v.asRecord().fields) != len(record.fields) {
		return "", false
	}
	fields := make([]string, len(record.fields))
	for i, field := range record.fields {
		literal, ok := s.literal(v.asRecord().fields[i], field.typ)
		if !ok {
			return "", false
		}
		fields[i] = field.name + ": " + literal
	}
	return record.sourceName() + "(" + strings.Join(fields, ", ") + ")", true
}

// choiceOrRecord resolves a nominal type name against the session's visible
// types, then the host-predeclared Option and Json choices.
func (s *Session) choiceOrRecord(name string) *recordType {
	if record := s.records[name]; record != nil {
		return record
	}
	if name == "Option" {
		return builtinOption
	}
	if name == "Json" {
		return builtinJSON
	}
	return nil
}

// literalChoice renders a choice value as its variant constructor, applying
// the type argument to generic variant payloads (Option; Json is concrete).
func (s *Session) literalChoice(v value, record *recordType, args []valueType, applied bool) (string, bool) {
	if v.asChoice() == nil {
		return "", false
	}
	tail := v.asChoice().name[strings.LastIndex(v.asChoice().name, ".")+1:]
	variant := -1
	for i, candidate := range record.variants {
		if candidate.name == tail {
			variant = i
			break
		}
	}
	if variant < 0 || len(v.asChoice().fields) != len(record.variants[variant].fields) {
		return "", false
	}
	fields := make([]string, len(v.asChoice().fields))
	for i, field := range v.asChoice().fields {
		fieldType := record.variants[variant].fields[i].typ
		if record.typeParam != "" && applied && len(args) == 1 {
			fieldType = substituteType(fieldType, record.typeParam, args[0])
		}
		literal, ok := s.literal(field, fieldType)
		if !ok {
			return "", false
		}
		fields[i] = literal
	}
	if len(fields) == 0 {
		return record.sourceName() + "." + record.variants[variant].name, true
	}
	return record.sourceName() + "." + record.variants[variant].name + "(" + strings.Join(fields, ", ") + ")", true
}

// exportTypeName renders a canonical valueType as Zhex source type syntax,
// stripping internal std/ origin prefixes from nominal standard-module types.
func exportTypeName(typ valueType) string {
	if params, result, ok := functionTypeParts(typ); ok {
		parts := make([]string, len(params))
		for i, param := range params {
			parts[i] = exportTypeName(param)
		}
		return "(" + strings.Join(parts, ", ") + ") -> " + exportTypeName(result)
	}
	if fields, ok := inlineRecordFields(typ); ok {
		parts := make([]string, len(fields))
		for i, field := range fields {
			parts[i] = field.name + ": " + exportTypeName(field.typ)
		}
		return "(" + strings.Join(parts, ", ") + ")"
	}
	if base, args, ok := typeApplication(typ); ok {
		parts := make([]string, len(args))
		for i, arg := range args {
			parts[i] = exportTypeName(arg)
		}
		return strings.TrimPrefix(base, "std/") + "<" + strings.Join(parts, ", ") + ">"
	}
	return strings.TrimPrefix(string(typ), "std/")
}

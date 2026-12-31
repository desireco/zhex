package lang

import (
	"fmt"
	"strconv"
	"strings"
	"zhex/internal/zhexrt"
)

func formatValue(v value, typ valueType) string {
	if v.function != nil {
		name, _, _ := strings.Cut(v.function.target.text, "@")
		return fmt.Sprintf("function(%s, %d remaining)", name, len(v.function.holes))
	}
	if _, ok := inlineRecordFields(typ); ok {
		return formatInlineRecordValue(v, typ)
	}
	switch typ {
	case intType:
		return zhexrt.Str(v.number)
	case boolType:
		return strconv.FormatBool(v.boolean)
	case stringType:
		return v.text
	case bytesType:
		return zhexrt.BytesSummary(zhexrt.BytesFromBytes(v.data))
	case unitType:
		return ""
	case errorType:
		return printed(v.fault)
	case bufferType:
		return fmt.Sprintf("buffer(%d bytes)", len(zhexrt.BufferData(&v.buffer.Buffer)))
	case fileType:
		return fmt.Sprintf("file(%q)", v.file.path)
	case lockType:
		if v.memLock != nil {
			return fmt.Sprintf("lock(%q)", v.memLock.path)
		}
		if v.lock == nil {
			return `lock("")`
		}
		return fmt.Sprintf("lock(%q)", v.lock.Path())
	case netResponseType:
		return zhexrt.NetResponseSummary(v.net.response)
	case netStreamType:
		return zhexrt.NetStreamSummary(v.net.stream)
	case netListenerType:
		return fmt.Sprintf("net-listener(%d)", zhexrt.NetPort(v.net.listener).AsInt64())
	case netRequestType:
		return "net-request(" + zhexrt.NetMethod(v.net.request) + ")"
	case netResponseWriterType:
		return "net-response-writer(" + zhexrt.NetWriterState(v.net.writer) + ")"
	case procType:
		return zhexrt.ProcSummary(v.proc)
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
	if v.set != nil {
		return fmt.Sprintf("set(%d members)", len(v.set.index))
	}
	if v.mapping != nil {
		return fmt.Sprintf("map(%d entries)", len(v.mapping.index))
	}
	if v.array != nil {
		return fmt.Sprintf("array(%d elements)", len(v.array.items))
	}
	if v.list != nil {
		return fmt.Sprintf("list(%d elements)", len(v.list.items))
	}
	if v.choice != nil {
		return fmt.Sprintf("choice(%s)", v.choice.name)
	}
	if v.record != nil {
		return fmt.Sprintf("record(%s)", v.record.name)
	}
	panic(fmt.Sprintf("unchecked print type %s", typ))
}

// formatInlineRecordValue renders an inline named record in canonical field
// order; String fields stay quoted and Bool lowercase, recursively.
func formatInlineRecordValue(v value, typ valueType) string {
	fields, ok := inlineRecordFields(typ)
	if !ok || v.record == nil {
		return fmt.Sprintf("record(%s)", typ)
	}
	parts := make([]string, len(fields))
	for i, field := range fields {
		parts[i] = field.name + ": " + formatInlineFieldValue(v.record.fields[i], field.typ)
	}
	return "(" + strings.Join(parts, ", ") + ")"
}

func formatInlineFieldValue(v value, typ valueType) string {
	if _, ok := inlineRecordFields(typ); ok {
		return formatInlineRecordValue(v, typ)
	}
	switch typ {
	case intType:
		return zhexrt.Str(v.number)
	case boolType:
		return strconv.FormatBool(v.boolean)
	case stringType:
		return strconv.Quote(v.text)
	}
	if _, isSet := setTypes(typ); isSet && v.set != nil {
		return renderSet(typ, v.set)
	}
	return formatValue(v, typ)
}

// renderSet shows a set's members in insertion order inside set braces;
// String members keep quotes so the element type stays visible, the shape
// json.encode emits.
func renderSet(typ valueType, s *setValue) string {
	rows := s.rows()
	parts := make([]string, len(rows))
	for i, k := range rows {
		switch typ {
		case "Set<String>":
			parts[i] = strconv.Quote(k.text)
		case "Set<Bool>":
			parts[i] = strconv.FormatBool(k.boolean)
		default:
			parts[i] = zhexrt.Str(k.number)
		}
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

// copyDetails snapshots the details map of error.new and error.wrap, so a
// later write to the caller's map does not reach the Error.
func copyDetails(m *mapValue) map[string]string {
	rows := m.rows()
	if len(rows) == 0 {
		return nil
	}
	details := make(map[string]string, len(rows))
	for _, entry := range rows {
		details[entry.key.text] = entry.value.text
	}
	return details
}

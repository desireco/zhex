package lang

import (
	"fmt"
	"strconv"
	"strings"
	"zhex/internal/zhexrt"
)

func formatValue(v value, typ valueType) string {
	if v.asFunction() != nil {
		name, _, _ := strings.Cut(v.asFunction().target.text, "@")
		return fmt.Sprintf("function(%s, %d remaining)", name, len(v.asFunction().holes))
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
		return zhexrt.BytesSummary(zhexrt.BytesFromBytes(v.asBytes()))
	case unitType:
		return ""
	case errorType:
		return printed(v.asFault())
	case bufferType:
		return fmt.Sprintf("buffer(%d bytes)", len(zhexrt.BufferData(&v.asBuffer().Buffer)))
	case fileType:
		return fmt.Sprintf("file(%q)", v.asFile().path)
	case lockType:
		if v.asMemLock() != nil {
			return fmt.Sprintf("lock(%q)", v.asMemLock().path)
		}
		if v.asLock() == nil {
			return `lock("")`
		}
		return fmt.Sprintf("lock(%q)", v.asLock().Path())
	case netResponseType:
		return zhexrt.NetResponseSummary(v.asNet().response)
	case netStreamType:
		return zhexrt.NetStreamSummary(v.asNet().stream)
	case netListenerType:
		return fmt.Sprintf("net-listener(%d)", zhexrt.NetPort(v.asNet().listener).AsInt64())
	case netRequestType:
		return "net-request(" + zhexrt.NetMethod(v.asNet().request) + ")"
	case netResponseWriterType:
		return "net-response-writer(" + zhexrt.NetWriterState(v.asNet().writer) + ")"
	case procType:
		return zhexrt.ProcSummary(v.asProc())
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
	if v.asSet() != nil {
		return fmt.Sprintf("set(%d members)", len(v.asSet().index))
	}
	if v.asMap() != nil {
		return fmt.Sprintf("map(%d entries)", len(v.asMap().index))
	}
	if v.asArray() != nil {
		return fmt.Sprintf("array(%d elements)", len(v.asArray().items))
	}
	if v.asList() != nil {
		return fmt.Sprintf("list(%d elements)", len(v.asList().items))
	}
	if v.asChoice() != nil {
		return fmt.Sprintf("choice(%s)", v.asChoice().name)
	}
	if v.asRecord() != nil {
		return fmt.Sprintf("record(%s)", v.asRecord().name)
	}
	panic(fmt.Sprintf("unchecked print type %s", typ))
}

// formatInlineRecordValue renders an inline named record in canonical field
// order; String fields stay quoted and Bool lowercase, recursively.
func formatInlineRecordValue(v value, typ valueType) string {
	fields, ok := inlineRecordFields(typ)
	if !ok || v.asRecord() == nil {
		return fmt.Sprintf("record(%s)", typ)
	}
	parts := make([]string, len(fields))
	for i, field := range fields {
		parts[i] = field.name + ": " + formatInlineFieldValue(v.asRecord().fields[i], field.typ)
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
	if _, isSet := setTypes(typ); isSet && v.asSet() != nil {
		return renderSet(typ, v.asSet())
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

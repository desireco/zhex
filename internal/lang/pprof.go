package lang

import (
	"compress/gzip"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"
)

// pprofSample aggregates one distinct call stack (leaf first) for --profile=pprof.
type pprofSample struct {
	frames         []profileKey
	calls          int64
	selfNs         int64
	selfAllocs     int64
	selfAllocBytes int64
}

func stackSampleKey(leaf profileKey, callers []profileFrame) string {
	var b strings.Builder
	writeKey := func(k profileKey) {
		b.WriteString(k.word)
		b.WriteByte(0)
		b.WriteString(k.file)
		b.WriteByte(0)
		b.WriteString(strconv.Itoa(k.line))
		b.WriteByte(1)
	}
	writeKey(leaf)
	for i := len(callers) - 1; i >= 0; i-- {
		writeKey(callers[i].key)
	}
	return b.String()
}

// writePprof serializes call-stack samples into a standard gzipped
// perftools.profiles.Profile protobuf readable by `go tool pprof`.
func writePprof(out io.Writer, start time.Time, samples map[string]*pprofSample) error {
	stringsList := []string{""}
	stringIdx := map[string]int64{"": 0}
	intern := func(s string) int64 {
		if idx, ok := stringIdx[s]; ok {
			return idx
		}
		idx := int64(len(stringsList))
		stringsList = append(stringsList, s)
		stringIdx[s] = idx
		return idx
	}

	type funcEntry struct {
		id  uint64
		key profileKey
	}
	var funcs []funcEntry
	funcID := map[profileKey]uint64{}
	internFunc := func(k profileKey) uint64 {
		if id, ok := funcID[k]; ok {
			return id
		}
		id := uint64(len(funcs) + 1)
		funcs = append(funcs, funcEntry{id: id, key: k})
		funcID[k] = id
		intern(k.word)
		intern(k.file)
		return id
	}

	// Stable ordering for deterministic protobuf output.
	keys := make([]string, 0, len(samples))
	for k := range samples {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var proto []byte

	// Field 1: sample_type (calls/count, cpu/nanoseconds, allocs/count, alloc_space/bytes).
	for _, st := range [][2]string{
		{"calls", "count"},
		{"cpu", "nanoseconds"},
		{"allocs", "count"},
		{"alloc_space", "bytes"},
	} {
		var vt []byte
		vt = appendInt64Field(vt, 1, intern(st[0]))
		vt = appendInt64Field(vt, 2, intern(st[1]))
		proto = appendBytesField(proto, 1, vt)
	}

	// Field 2: sample (location_id leaf-first, values).
	for _, k := range keys {
		s := samples[k]
		var locIDs []uint64
		for _, f := range s.frames {
			locIDs = append(locIDs, internFunc(f))
		}
		var sb []byte
		sb = appendPackedUint64Field(sb, 1, locIDs)
		sb = appendPackedInt64Field(sb, 2, []int64{s.calls, s.selfNs, s.selfAllocs, s.selfAllocBytes})
		proto = appendBytesField(proto, 2, sb)
	}

	// Field 4: location (one location per function/declaration site).
	for _, f := range funcs {
		var line []byte
		line = appendUint64Field(line, 1, f.id)
		if f.key.line > 0 {
			line = appendInt64Field(line, 2, int64(f.key.line))
		}
		var loc []byte
		loc = appendUint64Field(loc, 1, f.id)
		loc = appendBytesField(loc, 4, line)
		proto = appendBytesField(proto, 4, loc)
	}

	// Field 5: function.
	for _, f := range funcs {
		var fn []byte
		fn = appendUint64Field(fn, 1, f.id)
		fn = appendInt64Field(fn, 2, intern(f.key.word))
		fn = appendInt64Field(fn, 3, intern(f.key.word))
		if f.key.file != "" {
			fn = appendInt64Field(fn, 4, intern(f.key.file))
		}
		if f.key.line > 0 {
			fn = appendInt64Field(fn, 5, int64(f.key.line))
		}
		proto = appendBytesField(proto, 5, fn)
	}

	// Field 6: string_table.
	for _, s := range stringsList {
		proto = appendBytesField(proto, 6, []byte(s))
	}

	// Field 9: time_nanos, Field 10: duration_nanos.
	proto = appendInt64Field(proto, 9, start.UnixNano())
	dur := time.Since(start).Nanoseconds()
	if dur < 0 {
		dur = 0
	}
	proto = appendInt64Field(proto, 10, dur)

	gz := gzip.NewWriter(out)
	if _, err := gz.Write(proto); err != nil {
		_ = gz.Close()
		return err
	}
	return gz.Close()
}

func appendVarint(b []byte, v uint64) []byte {
	for v >= 0x80 {
		b = append(b, byte(v)|0x80)
		v >>= 7
	}
	return append(b, byte(v))
}

func appendTag(b []byte, field uint64, wire uint64) []byte {
	return appendVarint(b, (field<<3)|wire)
}

func appendUint64Field(b []byte, field uint64, v uint64) []byte {
	b = appendTag(b, field, 0)
	return appendVarint(b, v)
}

func appendInt64Field(b []byte, field uint64, v int64) []byte {
	b = appendTag(b, field, 0)
	return appendVarint(b, uint64(v))
}

func appendBytesField(b []byte, field uint64, data []byte) []byte {
	b = appendTag(b, field, 2)
	b = appendVarint(b, uint64(len(data)))
	return append(b, data...)
}

func appendPackedUint64Field(b []byte, field uint64, vals []uint64) []byte {
	var buf []byte
	for _, v := range vals {
		buf = appendVarint(buf, v)
	}
	return appendBytesField(b, field, buf)
}

func appendPackedInt64Field(b []byte, field uint64, vals []int64) []byte {
	var buf []byte
	for _, v := range vals {
		buf = appendVarint(buf, uint64(v))
	}
	return appendBytesField(b, field, buf)
}

package lang

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"
	"zhex/internal/zhexrt"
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

// ProfileMode selects the profiler output format.
type ProfileMode string

const (
	ProfileNone  ProfileMode = ""      // profiling off (zero cost)
	ProfileText  ProfileMode = "text"  // human-readable per-word table
	ProfileJSON  ProfileMode = "json"  // JSON array of per-word rows
	ProfilePprof ProfileMode = "pprof" // gzipped pprof protobuf for go tool pprof
)

type profileKey struct {
	word string
	file string
	line int
}

// profileRow is one word's aggregated timing and allocation record in --profile / --profile=json.
type profileRow struct {
	Word       string `json:"word"`
	File       string `json:"file"`
	Line       int    `json:"line"`
	Calls      int64  `json:"calls"`
	Allocs     int64  `json:"allocs"`
	AllocBytes int64  `json:"alloc_bytes"`
	SelfNs     int64  `json:"self_ns"`
	TotalNs    int64  `json:"total_ns"`
}

type profileFrame struct {
	key            profileKey
	start          time.Time
	childNs        int64
	allocs         int64
	selfAllocs     int64
	allocBytes     int64
	selfAllocBytes int64
}

type profiler struct {
	out    io.Writer
	mode   ProfileMode
	start  time.Time
	stack  []profileFrame
	rows   map[profileKey]*profileRow
	active map[profileKey]int
	stacks map[string]*pprofSample // populated only for ProfilePprof
}

func newProfiler(out io.Writer, mode ProfileMode) *profiler {
	if out == nil || mode == ProfileNone {
		return nil
	}
	p := &profiler{
		out:    out,
		mode:   mode,
		start:  time.Now(),
		rows:   make(map[profileKey]*profileRow),
		active: make(map[profileKey]int),
	}
	if mode == ProfilePprof {
		p.stacks = make(map[string]*pprofSample)
	}
	return p
}

func (p *profiler) push(word, file string, line int) {
	key := profileKey{word: word, file: file, line: line}
	p.active[key]++
	p.stack = append(p.stack, profileFrame{
		key:   key,
		start: time.Now(),
	})
}

func (p *profiler) alloc(count, bytes int64) {
	if len(p.stack) > 0 {
		top := &p.stack[len(p.stack)-1]
		top.allocs += count
		top.selfAllocs += count
		top.allocBytes += bytes
		top.selfAllocBytes += bytes
	}
}

func (p *profiler) pop() {
	n := len(p.stack)
	if n == 0 {
		return
	}
	frame := p.stack[n-1]
	p.stack = p.stack[:n-1]

	elapsed := time.Since(frame.start).Nanoseconds()
	if elapsed < 0 {
		elapsed = 0
	}
	self := elapsed - frame.childNs
	if self < 0 {
		self = 0
	}

	row := p.rows[frame.key]
	if row == nil {
		row = &profileRow{
			Word: frame.key.word,
			File: frame.key.file,
			Line: frame.key.line,
		}
		p.rows[frame.key] = row
	}
	row.Calls++
	row.SelfNs += self

	if p.stacks != nil {
		skey := stackSampleKey(frame.key, p.stack)
		sample := p.stacks[skey]
		if sample == nil {
			frames := make([]profileKey, 0, len(p.stack)+1)
			frames = append(frames, frame.key)
			for i := len(p.stack) - 1; i >= 0; i-- {
				frames = append(frames, p.stack[i].key)
			}
			sample = &pprofSample{frames: frames}
			p.stacks[skey] = sample
		}
		sample.calls++
		sample.selfNs += self
		sample.selfAllocs += frame.selfAllocs
		sample.selfAllocBytes += frame.selfAllocBytes
	}

	p.active[frame.key]--
	if p.active[frame.key] == 0 {
		row.TotalNs += elapsed
		row.Allocs += frame.allocs
		row.AllocBytes += frame.allocBytes
	}
	if len(p.stack) > 0 {
		p.stack[len(p.stack)-1].childNs += elapsed
		p.stack[len(p.stack)-1].allocs += frame.allocs
		p.stack[len(p.stack)-1].allocBytes += frame.allocBytes
	}
}

func (p *profiler) finish() {
	if p == nil || p.out == nil {
		return
	}
	for len(p.stack) > 0 {
		p.pop()
	}
	rows := make([]profileRow, 0, len(p.rows))
	for _, row := range p.rows {
		rows = append(rows, *row)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].SelfNs != rows[j].SelfNs {
			return rows[i].SelfNs > rows[j].SelfNs
		}
		if rows[i].TotalNs != rows[j].TotalNs {
			return rows[i].TotalNs > rows[j].TotalNs
		}
		if rows[i].Calls != rows[j].Calls {
			return rows[i].Calls > rows[j].Calls
		}
		return rows[i].Word < rows[j].Word
	})

	// A profiling sink is observational: write errors or panics never fail a run.
	func() {
		defer func() { _ = recover() }()
		if p.mode == ProfilePprof {
			_ = writePprof(p.out, p.start, p.stacks)
			return
		}
		if p.mode == ProfileJSON {
			data, err := json.Marshal(rows)
			if err != nil {
				return
			}
			_, _ = p.out.Write(append(data, '\n'))
			return
		}
		fmt.Fprintf(p.out, "%8s %10s %10s %10s %10s  %s\n", "calls", "allocs", "bytes", "self µs", "total µs", "word")
		for _, row := range rows {
			fmt.Fprintf(p.out, "%8d %10d %10d %10d %10d  %s\n", row.Calls, row.Allocs, row.AllocBytes, row.SelfNs/1000, row.TotalNs/1000, row.Word)
		}
	}()
}

// allocValueBytes returns a deterministic byte-size estimate for a freshly
// allocated Zhex value (strings use exact byte length; collections and records
// use fixed per-slot sizes so counts stay identical across platforms).
func allocValueBytes(v value) int64 {
	const (
		slotBytes = 16
		mapEntry  = 32
	)
	if v.asResult() != nil {
		if v.asResult().err == nil {
			return allocValueBytes(v.asResult().value)
		}
		return slotBytes
	}
	if v.asList() != nil {
		return int64(len(v.asList().items)) * slotBytes
	}
	if v.asMap() != nil {
		return int64(len(v.asMap().index)) * mapEntry
	}
	if v.asArray() != nil {
		return int64(len(v.asArray().items)) * slotBytes
	}
	if v.asSet() != nil {
		return int64(len(v.asSet().index)) * slotBytes
	}
	if v.asRecord() != nil {
		return int64(len(v.asRecord().fields)) * slotBytes
	}
	if v.asChoice() != nil {
		return int64(len(v.asChoice().fields)) * slotBytes
	}
	if v.asBuffer() != nil {
		return slotBytes + int64(len(zhexrt.BufferData(&v.asBuffer().Buffer)))
	}
	if v.asBytes() != nil {
		return int64(len(v.asBytes()))
	}
	if v.text != "" {
		return int64(len(v.text))
	}
	return 0
}

// allocatingBuiltins lists host operations that construct a fresh heap-backed
// string or collection value per call. Counted deterministically only when
// --profile is active.
var allocatingBuiltins = map[string]bool{
	"int.to-string":             true,
	"text.reverse":              true,
	"text.upper":                true,
	"text.lower":                true,
	"text.trim":                 true,
	"text.slice":                true,
	"text.replace":              true,
	"text.replace-once":         true,
	"text.between":              true,
	"text.split":                true,
	"text.lines":                true,
	"text.join":                 true,
	"text.to-code-points":       true,
	"text.from-code-points":     true,
	"text.repeat":               true,
	"text.pad-left":             true,
	"text.pad-right":            true,
	"text.wrap":                 true,
	"text.insert":               true,
	"text.remove":               true,
	"text.sentences":            true,
	"bytes.from-list":           true,
	"bytes.to-list":             true,
	"bytes.concat":              true,
	"bytes.from-utf8":           true,
	"bytes.to-utf8":             true,
	"bytes.to-utf8-lossy":       true,
	"file.read-bytes":           true,
	"file.read-lossy":           true,
	"file.open-bytes":           true,
	"file.read-chunk":           true,
	"list.new":                  true,
	"list.slice":                true,
	"list.concat":               true,
	"list.reverse":              true,
	"list.unique":               true,
	"list.map":                  true,
	"list.filter":               true,
	"list.try-map":              true,
	"list.map-indexed":          true,
	"list.zip-with":             true,
	"list.sort":                 true,
	"list.sort-by":              true,
	"list.sort-with":            true,
	"set.new":                   true,
	"set.values":                true,
	"map.keys":                  true,
	"map.values":                true,
	"array.new":                 true,
	"buffer.new":                true,
	"buffer.to-text":            true,
	"buffer.to-bytes":           true,
	"buffer.to-text-lossy":      true,
	"json.encode":               true,
	"json.parse":                true,
	"json.at":                   true,
	"json.list":                 true,
	"json.decode":               true,
	"console.args":              true,
	"console.options":           true,
	"xml.decode":                true,
	"net.headers":               true,
	"net.read-line":             true,
	"net.read-chunk":            true,
	"encoding.base64-encode":    true,
	"encoding.base64-decode":    true,
	"encoding.base64url-encode": true,
	"encoding.base64url-decode": true,
	"encoding.hex-encode":       true,
	"encoding.hex-decode":       true,
	"encoding.url-encode":       true,
	"encoding.url-decode":       true,
	"encoding.form-encode":      true,
	"encoding.form-decode":      true,
	"hash.sha256":               true,
	"hash.hmac-sha256":          true,
	"random.secure-bytes":       true,
	"random.uuid":               true,
}

func wordProfileName(w *word) string {
	if w.module != "" {
		return w.module + "." + w.shown()
	}
	return w.shown()
}

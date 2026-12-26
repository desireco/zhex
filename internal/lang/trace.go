package lang

import (
	"encoding/json"
	"fmt"
	"sort"
	"time"
)

// Trace step events per docs/diagnostics-plan.md Part 4 Phase A and
// docs/performance-plan.md Phase 2: one JSON object per line, fields in
// declaration order, with monotonic t (microseconds since run start).

type wordCallEvent struct {
	Event string   `json:"event"`
	Word  string   `json:"word"`
	File  string   `json:"file"`
	Line  int      `json:"line"`
	Args  []string `json:"args"`
	T     int64    `json:"t"`
}

type bindingEvent struct {
	Event string `json:"event"`
	Name  string `json:"name"`
	Value string `json:"value"`
	File  string `json:"file"`
	Line  int    `json:"line"`
	T     int64  `json:"t"`
}

// valueEvent is the shared shape of the flow-step, with-step, and word-return events.
type valueEvent struct {
	Event string `json:"event"`
	Word  string `json:"word"`
	Value string `json:"value"`
	File  string `json:"file"`
	Line  int    `json:"line"`
	T     int64  `json:"t"`
}

// deferEvent is the shared shape of the defer-push and defer-run events (#348).
type deferEvent struct {
	Event string `json:"event"`
	Word  string `json:"word"`
	File  string `json:"file"`
	Line  int    `json:"line"`
	T     int64  `json:"t"`
}

type traceCountKey struct {
	event string
	word  string
}

type traceCountRow struct {
	Event string `json:"event"`
	Word  string `json:"word"`
	N     int    `json:"n"`
}

type traceCountSummary struct {
	Event  string          `json:"event"`
	Counts []traceCountRow `json:"counts"`
}

func (r *runtime) traceElapsed() int64 {
	if r.traceStart.IsZero() {
		return 0
	}
	return time.Since(r.traceStart).Microseconds()
}

func (r *runtime) countTraceEvent(event, word string) {
	if r.traceCounts == nil {
		r.traceCounts = make(map[traceCountKey]int)
	}
	r.traceCounts[traceCountKey{event: event, word: word}]++
}

// traceWordCall reports a program-word invocation after its arguments are
// evaluated. A flow step passes the flowing value without argument
// expressions, so its static type falls back to the call's input type.
func (r *runtime) traceWordCall(x *expression, args []value) {
	if r.trace == nil {
		return
	}
	name := qualifiedName(x)
	if r.traceMode == TraceCount {
		r.countTraceEvent("word-call", name)
		return
	}
	rendered := make([]string, len(args))
	for i, a := range args {
		typ := x.inputType
		if x.word != nil && i < len(x.word.params) {
			typ = x.word.params[i].typ
		} else if i < len(x.args) {
			typ = x.args[i].typ
		}
		rendered[i] = formatValue(a, typ)
	}
	r.emit(wordCallEvent{Event: "word-call", Word: name, File: x.pos.file, Line: x.pos.line, Args: rendered, T: r.traceElapsed()})
}

func (r *runtime) traceBinding(pos position, b *binding, v value) {
	if r.trace == nil || r.traceMode == TraceWords {
		return
	}
	if r.traceMode == TraceCount {
		r.countTraceEvent("binding", b.name)
		return
	}
	r.emit(bindingEvent{Event: "binding", Name: b.name, Value: traceValue(v, b.typ), File: pos.file, Line: pos.line, T: r.traceElapsed()})
}

// traceValue renders a value for the event stream. A binding without postfix
// try holds a Result; those render as ok(inner) or err(message) — message
// only, single line — per the agent-facing event vocabulary.
func traceValue(v value, typ valueType) string {
	if typ == "" {
		return ""
	}
	inner, ok := resultInner(typ)
	if !ok {
		return formatValue(v, typ)
	}
	if v.result.err != nil {
		message := printed(v.result.err)
		if d, ok := v.result.err.(*diagnostic); ok {
			message = d.message
		}
		return fmt.Sprintf("err(%q)", message)
	}
	return fmt.Sprintf("ok(%q)", formatValue(v.result.value, inner))
}

func (r *runtime) traceFlowStep(x *expression, v value) {
	if r.trace == nil {
		return
	}
	name := qualifiedName(x)
	if r.traceMode == TraceCount {
		r.countTraceEvent("flow-step", name)
		return
	}
	r.emit(valueEvent{Event: "flow-step", Word: name, Value: formatValue(v, x.inputType), File: x.pos.file, Line: x.pos.line, T: r.traceElapsed()})
}

// traceWithStep reports a with block's step: like a flow step, but the value
// is always the block's fixed seed.
func (r *runtime) traceWithStep(x *expression, v value) {
	if r.trace == nil {
		return
	}
	name := qualifiedName(x)
	if r.traceMode == TraceCount {
		r.countTraceEvent("with-step", name)
		return
	}
	r.emit(valueEvent{Event: "with-step", Word: name, Value: formatValue(v, x.inputType), File: x.pos.file, Line: x.pos.line, T: r.traceElapsed()})
}

func (r *runtime) traceBuiltinCall(x *expression, args []value) {
	if r.trace == nil {
		return
	}
	if r.traceMode == TraceCount {
		r.countTraceEvent("word-call", x.text)
		return
	}
	// The details of error.new and error.wrap stay out of the stream, as a
	// host error's details do: they may hold sensitive values (#396).
	switch x.text {
	case "error.new":
		args = args[:2]
	case "error.wrap":
		args = args[:3]
	}
	rendered := make([]string, len(args))
	fnParams, _, isFn := functionTypeParts(x.typ)
	// Runtime argument i lines up with the checked expression x.args[i] for
	// both direct calls and flow steps: a flow step's prepended flow-value
	// expression at x.args[0] is the piped seed at runtime index 0. Trailing
	// constant defaults the runtime appended have no checked expression, so
	// they render from the builtin's signature (the check words' empty label,
	// resolved by special case, renders as the empty String it is). The
	// earlier length heuristic mistook an appended default for a piped seed
	// and shifted every following argument's type by one.
	for i, a := range args {
		var typ valueType
		switch {
		case isFn && i < len(fnParams):
			typ = fnParams[i]
		case i < len(x.args):
			typ = x.args[i].typ
		case len(builtinTrailingDefaults[x.text].values) > 0:
			if signature, ok := inferenceBuiltins[x.text]; ok && i < len(signature.params) {
				typ = signature.params[i]
			} else {
				typ = stringType
			}
		}
		rendered[i] = traceValue(a, typ)
	}
	r.emit(wordCallEvent{Event: "word-call", Word: x.text, File: x.pos.file, Line: x.pos.line, Args: rendered, T: r.traceElapsed()})
}

func (r *runtime) traceBuiltinReturn(x *expression, v value) {
	if r.trace == nil {
		return
	}
	if r.traceMode == TraceCount {
		r.countTraceEvent("word-return", x.text)
		return
	}
	typ := x.typ
	if _, res, ok := functionTypeParts(typ); ok {
		typ = res
	}
	r.emit(valueEvent{Event: "word-return", Word: x.text, Value: traceValue(v, typ), File: x.pos.file, Line: x.pos.line, T: r.traceElapsed()})
}

func (r *runtime) traceWordReturn(w *word, v value) {
	if r.trace == nil {
		return
	}
	name := w.shown()
	if w.module != "" {
		name = w.module + "." + name
	}
	if r.traceMode == TraceCount {
		r.countTraceEvent("word-return", name)
		return
	}
	r.emit(valueEvent{Event: "word-return", Word: name, Value: traceValue(v, w.result), File: w.pos.file, Line: w.pos.line, T: r.traceElapsed()})
}

// traceDefer reports a defer statement's registration (defer-push, after the
// eager capture) and its invocation at word exit (defer-run, before the
// call): word is the deferred target — qualified word, builtin, or binding.
func (r *runtime) traceDefer(event string, pos position, word string) {
	if r.trace == nil {
		return
	}
	if r.traceMode == TraceCount {
		r.countTraceEvent(event, word)
		return
	}
	r.emit(deferEvent{Event: event, Word: word, File: pos.file, Line: pos.line, T: r.traceElapsed()})
}

// flushTraceCounts writes the aggregated count summary when TraceCount is active.
func (r *runtime) flushTraceCounts() {
	if r.trace == nil || r.traceMode != TraceCount {
		return
	}
	rows := make([]traceCountRow, 0, len(r.traceCounts))
	for k, n := range r.traceCounts {
		rows = append(rows, traceCountRow{Event: k.event, Word: k.word, N: n})
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].N != rows[j].N {
			return rows[i].N > rows[j].N
		}
		if rows[i].Event != rows[j].Event {
			return rows[i].Event < rows[j].Event
		}
		return rows[i].Word < rows[j].Word
	})
	if r.traceReportJSON {
		r.emit(traceCountSummary{Event: "trace-count", Counts: rows})
		return
	}
	func() {
		defer func() { _ = recover() }()
		fmt.Fprintf(r.trace, "%-12s %8s  %s\n", "event", "n", "word")
		for _, row := range rows {
			fmt.Fprintf(r.trace, "%-12s %8d  %s\n", row.Event, row.N, row.Word)
		}
	}()
}

// qualifiedName names a call for the event stream: a module's word carries
// its module prefix; everything else keeps the name as written.
func qualifiedName(x *expression) string {
	if x.word != nil && x.word.module != "" {
		return x.word.module + "." + x.word.shown()
	}
	if x.word != nil && x.word.field != "" {
		return x.word.field
	}
	return x.text
}

// shortcut: trace write errors are dropped — tracing must never fail a run.
func (r *runtime) emit(event any) {
	line, err := json.Marshal(event)
	if err != nil {
		return
	}
	// A tracing sink is observational: even a panicking host writer must not
	// change the program's result or prevent resource unwinding.
	func() {
		defer func() { _ = recover() }()
		_, _ = r.trace.Write(append(line, '\n'))
	}()
}

package lang

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strconv"
	"sync/atomic"
	"time"
	"zhex/internal/zhexrt"
)

type partialValue struct {
	target *expression
	values []value
	holes  []int
	source *expression // the partial a constant holds, for the compilers (#542)
}

const maxCollectionElements = 1000000

type listValue struct {
	items  []value
	active int
}

type choiceValue struct {
	name    string
	variant int
	fields  []value
}

type arrayValue struct {
	shape  []int64
	items  []value
	active int
}

type recordValue struct {
	name   string
	fields []value
}

// bufferValue is a pointer in value, so names alias one buffer. The bytes
// live in the shared zhexrt.Buffer (#342), so the interpreter and the
// native target run one byte-backed implementation.
type bufferValue struct{ zhexrt.Buffer }

// fileValue keeps the handle so close can release it; closed makes close
// idempotent and read-after-close a file-read failure. mode is the
// handle's read mode (fileModeLine or fileModeBytes, see files.go); eof is
// the sticky end of file of the handle's read word, and readErr byte mode's
// recorded read failure.
type fileValue struct {
	path      string
	handle    *os.File
	memReader io.Reader
	reader    *bufio.Reader
	closed    bool
	mode      fileMode
	eof       bool
	readErr   error
}

type errorOccurrence struct {
	reported bool
	id       string
}

type inputResult struct {
	value value
	err   error
}

// ExitError requests a deliberate program exit; embedders choose how to apply it.
type ExitError struct{ Status int }

func (e *ExitError) Error() string { return fmt.Sprintf("program requested exit status %d", e.Status) }

type returnValue struct{ result value }

func (r *returnValue) Error() string { return "return" }

// breakSignal and continueSignal unwind break and continue to the
// innermost enclosing loop statement (#347); every other construct
// forwards them like returnValue, and loop statements catch their own.
type breakSignal struct{}

func (b *breakSignal) Error() string { return "break" }

type continueSignal struct{}

func (c *continueSignal) Error() string { return "continue" }

var (
	errBreakSignal    = &breakSignal{}
	errContinueSignal = &continueSignal{}
)

// propagation crosses nested blocks but is caught by the current word or runner.
type propagation struct {
	cause    error
	boundary position
}

func (p *propagation) Error() string { return p.cause.Error() }
func unwrapPropagation(err error) error {
	if p, ok := err.(*propagation); ok {
		return p.cause
	}
	return err
}

// frame holds local binding values for one word call, program body, or REPL
// session. Checked word and program bodies index directly into slots (sliced
// from runtime.frameStack with zero heap allocation); REPL sessions, defer
// catch handlers, and default expressions fall back to extras.
type frame struct {
	slots  []value
	extras map[*binding]value
}

func (f *frame) get(b *binding) value {
	if s := b.slot; uint(s) < uint(len(f.slots)) {
		return f.slots[s]
	}
	return f.extras[b]
}

func (f *frame) set(b *binding, v value) {
	if s := b.slot; uint(s) < uint(len(f.slots)) {
		f.slots[s] = v
		return
	}
	if f.extras == nil {
		f.extras = make(map[*binding]value)
	}
	f.extras[b] = v
}

// deferredCall is one executed defer statement (#348): the call expression
// with its eagerly evaluated arguments, the callee closure value when the
// call invokes a binding, an optional catch expression whose handler bindings
// were snapshotted at defer time, and the statement's position for tracing.
type deferredCall struct {
	call     *expression
	args     []value
	callee   *partialValue
	catch    *expression
	captures []deferredCapture
	pos      position
}

type deferredCapture struct {
	binding *binding
	value   value
}

type runtime struct {
	input           *bufio.Reader
	output          io.Writer
	diagnostics     io.Writer
	trace           io.Writer // nil disables the JSONL step-event stream
	traceMode       TraceMode
	traceReportJSON bool
	traceStart      time.Time
	traceCounts     map[traceCountKey]int
	prof            *profiler  // nil disables profiling (zero cost)
	heartbeat       *heartbeat // nil disables periodic heartbeats (zero cost)
	depth           int
	defaultDepth    int
	args            []string
	records         map[string]*recordType
	defers          []deferredCall // active deferred calls, LIFO; nil until a defer executes
	clock           *time.Time     // the time check.clock set for this test; nil reads the real clock
	memfs           *memFS         // the in-memory filesystem check.files set for this test; nil uses real disk
	cancel          *zhexrt.Cancel
	stop            *atomic.Bool // set when a bounded replay runs out of time; nil in ordinary runs
	syncInput       bool         // program read-line stays synchronous with no line pump (the interactive REPL's editor owns the terminal); waits like duration.sleep still see cancel
	pump            *pumpSlot
	inputIsStdin    bool          // r.input wraps the process's standard input
	rawInput        *bufio.Reader // optional underlying raw stream for terminal.read-key (interactive REPL)
	argStack        []value       // reusable operand stack for call arguments
	frameStack      []value       // reusable local-slot stack for word/program frames
	retVal          returnValue   // reusable sentinel for early return unwinding
	printBuf        []byte        // reusable scratch buffer for print lines
}

// Run checks a file before executing it against the supplied console streams.
func Run(file, source string, input io.Reader, output io.Writer) error {
	return RunWithTrace(file, source, input, output, nil)
}

// RunWithTrace is Run with JSONL step events written to trace; nil trace
// leaves the run identical to Run.
func RunWithTrace(file, source string, input io.Reader, output, trace io.Writer) error {
	return RunWithArgs(file, source, input, output, trace, nil)
}

// RunWithArgs is RunWithTrace with the program's command-line arguments,
// readable through console.arg and console.args-count.
func RunWithArgs(file, source string, input io.Reader, output, trace io.Writer, args []string) error {
	return RunWithModules(file, source, input, output, trace, args, nil)
}

// RunWithModules is RunWithArgs for multi-file programs: resolve supplies
// each use directive's module, following the sibling <name>.zhex convention.
func RunWithModules(file, source string, input io.Reader, output, trace io.Writer, args []string, resolve func(name string) (ModuleSource, bool)) error {
	return RunWithModulesOptions(file, source, input, output, RunOptions{Trace: trace, Args: args}, resolve)
}

// RunWithModulesOptions compiles and runs modules with optional reporting and diagnostic output.
func RunWithModulesOptions(file, source string, input io.Reader, output io.Writer, options RunOptions, resolve func(name string) (ModuleSource, bool)) error {
	p, err := CompileModules(file, source, resolve)
	if err != nil {
		return err
	}
	return p.RunWithOptions(input, output, options)
}

// Run executes an already checked program with fresh local state.
func (p *Program) Run(input io.Reader, output io.Writer) error {
	return p.RunWithTrace(input, output, nil)
}

// RunWithTrace executes like Run and writes step events to trace when non-nil.
func (p *Program) RunWithTrace(input io.Reader, output, trace io.Writer) error {
	return p.RunWithArgs(input, output, trace, nil)
}

// RunWithArgs executes like RunWithTrace with the program's arguments.
func (p *Program) RunWithArgs(input io.Reader, output, trace io.Writer, args []string) error {
	return p.RunWithOptions(input, output, RunOptions{Trace: trace, Args: args})
}

// RunWithOptions executes a checked program with optional host reporting.
func (p *Program) RunWithOptions(input io.Reader, output io.Writer, options RunOptions) error {
	reader, ok := input.(*bufio.Reader)
	if !ok {
		reader = bufio.NewReader(input)
	}
	diagnostics := options.Diagnostics
	if diagnostics == nil {
		diagnostics = io.Discard
	}
	if options.Cost != nil {
		FormatCostNotes(options.Cost, p.CostNotes(), options.CostJSON)
	}
	hb := newHeartbeat(options.Heartbeat, options.HeartbeatInterval)
	if hb != nil {
		defer hb.stop()
	}
	// The terminal safety net: cooked mode is restored on every exit path —
	// normal return, diagnostic, ExitError, and panic unwinding.
	defer zhexrt.RestoreTerminalBestEffort()
	r := runtime{
		input:           reader,
		output:          output,
		diagnostics:     diagnostics,
		trace:           options.Trace,
		traceMode:       options.TraceMode,
		traceReportJSON: options.TraceReportJSON,
		prof:            newProfiler(options.Profile, options.ProfileMode),
		heartbeat:       hb,
		args:            options.Args,
		records:         programRecords(p),
		cancel:          options.Cancel,
		inputIsStdin:    input == os.Stdin,
	}
	defer func() {
		if r.pump != nil && r.pump.pump != nil {
			r.pump.pump.Close()
		}
	}()
	if r.trace != nil {
		r.traceStart = time.Now()
		if r.traceMode == TraceCount {
			r.traceCounts = make(map[traceCountKey]int)
		}
	}
	var err error
	if len(p.body) == 0 {
		err = r.runEntryMain(p)
	} else {
		frameBase := r.pushFrame(p.slotCount)
		var env frame
		if p.slotCount > 0 {
			env.slots = r.frameStack[frameBase : frameBase+p.slotCount : frameBase+p.slotCount]
		}
		_, err = r.block(p.body, &env)
		r.popFrame(frameBase)
	}
	// Top-level defers run at script exit, before a pending failure is
	// reported; a defer's own failure replaces it (#348).
	err = r.drainDefers(0, err)
	r.prof.finish()
	r.flushTraceCounts()
	err = unwrapPropagation(err)
	return annotateSource(err, p.sources)
}

// entryMainWord returns the entry file's reserved zero-argument main word
// (#134) when the top level has no statements; module words and a main beside
// top-level statements never qualify. The checker rejects parameters on it.
func entryMainWord(p *Program) *word {
	if len(p.body) != 0 {
		return nil
	}
	for _, w := range p.words {
		if w.name == "main" && len(w.params) == 0 && w.module == "" {
			return w
		}
	}
	return nil
}

// runEntryMain invokes main as the program's body. A failing Result reports
// exactly like a top-level try, so it propagates to the boundary below.
func (r *runtime) runEntryMain(p *Program) error {
	w := entryMainWord(p)
	if w == nil {
		return nil
	}
	v, err := r.call(&expression{kind: "call", text: w.name, word: w, pos: w.pos}, nil)
	if err != nil {
		return err
	}
	if v.asResult() != nil && v.asResult().err != nil {
		return &propagation{cause: v.asResult().err, boundary: w.pos}
	}
	return nil
}

func (r *runtime) block(body []*statement, env *frame) (value, error) {
	var result value
	for _, s := range body {
		var err error
		result, err = r.statement(s, env)
		if err != nil {
			return value{}, err
		}
	}
	return result, nil
}

func (r *runtime) statement(s *statement, env *frame) (value, error) {
	op := s.op
	if op == stmtUnresolved {
		op = stmtOpFor(s.kind)
		s.op = op
	}
	switch op {
	case stmtExpression:
		return r.expression(s.expr, env)
	case stmtLet, stmtVar, stmtAssign:
		v, err := r.expression(s.expr, env)
		if err != nil {
			return value{}, err
		}
		env.set(s.binding, v)
		if r.trace != nil {
			r.traceBinding(s.pos, s.binding, v)
		}
		return value{}, nil
	case stmtIf:
		v, err := r.expression(s.expr, env)
		if err != nil {
			return value{}, err
		}
		if v.boolean {
			return r.block(s.body, env)
		}
		return r.block(s.otherwise, env)
	case stmtReturn:
		if s.expr == nil {
			r.retVal.result = value{}
			return value{}, &r.retVal
		}
		v, err := r.expression(s.expr, env)
		if err != nil {
			return value{}, err
		}
		r.retVal.result = v
		return value{}, &r.retVal
	case stmtFor:
		v, err := r.expression(s.expr, env)
		if err != nil {
			return value{}, err
		}
		end, step, err := r.rangeEndStep(s.end, s.step, env)
		if err != nil {
			return value{}, err
		}
		if (s.step == nil || step == zhexrt.I64(1)) && v.number.Fits64() && end.Fits64() {
			start, limit := v.number.AsInt64(), end.AsInt64()
			slot := s.binding.slot
			useSlot := uint(slot) < uint(len(env.slots))
			for i := start; i < limit; i++ {
				if r.stop != nil && r.stop.Load() {
					return value{}, errReplayStopped
				}
				iv := value{number: zhexrt.I64(i)}
				if useSlot {
					env.slots[slot] = iv
				} else {
					env.set(s.binding, iv)
				}
				if r.trace != nil {
					r.traceBinding(s.pos, s.binding, iv)
				}
				if _, err := r.block(s.body, env); err != nil {
					if _, ok := err.(*breakSignal); ok {
						break
					}
					if _, ok := err.(*continueSignal); !ok {
						return value{}, err
					}
				}
			}
			return value{}, nil
		}
		for n := v.number; rangeHas(n, end, step); {
			if r.stop != nil && r.stop.Load() {
				return value{}, errReplayStopped
			}
			env.set(s.binding, value{number: n})
			if r.trace != nil {
				r.traceBinding(s.pos, s.binding, value{number: n})
			}
			if _, err := r.block(s.body, env); err != nil {
				if _, ok := err.(*breakSignal); ok {
					break
				}
				if _, ok := err.(*continueSignal); !ok {
					return value{}, err
				}
			}
			next, ok := rangeNext(n, step)
			if !ok {
				break
			}
			n = next
		}
		return value{}, nil
	case stmtWhile:
		v, err := r.expression(s.expr, env)
		if err != nil {
			return value{}, err
		}
		for v.boolean {
			if r.stop != nil && r.stop.Load() {
				return value{}, errReplayStopped
			}
			if _, err := r.block(s.body, env); err != nil {
				if _, ok := err.(*breakSignal); ok {
					break
				}
				if _, ok := err.(*continueSignal); ok {
					v, err = r.expression(s.expr, env)
					if err != nil {
						return value{}, err
					}
					continue
				}
				return value{}, err
			}
			v, err = r.expression(s.expr, env)
			if err != nil {
				return value{}, err
			}
		}
		return value{}, nil
	case stmtForCollection:
		v, err := r.expression(s.expr, env)
		if err != nil {
			return value{}, err
		}
		return r.forCollection(s, v, env)
	case stmtForLines:
		v, err := r.expression(s.expr, env)
		if err != nil {
			return value{}, err
		}
		return r.forLines(s, v.text, env)
	case stmtForConsole:
		return r.forConsole(s, env)
	case stmtLetPattern:
		v, err := r.expression(s.expr, env)
		if err != nil {
			return value{}, err
		}
		fields := v.asRecord().fields
		for i := range s.pattern {
			entry := &s.pattern[i]
			fieldVal := fields[entry.index]
			env.set(entry.binding, fieldVal)
			if r.trace != nil {
				r.traceBinding(entry.bindingPos, entry.binding, fieldVal)
			}
		}
		return value{}, nil
	case stmtFlow:
		v, err := r.expression(s.expr, env)
		if err != nil {
			return value{}, err
		}
		seed := v
		for _, step := range s.steps {
			if r.trace != nil {
				if s.with != "" {
					r.traceWithStep(step, seed)
				} else {
					r.traceFlowStep(step, v)
				}
			}
			if err := r.callee(step, env); err != nil {
				return value{}, err
			}
			var callable *partialValue
			if step.binding != nil {
				callable = env.get(step.binding).asFunction()
			}
			first := v
			if s.with != "" {
				first = seed
			}
			n := len(step.args)
			base := r.pushArgs(n)
			if step.normalized && n > 0 && step.args[0].kind == "flow-value" {
				r.argStack[base] = first
				for k, src := range step.sourceArgs {
					if src.kind == "flow-value" || src.kind == "hole" {
						continue
					}
					item, err := r.expression(src, env)
					if err != nil {
						r.popArgs(base)
						return value{}, err
					}
					r.argStack[base+step.sourceParams[k]] = item
				}
				if err := r.fillCallDefaultsAt(step, base); err != nil {
					r.popArgs(base)
					return value{}, err
				}
			} else {
				r.argStack[base] = first
				for i, arg := range step.args[1:] {
					if arg.kind == "hole" {
						continue
					}
					item, err := r.expression(arg, env)
					if err != nil {
						r.popArgs(base)
						return value{}, err
					}
					r.argStack[base+1+i] = item
				}
			}
			args := r.argStack[base : base+n : base+n]
			v, err = r.invoke(step, args, callable)
			r.popArgs(base)
			if err != nil {
				return value{}, err
			}
			if step.propagate {
				if v.asResult().err != nil {
					return value{}, &propagation{cause: v.asResult().err, boundary: step.pos}
				}
				v = v.asResult().value
			}
		}
		return v, nil
	case stmtDefer:
		if err := r.pushDefer(s, env); err != nil {
			return value{}, err
		}
		return value{}, nil
	case stmtBreak:
		return value{}, errBreakSignal
	case stmtContinue:
		return value{}, errContinueSignal
	case stmtPass:
		return value{}, nil
	}
	return value{}, nil
}

func collectLimitError(pos position) error {
	return errorAt(pos, CodeCollectionLimit, "collect exceeds element limit")
}

// forCollection runs a collection for-in loop in its own frame so statement()
// carries no defer overhead on the hot path.
func (r *runtime) forCollection(s *statement, v value, env *frame) (value, error) {
	if m := v.asMap(); m != nil {
		m.active++
		defer func() { m.active-- }()
		for _, entry := range m.rows() {
			if r.stop != nil && r.stop.Load() {
				return value{}, errReplayStopped
			}
			first := entry.value
			if s.secondBinding != nil {
				first = m.keyValue(entry.key)
				env.set(s.secondBinding, entry.value)
				if r.trace != nil {
					r.traceBinding(s.pos, s.secondBinding, entry.value)
				}
			}
			env.set(s.binding, first)
			if r.trace != nil {
				r.traceBinding(s.pos, s.binding, first)
			}
			if _, err := r.block(s.body, env); err != nil {
				if _, ok := err.(*breakSignal); ok {
					break
				}
				if _, ok := err.(*continueSignal); ok {
					continue
				}
				return value{}, err
			}
		}
		return value{}, nil
	}
	var items []value
	l := v.asList()
	var arr *arrayValue
	if l != nil {
		l.active++
		defer func() { l.active-- }()
		items = l.items
	} else {
		arr = v.asArray()
		arr.active++
		defer func() { arr.active-- }()
		items = arr.items
	}
	for index, item := range items {
		if r.stop != nil && r.stop.Load() {
			return value{}, errReplayStopped
		}
		first := item
		if s.secondBinding != nil {
			if l != nil {
				first = value{number: zhexrt.I64(int64(index))}
			} else {
				coords := make([]value, len(arr.shape))
				n := int64(index)
				for i := len(coords) - 1; i >= 0; i-- {
					coords[i] = value{number: zhexrt.I64(n % arr.shape[i])}
					n /= arr.shape[i]
				}
				first = listVal(&listValue{items: coords})
			}
			env.set(s.secondBinding, item)
			if r.trace != nil {
				r.traceBinding(s.pos, s.secondBinding, item)
			}
		}
		env.set(s.binding, first)
		if r.trace != nil {
			r.traceBinding(s.pos, s.binding, first)
		}
		if _, err := r.block(s.body, env); err != nil {
			if _, ok := err.(*breakSignal); ok {
				break
			}
			if _, ok := err.(*continueSignal); ok {
				continue
			}
			return value{}, err
		}
	}
	return value{}, nil
}

// forLines runs a file.stream loop in its own frame so statement() carries no
// defer overhead on the hot path.
func (r *runtime) forLines(s *statement, path string, env *frame) (value, error) {
	if err := streamBoundary(s.pos); err != nil {
		return value{}, err
	}
	var f *fileValue
	var err error
	if r.memfs != nil {
		f, err = r.memfs.openFile(s.pos, path, fileModeLine)
	} else {
		f, err = openFile(s.pos, path)
	}
	if err != nil {
		if d, ok := err.(*diagnostic); ok {
			d.operation = "file.stream"
		}
		return value{}, err
	}
	defer f.close()
	for {
		if r.stop != nil && r.stop.Load() {
			return value{}, errReplayStopped
		}
		line, ok, err := f.nextLine(s.pos)
		if err != nil {
			if d, ok := err.(*diagnostic); ok {
				d.operation = "file.stream"
			}
			return value{}, err
		}
		if !ok {
			return value{}, nil
		}
		env.set(s.binding, value{text: line})
		if r.trace != nil {
			r.traceBinding(s.pos, s.binding, value{text: line})
		}
		if _, err := r.block(s.body, env); err != nil {
			if _, ok := err.(*breakSignal); ok {
				return value{}, nil
			}
			if _, ok := err.(*continueSignal); ok {
				continue
			}
			return value{}, err
		}
	}
}

// pushDefer registers one executed defer statement: supplied arguments and
// omitted word defaults evaluate eagerly in source order, the callee closure
// value (when the call invokes a binding) and the catch handler's enclosing
// bindings are snapshotted now, and the call itself runs at the enclosing
// word's exit (#348).
func (r *runtime) pushDefer(s *statement, env *frame) error {
	call := s.expr
	var catch *expression
	if call != nil && call.kind == "catch" {
		catch = call
		call = call.left
	}
	if err := r.callee(call, env); err != nil {
		return err
	}
	stackArgs, base, err := r.evalCallArgs(call, env)
	if err != nil {
		return err
	}
	var args []value
	if len(stackArgs) > 0 {
		args = make([]value, len(stackArgs))
		copy(args, stackArgs)
	}
	r.popArgs(base)
	if call.word != nil {
		// Omitted word defaults evaluate eagerly with the supplied
		// arguments, in the same declaring-module environment r.call uses,
		// so nothing is re-evaluated at word exit (#348). Ordinary calls
		// keep lazy defaults.
		for i := len(args); i < len(call.word.params); i++ {
			v, err := r.expression(call.word.params[i].defaultExpr, &frame{})
			if err != nil {
				return err
			}
			args = append(args, v)
		}
	}
	d := deferredCall{call: call, args: args, catch: catch, pos: s.pos}
	if call.binding != nil {
		d.callee = env.get(call.binding).asFunction()
	}
	for _, b := range s.deferCaptures {
		d.captures = append(d.captures, deferredCapture{binding: b, value: env.get(b)})
	}
	r.defers = append(r.defers, d)
	if r.trace != nil {
		r.traceDefer("defer-push", s.pos, qualifiedName(call))
	}
	return nil
}

// runDeferred invokes one registered call and drops its plain result; a
// failing Result runs the catch handler with the snapshotted bindings and
// the error binding, if the defer carries one.
func (r *runtime) runDeferred(d deferredCall) error {
	if r.trace != nil {
		r.traceDefer("defer-run", d.pos, qualifiedName(d.call))
	}
	var v value
	var err error
	if d.call.binding != nil {
		v, err = r.invoke(d.call, d.args, d.callee)
	} else {
		v, err = r.call(d.call, d.args)
	}
	if err != nil {
		return err
	}
	if d.catch == nil || v.asResult() == nil || v.asResult().err == nil {
		return nil // a plain value, or a handled Result's success, drops
	}
	handler := frame{extras: make(map[*binding]value, len(d.captures)+1)}
	for _, c := range d.captures {
		handler.extras[c.binding] = c.value
	}
	if d.catch.binding != nil {
		handler.extras[d.catch.binding] = faultVal(v.asResult().err)
	}
	_, err = r.block(d.catch.handler, &handler)
	return err
}

// forConsole runs a console.lines loop: one line of the shared input per pass,
// read only when the pass starts, so whatever the loop leaves stays for a
// later read-line or loop. As with file.stream, a failed read is a hard
// diagnostic, and so is a cancellation.
func (r *runtime) forConsole(s *statement, env *frame) (value, error) {
	stop := func(err *zhexrt.Error) (value, error) {
		err.Operation = "console.lines"
		return value{}, fromRT(err)
	}
	for {
		var line string
		var err error
		cancelled := r.cancel != nil && r.cancel.Pending()
		if !cancelled {
			line, err, cancelled = r.readInput(s.source)
		}
		if cancelled {
			if r.cancel != nil {
				r.cancel.Consume()
			}
			return stop(zhexrt.CancelledError(rtPos(s.pos), "console.lines"))
		}
		line, ok, failed := zhexrt.InputLine(rtPos(s.pos), line, err)
		if failed != nil {
			return stop(failed)
		}
		if !ok {
			if zhexrt.InputCutOff(r.cancel) {
				r.cancel.Consume()
				return stop(zhexrt.CancelledError(rtPos(s.pos), "console.lines"))
			}
			return value{}, nil
		}
		env.set(s.binding, value{text: line})
		if r.trace != nil {
			r.traceBinding(s.pos, s.binding, value{text: line})
		}
		if _, err := r.block(s.body, env); err != nil {
			if _, ok := err.(*breakSignal); ok {
				return value{}, nil
			}
			if _, ok := err.(*continueSignal); ok {
				continue
			}
			return value{}, err
		}
	}
}

// drainDefers runs the defers registered at or after mark in LIFO order and
// truncates the stack, clearing popped entries so their captured references
// release. All active defers run even if one fails; a defer's own failure
// replaces the pending result or earlier failure — last-run failure wins,
// matching Go's panic replacement (#348).
func (r *runtime) drainDefers(mark int, pending error) error {
	for len(r.defers) > mark {
		last := len(r.defers) - 1
		d := r.defers[last]
		r.defers[last] = deferredCall{}
		r.defers = r.defers[:last]
		if err := r.runDeferred(d); err != nil {
			pending = err
		}
	}
	return pending
}

func (r *runtime) evalCollect(x *expression, env *frame) (value, error) {
	items := make([]value, 0)
	if err := r.evalCollectEntries(x.entries, env, &items); err != nil {
		return value{}, err
	}
	if r.prof != nil {
		r.prof.alloc(1, int64(len(items))*16)
	}
	return listVal(&listValue{items: items}), nil
}

func (r *runtime) evalCollectEntries(entries []*collectEntry, env *frame, items *[]value) error {
	for _, e := range entries {
		switch e.kind {
		case "expression":
			v, err := r.expression(e.expr, env)
			if err != nil {
				return err
			}
			if len(*items) >= maxCollectionElements {
				return collectLimitError(e.expr.pos)
			}
			*items = append(*items, v)
		case "splice":
			src, err := r.expression(e.expr, env)
			if err != nil {
				return err
			}
			if len(src.asList().items) > maxCollectionElements-len(*items) {
				return collectLimitError(e.expr.pos)
			}
			*items = append(*items, src.asList().items...)
		case "if":
			cond, err := r.expression(e.expr, env)
			if err != nil {
				return err
			}
			branch := e.body
			if !cond.boolean {
				branch = e.otherwise
			}
			if err := r.evalCollectEntries(branch, env, items); err != nil {
				return err
			}
		case "for":
			if err := r.evalCollectFor(e, env, items); err != nil {
				return err
			}
		}
	}
	return nil
}

// rangeEndStep evaluates a range's end and step once (the start is already
// evaluated by the caller), defaulting the step to 1 and failing range-step
// on a zero step before any iteration.
func (r *runtime) rangeEndStep(endExpr, stepExpr *expression, env *frame) (i128, i128, error) {
	end, err := r.expression(endExpr, env)
	if err != nil {
		return i128{}, i128{}, err
	}
	step := zhexrt.I64(1)
	if stepExpr != nil {
		v, err := r.expression(stepExpr, env)
		if err != nil {
			return i128{}, i128{}, err
		}
		if zhexrt.Cmp(v.number, zhexrt.I64(0)) == 0 {
			return i128{}, i128{}, errorAt(stepExpr.pos, CodeRangeStep, "range step must not be 0")
		}
		step = v.number
	}
	return end.number, step, nil
}

func rangeHas(n, end, step i128) bool {
	if zhexrt.Cmp(step, zhexrt.I64(0)) > 0 {
		return zhexrt.Cmp(n, end) < 0
	}
	return zhexrt.Cmp(n, end) > 0
}

// rangeNext advances n by step; stepping past the edge of Int ends the loop
// there instead of overflowing.
func rangeNext(n, step i128) (i128, bool) {
	next, overflow := zhexrt.AddOvf(n, step)
	return next, !overflow
}

func (r *runtime) evalCollectFor(e *collectEntry, env *frame, items *[]value) error {
	v, err := r.expression(e.expr, env)
	if err != nil {
		return err
	}
	if e.rangeEnd != nil {
		end, step, err := r.rangeEndStep(e.rangeEnd, e.rangeStep, env)
		if err != nil {
			return err
		}
		if (e.rangeStep == nil || step == zhexrt.I64(1)) && v.number.Fits64() && end.Fits64() {
			start, limit := v.number.AsInt64(), end.AsInt64()
			slot := e.binding.slot
			useSlot := uint(slot) < uint(len(env.slots))
			for i := start; i < limit; i++ {
				if r.stop != nil && r.stop.Load() {
					return errReplayStopped
				}
				iv := value{number: zhexrt.I64(i)}
				if useSlot {
					env.slots[slot] = iv
				} else {
					env.set(e.binding, iv)
				}
				if r.trace != nil {
					r.traceBinding(e.pos, e.binding, iv)
				}
				if err := r.evalCollectEntries(e.body, env, items); err != nil {
					return err
				}
			}
			return nil
		}
		for n := v.number; rangeHas(n, end, step); {
			if r.stop != nil && r.stop.Load() {
				return errReplayStopped
			}
			env.set(e.binding, value{number: n})
			if r.trace != nil {
				r.traceBinding(e.pos, e.binding, value{number: n})
			}
			if err := r.evalCollectEntries(e.body, env, items); err != nil {
				return err
			}
			next, ok := rangeNext(n, step)
			if !ok {
				break
			}
			n = next
		}
		return nil
	}
	if v.asMap() != nil {
		m := v.asMap()
		m.active++
		defer func() { m.active-- }()
		for _, entry := range m.rows() {
			if r.stop != nil && r.stop.Load() {
				return errReplayStopped
			}
			first := entry.value
			if e.secondBinding != nil {
				first = m.keyValue(entry.key)
				env.set(e.secondBinding, entry.value)
				if r.trace != nil {
					r.traceBinding(e.pos, e.secondBinding, entry.value)
				}
			}
			env.set(e.binding, first)
			if r.trace != nil {
				r.traceBinding(e.pos, e.binding, first)
			}
			if err := r.evalCollectEntries(e.body, env, items); err != nil {
				return err
			}
		}
		return nil
	}
	var sourceItems []value
	if v.asList() != nil {
		v.asList().active++
		defer func() { v.asList().active-- }()
		sourceItems = v.asList().items
	} else if v.asArray() != nil {
		v.asArray().active++
		defer func() { v.asArray().active-- }()
		sourceItems = v.asArray().items
	} else {
		return errorAt(e.pos, CodeUnsupportedCode, "collect for requires a List, Array, or Map")
	}
	for index, item := range sourceItems {
		if r.stop != nil && r.stop.Load() {
			return errReplayStopped
		}
		first := item
		if e.secondBinding != nil {
			if v.asList() != nil {
				first = value{number: zhexrt.I64(int64(index))}
			} else {
				coords := make([]value, len(v.asArray().shape))
				n := int64(index)
				for i := len(v.asArray().shape) - 1; i >= 0; i-- {
					coords[i] = value{number: zhexrt.I64(n % v.asArray().shape[i])}
					n /= v.asArray().shape[i]
				}
				first = listVal(&listValue{items: coords})
			}
			env.set(e.secondBinding, item)
			if r.trace != nil {
				r.traceBinding(e.pos, e.secondBinding, item)
			}
		}
		env.set(e.binding, first)
		if r.trace != nil {
			r.traceBinding(e.pos, e.binding, first)
		}
		if err := r.evalCollectEntries(e.body, env, items); err != nil {
			return err
		}
	}
	return nil
}

func (r *runtime) expression(x *expression, env *frame) (value, error) {
	op := x.op
	if op == exprUnresolved {
		op = exprOpFor(x.kind, x.text)
		x.op = op
	}
	switch op {
	case exprInt:
		return value{number: x.number}, nil
	case exprBoolTrue:
		return value{boolean: true}, nil
	case exprBoolFalse:
		return value{}, nil
	case exprString:
		return value{text: x.text}, nil
	case exprName:
		if x.record != nil && x.record.choice {
			return choiceVal(&choiceValue{name: x.record.sourceName() + "." + x.record.variants[x.variant].name, variant: x.variant}), nil
		}
		if x.constDecl != nil {
			return constUse(x), nil
		}
		v := env.get(x.binding)
		for _, index := range x.fields {
			v = v.asRecord().fields[index]
		}
		return v, nil
	case exprBinary:
		left, err := r.expression(x.left, env)
		if err != nil {
			return value{}, err
		}
		bop := x.bop
		if bop == binUnresolved {
			bop = binOpFor(x)
			x.bop = bop
		}
		if bop == binAnd && !left.boolean {
			return left, nil
		}
		if bop == binOr && left.boolean {
			return left, nil
		}
		right, err := r.expression(x.right, env)
		if err != nil {
			return value{}, err
		}
		v, err := binaryOp(x, bop, left, right, r.records)
		if err == nil && r.prof != nil && (bop == binAddStr || bop == binAddStrMixed) {
			r.prof.alloc(1, int64(len(v.text)))
		}
		if d, ok := err.(*diagnostic); ok && d.operation == "" {
			d.operation = x.text
		}
		return v, err
	case exprCall:
		if x.callFast {
			return r.callUserFast(x, env)
		}
		if err := r.callee(x, env); err != nil {
			return value{}, err
		}
		var callable *partialValue
		if x.binding != nil {
			callable = env.get(x.binding).asFunction()
		}
		if x.partial {
			args := make([]value, len(x.args))
			if len(x.sourceArgs) > 0 {
				for k, src := range x.sourceArgs {
					if src.kind == "hole" || src.kind == "flow-value" {
						continue
					}
					v, err := r.expression(src, env)
					if err != nil {
						return value{}, err
					}
					args[x.sourceParams[k]] = v
				}
			} else {
				for i, arg := range x.args {
					if arg.kind == "hole" || arg.kind == "default" {
						continue
					}
					v, err := r.expression(arg, env)
					if err != nil {
						return value{}, err
					}
					args[i] = v
				}
			}
			return r.invoke(x, args, callable)
		}
		args, base, err := r.evalCallArgs(x, env)
		if err != nil {
			return value{}, err
		}
		res, err := r.invoke(x, args, callable)
		r.popArgs(base)
		return res, err
	case exprField:
		v, err := r.expression(x.left, env)
		if err != nil {
			return value{}, err
		}
		for _, index := range x.fields {
			v = v.asRecord().fields[index]
		}
		return v, nil
	case exprIndex, exprIndexWrite:
		isWrite := op == exprIndexWrite
		idx := x
		if isWrite {
			idx = x.left
		}
		receiver, err := r.expression(idx.left, env)
		if err != nil {
			return value{}, err
		}
		var firstKey value
		var firstIndex i128
		var idxBuf [4]i128
		var indices []i128
		if len(idx.args) == 1 {
			v, err := r.expression(idx.args[0], env)
			if err != nil {
				return value{}, err
			}
			firstKey = v
			firstIndex = v.number
		} else {
			if len(idx.args) <= len(idxBuf) {
				indices = idxBuf[:len(idx.args)]
			} else {
				indices = make([]i128, len(idx.args))
			}
			for i, arg := range idx.args {
				v, err := r.expression(arg, env)
				if err != nil {
					return value{}, err
				}
				indices[i] = v.number
			}
		}
		var item value
		if isWrite {
			item, err = r.expression(x.right, env)
			if err != nil {
				return value{}, err
			}
		}
		if idx.left.typ == bytesType {
			if isWrite {
				return value{}, withHint(errorAt(x.pos, CodeArgumentType, "Bytes is immutable and cannot be assigned by index"), "build a new Bytes with bytes.concat or bytes.slice")
			}
			res := zhexrt.BytesAt(rtPos(x.pos), zhexrt.BytesFromBytes(receiver.asBytes()), firstIndex)
			if !x.checkedIndex {
				if res.Err != nil {
					return value{}, fromRT(res.Err)
				}
				return value{number: res.Value}, nil
			}
			result := resultVal(&inputResult{})
			if res.Err != nil {
				result.asResult().err = fromRT(res.Err)
			} else {
				result.asResult().value = value{number: res.Value}
			}
			return result, nil
		}
		if m := receiver.asMap(); m != nil {
			if isWrite {
				if err := m.guard(x.pos, "map.set"); err != nil {
					return value{}, err
				}
				m.put(firstKey, item)
				return value{}, nil
			}
			return m.lookup(firstKey), nil
		}
		if l := receiver.asList(); l != nil {
			if isWrite {
				if l.active > 0 {
					return plainWriteResult(failedCollection(x.pos, CodeCollectionIterating, "list.set", "collection is being iterated", nil))
				}
				pos, ok := resolveIndex(firstIndex, int64(len(l.items)))
				if !ok {
					return plainWriteResult(failedCollection(x.pos, CodeListRange, "list.set", "list index is out of range", map[string]string{"index": zhexrt.Str(firstIndex), "length": strconv.Itoa(len(l.items))}))
				}
				l.items[pos] = item
				return value{}, nil
			}
			if !x.checkedIndex {
				pos, ok := resolveIndex(firstIndex, int64(len(l.items)))
				if !ok {
					return plainReadResult(failedCollection(x.pos, CodeListRange, "list.index", "list index is out of range", map[string]string{"index": zhexrt.Str(firstIndex), "length": strconv.Itoa(len(l.items))}))
				}
				return l.items[pos], nil
			}
			return listRead(x.pos, l, firstIndex), nil
		}
		if indices == nil {
			idxBuf[0] = firstIndex
			indices = idxBuf[:1]
		}
		if isWrite {
			return arrayWritePlain(x.pos, receiver.asArray(), indices, item)
		}
		if !x.checkedIndex {
			return arrayIndexPlain(x.pos, receiver.asArray(), indices)
		}
		return arrayIndex(x.pos, receiver.asArray(), indices, value{}, false), nil
	case exprUnaryNot:
		v, err := r.expression(x.left, env)
		if err != nil {
			return value{}, err
		}
		return value{boolean: !v.boolean}, nil
	case exprUnaryNeg:
		v, err := r.expression(x.left, env)
		if err != nil {
			return value{}, err
		}
		n, ok := zhexrt.NegOvf(v.number)
		if !ok {
			d := errorAt(x.pos, CodeIntegerOverflow, "integer overflow").(*diagnostic)
			d.operation = x.text
			return value{}, d
		}
		return value{number: n}, nil
	case exprTry:
		v, err := r.expression(x.left, env)
		if err != nil {
			return value{}, err
		}
		if v.asResult().err != nil {
			return value{}, &propagation{cause: v.asResult().err, boundary: x.pos}
		}
		return v.asResult().value, nil
	case exprCatch:
		v, err := r.expression(x.left, env)
		if err != nil {
			return value{}, err
		}
		if _, ok := optionInner(x.left.typ); ok {
			if v.asChoice() != nil && v.asChoice().variant == 1 {
				return v.asChoice().fields[0], nil
			}
			return r.block(x.handler, env)
		}
		if v.asResult().err == nil {
			return v.asResult().value, nil
		}
		if x.binding != nil {
			env.set(x.binding, faultVal(v.asResult().err))
		}
		return r.block(x.handler, env)
	case exprMatch:
		subject, err := r.expression(x.left, env)
		if err != nil {
			return value{}, err
		}
		var pairsBuf [4]boundValue
		for _, arm := range x.arms {
			pairs := pairsBuf[:0]
			matched := false
			for pi := range arm.patterns {
				if r.patternMatches(&arm.patterns[pi], subject, &pairs) {
					matched = true
					break
				}
			}
			if matched {
				for _, pair := range pairs {
					env.set(pair.b, pair.v)
					if r.trace != nil {
						r.traceBinding(arm.pos, pair.b, pair.v)
					}
				}
				return r.block(arm.body, env)
			}
		}
		return value{}, errorAt(x.pos, CodeUnsupportedCode, "unmatched choice")
	case exprIs:
		subject, err := r.expression(x.left, env)
		if err != nil {
			return value{}, err
		}
		var pairsBuf [4]boundValue
		pairs := pairsBuf[:0]
		if !r.patternMatches(&x.arms[0].patterns[0], subject, &pairs) {
			return value{}, nil
		}
		for _, pair := range pairs {
			env.set(pair.b, pair.v)
			if r.trace != nil {
				r.traceBinding(x.arms[0].pos, pair.b, pair.v)
			}
		}
		return value{boolean: true}, nil
	case exprList:
		items := make([]value, len(x.args))
		for i, item := range x.args {
			var err error
			items[i], err = r.expression(item, env)
			if err != nil {
				return value{}, err
			}
		}
		if r.prof != nil {
			r.prof.alloc(1, int64(len(items))*16)
		}
		return listVal(&listValue{items: items}), nil
	case exprMap:
		keyType, _, _ := mapTypes(x.typ)
		m := &mapValue{keyType: keyType, index: make(map[mapKey]int)}
		for i := 0; i < len(x.args); i += 2 {
			k, err := r.expression(x.args[i], env)
			if err != nil {
				return value{}, err
			}
			v, err := r.expression(x.args[i+1], env)
			if err != nil {
				return value{}, err
			}
			m.put(k, v)
		}
		if r.prof != nil {
			r.prof.alloc(1, int64(len(m.index))*32)
		}
		return mapVal(m), nil
	case exprSlice:
		receiver, err := r.expression(x.left, env)
		if err != nil {
			return value{}, err
		}
		start := zhexrt.I64(0)
		if x.args[0] != nil {
			v, err := r.expression(x.args[0], env)
			if err != nil {
				return value{}, err
			}
			start = v.number
		}
		var end i128
		hasEnd := false
		if x.args[1] != nil {
			v, err := r.expression(x.args[1], env)
			if err != nil {
				return value{}, err
			}
			end = v.number
			hasEnd = true
		}
		if x.left.typ == bytesType {
			data := zhexrt.BytesFromBytes(receiver.asBytes())
			if hasEnd {
				return bytesVal(zhexrt.BytesData(zhexrt.BytesSlice(data, start, end))), nil
			}
			return bytesVal(zhexrt.BytesData(zhexrt.BytesSliceFrom(data, start))), nil
		}
		return listSlice(receiver.asList(), start, end, hasEnd), nil
	case exprInlineRecord:
		fields := make([]value, len(x.args))
		for i, arg := range x.args {
			item, err := r.expression(arg, env)
			if err != nil {
				return value{}, err
			}
			index := i
			if i < len(x.argFields) {
				index = x.argFields[i]
			}
			fields[index] = item
		}
		if r.prof != nil {
			r.prof.alloc(1, int64(len(fields))*16)
		}
		return recordVal(&recordValue{name: string(x.typ), fields: fields}), nil
	case exprRecordWith:
		v, err := r.expression(x.left, env)
		if err != nil {
			return value{}, err
		}
		// The receiver evaluates once; then each new value, in the order
		// written. Fields not named keep their values, sharing lists and
		// maps with the old record exactly as a constructor does.
		fields := append([]value(nil), v.asRecord().fields...)
		for i, arg := range x.args {
			newValue, err := r.expression(arg, env)
			if err != nil {
				return value{}, err
			}
			fields[x.argFields[i]] = newValue
		}
		if r.prof != nil {
			r.prof.alloc(1, int64(len(fields))*16)
		}
		return recordVal(&recordValue{name: v.asRecord().name, fields: fields}), nil
	case exprCollect:
		return r.evalCollect(x, env)
	case exprStatementValue:
		return r.statement(x.statement, env)
	}
	return value{}, errorAt(x.pos, CodeUnsupportedCode, "unsupported expression")
}

// invoke resolves a checked callable binding without introducing a dispatch
// chain: re-partial application updates the original closure's slots.
func (r *runtime) invoke(x *expression, args []value, closure *partialValue) (value, error) {
	if x.binding == nil {
		return r.call(x, args)
	}
	if closure == nil {
		return value{}, errorAt(x.pos, CodeUnsupportedCode, "missing function value")
	}
	values := append([]value(nil), closure.values...)
	var remaining []int
	for i, pos := range closure.holes {
		if x.args[i].kind == "hole" {
			remaining = append(remaining, pos)
		} else {
			values[pos] = args[i]
		}
	}
	if len(remaining) != 0 {
		return functionVal(&partialValue{target: closure.target, values: values, holes: remaining}), nil
	}
	target := *closure.target
	target.pos, target.end = x.pos, x.end
	if err := r.fillCallDefaults(&target, values); err != nil {
		return value{}, err
	}
	return r.call(&target, values)
}

// callFunction invokes a captured function value with every hole filled; the
// checker guarantees the argument count matches the holes.
func (r *runtime) callFunction(fn *partialValue, pos position, args ...value) (value, error) {
	values := append([]value(nil), fn.values...)
	for i, at := range fn.holes {
		values[at] = args[i]
	}
	target := *fn.target
	target.pos, target.end = pos, pos
	if err := r.fillCallDefaults(&target, values); err != nil {
		return value{}, err
	}
	return r.call(&target, values)
}

func (r *runtime) pushArgs(n int) int {
	base := len(r.argStack)
	if n == 0 {
		return base
	}
	need := base + n
	if cap(r.argStack) >= need {
		r.argStack = r.argStack[:need]
	} else {
		newCap := cap(r.argStack) * 2
		if newCap < need {
			newCap = need
		}
		if newCap < 16 {
			newCap = 16
		}
		grown := make([]value, need, newCap)
		copy(grown, r.argStack)
		r.argStack = grown
	}
	return base
}

func (r *runtime) popArgs(base int) {
	if len(r.argStack) > base {
		clear(r.argStack[base:])
		r.argStack = r.argStack[:base]
	}
}

func (r *runtime) pushFrame(n int) int {
	base := len(r.frameStack)
	if n == 0 {
		return base
	}
	need := base + n
	if cap(r.frameStack) >= need {
		r.frameStack = r.frameStack[:need]
	} else {
		newCap := cap(r.frameStack) * 2
		if newCap < need {
			newCap = need
		}
		if newCap < 16 {
			newCap = 16
		}
		grown := make([]value, need, newCap)
		copy(grown, r.frameStack)
		r.frameStack = grown
	}
	return base
}

func (r *runtime) popFrame(base int) {
	if len(r.frameStack) > base {
		clear(r.frameStack[base:])
		r.frameStack = r.frameStack[:base]
	}
}

func (r *runtime) popFrameFor(base int, hasPtrs bool) {
	if len(r.frameStack) > base {
		if hasPtrs {
			clear(r.frameStack[base:])
		}
		r.frameStack = r.frameStack[:base]
	}
}

// callUserFast evaluates a plain positional user-word call directly into the
// callee's frame on r.frameStack, skipping argStack push/copy/pop and generic
// call dispatch overhead.
func (r *runtime) callUserFast(x *expression, env *frame) (value, error) {
	w := x.word
	nSlots := w.slotCount
	frameBase := r.pushFrame(nSlots)
	for i, arg := range x.args {
		v, err := r.expression(arg, env)
		if err != nil {
			r.popFrameFor(frameBase, w.hasPtrSlots)
			return value{}, err
		}
		r.frameStack[frameBase+i] = v
	}
	if r.depth >= 256 {
		r.popFrameFor(frameBase, w.hasPtrSlots)
		d := errorAt(x.pos, CodeDepthLimit, "word call depth limit of 256 exceeded").(*diagnostic)
		d.operation = qualifiedName(x)
		return value{}, d
	}
	if r.stop != nil && r.stop.Load() {
		r.popFrameFor(frameBase, w.hasPtrSlots)
		return value{}, errReplayStopped
	}
	r.depth++
	if r.heartbeat != nil {
		r.heartbeat.enter(x)
	}
	if r.prof != nil {
		r.prof.push(wordProfileName(w), w.pos.file, w.pos.line)
	}
	var calleeEnv frame
	if nSlots > 0 {
		calleeEnv.slots = r.frameStack[frameBase : frameBase+nSlots : frameBase+nSlots]
	}
	if r.trace != nil {
		args := calleeEnv.slots[:len(w.params)]
		r.traceWordCall(x, args)
		for i, p := range w.params {
			r.traceBinding(p.pos, p.binding, args[i])
		}
	}
	var mark int
	if w.hasDefer {
		mark = len(r.defers)
	}
	result, err := r.block(w.body, &calleeEnv)
	r.popFrameFor(frameBase, w.hasPtrSlots)
	if returned, ok := err.(*returnValue); ok {
		result, err = returned.result, nil
		returned.result = value{}
	}
	if propagated, ok := err.(*propagation); ok {
		result = resultVal(&inputResult{err: propagated.cause})
		err = nil
	}
	if w.hasDefer {
		err = r.drainDefers(mark, err)
	}
	if r.prof != nil {
		r.prof.pop()
	}
	r.depth--
	if err != nil {
		if w.std {
			err = called(x.pos, err)
		}
		return value{}, err
	}
	if w.inferred && result.asResult() == nil {
		result = resultVal(&inputResult{value: result})
	}
	if w.std && result.asResult() != nil && result.asResult().err != nil {
		result = resultVal(&inputResult{err: called(x.pos, result.asResult().err)})
	}
	if r.trace != nil {
		r.traceWordReturn(w, result)
	}
	return result, nil
}

// evalCallArgs evaluates a call's supplied arguments in source order, places
// them in parameter order on r.argStack, then evaluates omitted defaults in
// parameter order. Callers must restore the stack with r.popArgs(base).
func (r *runtime) evalCallArgs(x *expression, env *frame) ([]value, int, error) {
	n := len(x.args)
	if n == 0 {
		return nil, len(r.argStack), nil
	}
	base := r.pushArgs(n)
	if len(x.sourceArgs) > 0 {
		for k, src := range x.sourceArgs {
			if src.kind == "hole" || src.kind == "flow-value" {
				continue
			}
			v, err := r.expression(src, env)
			if err != nil {
				r.popArgs(base)
				return nil, base, err
			}
			r.argStack[base+x.sourceParams[k]] = v
		}
	} else {
		for i, arg := range x.args {
			if arg.kind == "hole" || arg.kind == "default" {
				continue
			}
			v, err := r.expression(arg, env)
			if err != nil {
				r.popArgs(base)
				return nil, base, err
			}
			r.argStack[base+i] = v
		}
	}
	if err := r.fillCallDefaultsAt(x, base); err != nil {
		r.popArgs(base)
		return nil, base, err
	}
	return r.argStack[base : base+n : base+n], base, nil
}

func (r *runtime) fillCallDefaultsAt(x *expression, base int) error {
	for i, arg := range x.args {
		if arg.kind != "default" {
			continue
		}
		if r.defaultDepth >= 256 {
			return errorAt(x.pos, CodeDepthLimit, "default depth limit of 256 exceeded")
		}
		r.defaultDepth++
		v, err := r.defaultValue(arg)
		r.defaultDepth--
		if err != nil {
			return err
		}
		r.argStack[base+i] = v
	}
	return nil
}

func (r *runtime) fillCallDefaults(x *expression, args []value) error {
	for i, arg := range x.args {
		if arg.kind != "default" {
			continue
		}
		if r.defaultDepth >= 256 {
			return errorAt(x.pos, CodeDepthLimit, "default depth limit of 256 exceeded")
		}
		r.defaultDepth++
		v, err := r.defaultValue(arg)
		r.defaultDepth--
		if err != nil {
			return err
		}
		args[i] = v
	}
	return nil
}

func (r *runtime) defaultValue(arg *expression) (value, error) {
	if arg.left != nil {
		return r.expression(arg.left, &frame{})
	}
	d, ok := builtinTrailingDefaults[arg.text]
	if !ok || len(d.values) == 0 {
		return value{}, errorAt(arg.pos, CodeUnsupportedCode, "%s has no built-in default for parameter %d", arg.text, arg.defaultIndex+1)
	}
	first := d.arity - len(d.values)
	index := arg.defaultIndex - first
	if index < 0 || index >= len(d.values) {
		return value{}, errorAt(arg.pos, CodeUnsupportedCode, "%s has no built-in default for parameter %d", arg.text, arg.defaultIndex+1)
	}
	return d.values[index], nil
}

func (r *runtime) call(x *expression, args []value) (value, error) {
	if x.partial {
		if r.prof != nil {
			r.prof.alloc(1, int64(len(args))*16)
		}
		target := *x
		target.partial = false
		return functionVal(&partialValue{target: &target, values: append([]value(nil), args...), holes: append([]int(nil), x.holes...)}), nil
	}
	if x.record != nil {
		if x.record.choice {
			if r.prof != nil {
				r.prof.alloc(1, int64(len(args))*16)
			}
			var fields []value
			if len(args) > 0 {
				fields = make([]value, len(args))
				copy(fields, args)
			}
			return choiceVal(&choiceValue{name: x.record.sourceName() + "." + x.record.variants[x.variant].name, variant: x.variant, fields: fields}), nil
		}
		fields := make([]value, len(x.record.fields))
		if r.prof != nil {
			r.prof.alloc(1, int64(len(fields))*16)
		}
		if len(args) == len(x.record.fields) {
			if len(x.argNames) == 0 {
				copy(fields, args)
			} else {
				for i, arg := range args {
					fields[x.argFields[i]] = arg
				}
			}
			return recordVal(&recordValue{name: x.record.sourceName(), fields: fields}), nil
		}
		return r.callRecordWithDefaults(x, args, fields)
	}
	if x.word == nil {
		if x.builtinOp == builtinUnresolved {
			resolveBuiltinExpr(x)
		}
		if x.builtinHasDefaults {
			if d := builtinTrailingDefaults[x.text]; len(d.values) > 0 && len(args) < d.arity {
				first := len(args) - (d.arity - len(d.values))
				if first < 0 {
					// The checker and the default table disagree; degrade to a
					// diagnostic instead of slicing from a negative index.
					return value{}, errorAt(x.pos, CodeUnsupportedCode, "%s default table expects %d to %d arguments, found %d", x.text, d.arity-len(d.values), d.arity, len(args))
				}
				args = append(args, d.values[first:]...)
			}
		}
		if r.trace != nil {
			r.traceBuiltinCall(x, args)
		}
		if r.prof != nil {
			r.prof.push(x.text, "", 0)
		}
		result, err := r.builtin(x, args)
		if r.prof != nil {
			if err == nil && allocatingBuiltins[x.text] {
				r.prof.alloc(1, allocValueBytes(result))
			}
			r.prof.pop()
		}
		if d, ok := err.(*diagnostic); ok && d.operation == "" {
			d.operation = x.text
		}
		if result.asResult() != nil && result.asResult().err != nil {
			if d, ok := result.asResult().err.(*diagnostic); ok && d.operation == "" {
				d.operation = x.text
				if d.details == nil {
					d.details = make(map[string]string)
				}
				switch x.text {
				case "console.arg":
					d.details["index"] = zhexrt.Str(args[0].number)
					d.details["argument-count"] = strconv.Itoa(len(r.args))
				case "file.read", "file.read-bytes", "file.read-lossy", "file.open", "file.open-bytes":
					d.details["path"] = args[0].text
				case "file.read-line", "file.read-chunk":
					d.details["path"] = args[0].asFile().path
				}
			}
		}
		if err == nil && x.builtinUnwrapChecked {
			result, err = plainReadResult(result)
		}
		if err == nil && r.trace != nil {
			r.traceBuiltinReturn(x, result)
		}
		return result, err
	}
	if x.word.host != nil {
		if r.trace != nil {
			r.traceBuiltinCall(x, args)
		}
		if r.prof != nil {
			r.prof.push(x.text, "", 0)
		}
		result, err := x.word.host(r, x, args)
		if r.prof != nil {
			r.prof.pop()
		}
		if d, ok := err.(*diagnostic); ok && d.operation == "" {
			d.operation = x.text
		}
		if err == nil && r.trace != nil {
			r.traceBuiltinReturn(x, result)
		}
		return result, err
	}
	if r.depth >= 256 {
		d := errorAt(x.pos, CodeDepthLimit, "word call depth limit of 256 exceeded").(*diagnostic)
		d.operation = qualifiedName(x)
		return value{}, d
	}
	if r.stop != nil && r.stop.Load() {
		return value{}, errReplayStopped
	}
	r.depth++
	for i := len(args); i < len(x.word.params); i++ {
		v, err := r.expression(x.word.params[i].defaultExpr, &frame{})
		if err != nil {
			r.depth--
			return value{}, err
		}
		args = append(args, v)
	}
	if r.heartbeat != nil {
		r.heartbeat.enter(x)
	}
	if r.prof != nil {
		r.prof.push(wordProfileName(x.word), x.word.pos.file, x.word.pos.line)
	}
	if r.trace != nil {
		r.traceWordCall(x, args)
	}
	var mark int
	if x.word.hasDefer {
		mark = len(r.defers)
	}
	nSlots := x.word.slotCount
	frameBase := r.pushFrame(nSlots)
	var env frame
	if nSlots > 0 {
		env.slots = r.frameStack[frameBase : frameBase+nSlots : frameBase+nSlots]
		if r.trace == nil {
			copy(env.slots[:len(x.word.params)], args)
		} else {
			for i, p := range x.word.params {
				env.slots[i] = args[i]
				r.traceBinding(p.pos, p.binding, args[i])
			}
		}
	}
	result, err := r.block(x.word.body, &env)
	r.popFrameFor(frameBase, x.word.hasPtrSlots)
	if returned, ok := err.(*returnValue); ok {
		result, err = returned.result, nil
		returned.result = value{}
	}
	if propagated, ok := err.(*propagation); ok {
		result = resultVal(&inputResult{err: propagated.cause})
		err = nil
	}
	if x.word.hasDefer {
		// Every exit path — normal tail, return, propagation, diagnostics,
		// and ExitError (console.exit/fail) — drains this invocation's
		// defers before the caller sees anything (#348). Words without a
		// defer pay one bool test.
		err = r.drainDefers(mark, err)
	}
	if r.prof != nil {
		r.prof.pop()
	}
	r.depth--
	if err != nil {
		if x.word.std {
			err = called(x.pos, err)
		}
		return value{}, err
	}
	if x.word.inferred && result.asResult() == nil {
		result = resultVal(&inputResult{value: result})
	}
	// The boundary where an error leaves a standard module (#401): one bool
	// test on a successful call.
	if x.word.std && result.asResult() != nil && result.asResult().err != nil {
		result = resultVal(&inputResult{err: called(x.pos, result.asResult().err)})
	}
	if r.trace != nil {
		r.traceWordReturn(x.word, result)
	}
	return result, nil
}

// callRecordWithDefaults evaluates omitted record field defaults in its own
// frame so call() carries no defer overhead on the hot path.
func (r *runtime) callRecordWithDefaults(x *expression, args []value, fields []value) (value, error) {
	present := make([]bool, len(fields))
	for i, arg := range args {
		index := i
		if len(x.argNames) != 0 {
			index = x.argFields[i]
		}
		fields[index], present[index] = arg, true
	}
	if r.defaultDepth >= 256 {
		return value{}, errorAt(x.pos, CodeDepthLimit, "record default depth limit of 256 exceeded")
	}
	r.defaultDepth++
	defer func() { r.defaultDepth-- }()
	for i, field := range x.record.fields {
		if present[i] {
			continue
		}
		v, err := r.expression(field.defaultExpr, &frame{})
		if err != nil {
			return value{}, err
		}
		fields[i] = v
	}
	return recordVal(&recordValue{name: x.record.sourceName(), fields: fields}), nil
}

// equalTypedValue implements == for the equality-capable types: Int, Bool,
// String, Bytes, Json, and the records, choices, lists, arrays, sets, maps,
// and Options built from them (checked before evaluation). It is the same
// structural comparison check.equal makes.
func equalTypedValue(a, b value, typ valueType, records map[string]*recordType) bool {
	// deepDiff words the difference, which a comparison in a loop would pay
	// for each time.
	if equal, plain := plainEqual(a, b, typ); plain {
		return equal
	}
	equal, _ := deepDiff(a, b, typ, records, "")
	return equal
}

func binary(x *expression, a, b value, records map[string]*recordType) (value, error) {
	bop := x.bop
	if bop == binUnresolved {
		bop = binOpFor(x)
	}
	return binaryOp(x, bop, a, b, records)
}

func binaryOp(x *expression, bop binOp, a, b value, records map[string]*recordType) (value, error) {
	switch bop {
	case binAddInt:
		n, overflow := zhexrt.AddOvf(a.number, b.number)
		if overflow {
			return value{}, errorAt(x.pos, CodeIntegerOverflow, "integer overflow")
		}
		return value{number: n}, nil
	case binSub:
		n, overflow := zhexrt.SubOvf(a.number, b.number)
		if overflow {
			return value{}, errorAt(x.pos, CodeIntegerOverflow, "integer overflow")
		}
		return value{number: n}, nil
	case binMul:
		n, overflow := zhexrt.MulOvf(a.number, b.number)
		if overflow {
			return value{}, errorAt(x.pos, CodeIntegerOverflow, "integer overflow")
		}
		return value{number: n}, nil
	case binDiv:
		if b.number.IsZero() {
			return value{}, errorAt(x.pos, CodeDivisionZero, "division or remainder by zero")
		}
		if a.number == i128Min && b.number == zhexrt.I64(-1) {
			return value{}, errorAt(x.pos, CodeIntegerOverflow, "integer overflow")
		}
		n, _ := zhexrt.DivMod(a.number, b.number)
		return value{number: n}, nil
	case binMod:
		if b.number.IsZero() {
			return value{}, errorAt(x.pos, CodeDivisionZero, "division or remainder by zero")
		}
		if a.number == i128Min && b.number == zhexrt.I64(-1) {
			return value{number: zhexrt.I64(0)}, nil
		}
		_, rem := zhexrt.DivMod(a.number, b.number)
		return value{number: rem}, nil
	case binAddStr:
		return value{text: a.text + b.text}, nil
	case binAddStrMixed:
		leftText, rightText := a.text, b.text
		if x.left.typ == intType {
			leftText = zhexrt.Str(a.number)
		}
		if x.right.typ == intType {
			rightText = zhexrt.Str(b.number)
		}
		return value{text: leftText + rightText}, nil
	case binLt:
		return value{boolean: zhexrt.Cmp(a.number, b.number) < 0}, nil
	case binLtEq:
		return value{boolean: zhexrt.Cmp(a.number, b.number) <= 0}, nil
	case binGt:
		return value{boolean: zhexrt.Cmp(a.number, b.number) > 0}, nil
	case binGtEq:
		return value{boolean: zhexrt.Cmp(a.number, b.number) >= 0}, nil
	case binEqInt:
		return value{boolean: a.number == b.number}, nil
	case binNotEqInt:
		return value{boolean: a.number != b.number}, nil
	case binEqStr:
		return value{boolean: a.text == b.text}, nil
	case binNotEqStr:
		return value{boolean: a.text != b.text}, nil
	case binEqBool:
		return value{boolean: a.boolean == b.boolean}, nil
	case binNotEqBool:
		return value{boolean: a.boolean != b.boolean}, nil
	case binEq:
		return value{boolean: equalTypedValue(a, b, x.left.typ, records)}, nil
	case binNotEq:
		return value{boolean: !equalTypedValue(a, b, x.left.typ, records)}, nil
	case binAnd, binOr:
		return value{boolean: b.boolean}, nil
	}
	return value{}, errorAt(x.pos, CodeUnsupportedCode, "unsupported operator %q", x.text)
}

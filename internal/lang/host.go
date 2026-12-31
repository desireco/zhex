package lang

import (
	"io"
	"os"
	"strings"
	"unicode/utf8"
	"zhex/internal/zhexrt"
)

func (r *runtime) write(pos position, text string) error {
	n, err := io.WriteString(r.output, text)
	if err == nil && n != len(text) {
		err = io.ErrShortWrite
	}
	if err != nil {
		return errorAt(pos, CodeConsoleOutput, "console output failed: %v", err)
	}
	if flusher, ok := r.output.(interface{ Flush() error }); ok {
		if err := flusher.Flush(); err != nil {
			return errorAt(pos, CodeConsoleOutput, "console output failed: %v", err)
		}
	}
	return nil
}

// boundaryError shapes a wordBoundary fence for the word's result type:
// Result words keep the failure inside their own Result (catchable), while a
// fenced plain Bool/Unit word is a hard runtime diagnostic.
func boundaryError(x *expression, err error) (value, error) {
	if isResult(x.typ) {
		return value{result: &inputResult{err: err}}, nil
	}
	return value{}, err
}

// netResult adapts a zhexrt server Result into the interpreter's
// Result-carrying value: a failure stays catchable inside the Result, a
// success runs through map. A nil pointer success is Option.None
// (net.accept's timeout), anything else the Some payload.
func netResult[T any](x *expression, res zhexrt.Result[T], conv func(T) value) (value, error) {
	if res.Err != nil {
		return value{result: &inputResult{err: fromRT(res.Err)}}, nil
	}
	return value{result: &inputResult{value: conv(res.Value)}}, nil
}

// headerMap converts a Map<String, List<String>> value into the runtime
// header map the server words write.
func headerMap(v value) *zhexrt.Map[string, *zhexrt.List[string]] {
	if v.mapping == nil {
		return nil
	}
	out := zhexrt.NewMap[string, *zhexrt.List[string]]()
	for _, e := range v.mapping.rows() {
		list := &zhexrt.List[string]{}
		for _, item := range e.value.list.items {
			list.Items = append(list.Items, item.text)
		}
		zhexrt.MapPut(out, e.key.text, list)
	}
	return out
}

// bytesValue wraps the interpreter's byte slice into the runtime Bytes.
func bytesValue(v value) zhexrt.Bytes {
	return zhexrt.BytesFromBytes(v.data)
}

// expressionDefault evaluates one record type default at decode time, afresh
// for each record that omits the field, under the constructor's depth guard.
func (r *runtime) expressionDefault(x *expression) (value, error) {
	if r.defaultDepth >= 256 {
		return value{}, errorAt(x.pos, CodeDepthLimit, "record default depth limit of 256 exceeded")
	}
	r.defaultDepth++
	defer func() { r.defaultDepth-- }()
	return r.expression(x, make(frame))
}

// builtin dispatches the built-in words. The pure text/int words call the
// zhexrt implementations the native target shares (the M3 extraction);
// operations over dynamic values (collections, buffers, files) or with
// injectable failure seams stay here, byte-equal by the differential
// gates.
func (r *runtime) builtin(x *expression, args []value) (value, error) {
	if err := wordBoundary(x); err != nil {
		return boundaryError(x, err)
	}
	if ns, _, ok := strings.Cut(x.text, "."); ok {
		switch ns {
		case "map", "set", "array", "list":
			return r.collectionBuiltin(x, args)
		case "int", "text":
			return r.textIntBuiltin(x, args)
		case "bytes", "encoding", "hash", "random", "buffer":
			return r.bytesBufferBuiltin(x, args)
		case "file":
			return r.fileBuiltin(x, args)
		case "net":
			return r.netBuiltin(x, args)
		case "terminal":
			return r.terminalBuiltin(x, args)
		case "proc":
			return r.processBuiltin(x, args)
		}
	}
	switch x.text {
	case "date.new", "date.parse", "date.to-string", "date.add-days", "date.today", "time.new", "time.parse", "time.to-string", "duration.new", "duration.parse", "duration.to-string", "duration.between", "duration.to-milliseconds", "duration.from-milliseconds":
		return r.temporalBuiltin(x, args)
	case "check.clock":
		now := args[0].moment
		r.clock = &now
		return value{}, nil
	case "check.files":
		r.memfs = newMemFS(r.memNow())
		return value{}, nil
	case "check.fail-next-write":
		if r.memfs == nil {
			return value{}, withSpan(errorAt(x.pos, CodeCheckFiles, "check.fail-next-write requires check.files() to be called first"), x)
		}
		if err := r.memfs.armFailNextWrite(x.pos, args[0].text); err != nil {
			return value{}, withSpan(err, x)
		}
		return value{}, nil
	case "duration.sleep":
		if r.clock != nil {
			return r.sleepOnTestClock(x, zhexrt.Duration(args[0].number.AsInt64()))
		}
		// The interruptible wait (#334): the shared runtime consumes a
		// pending cancellation before any early return, so the pending flag
		// never survives a zero or negative sleep. A nil cancel sleeps
		// plainly (library embedders, zhex test, doctests, bench, LSP).
		if r.heartbeat != nil {
			r.heartbeat.beginWait(x)
		}
		res := zhexrt.DurationSleep(rtPos(x.pos), zhexrt.Duration(args[0].number.AsInt64()), r.cancel)
		if r.heartbeat != nil {
			r.heartbeat.endWait()
		}
		if res.Err != nil {
			return value{result: &inputResult{err: fromRT(res.Err)}}, nil
		}
		return value{result: &inputResult{value: value{}}}, nil
	case "instant.now", "instant.parse", "instant.to-string", "instant.add-duration", "timezone.load", "timezone.system", "timezone.name", "zoned.new", "zoned.to-string", "zoned.instant", "zoned.in-zone", "zoned.add-days", "zoned.add-duration":
		return r.temporalBuiltin(x, args)
	case "json.decode":
		v, err := decodeJSON(x.pos, args[0].text, args[1], x.jsonSchema, r.expressionDefault)
		if err != nil {
			return value{}, err
		}
		return v, nil
	case "json.encode":
		if x.jsonSchema == nil {
			return encodeJSONTree(x.pos, args[0]), nil
		}
		return encodeJSON(x.pos, args[0], x.jsonSchema), nil
	case "json.field":
		return jsonFieldOption(args[0], args[1].text), nil
	case "json.at":
		return jsonAtValue(args[0], args[1].list), nil
	case "json.text", "json.int", "json.bool", "json.list", "json.object":
		return readJSONField(x.pos, x.text, args[0], args[1].text), nil
	case "json.parse":
		return parseJSONTree(x.pos, args[0].text), nil
	case "xml.decode":
		v, err := decodeXML(x.pos, args[0].text, args[1], x.jsonSchema, r.expressionDefault)
		if err != nil {
			return value{}, err
		}
		return v, nil
	case "ok":
		success := value{} // ok() succeeds with Unit
		if len(args) > 0 {
			success = args[0]
		}
		return value{result: &inputResult{value: success}}, nil
	case "err":
		return value{result: &inputResult{err: args[0].fault}}, nil
	case "fail":
		// fail(code, message) is return err(error.new(code, message)):
		// the propagation it raises becomes this word's err Result at the
		// word boundary, or the unhandled diagnostic at the top level.
		d := errorAt(x.pos, Code(args[0].text), "%s", args[1].text).(*diagnostic)
		d.operation = "error.new"
		return value{}, &propagation{cause: d, boundary: x.pos}
	case "error.new":
		d := errorAt(x.pos, Code(args[0].text), "%s", args[1].text).(*diagnostic)
		d.operation = "error.new"
		d.details = copyDetails(args[2].mapping)
		return value{fault: d}, nil
	case "error.wrap":
		cause := args[2].fault.(*diagnostic)
		d := errorAt(cause.pos, Code(args[0].text), "%s", args[1].text).(*diagnostic)
		d.operation, d.cause, d.caller = cause.operation, cause, cause.caller
		d.details = copyDetails(args[3].mapping)
		return value{fault: d}, nil
	case "error.cause":
		cause := args[0].fault.(*diagnostic).cause
		if cause == nil {
			return value{choice: &choiceValue{name: "Option.None", variant: 0}}, nil
		}
		return value{choice: &choiceValue{name: "Option.Some", variant: 1, fields: []value{{fault: cause}}}}, nil
	case "error.code":
		return value{text: string(args[0].fault.(*diagnostic).code)}, nil
	case "error.message":
		return value{text: args[0].fault.(*diagnostic).message}, nil
	case "error.operation":
		return value{text: args[0].fault.(*diagnostic).operation}, nil
	case "error.file":
		return value{text: args[0].fault.(*diagnostic).pos.file}, nil
	case "error.line":
		return value{number: zhexrt.I64(int64(args[0].fault.(*diagnostic).pos.line))}, nil
	case "error.column":
		return value{number: zhexrt.I64(int64(args[0].fault.(*diagnostic).pos.column))}, nil
	case "error.detail":
		return value{text: args[0].fault.(*diagnostic).details[args[1].text]}, nil
	case "print":
		text := formatValue(args[0], x.inputType)
		if args[0].set != nil {
			text = renderSet(x.inputType, args[0].set)
		}
		return value{}, r.write(x.pos, text+"\n")
	case "value.show":
		return value{text: renderShowValue(args[0], x.inputType, r.records)}, nil
	case "read-line":
		if r.cancel != nil && r.cancel.Pending() {
			return r.cancelledResult(x), nil
		}
		if err := r.write(x.pos, args[0].text); err != nil {
			return value{}, err
		}
		line, err, cancelled := r.readInput(x)
		if cancelled {
			return r.cancelledResult(x), nil
		}
		if err == io.EOF && len(line) == 0 {
			e := errorAt(x.pos, CodeConsoleInput, "end of input").(*diagnostic)
			e.details = map[string]string{"reason": "end-of-file"}
			return value{result: &inputResult{err: e}}, nil
		}
		if err != nil && err != io.EOF {
			e := errorAt(x.pos, CodeConsoleInput, "console input failed: %v", err).(*diagnostic)
			e.details = map[string]string{"reason": "read-failed"}
			return value{result: &inputResult{err: e}}, nil
		}
		line = zhexrt.Chomp(line)
		if !utf8.ValidString(line) {
			return value{result: &inputResult{err: errorAt(x.pos, CodeConsoleUTF8, "console input is not valid UTF-8")}}, nil
		}
		return value{result: &inputResult{value: value{text: line}}}, nil
	case "console.fail":
		_, _ = io.WriteString(r.diagnostics, args[0].text+"\n")
		return value{}, &ExitError{Status: 1}
	case "console.err":
		_, _ = io.WriteString(r.diagnostics, args[0].text+"\n")
		return value{}, nil
	case "console.write":
		return value{}, r.write(x.pos, args[0].text)
	case "console.err-write":
		_, _ = io.WriteString(r.diagnostics, args[0].text)
		if flusher, ok := r.diagnostics.(interface{ Flush() error }); ok {
			_ = flusher.Flush()
		}
		return value{}, nil
	case "console.exit":
		status := args[0].number
		if status.Negative() || zhexrt.Cmp(status, zhexrt.I64(255)) > 0 {
			return value{}, errorAt(x.pos, CodeExitStatus, "console.exit status must be between 0 and 255, found %s", zhexrt.Str(status))
		}
		return value{}, &ExitError{Status: int(status.AsInt64())}
	case "console.read-all":
		if r.cancel != nil && r.cancel.Pending() {
			return r.cancelledResult(x), nil
		}
		data, err, cancelled := r.readAllInput(x)
		if cancelled {
			return r.cancelledResult(x), nil
		}
		if err != nil {
			e := errorAt(x.pos, CodeConsoleInput, "console input failed: %v", err).(*diagnostic)
			e.details = map[string]string{"reason": "read-failed"}
			return value{result: &inputResult{err: e}}, nil
		}
		if !utf8.Valid(data) {
			return value{result: &inputResult{err: errorAt(x.pos, CodeConsoleUTF8, "console input is not valid UTF-8")}}, nil
		}
		return value{result: &inputResult{value: value{text: string(data)}}}, nil
	case "console.arg":
		i := args[0].number
		if !i.Fits64() || i.AsInt64() < 0 || i.AsInt64() >= int64(len(r.args)) {
			return value{result: &inputResult{err: errorAt(x.pos, CodeArgumentMissing, "argument index %s is out of range; the program received %d", zhexrt.Str(i), len(r.args))}}, nil
		}
		return value{result: &inputResult{value: value{text: r.args[i.AsInt64()]}}}, nil
	case "console.args":
		return textList(r.args), nil
	case "console.options":
		return readOptions(x, listTexts(args[0].list), args[1]), nil
	case "console.usage":
		return optionsUsage(x, args[0].text, args[1]), nil
	case "console.args-count":
		return value{number: zhexrt.I64(int64(len(r.args)))}, nil
	case "env.all":
		return r.processBuiltin(x, args)
	case "env.get":
		if text, ok := os.LookupEnv(args[0].text); ok {
			return value{choice: &choiceValue{name: "Option.Some", variant: 1, fields: []value{{text: text}}}}, nil
		}
		return value{choice: &choiceValue{name: "Option.None", variant: 0}}, nil
	case "env.load":
		loaded := zhexrt.EnvLoad(rtPos(x.pos), args[0].text)
		if loaded.Err != nil {
			return value{result: &inputResult{err: fromRT(loaded.Err)}}, nil
		}
		return value{result: &inputResult{}}, nil
	case "check.equal":
		return value{}, r.evalCheckEqual(x, args[0], args[1], args[2].text, true)
	case "check.not-equal":
		return value{}, r.evalCheckEqual(x, args[0], args[1], args[2].text, false)
	case "check.true":
		return value{}, r.evalCheckBool(x, args[0].boolean, true, args[1].text)
	case "check.false":
		return value{}, r.evalCheckBool(x, args[0].boolean, false, args[1].text)
	case "check.fail":
		return value{}, r.evalCheckFail(x, args[0].text)
	}
	return value{}, errorAt(x.pos, CodeUnsupportedCode, "unknown built-in operation %q", x.text)
}

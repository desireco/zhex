package lang

import (
	"io"
	"math"
	"os"
	"strings"
	"unicode/utf8"
	"zhex/internal/zhexrt"
)

type builtinID uint16

const (
	builtinUnresolved builtinID = iota
	// Direct hot-path builtins (integer jump table, zero string comparison at runtime).
	builtinPrint
	builtinValueShow
	builtinTextUpper
	builtinTextLower
	builtinTextTrim
	builtinTextLength
	builtinTextLineCount
	builtinTextWordCount
	builtinTextContains
	builtinTextIndexOf
	builtinTextCodeAt
	builtinTextSlice
	builtinTextReverse
	builtinTextToInt
	builtinTextStartsWith
	builtinTextEndsWith
	builtinIntToString
	builtinListLength
	builtinListIsEmpty
	builtinListAppend
	builtinListFirst
	builtinListLast
	builtinListNew
	builtinMapLength
	builtinMapContains
	builtinMapGet
	builtinMapPut
	builtinSetContains
	builtinSetAdd
	builtinSetLength
	builtinBufferNew
	builtinBufferAppend
	builtinBufferAddLine
	builtinBufferToText
	builtinBytesLength
	builtinBytesAt
	builtinConsoleArg
	builtinConsoleArgsCount
	builtinConsoleWrite
	builtinOk
	builtinErr
	builtinFail
	// Namespace-group dispatchers (skip strings.Cut and namespace switch).
	builtinGroupCollection
	builtinGroupTextInt
	builtinGroupBytesBuffer
	builtinGroupFile
	builtinGroupNet
	builtinGroupTerminal
	builtinGroupProcess
	builtinGroupTemporal
	builtinGroupHost
)

var builtinIDMap = func() map[string]builtinID {
	m := map[string]builtinID{
		"print":              builtinPrint,
		"value.show":         builtinValueShow,
		"text.upper":         builtinTextUpper,
		"text.lower":         builtinTextLower,
		"text.trim":          builtinTextTrim,
		"text.length":        builtinTextLength,
		"text.line-count":    builtinTextLineCount,
		"text.word-count":    builtinTextWordCount,
		"text.contains":      builtinTextContains,
		"text.index-of":      builtinTextIndexOf,
		"text.code-at":       builtinTextCodeAt,
		"text.slice":         builtinTextSlice,
		"text.reverse":       builtinTextReverse,
		"text.to-int":        builtinTextToInt,
		"text.starts-with":   builtinTextStartsWith,
		"text.ends-with":     builtinTextEndsWith,
		"int.to-string":      builtinIntToString,
		"list.length":        builtinListLength,
		"list.is-empty":      builtinListIsEmpty,
		"list.append":        builtinListAppend,
		"list.first":         builtinListFirst,
		"list.last":          builtinListLast,
		"list.new":           builtinListNew,
		"map.length":         builtinMapLength,
		"map.contains":       builtinMapContains,
		"map.get":            builtinMapGet,
		"map.put":            builtinMapPut,
		"set.contains":       builtinSetContains,
		"set.add":            builtinSetAdd,
		"set.length":         builtinSetLength,
		"buffer.new":         builtinBufferNew,
		"buffer.append":      builtinBufferAppend,
		"buffer.add-line":    builtinBufferAddLine,
		"buffer.to-text":     builtinBufferToText,
		"bytes.length":       builtinBytesLength,
		"bytes.at":           builtinBytesAt,
		"console.arg":        builtinConsoleArg,
		"console.args-count": builtinConsoleArgsCount,
		"console.write":      builtinConsoleWrite,
		"ok":                 builtinOk,
		"err":                builtinErr,
		"fail":               builtinFail,
		"env.all":            builtinGroupProcess,
		"duration.sleep":     builtinGroupHost,
	}
	for _, name := range hostWords {
		if _, exists := m[name]; exists {
			continue
		}
		switch name {
		case "range", "file.stream", "console.lines":
			continue
		}
		ns, _, ok := strings.Cut(name, ".")
		if !ok {
			m[name] = builtinGroupHost
			continue
		}
		switch ns {
		case "map", "set", "array", "list":
			m[name] = builtinGroupCollection
		case "int", "text":
			m[name] = builtinGroupTextInt
		case "bytes", "encoding", "hash", "random", "buffer":
			m[name] = builtinGroupBytesBuffer
		case "file":
			m[name] = builtinGroupFile
		case "net":
			m[name] = builtinGroupNet
		case "terminal":
			m[name] = builtinGroupTerminal
		case "proc":
			m[name] = builtinGroupProcess
		case "date", "time", "duration", "instant", "timezone", "zoned":
			m[name] = builtinGroupTemporal
		default:
			m[name] = builtinGroupHost
		}
	}
	return m
}()

func lookupBuiltinID(name string) builtinID {
	return builtinIDMap[name]
}

func resolveBuiltinExpr(x *expression) {
	x.builtinOp = lookupBuiltinID(x.text)
	if d, ok := builtinTrailingDefaults[x.text]; ok && len(d.values) > 0 {
		x.builtinHasDefaults = true
	}
	x.builtinUnwrapChecked = isCheckedCollectionOperation(x.text) && !x.checkedCollection
}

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

const maxRetainedPrintBuf = 64 * 1024

func (r *runtime) writeLine(pos position, text string) error {
	buf := append(r.printBuf[:0], text...)
	buf = append(buf, '\n')
	n, err := r.output.Write(buf)
	if cap(buf) <= maxRetainedPrintBuf {
		r.printBuf = buf[:0]
	} else {
		r.printBuf = nil
	}
	if err == nil && n != len(buf) {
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
		return resultVal(&inputResult{err: err}), nil
	}
	return value{}, err
}

// netResult adapts a zhexrt server Result into the interpreter's
// Result-carrying value: a failure stays catchable inside the Result, a
// success runs through map. A nil pointer success is Option.None
// (net.accept's timeout), anything else the Some payload.
func netResult[T any](x *expression, res zhexrt.Result[T], conv func(T) value) (value, error) {
	if res.Err != nil {
		return resultVal(&inputResult{err: fromRT(res.Err)}), nil
	}
	return resultVal(&inputResult{value: conv(res.Value)}), nil
}

// headerMap converts a Map<String, List<String>> value into the runtime
// header map the server words write.
func headerMap(v value) *zhexrt.Map[string, *zhexrt.List[string]] {
	if v.asMap() == nil {
		return nil
	}
	out := zhexrt.NewMap[string, *zhexrt.List[string]]()
	for _, e := range v.asMap().rows() {
		list := &zhexrt.List[string]{}
		for _, item := range e.value.asList().items {
			list.Items = append(list.Items, item.text)
		}
		zhexrt.MapPut(out, e.key.text, list)
	}
	return out
}

// bytesValue wraps the interpreter's byte slice into the runtime Bytes.
func bytesValue(v value) zhexrt.Bytes {
	return zhexrt.BytesFromBytes(v.asBytes())
}

// expressionDefault evaluates one record type default at decode time, afresh
// for each record that omits the field, under the constructor's depth guard.
func (r *runtime) expressionDefault(x *expression) (value, error) {
	if r.defaultDepth >= 256 {
		return value{}, errorAt(x.pos, CodeDepthLimit, "record default depth limit of 256 exceeded")
	}
	r.defaultDepth++
	defer func() { r.defaultDepth-- }()
	return r.expression(x, &frame{})
}

// builtin dispatches the built-in words using the check-time pre-resolved
// builtinID. The pure text/int words call the zhexrt implementations the
// native target shares (the M3 extraction); operations over dynamic values
// (collections, buffers, files) or with injectable failure seams stay here,
// byte-equal by the differential gates.
func (r *runtime) builtin(x *expression, args []value) (value, error) {
	if err := wordBoundary(x); err != nil {
		return boundaryError(x, err)
	}
	op := x.builtinOp
	if op == builtinUnresolved {
		op = lookupBuiltinID(x.text)
	}
	switch op {
	case builtinPrint:
		text := formatValue(args[0], x.inputType)
		if args[0].asSet() != nil {
			text = renderSet(x.inputType, args[0].asSet())
		}
		return value{}, r.writeLine(x.pos, text)
	case builtinValueShow:
		return value{text: renderShowValue(args[0], x.inputType, r.records)}, nil
	case builtinTextUpper:
		return value{text: zhexrt.TextUpper(args[0].text)}, nil
	case builtinTextLower:
		return value{text: zhexrt.TextLower(args[0].text)}, nil
	case builtinTextTrim:
		return value{text: zhexrt.TextTrim(args[0].text)}, nil
	case builtinTextLength:
		return value{number: zhexrt.TextLength(args[0].text)}, nil
	case builtinTextLineCount:
		return value{number: zhexrt.TextLineCount(args[0].text)}, nil
	case builtinTextWordCount:
		return value{number: zhexrt.TextWordCount(args[0].text)}, nil
	case builtinTextContains:
		return value{boolean: zhexrt.TextContains(args[0].text, args[1].text)}, nil
	case builtinTextIndexOf:
		return value{number: zhexrt.TextIndexOf(args[0].text, args[1].text)}, nil
	case builtinTextCodeAt:
		return value{number: zhexrt.TextCodeAt(args[0].text, args[1].number)}, nil
	case builtinTextSlice:
		end := zhexrt.I64(math.MaxInt64)
		if len(args) == 3 {
			end = args[2].number
		}
		return value{text: zhexrt.TextSlice(rtPos(x.pos), args[0].text, args[1].number, end)}, nil
	case builtinTextReverse:
		return value{text: zhexrt.TextReverse(args[0].text)}, nil
	case builtinTextToInt:
		number, ok := zhexrt.Parse(args[0].text)
		if !ok {
			return resultVal(&inputResult{err: errorAt(x.pos, CodeTextToInt, "%q is not a signed 128-bit decimal integer", args[0].text)}), nil
		}
		return resultVal(&inputResult{value: value{number: number}}), nil
	case builtinTextStartsWith:
		return value{boolean: zhexrt.TextStartsWith(args[0].text, args[1].text)}, nil
	case builtinTextEndsWith:
		return value{boolean: zhexrt.TextEndsWith(args[0].text, args[1].text)}, nil
	case builtinIntToString:
		return value{text: zhexrt.Str(args[0].number)}, nil
	case builtinListLength:
		return value{number: zhexrt.I64(int64(len(args[0].asList().items)))}, nil
	case builtinListIsEmpty:
		return value{boolean: len(args[0].asList().items) == 0}, nil
	case builtinListAppend:
		if args[0].asList().active > 0 {
			return failedCollection(x.pos, CodeCollectionIterating, "list.append", "collection is being iterated", nil), nil
		}
		if len(args[0].asList().items) >= maxCollectionElements {
			return failedCollection(x.pos, CodeCollectionLimit, "list.append", "list exceeds element limit", nil), nil
		}
		args[0].asList().items = append(args[0].asList().items, args[1])
		return resultVal(&inputResult{value: args[0]}), nil
	case builtinListFirst:
		if len(args[0].asList().items) == 0 {
			return failedCollection(x.pos, CodeListRange, "list.first", "list index is out of range", map[string]string{"index": "0", "length": "0"}), nil
		}
		return resultVal(&inputResult{value: args[0].asList().items[0]}), nil
	case builtinListLast:
		if len(args[0].asList().items) == 0 {
			return failedCollection(x.pos, CodeListRange, "list.last", "list index is out of range", map[string]string{"index": "-1", "length": "0"}), nil
		}
		return resultVal(&inputResult{value: args[0].asList().items[len(args[0].asList().items)-1]}), nil
	case builtinListNew:
		return listVal(&listValue{}), nil
	case builtinMapLength:
		return value{number: zhexrt.I64(int64(len(args[0].asMap().index)))}, nil
	case builtinMapContains:
		_, ok := args[0].asMap().index[args[0].asMap().key(args[1])]
		return value{boolean: ok}, nil
	case builtinMapGet:
		m := args[0].asMap()
		if i, ok := m.index[m.key(args[1])]; ok {
			return m.entries[i].value, nil
		}
		return args[2], nil
	case builtinMapPut:
		if err := args[0].asMap().guard(x.pos, "map.put"); err != nil {
			return value{}, err
		}
		args[0].asMap().put(args[1], args[2])
		return args[0], nil
	case builtinSetContains:
		return value{boolean: args[0].asSet().has(args[1])}, nil
	case builtinSetAdd:
		if err := args[0].asSet().guard(x.pos, "set.add"); err != nil {
			return value{}, err
		}
		args[0].asSet().add(args[1])
		return args[0], nil
	case builtinSetLength:
		return value{number: zhexrt.I64(int64(len(args[0].asSet().index)))}, nil
	case builtinBufferNew:
		return bufferVal(&bufferValue{}), nil
	case builtinBufferAppend:
		return r.bufferMutation(x, args[0], func(b *zhexrt.Buffer) *zhexrt.Buffer {
			return zhexrt.BufferAppend(rtPos(x.pos), b, args[1].text)
		})
	case builtinBufferAddLine:
		return r.bufferMutation(x, args[0], func(b *zhexrt.Buffer) *zhexrt.Buffer {
			return zhexrt.BufferAddLine(rtPos(x.pos), b, args[1].text)
		})
	case builtinBufferToText:
		res := zhexrt.BufferToText(rtPos(x.pos), &args[0].asBuffer().Buffer)
		if res.Err != nil {
			return resultVal(&inputResult{err: fromRT(res.Err)}), nil
		}
		return resultVal(&inputResult{value: value{text: res.Value}}), nil
	case builtinBytesLength:
		return value{number: zhexrt.BytesLength(zhexrt.BytesFromBytes(args[0].asBytes()))}, nil
	case builtinBytesAt:
		res := zhexrt.BytesAt(rtPos(x.pos), zhexrt.BytesFromBytes(args[0].asBytes()), args[1].number)
		if res.Err != nil {
			return resultVal(&inputResult{err: fromRT(res.Err)}), nil
		}
		return resultVal(&inputResult{value: value{number: res.Value}}), nil
	case builtinConsoleArg:
		i := args[0].number
		if !i.Fits64() || i.AsInt64() < 0 || i.AsInt64() >= int64(len(r.args)) {
			return resultVal(&inputResult{err: errorAt(x.pos, CodeArgumentMissing, "argument index %s is out of range; the program received %d", zhexrt.Str(i), len(r.args))}), nil
		}
		return resultVal(&inputResult{value: value{text: r.args[i.AsInt64()]}}), nil
	case builtinConsoleArgsCount:
		return value{number: zhexrt.I64(int64(len(r.args)))}, nil
	case builtinConsoleWrite:
		return value{}, r.write(x.pos, args[0].text)
	case builtinOk:
		success := value{} // ok() succeeds with Unit
		if len(args) > 0 {
			success = args[0]
		}
		return resultVal(&inputResult{value: success}), nil
	case builtinErr:
		return resultVal(&inputResult{err: args[0].asFault()}), nil
	case builtinFail:
		// fail(code, message) is return err(error.new(code, message)):
		// the propagation it raises becomes this word's err Result at the
		// word boundary, or the unhandled diagnostic at the top level.
		d := errorAt(x.pos, Code(args[0].text), "%s", args[1].text).(*diagnostic)
		d.operation = "error.new"
		return value{}, &propagation{cause: d, boundary: x.pos}
	case builtinGroupCollection:
		return r.collectionBuiltin(x, args)
	case builtinGroupTextInt:
		return r.textIntBuiltin(x, args)
	case builtinGroupBytesBuffer:
		return r.bytesBufferBuiltin(x, args)
	case builtinGroupFile:
		return r.fileBuiltin(x, args)
	case builtinGroupNet:
		return r.netBuiltin(x, args)
	case builtinGroupTerminal:
		return r.terminalBuiltin(x, args)
	case builtinGroupProcess:
		return r.processBuiltin(x, args)
	case builtinGroupTemporal:
		return r.temporalBuiltin(x, args)
	case builtinGroupHost:
		return r.hostBuiltin(x, args)
	}
	return value{}, errorAt(x.pos, CodeUnsupportedCode, "unknown built-in operation %q", x.text)
}

func (r *runtime) hostBuiltin(x *expression, args []value) (value, error) {
	switch x.text {
	case "check.clock":
		now := args[0].asMoment()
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
			return resultVal(&inputResult{err: fromRT(res.Err)}), nil
		}
		return resultVal(&inputResult{value: value{}}), nil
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
		return jsonAtValue(args[0], args[1].asList()), nil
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
	case "error.new":
		d := errorAt(x.pos, Code(args[0].text), "%s", args[1].text).(*diagnostic)
		d.operation = "error.new"
		d.details = copyDetails(args[2].asMap())
		return faultVal(d), nil
	case "error.wrap":
		cause := args[2].asFault().(*diagnostic)
		d := errorAt(cause.pos, Code(args[0].text), "%s", args[1].text).(*diagnostic)
		d.operation, d.cause, d.caller = cause.operation, cause, cause.caller
		d.details = copyDetails(args[3].asMap())
		return faultVal(d), nil
	case "error.cause":
		cause := args[0].asFault().(*diagnostic).cause
		if cause == nil {
			return choiceVal(&choiceValue{name: "Option.None", variant: 0}), nil
		}
		return choiceVal(&choiceValue{name: "Option.Some", variant: 1, fields: []value{faultVal(cause)}}), nil
	case "error.code":
		return value{text: string(args[0].asFault().(*diagnostic).code)}, nil
	case "error.message":
		return value{text: args[0].asFault().(*diagnostic).message}, nil
	case "error.operation":
		return value{text: args[0].asFault().(*diagnostic).operation}, nil
	case "error.file":
		return value{text: args[0].asFault().(*diagnostic).pos.file}, nil
	case "error.line":
		return value{number: zhexrt.I64(int64(args[0].asFault().(*diagnostic).pos.line))}, nil
	case "error.column":
		return value{number: zhexrt.I64(int64(args[0].asFault().(*diagnostic).pos.column))}, nil
	case "error.detail":
		return value{text: args[0].asFault().(*diagnostic).details[args[1].text]}, nil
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
			return resultVal(&inputResult{err: e}), nil
		}
		if err != nil && err != io.EOF {
			e := errorAt(x.pos, CodeConsoleInput, "console input failed: %v", err).(*diagnostic)
			e.details = map[string]string{"reason": "read-failed"}
			return resultVal(&inputResult{err: e}), nil
		}
		line = zhexrt.Chomp(line)
		if !utf8.ValidString(line) {
			return resultVal(&inputResult{err: errorAt(x.pos, CodeConsoleUTF8, "console input is not valid UTF-8")}), nil
		}
		return resultVal(&inputResult{value: value{text: line}}), nil
	case "console.fail":
		_, _ = io.WriteString(r.diagnostics, args[0].text+"\n")
		return value{}, &ExitError{Status: 1}
	case "console.err":
		_, _ = io.WriteString(r.diagnostics, args[0].text+"\n")
		return value{}, nil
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
			return resultVal(&inputResult{err: e}), nil
		}
		if !utf8.Valid(data) {
			return resultVal(&inputResult{err: errorAt(x.pos, CodeConsoleUTF8, "console input is not valid UTF-8")}), nil
		}
		return resultVal(&inputResult{value: value{text: string(data)}}), nil
	case "console.args":
		return textList(r.args), nil
	case "console.options":
		return readOptions(x, listTexts(args[0].asList()), args[1]), nil
	case "console.usage":
		return optionsUsage(x, args[0].text, args[1]), nil
	case "env.get":
		if text, ok := os.LookupEnv(args[0].text); ok {
			return choiceVal(&choiceValue{name: "Option.Some", variant: 1, fields: []value{{text: text}}}), nil
		}
		return choiceVal(&choiceValue{name: "Option.None", variant: 0}), nil
	case "env.load":
		loaded := zhexrt.EnvLoad(rtPos(x.pos), args[0].text)
		if loaded.Err != nil {
			return resultVal(&inputResult{err: fromRT(loaded.Err)}), nil
		}
		return resultVal(&inputResult{}), nil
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

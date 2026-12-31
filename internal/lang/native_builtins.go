package lang

import (
	"fmt"
	"strings"

	"zhex/internal/zhexrt"
)

// ---------------------------------------------------------------- builtins

// builtin emits the compiled builtins; anything else fences with its
// name, so the diagnostic names exactly what the program used. Checked
// collection operations in their plain form harden the failure.
func (e *nativeEmitter) builtin(x *expression) string {
	var args []string
	if len(x.sourceArgs) > 0 {
		args = e.nativeCallArgs(x)
	} else {
		args = e.callArgs(x)
	}
	call := e.builtinCall(x, args)
	if call == "" {
		nativeFence(x.pos, x.text)
	}
	// A built-in handed a standard-module word runs it at this position.
	for _, arg := range x.args {
		if e.stdPartials[arg.typ] && !inStdModule(x.pos) && !isCheckedCollectionOperation(x.text) {
			call = e.invocation(x.pos, x.typ, call)
			break
		}
	}
	if isCheckedCollectionOperation(x.text) && !x.checkedCollection {
		return e.hardUnwrap(call)
	}
	return call
}

// builtinCall preserves the interpreter's operation provenance on failed
// builtin Results, including calls deferred by a partial application.
func (e *nativeEmitter) builtinCall(x *expression, args []string) string {
	call := e.rawBuiltinCall(x, args)
	result := x.typ
	if _, output, ok := functionTypeParts(result); ok && x.partial {
		result = output
	}
	// A built-in that runs a function value invokes it at its own position.
	// The checked collection operations only store one.
	if call != "" && !isCheckedCollectionOperation(x.text) {
		for _, arg := range x.args {
			if e.partials[arg.typ] {
				call = e.invokedFrom(x.pos, result, call)
				break
			}
		}
	}
	if call != "" && (isResult(result) || isCheckedCollectionOperation(x.text)) {
		return fmt.Sprintf("zhexrt.WithOperation(%s, %q)", call, x.text)
	}
	return call
}

// rawBuiltinCall resolves one builtin to its zhexrt call, or "" when the
// name is outside the compiled vocabulary.
func (e *nativeEmitter) rawBuiltinCall(x *expression, args []string) string {
	pos := e.posVar(x.pos)
	need := func(n int) {
		if len(args) < n {
			nativeFence(x.pos, x.text)
		}
	}
	switch x.text {
	// console and input
	case "print":
		need(1)
		if isInlineRecordType(x.args[0].typ) {
			temp := e.temp()
			e.pre("%s := %s", temp, args[0])
			return fmt.Sprintf("zhexrt.Print(%s, %s)", pos, e.inlinePrintExpr(temp, x.args[0].typ))
		}
		if x.args[0].typ == intType {
			return fmt.Sprintf("zhexrt.PrintInt(%s, %s)", pos, args[0])
		}
		if x.args[0].typ == boolType {
			return fmt.Sprintf("zhexrt.PrintBool(%s, %s)", pos, args[0])
		}
		if x.inputType == bytesType || x.args[0].typ == bytesType {
			return fmt.Sprintf("zhexrt.Print(%s, zhexrt.BytesSummary(%s))", pos, args[0])
		}
		if elem, ok := setTypes(x.inputType); ok {
			// the interpreter's set braces; String members stay quoted
			show := map[valueType]string{intType: "zhexrt.SetStringInt", stringType: "zhexrt.SetStringString", boolType: "zhexrt.SetStringBool"}[elem]
			return fmt.Sprintf("zhexrt.Print(%s, %s(%s))", pos, show, args[0])
		}
		return fmt.Sprintf("zhexrt.Print(%s, %s)", pos, args[0])
	case "value.show":
		need(1)
		temp := e.temp()
		e.pre("%s := %s", temp, args[0])
		shown := e.showExpr(x.pos, temp, x.args[0].typ, "0")
		if !strings.Contains(shown, temp) {
			// The opaque kinds name themselves without reading the
			// value; the argument still evaluates for its effects.
			e.pre("_ = %s", temp)
		}
		return shown
	case "read-line":
		need(1)
		return fmt.Sprintf("zhexrt.ReadLine(%s, %s)", pos, args[0])
	case "text.to-int":
		need(1)
		return fmt.Sprintf("zhexrt.ToInt(%s, %s)", pos, args[0])
	case "int.to-string":
		need(1)
		return fmt.Sprintf("zhexrt.Str(%s)", args[0])
	case "int.mod-floor":
		need(2)
		// The shared floored modulo body: division-zero on a zero modulus.
		return fmt.Sprintf("zhexrt.ModFloor(%s, %s, %s)", pos, args[0], args[1])
	case "int.and", "int.or", "int.xor":
		need(2)
		// Pure limbwise bit operations (#231): two's complement over the
		// full 128-bit width, no failure modes to carry a position for.
		return fmt.Sprintf("zhexrt.%s(%s, %s)", map[string]string{
			"int.and": "And",
			"int.or":  "Or",
			"int.xor": "Xor",
		}[x.text], args[0], args[1])
	case "int.popcount":
		need(1)
		return fmt.Sprintf("zhexrt.Popcount(%s)", args[0])
	case "int.count-trailing-zeros":
		need(1)
		return fmt.Sprintf("zhexrt.CountTrailingZeros(%s)", args[0])
	case "int.shift-left", "int.shift-right":
		need(2)
		// The shared checked bodies (#231): int-shift-count on a negative
		// count, integer-overflow when shift-left's result leaves the range.
		return fmt.Sprintf("zhexrt.%s(%s, %s, %s)", map[string]string{
			"int.shift-left":  "ShiftLeft",
			"int.shift-right": "ShiftRight",
		}[x.text], pos, args[0], args[1])
	case "console.read-all":
		return fmt.Sprintf("zhexrt.ConsoleReadAll(%s)", pos)
	case "console.arg":
		need(1)
		return fmt.Sprintf("zhexrt.ArgsAt(%s, %s)", pos, args[0])
	case "console.args":
		return "zhexrt.ProgramArgs()"
	case "console.options", "console.usage":
		need(2)
		return e.optionsCall(x, pos, args)
	case "console.args-count":
		return "zhexrt.ArgsCount()"
	case "console.exit":
		need(1)
		return fmt.Sprintf("zhexrt.ExitWith(%s, %s)", pos, args[0])
	case "console.fail":
		need(1)
		return fmt.Sprintf("zhexrt.FailWith(%s)", args[0])
	case "console.err":
		need(1)
		return fmt.Sprintf("zhexrt.ConsoleErr(%s)", args[0])
	case "console.write":
		need(1)
		return fmt.Sprintf("zhexrt.ConsoleWrite(%s, %s)", pos, args[0])
	case "console.err-write":
		need(1)
		return fmt.Sprintf("zhexrt.ConsoleErrWrite(%s)", args[0])
	case "terminal.stdin-is-tty":
		return "zhexrt.StdinIsTTY()"
	case "terminal.stdout-is-tty":
		return "zhexrt.StdoutIsTTY()"
	case "terminal.stderr-is-tty":
		return "zhexrt.StderrIsTTY()"
	case "terminal.enter-raw":
		return fmt.Sprintf("zhexrt.TerminalEnterRaw(%s)", pos)
	case "terminal.leave-raw":
		return fmt.Sprintf("zhexrt.TerminalLeaveRaw(%s)", pos)
	case "terminal.read-key":
		timeout := "zhexrt.I64(0)" // the omitted timeout default: poll
		if len(args) > 0 {
			timeout = args[0]
		}
		return fmt.Sprintf("zhexrt.TerminalReadKeyActive(%s, %s)", pos, timeout)
	case "terminal.size":
		inner, ok := resultInner(x.typ)
		if !ok {
			nativeFence(x.pos, x.text)
		}
		structName := e.inlineStructName(inner)
		names := e.inlineRecordFieldNames(inner)
		return fmt.Sprintf("zhexrt.MapResult(zhexrt.TerminalSize(%s), func(v zhexrt.TerminalSizeValue) *%s { return &%s{%s: v.Cols, %s: v.Rows} })", pos, structName, structName, names[0], names[1])
	case "net.fetch":
		need(4)
		timeout := "zhexrt.I64(300000)" // the omitted timeout-ms default: five minutes
		if len(args) > 4 {
			timeout = args[4]
		}
		return fmt.Sprintf("zhexrt.NetFetchActive(%s, %s, %s, %s, %s, %s)", pos, args[0], args[1], args[2], args[3], timeout)
	case "net.status":
		need(1)
		return fmt.Sprintf("zhexrt.NetStatus(%s)", args[0])
	case "net.status-text":
		need(1)
		return fmt.Sprintf("zhexrt.NetStatusText(%s)", args[0])
	case "net.url":
		need(1)
		return fmt.Sprintf("zhexrt.NetURL(%s)", args[0])
	case "net.headers":
		need(1)
		return fmt.Sprintf("zhexrt.NetHeaders(%s)", args[0])
	case "net.response-stream":
		need(1)
		return fmt.Sprintf("zhexrt.NetResponseStream(%s)", args[0])
	case "net.close-response":
		need(1)
		return fmt.Sprintf("zhexrt.NetCloseResponse(%s)", args[0])
	case "net.read-line":
		// The omitted defaults: the 300_000 ms stall watchdog and the
		// 1_048_576-byte line cap, in the word's parameter order.
		need(1)
		timeout := "zhexrt.I64(300000)"
		if len(args) > 1 {
			timeout = args[1]
		}
		maxBytes := "zhexrt.I64(1048576)"
		if len(args) > 2 {
			maxBytes = args[2]
		}
		return fmt.Sprintf("zhexrt.NetReadLineActive(%s, %s, %s, %s)", pos, args[0], timeout, maxBytes)
	case "net.read-chunk":
		// The omitted defaults: the 300_000 ms stall watchdog and the
		// 65_536-byte chunk, in the word's parameter order.
		need(1)
		timeout := "zhexrt.I64(300000)"
		if len(args) > 1 {
			timeout = args[1]
		}
		maxBytes := "zhexrt.I64(65536)"
		if len(args) > 2 {
			maxBytes = args[2]
		}
		return fmt.Sprintf("zhexrt.NetReadChunkActive(%s, %s, %s, %s)", pos, args[0], timeout, maxBytes)
	case "net.used":
		need(1)
		return fmt.Sprintf("zhexrt.NetUsed(%s)", args[0])
	case "net.close":
		need(1)
		return fmt.Sprintf("zhexrt.NetClose(%s)", args[0])
	case "env.get":
		need(1)
		return fmt.Sprintf("zhexrt.EnvGet(%s)", args[0])
	case "env.load":
		need(1)
		return fmt.Sprintf("zhexrt.EnvLoad(%s, %s)", pos, args[0])
	case "env.all":
		return "zhexrt.EnvAll()"
	case "proc.open-url":
		need(1)
		return fmt.Sprintf("zhexrt.ProcOpenURL(%s, %s)", pos, args[0])
	case "proc.spawn":
		need(5)
		return fmt.Sprintf("zhexrt.ProcSpawnActive(%s, %s, %s, %s, %s, %s)", pos, args[0], args[1], args[2], args[3], args[4])
	case "proc.write-line":
		need(2)
		return fmt.Sprintf("zhexrt.ProcWriteLineActive(%s, %s, %s)", pos, args[0], args[1])
	case "proc.write-bytes":
		need(2)
		return fmt.Sprintf("zhexrt.ProcWriteBytesActive(%s, %s, %s)", pos, args[0], args[1])
	case "proc.close-stdin":
		need(1)
		return fmt.Sprintf("zhexrt.ProcCloseStdin(%s)", args[0])
	case "proc.read-line":
		// timeout-ms defaults to five idle minutes, max-bytes to one mebibyte.
		need(1)
		if len(args) == 1 {
			return fmt.Sprintf("zhexrt.ProcReadLineActive(%s, %s, zhexrt.I64(300000), zhexrt.I64(1048576))", pos, args[0])
		}
		if len(args) == 2 {
			return fmt.Sprintf("zhexrt.ProcReadLineActive(%s, %s, %s, zhexrt.I64(1048576))", pos, args[0], args[1])
		}
		return fmt.Sprintf("zhexrt.ProcReadLineActive(%s, %s, %s, %s)", pos, args[0], args[1], args[2])
	case "proc.wait":
		// timeout-ms defaults to zero: wait forever.
		need(1)
		if len(args) == 1 {
			return fmt.Sprintf("zhexrt.ProcWaitActive(%s, %s, zhexrt.I64(0))", pos, args[0])
		}
		return fmt.Sprintf("zhexrt.ProcWaitActive(%s, %s, %s)", pos, args[0], args[1])
	case "proc.ended":
		need(1)
		return fmt.Sprintf("zhexrt.ProcEnded(%s)", args[0])
	case "proc.kill":
		need(1)
		return fmt.Sprintf("zhexrt.ProcKill(%s)", args[0])
	case "proc.run":
		need(8)
		return fmt.Sprintf("zhexrt.ProcRunActive(%s, %s, %s, %s, %s, %s, %s, %s, %s)",
			pos, args[0], args[1], args[2], args[3], args[4], args[5], args[6], args[7])

	// error words
	case "error.new":
		need(2)
		details := "nil"
		if len(args) > 2 {
			details = args[2]
		}
		return fmt.Sprintf("zhexrt.ErrorNew(%s, %s, %s, %s)", pos, args[0], args[1], details)
	case "error.wrap":
		need(3)
		details := "nil"
		if len(args) > 3 {
			details = args[3]
		}
		return fmt.Sprintf("zhexrt.ErrorWrap(%s, %s, %s, %s, %s)", pos, args[0], args[1], args[2], details)
	case "error.cause":
		need(1)
		return fmt.Sprintf("zhexrt.ErrorCause(%s)", args[0])
	case "error.code":
		need(1)
		return fmt.Sprintf("zhexrt.ErrorCode(%s)", args[0])
	case "error.message":
		need(1)
		return fmt.Sprintf("zhexrt.ErrorMessage(%s)", args[0])
	case "error.operation":
		need(1)
		return fmt.Sprintf("zhexrt.ErrorOperation(%s)", args[0])
	case "error.file":
		need(1)
		return fmt.Sprintf("zhexrt.ErrorFile(%s)", args[0])
	case "error.line":
		need(1)
		return fmt.Sprintf("zhexrt.ErrorLine(%s)", args[0])
	case "error.column":
		need(1)
		return fmt.Sprintf("zhexrt.ErrorColumn(%s)", args[0])
	case "error.detail":
		need(2)
		return fmt.Sprintf("zhexrt.ErrorDetail(%s, %s)", args[0], args[1])

	// ok / err
	case "ok":
		if len(args) == 0 {
			return "zhexrt.Ok(zhexrt.Unit{})"
		}
		need(1)
		return fmt.Sprintf("zhexrt.Ok(%s)", args[0])
	case "err":
		need(1)
		inner, _ := resultInner(x.typ)
		return fmt.Sprintf("zhexrt.Result[%s]{Err: %s}", e.goType(x.pos, inner), args[0])

	// temporal words
	case "date.new":
		need(3)
		return fmt.Sprintf("zhexrt.DateNew(%s, %s, %s, %s)", pos, args[0], args[1], args[2])
	case "date.parse":
		need(1)
		return fmt.Sprintf("zhexrt.DateParse(%s, %s)", pos, args[0])
	case "date.to-string":
		need(1)
		return fmt.Sprintf("zhexrt.DateToString(%s)", args[0])
	case "date.add-days":
		need(2)
		return fmt.Sprintf("zhexrt.DateAddDays(%s, %s, %s)", pos, args[0], args[1])
	case "date.today":
		need(1)
		return fmt.Sprintf("zhexrt.DateToday(%s)", args[0])
	case "time.new":
		need(3)
		return fmt.Sprintf("zhexrt.TimeNew(%s, %s, %s, %s)", pos, args[0], args[1], args[2])
	case "time.parse":
		need(1)
		return fmt.Sprintf("zhexrt.TimeParse(%s, %s)", pos, args[0])
	case "time.to-string":
		need(1)
		return fmt.Sprintf("zhexrt.TimeToString(%s)", args[0])
	case "duration.new":
		need(1)
		return fmt.Sprintf("zhexrt.DurationNew(%s, %s)", pos, args[0])
	case "duration.parse":
		need(1)
		return fmt.Sprintf("zhexrt.DurationParse(%s, %s)", pos, args[0])
	case "duration.to-string":
		need(1)
		return fmt.Sprintf("zhexrt.DurationToString(%s)", args[0])
	case "duration.between":
		need(2)
		return fmt.Sprintf("zhexrt.DurationBetween(%s, %s, %s)", pos, args[0], args[1])
	case "duration.to-milliseconds":
		need(1)
		return fmt.Sprintf("zhexrt.DurationToMilliseconds(%s)", args[0])
	case "duration.from-milliseconds":
		need(1)
		return fmt.Sprintf("zhexrt.DurationFromMilliseconds(%s, %s)", pos, args[0])
	case "duration.sleep":
		// The active-cancellation seam (#334): zhexrt.Run installs the
		// signal-driven cancel before entry, and builtinCall wraps the
		// Result with WithOperation so a failure names duration.sleep.
		need(1)
		return fmt.Sprintf("zhexrt.DurationSleepActive(%s, %s)", pos, args[0])
	case "instant.now":
		return "zhexrt.InstantNow()"
	case "instant.parse":
		need(1)
		return fmt.Sprintf("zhexrt.InstantParse(%s, %s)", pos, args[0])
	case "instant.to-string":
		need(1)
		return fmt.Sprintf("zhexrt.InstantToString(%s)", args[0])
	case "instant.add-duration":
		need(2)
		return fmt.Sprintf("zhexrt.InstantAddDuration(%s, %s, %s)", pos, args[0], args[1])
	case "timezone.load":
		need(1)
		e.usesTZData = true
		return fmt.Sprintf("zhexrt.TimeZoneLoad(%s, %s)", pos, args[0])
	case "timezone.system":
		e.usesTZData = true
		return fmt.Sprintf("zhexrt.TimeZoneSystem(%s)", pos)
	case "timezone.name":
		need(1)
		return fmt.Sprintf("zhexrt.TimeZoneName(%s)", args[0])
	case "zoned.new":
		need(3)
		return fmt.Sprintf("zhexrt.ZonedNew(%s, %s, %s, %s)", pos, args[0], args[1], args[2])
	case "zoned.to-string":
		need(1)
		return fmt.Sprintf("zhexrt.ZonedToString(%s)", args[0])
	case "zoned.instant":
		need(1)
		return fmt.Sprintf("zhexrt.ZonedInstant(%s)", args[0])
	case "zoned.in-zone":
		need(2)
		return fmt.Sprintf("zhexrt.ZonedInZone(%s, %s, %s)", pos, args[0], args[1])
	case "zoned.add-days":
		need(2)
		return fmt.Sprintf("zhexrt.ZonedAddDays(%s, %s, %s)", pos, args[0], args[1])
	case "zoned.add-duration":
		need(2)
		return fmt.Sprintf("zhexrt.ZonedAddDuration(%s, %s, %s)", pos, args[0], args[1])

	// text words
	case "text.reverse":
		need(1)
		return fmt.Sprintf("zhexrt.TextReverse(%s)", args[0])
	case "text.length":
		need(1)
		return fmt.Sprintf("zhexrt.TextLength(%s)", args[0])
	case "text.line-count":
		need(1)
		return fmt.Sprintf("zhexrt.TextLineCount(%s)", args[0])
	case "text.word-count":
		need(1)
		return fmt.Sprintf("zhexrt.TextWordCount(%s)", args[0])
	case "text.upper":
		need(1)
		return fmt.Sprintf("zhexrt.TextUpper(%s)", args[0])
	case "text.lower":
		need(1)
		return fmt.Sprintf("zhexrt.TextLower(%s)", args[0])
	case "text.trim":
		need(1)
		return fmt.Sprintf("zhexrt.TextTrim(%s)", args[0])
	case "text.contains":
		need(2)
		return fmt.Sprintf("zhexrt.TextContains(%s, %s)", args[0], args[1])
	case "text.index-of":
		need(2)
		return fmt.Sprintf("zhexrt.TextIndexOf(%s, %s)", args[0], args[1])
	case "text.code-at":
		need(2)
		return fmt.Sprintf("zhexrt.TextCodeAt(%s, %s)", args[0], args[1])
	case "text.slice":
		if len(args) == 3 {
			return fmt.Sprintf("zhexrt.TextSlice(%s, %s, %s, %s)", pos, args[0], args[1], args[2])
		}
		need(2)
		return fmt.Sprintf("zhexrt.TextSliceFrom(%s, %s, %s)", pos, args[0], args[1])
	case "text.replace":
		need(3)
		return fmt.Sprintf("zhexrt.TextReplace(%s, %s, %s, %s)", pos, args[0], args[1], args[2])
	case "text.between":
		need(3)
		return fmt.Sprintf("zhexrt.TextBetween(%s, %s, %s, %s)", pos, args[0], args[1], args[2])
	case "text.replace-once":
		need(3)
		return fmt.Sprintf("zhexrt.TextReplaceOnce(%s, %s, %s, %s)", pos, args[0], args[1], args[2])
	case "text.split":
		need(2)
		return fmt.Sprintf("zhexrt.TextSplit(%s, %s, %s)", pos, args[0], args[1])
	case "text.lines":
		need(1)
		return fmt.Sprintf("zhexrt.TextLines(%s, %s)", pos, args[0])
	case "text.join":
		need(2)
		return fmt.Sprintf("zhexrt.TextJoin(%s, %s)", args[0], args[1])
	case "text.to-code-points":
		need(1)
		return fmt.Sprintf("zhexrt.TextToCodePoints(%s, %s)", pos, args[0])
	case "text.from-code-points":
		need(1)
		return fmt.Sprintf("zhexrt.TextFromCodePoints(%s, %s)", pos, args[0])
	case "text.starts-with":
		need(2)
		return fmt.Sprintf("zhexrt.TextStartsWith(%s, %s)", args[0], args[1])
	case "text.ends-with":
		need(2)
		return fmt.Sprintf("zhexrt.TextEndsWith(%s, %s)", args[0], args[1])
	case "text.repeat":
		need(2)
		return fmt.Sprintf("zhexrt.TextRepeat(%s, %s, %s)", pos, args[0], args[1])
	case "text.pad-left":
		need(2)
		if len(args) == 2 {
			return fmt.Sprintf("zhexrt.TextPadLeft(%s, %s, %s, \" \")", pos, args[0], args[1])
		}
		return fmt.Sprintf("zhexrt.TextPadLeft(%s, %s, %s, %s)", pos, args[0], args[1], args[2])
	case "text.pad-right":
		need(2)
		if len(args) == 2 {
			return fmt.Sprintf("zhexrt.TextPadRight(%s, %s, %s, \" \")", pos, args[0], args[1])
		}
		return fmt.Sprintf("zhexrt.TextPadRight(%s, %s, %s, %s)", pos, args[0], args[1], args[2])
	case "text.wrap":
		need(2)
		return fmt.Sprintf("zhexrt.TextWrap(%s, %s, %s)", pos, args[0], args[1])
	case "text.insert":
		need(3)
		return fmt.Sprintf("zhexrt.TextInsert(%s, %s, %s, %s)", pos, args[0], args[1], args[2])
	case "text.remove":
		need(3)
		return fmt.Sprintf("zhexrt.TextRemove(%s, %s, %s)", args[0], args[1], args[2])
	// set words
	case "set.new":
		elem, _ := setTypes(x.typ)
		return fmt.Sprintf("zhexrt.NewSet[%s]()", e.goType(x.pos, elem))
	case "set.add":
		need(2)
		return fmt.Sprintf("zhexrt.SetAdd(%s, %q, %s, %s)", pos, x.text, args[0], args[1])
	case "set.remove":
		need(2)
		return fmt.Sprintf("zhexrt.SetRemove(%s, %q, %s, %s)", pos, x.text, args[0], args[1])
	case "set.contains":
		need(2)
		return fmt.Sprintf("zhexrt.SetContains(%s, %s)", args[0], args[1])
	case "set.length":
		need(1)
		return fmt.Sprintf("zhexrt.SetLength(%s)", args[0])
	case "set.values":
		need(1)
		return fmt.Sprintf("zhexrt.SetValues(%s, %q, %s)", pos, x.text, args[0])
	case "text.sentences":
		need(1)
		return fmt.Sprintf("zhexrt.TextSentences(%s, %s)", pos, args[0])

	// list words
	case "list.new":
		_, inner, _ := collectionInner(x.typ)
		return fmt.Sprintf("&zhexrt.List[%s]{}", e.goType(x.pos, inner))
	case "list.append":
		need(2)
		return fmt.Sprintf("zhexrt.ListAppend(%s, %s, %s)", pos, args[0], args[1])
	case "list.insert":
		need(3)
		return fmt.Sprintf("zhexrt.ListInsert(%s, %s, %s, %s)", pos, args[0], args[1], args[2])
	case "list.first":
		need(1)
		return fmt.Sprintf("zhexrt.ListFirst(%s, %s)", pos, args[0])
	case "list.last":
		need(1)
		return fmt.Sprintf("zhexrt.ListLast(%s, %s)", pos, args[0])
	case "list.slice":
		if len(args) == 3 {
			return fmt.Sprintf("zhexrt.ListSlice(%s, %s, %s)", args[0], args[1], args[2])
		}
		need(2)
		return fmt.Sprintf("zhexrt.ListSliceFrom(%s, %s)", args[0], args[1])
	case "list.length":
		need(1)
		return fmt.Sprintf("zhexrt.ListLength(%s)", args[0])
	case "list.is-empty":
		need(1)
		return fmt.Sprintf("(zhexrt.ListLength(%s) == zhexrt.I64(0))", args[0])
	case "list.map":
		need(2)
		return fmt.Sprintf("zhexrt.ListMap(%s, %s)", args[0], args[1])
	case "list.filter":
		need(2)
		return fmt.Sprintf("zhexrt.ListFilter(%s, %s)", args[0], args[1])
	case "list.fold":
		need(3)
		return fmt.Sprintf("zhexrt.ListFold(%s, %s, %s)", args[0], args[1], args[2])
	case "list.find":
		need(2)
		return fmt.Sprintf("zhexrt.ListFind(%s, %s)", args[0], args[1])
	case "list.any":
		need(2)
		return fmt.Sprintf("zhexrt.ListAny(%s, %s)", args[0], args[1])
	case "list.all":
		need(2)
		return fmt.Sprintf("zhexrt.ListAll(%s, %s)", args[0], args[1])
	case "list.contains":
		need(2)
		return fmt.Sprintf("zhexrt.ListContains(%s, %s)", args[0], args[1])
	case "list.sort":
		need(1)
		if x.inputType == "List<String>" {
			return fmt.Sprintf("zhexrt.ListSortStrings(%s)", args[0])
		}
		return fmt.Sprintf("zhexrt.ListSortInts(%s)", args[0])
	case "list.sort-by":
		need(2)
		if e.sortKeyIsText(x) {
			return fmt.Sprintf("zhexrt.ListSortByString(%s, %s)", args[0], args[1])
		}
		return fmt.Sprintf("zhexrt.ListSortByInt(%s, %s)", args[0], args[1])
	case "list.concat":
		need(1)
		return fmt.Sprintf("zhexrt.ListConcat(%s, %s)", pos, args[0])
	case "list.append-all":
		need(2)
		return fmt.Sprintf("zhexrt.ListAppendAll(%s, %s, %s)", pos, args[0], args[1])
	case "list.reverse":
		need(1)
		return fmt.Sprintf("zhexrt.ListReverse(%s)", args[0])
	case "list.remove-at":
		need(2)
		return fmt.Sprintf("zhexrt.ListRemoveAt(%s, %s, %s)", pos, args[0], args[1])
	case "list.unique":
		need(1)
		if x.inputType == "List<String>" {
			return fmt.Sprintf("zhexrt.ListUniqueStrings(%s)", args[0])
		}
		return fmt.Sprintf("zhexrt.ListUniqueInts(%s)", args[0])
	case "list.map-indexed":
		need(2)
		return fmt.Sprintf("zhexrt.ListMapIndexed(%s, %s)", args[0], args[1])
	case "list.zip-with":
		need(3)
		return fmt.Sprintf("zhexrt.ListZipWith(%s, %s, %s)", args[0], args[1], args[2])
	case "list.sort-with":
		need(2)
		return fmt.Sprintf("zhexrt.ListSortWith(%s, %s)", args[0], args[1])
	case "list.try-map":
		need(2)
		return fmt.Sprintf("zhexrt.ListTryMap(%s, %s)", args[0], args[1])

	// map words
	case "map.length":
		need(1)
		return fmt.Sprintf("zhexrt.MapLength(%s)", args[0])
	case "map.contains":
		need(2)
		return fmt.Sprintf("zhexrt.MapContains(%s, %s)", args[0], args[1])
	case "map.get":
		need(3)
		if _, _, ok := functionTypeParts(x.typ); ok && !x.partial {
			// Go cannot tell a function literal's type from the map's named one.
			return fmt.Sprintf("zhexrt.MapGet(%s, %s, %s(%s))", args[0], args[1], e.goType(x.pos, x.typ), args[2])
		}
		return fmt.Sprintf("zhexrt.MapGet(%s, %s, %s)", args[0], args[1], args[2])
	case "map.put":
		need(3)
		return fmt.Sprintf("zhexrt.MapPutChecked(%s, %q, %s, %s, %s)", pos, x.text, args[0], args[1], args[2])
	case "map.remove":
		need(2)
		return fmt.Sprintf("zhexrt.MapRemove(%s, %q, %s, %s)", pos, x.text, args[0], args[1])
	case "map.merge":
		need(2)
		return fmt.Sprintf("zhexrt.MapMerge(%s, %s, %s)", pos, args[0], args[1])
	case "map.keys":
		need(1)
		return fmt.Sprintf("zhexrt.MapKeys(%s, %q, %s)", pos, x.text, args[0])
	case "map.values":
		need(1)
		return fmt.Sprintf("zhexrt.MapValues(%s, %q, %s)", pos, x.text, args[0])

	// array words
	case "array.new":
		need(2)
		return fmt.Sprintf("zhexrt.ArrayNew(%s, %s, %s)", pos, args[0], args[1])
	case "array.resize":
		need(3)
		return fmt.Sprintf("zhexrt.ArrayResize(%s, %s, %s, %s)", pos, args[0], args[1], args[2])
	case "array.shape":
		need(1)
		return fmt.Sprintf("zhexrt.ArrayShape(%s)", args[0])
	case "array.rank":
		need(1)
		return fmt.Sprintf("zhexrt.ArrayRank(%s)", args[0])
	case "array.select":
		need(2)
		return fmt.Sprintf("zhexrt.ArraySelect(%s, %s, %s)", pos, args[0], args[1])
	case "array.length":
		need(1)
		return fmt.Sprintf("zhexrt.ArrayLength(%s)", args[0])

	// bytes words
	case "bytes.empty":
		return "zhexrt.BytesEmpty()"
	case "bytes.from-list":
		need(1)
		return fmt.Sprintf("zhexrt.BytesFromList(%s, %s)", pos, args[0])
	case "bytes.to-list":
		need(1)
		return fmt.Sprintf("zhexrt.BytesToList(%s, %s)", pos, args[0])
	case "bytes.length":
		need(1)
		return fmt.Sprintf("zhexrt.BytesLength(%s)", args[0])
	case "bytes.at":
		need(2)
		return fmt.Sprintf("zhexrt.BytesAt(%s, %s, %s)", pos, args[0], args[1])
	case "bytes.slice":
		need(3)
		return fmt.Sprintf("zhexrt.BytesSlice(%s, %s, %s)", args[0], args[1], args[2])
	case "bytes.concat":
		need(1)
		return fmt.Sprintf("zhexrt.BytesConcat(%s, %s)", pos, args[0])
	case "bytes.from-utf8":
		need(1)
		return fmt.Sprintf("zhexrt.BytesFromUTF8(%s, %s)", pos, args[0])
	case "bytes.to-utf8":
		need(1)
		return fmt.Sprintf("zhexrt.BytesToUTF8(%s, %s)", pos, args[0])
	case "bytes.to-utf8-lossy":
		need(1)
		return fmt.Sprintf("zhexrt.BytesToUTF8Lossy(%s)", args[0])

	// encoding, hash, and random words (#336)
	case "encoding.base64-encode":
		need(1)
		return fmt.Sprintf("zhexrt.Base64Encode(%s)", args[0])
	case "encoding.base64-decode":
		need(1)
		return fmt.Sprintf("zhexrt.Base64Decode(%s, %s)", pos, args[0])
	case "encoding.base64url-encode":
		need(1)
		return fmt.Sprintf("zhexrt.Base64URLEncode(%s)", args[0])
	case "encoding.base64url-decode":
		need(1)
		return fmt.Sprintf("zhexrt.Base64URLDecode(%s, %s)", pos, args[0])
	case "encoding.hex-encode":
		need(1)
		return fmt.Sprintf("zhexrt.HexEncode(%s)", args[0])
	case "encoding.hex-decode":
		need(1)
		return fmt.Sprintf("zhexrt.HexDecode(%s, %s)", pos, args[0])
	case "encoding.url-encode":
		need(1)
		return fmt.Sprintf("zhexrt.URLEncode(%s)", args[0])
	case "encoding.url-decode":
		need(1)
		return fmt.Sprintf("zhexrt.URLDecode(%s, %s)", pos, args[0])
	case "encoding.form-encode":
		need(1)
		return fmt.Sprintf("zhexrt.FormEncode(%s)", args[0])
	case "encoding.form-decode":
		need(1)
		return fmt.Sprintf("zhexrt.FormDecode(%s, %s)", pos, args[0])
	case "hash.sha256":
		need(1)
		return fmt.Sprintf("zhexrt.SHA256(%s)", args[0])
	case "hash.hmac-sha256":
		need(2)
		return fmt.Sprintf("zhexrt.HMACSHA256(%s, %s)", args[0], args[1])
	case "random.secure-bytes":
		need(1)
		return fmt.Sprintf("zhexrt.SecureBytes(%s, %s)", pos, args[0])
	case "random.secure-int":
		need(2)
		return fmt.Sprintf("zhexrt.SecureInt(%s, %s, %s)", pos, args[0], args[1])
	case "random.uuid":
		return fmt.Sprintf("zhexrt.UUID(%s)", pos)

	// buffer words (#342): the shared byte-backed zhexrt.Buffer; every
	// mutation returns its receiver, and the words that can fail carry pos
	// (the cap on the growing ones, UTF-8 on the line views and to-text).
	case "buffer.new":
		return "zhexrt.BufferNew()"
	case "buffer.add-line":
		need(2)
		return fmt.Sprintf("zhexrt.BufferAddLine(%s, %s, %s)", pos, args[0], args[1])
	case "buffer.append":
		need(2)
		return fmt.Sprintf("zhexrt.BufferAppend(%s, %s, %s)", pos, args[0], args[1])
	case "buffer.append-bytes":
		need(2)
		return fmt.Sprintf("zhexrt.BufferAppendBytes(%s, %s, %s)", pos, args[0], args[1])
	case "buffer.clear":
		need(1)
		return fmt.Sprintf("zhexrt.BufferClear(%s)", args[0])
	case "buffer.line-count":
		need(1)
		return fmt.Sprintf("zhexrt.BufferLineCount(%s, %s)", pos, args[0])
	case "buffer.line":
		need(2)
		return fmt.Sprintf("zhexrt.BufferLine(%s, %s, %s)", pos, args[0], args[1])
	case "buffer.set-line":
		need(3)
		return fmt.Sprintf("zhexrt.BufferSetLine(%s, %s, %s, %s)", pos, args[0], args[1], args[2])
	case "buffer.byte-length":
		need(1)
		return fmt.Sprintf("zhexrt.BufferByteLength(%s)", args[0])
	case "buffer.to-bytes":
		need(1)
		return fmt.Sprintf("zhexrt.BufferToBytes(%s)", args[0])
	case "buffer.to-text":
		need(1)
		return fmt.Sprintf("zhexrt.BufferToText(%s, %s)", pos, args[0])
	case "buffer.to-text-lossy":
		need(1)
		return fmt.Sprintf("zhexrt.BufferToTextLossy(%s)", args[0])

	// file words
	case "file.read":
		need(1)
		return fmt.Sprintf("zhexrt.FileRead(%s, %s)", pos, args[0])
	case "file.read-bytes":
		// max-bytes defaults to the Bytes cap when omitted (direct calls,
		// flow steps, and partial closures all hand in the supplied
		// arguments only — the same rule as file.write's append).
		need(1)
		if len(args) == 1 {
			return fmt.Sprintf("zhexrt.FileReadBytes(%s, %s, zhexrt.I64(%d))", pos, args[0], zhexrt.MaxBytes)
		}
		return fmt.Sprintf("zhexrt.FileReadBytes(%s, %s, %s)", pos, args[0], args[1])
	case "file.read-lossy":
		need(1)
		return fmt.Sprintf("zhexrt.FileReadLossy(%s, %s)", pos, args[0])
	case "file.open":
		need(1)
		return fmt.Sprintf("zhexrt.FileOpen(%s, %s)", pos, args[0])
	case "file.open-bytes":
		need(1)
		return fmt.Sprintf("zhexrt.FileOpenBytes(%s, %s)", pos, args[0])
	case "file.read-chunk":
		// max-bytes defaults to one 64 KiB chunk when omitted.
		need(1)
		if len(args) == 1 {
			return fmt.Sprintf("zhexrt.FileReadChunk(%s, %s, zhexrt.I64(%d))", pos, args[0], zhexrt.DefaultReadChunkBytes)
		}
		return fmt.Sprintf("zhexrt.FileReadChunk(%s, %s, %s)", pos, args[0], args[1])
	case "file.read-line":
		need(1)
		return fmt.Sprintf("zhexrt.FileReadLineOf(%s, %s)", pos, args[0])
	case "file.close":
		need(1)
		return fmt.Sprintf("zhexrt.FileClose(%s)", args[0])
	case "file.set-mode":
		need(2)
		return fmt.Sprintf("zhexrt.FileSetMode(%s, %s, %s)", pos, args[0], args[1])
	case "file.write-private":
		need(2)
		return fmt.Sprintf("zhexrt.FileWritePrivate(%s, %s, %s)", pos, args[0], args[1])
	case "file.make-folder-private":
		need(1)
		if len(args) == 1 {
			return fmt.Sprintf("zhexrt.FileMakeFolderPrivate(%s, %s, false)", pos, args[0])
		}
		return fmt.Sprintf("zhexrt.FileMakeFolderPrivate(%s, %s, %s)", pos, args[0], args[1])
	case "file.lock":
		need(1)
		if len(args) == 1 {
			return fmt.Sprintf("zhexrt.FileLock(%s, %s, false, false)", pos, args[0])
		}
		if len(args) == 2 {
			return fmt.Sprintf("zhexrt.FileLock(%s, %s, %s, false)", pos, args[0], args[1])
		}
		return fmt.Sprintf("zhexrt.FileLock(%s, %s, %s, %s)", pos, args[0], args[1], args[2])
	case "file.unlock":
		need(1)
		return fmt.Sprintf("zhexrt.LockUnlock(%s)", args[0])
	case "net.listen":
		need(2)
		return fmt.Sprintf("zhexrt.NetListen(%s, %s, %s)", pos, args[0], args[1])
	case "net.port":
		need(1)
		return fmt.Sprintf("zhexrt.NetPort(%s)", args[0])
	case "net.accept":
		need(1)
		if len(args) == 1 {
			return fmt.Sprintf("zhexrt.NetAcceptActiveOption(%s, %s, zhexrt.I64(0))", pos, args[0])
		}
		return fmt.Sprintf("zhexrt.NetAcceptActiveOption(%s, %s, %s)", pos, args[0], args[1])
	case "net.method":
		need(1)
		return fmt.Sprintf("zhexrt.NetMethod(%s)", args[0])
	case "net.request-url":
		need(1)
		return fmt.Sprintf("zhexrt.NetRequestURL(%s)", args[0])
	case "net.request-headers":
		need(1)
		return fmt.Sprintf("zhexrt.NetRequestHeaders(%s)", args[0])
	case "net.request-stream":
		need(1)
		return fmt.Sprintf("zhexrt.NetRequestStream(%s)", args[0])
	case "net.respond":
		need(5)
		return fmt.Sprintf("zhexrt.NetRespondActive(%s, %s, %s, %s, %s, %s)", pos, args[0], args[1], args[2], args[3], args[4])
	case "net.respond-stream":
		need(4)
		return fmt.Sprintf("zhexrt.NetRespondStreamActive(%s, %s, %s, %s, %s)", pos, args[0], args[1], args[2], args[3])
	case "net.write-chunk":
		need(2)
		return fmt.Sprintf("zhexrt.NetWriteChunkActive(%s, %s, %s)", pos, args[0], args[1])
	case "net.finish-response":
		need(1)
		return fmt.Sprintf("zhexrt.NetFinishResponse(%s, %s)", pos, args[0])
	case "net.close-request":
		need(1)
		return fmt.Sprintf("zhexrt.NetCloseRequest(%s)", args[0])
	case "net.close-listener":
		need(1)
		return fmt.Sprintf("zhexrt.NetCloseListener(%s)", args[0])
	case "file.write":
		need(2)
		if len(args) == 2 {
			return fmt.Sprintf("zhexrt.FileWrite(%s, %s, %s, false)", pos, args[0], args[1])
		}
		return fmt.Sprintf("zhexrt.FileWrite(%s, %s, %s, %s)", pos, args[0], args[1], args[2])
	case "file.write-bytes":
		need(2)
		if len(args) == 2 {
			return fmt.Sprintf("zhexrt.FileWriteBytes(%s, %s, %s, false)", pos, args[0], args[1])
		}
		return fmt.Sprintf("zhexrt.FileWriteBytes(%s, %s, %s, %s)", pos, args[0], args[1], args[2])
	case "file.list":
		need(1)
		return fmt.Sprintf("zhexrt.FileList(%s, %s)", pos, args[0])
	case "file.exists":
		need(1)
		return fmt.Sprintf("zhexrt.FileExists(%s, %s)", pos, args[0])
	case "file.size":
		need(1)
		return fmt.Sprintf("zhexrt.FileSize(%s, %s)", pos, args[0])
	case "file.modified":
		need(1)
		return fmt.Sprintf("zhexrt.FileModified(%s, %s)", pos, args[0])
	case "file.join":
		need(2)
		return fmt.Sprintf("zhexrt.FileJoin(%s, %s)", args[0], args[1])
	case "file.base":
		need(1)
		return fmt.Sprintf("zhexrt.FileBase(%s)", args[0])
	case "file.extension":
		need(1)
		return fmt.Sprintf("zhexrt.FileExtension(%s)", args[0])
	case "file.directory-of":
		need(1)
		return fmt.Sprintf("zhexrt.FileDirectoryOf(%s)", args[0])
	case "file.make-folder":
		need(1)
		if len(args) == 1 {
			return fmt.Sprintf("zhexrt.FileMakeFolder(%s, %s, false)", pos, args[0])
		}
		return fmt.Sprintf("zhexrt.FileMakeFolder(%s, %s, %s)", pos, args[0], args[1])
	case "file.make-temp-folder":
		if len(args) == 0 {
			return fmt.Sprintf("zhexrt.FileMakeTempFolder(%s, \"zhex-\")", pos)
		}
		return fmt.Sprintf("zhexrt.FileMakeTempFolder(%s, %s)", pos, args[0])
	case "file.delete":
		need(1)
		return fmt.Sprintf("zhexrt.FileDelete(%s, %s)", pos, args[0])
	case "file.delete-tree":
		need(1)
		return fmt.Sprintf("zhexrt.FileDeleteTree(%s, %s)", pos, args[0])
	case "file.move":
		need(2)
		if len(args) == 2 {
			return fmt.Sprintf("zhexrt.FileMove(%s, %s, %s, false)", pos, args[0], args[1])
		}
		return fmt.Sprintf("zhexrt.FileMove(%s, %s, %s, %s)", pos, args[0], args[1], args[2])
	case "file.sync":
		need(1)
		return fmt.Sprintf("zhexrt.FileSync(%s, %s)", pos, args[0])

	// json tree words
	case "json.field":
		need(2)
		return fmt.Sprintf("zhexrt.JsonFieldOption(%s, %s)", args[0], args[1])
	case "json.at":
		need(2)
		return fmt.Sprintf("zhexrt.JsonAt(%s, %s)", args[0], args[1])
	case "json.text", "json.int", "json.bool", "json.list", "json.object":
		need(2)
		name := map[string]string{"json.text": "JsonText", "json.int": "JsonInt", "json.bool": "JsonBool", "json.list": "JsonList", "json.object": "JsonObject"}[x.text]
		return fmt.Sprintf("zhexrt.%s(%s, %s, %s)", name, pos, args[0], args[1])
	case "json.parse":
		need(1)
		return fmt.Sprintf("zhexrt.JsonParse(%s, %s)", pos, args[0])
	case "json.encode":
		need(1)
		if x.jsonSchema == nil {
			return fmt.Sprintf("zhexrt.JsonEncode(%s, %s)", pos, args[0])
		}
		return fmt.Sprintf("zhexrt.JsonEncodeValue(%s, %s, %s)", pos, args[0], e.jsonCodecExpr(x.jsonSchema, false))
	case "json.decode":
		need(2)
		return fmt.Sprintf("zhexrt.JsonDecodeValue(%s, %s, %s, %s)", pos, args[0], args[1], e.jsonCodecExpr(x.jsonSchema, true))
	}
	return ""
}

// sortKeyIsText reports whether sort-by's key function returns String.
func (e *nativeEmitter) sortKeyIsText(x *expression) bool {
	if len(x.args) >= 2 {
		if _, result, ok := functionTypeParts(x.args[1].typ); ok {
			return result == stringType
		}
	}
	return false
}

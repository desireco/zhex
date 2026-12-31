package lang

import "fmt"

// builtinCore emits a builtin's call lines with every argument already on
// the stack (used by thunk bodies; args were env-unboxed or param-loaded).
func (e *watEmitter) builtinCore(x *expression) {
	switch x.text {
	case "json.field", "json.text", "json.int", "json.bool", "json.list", "json.object":
		e.line("call " + watJsonFieldWords[x.text])
	case "json.at":
		e.line("call " + watJsonAt)
	case "error.new", "error.wrap", "error.cause", "error.code", "error.message",
		"error.detail", "error.operation", "error.file", "error.line", "error.column":
		e.errorWord(x)
	case "text.reverse":
		e.line("call " + watTextReverse)
	case "text.length":
		e.line("array.len")
		e.line("i64.extend_i32_u")
	case "text.slice":
		if len(x.args) == 2 {
			e.line("i64.const 9223372036854775807") // omitted end: the end of the text
		}
		e.line("call " + watTextSlice)
	case "text.index-of":
		e.line("call " + watTextIndexOf)
	case "text.contains":
		e.line("call " + watTextContains)
	case "text.upper":
		e.line("call " + watTextUpper)
	case "text.lower":
		e.line("call " + watTextLower)
	case "text.trim":
		e.line("call " + watTextTrim)
	case "text.split":
		e.line("call " + watTextSplit)
	case "text.lines":
		e.line("call " + watTextLines)
	case "text.join":
		e.line("call " + watTextJoin)
	case "text.replace":
		e.line("call " + watTextReplace)
	case "text.replace-once":
		e.line("call " + watTextReplaceOnce)
	case "text.between":
		e.line("call " + watTextBetween)
	case "map.get":
		k, v := e.mapSpecs(x)
		e.line("call " + watMapGet(k, v))
		if isUnitValue(x.typ) {
			e.line("drop")
		} else if v == watSpecRef {
			e.castFromEqref(x.typ)
		}
	case "text.starts-with":
		e.line("call " + watTextStartsWith)
	case "text.ends-with":
		e.line("call " + watTextEndsWith)
	case "text.line-count":
		e.line("call " + watTextLineCount)
	case "text.word-count":
		e.line("call " + watTextWordCount)
	case "text.to-int":
		e.line("call " + watTextToInt)
	case "int.to-string":
		e.line("call " + watIntToString)
	case "int.mod-floor":
		e.line("call " + watIntModFloor)
	case "list.contains":
		_, inner, _ := collectionInner(x.args[0].typ)
		e.line("call " + watListContains(watSpecOf(inner)))
	case "list.slice":
		_, inner, _ := collectionInner(x.args[0].typ)
		if len(x.args) == 2 {
			e.line("i64.const 9223372036854775807")
		}
		e.line("call " + watListSlice(watSpecOf(inner)))
	case "bytes.empty":
		e.line("call " + watBytesEmpty)
	case "bytes.from-list":
		e.line("call " + watBytesFromList)
	case "bytes.to-list":
		e.line("call " + watBytesToList)
	case "bytes.length":
		e.line("call " + watBytesLength)
	case "bytes.at":
		if x.checkedCollection {
			e.line("call " + watBytesAtChecked)
		} else {
			e.line("call " + watBytesAtPlain)
		}
	case "bytes.slice":
		e.line("call " + watBytesSlice)
	case "bytes.concat":
		if x.checkedCollection {
			e.line("call " + watBytesConcatChecked)
		} else {
			e.line("call " + watBytesConcatPlain)
		}
	case "bytes.from-utf8":
		e.line("call " + watBytesFromUTF8)
	case "bytes.to-utf8":
		e.line("call " + watBytesToUTF8)
	case "bytes.to-utf8-lossy":
		e.line("call " + watBytesToUTF8Lossy)
	case "value.show":
		e.emitShowCore(x)
	case "print":
		e.printCore(x, true)
	case "console.write":
		e.line("call " + watPrintStr)
	case "file.close":
		e.line("call " + watFileClose)
	case "file.write":
		if len(x.args) < 3 {
			e.line("i32.const 0") // omitted append default: false
		}
		e.line("call " + watFileWrite)
	case "file.write-bytes":
		if len(x.args) < 3 {
			e.line("i32.const 0") // omitted append default: false
		}
		e.line("call " + watFileWriteBytes)
	case "buffer.add-line":
		e.line("call " + watBufferAddLine)
	case "buffer.append":
		e.line("call " + watBufferAppend)
	case "buffer.append-bytes":
		e.line("call " + watBufferAppendBytes)
	case "buffer.clear":
		e.line("call " + watBufferClear)
	case "buffer.line-count":
		e.line("call " + watBufferLineCount)
	case "buffer.line":
		if x.checkedCollection {
			e.line("call " + watBufferLine)
		} else {
			e.line("call " + watBufferLinePlain)
		}
	case "buffer.set-line":
		if x.checkedCollection {
			e.line("call " + watBufferSetLine)
		} else {
			e.line("call " + watBufferSetLinePlain)
		}
	case "buffer.to-text":
		e.line("call " + watBufferToText)
	case "buffer.to-bytes":
		e.line("call " + watBufferToBytes)
	case "buffer.to-text-lossy":
		e.line("call " + watBufferToTextLossy)
	case "buffer.byte-length":
		e.line("call " + watBufferByteLength)
	default:
		watFence(x.pos, x.text)
	}
}

func (e *watEmitter) builtinCall(x *expression) {
	switch x.text {
	case "value.show":
		e.emitShowCall(x)
	case "print":
		e.printCall(x)
	case "console.write":
		// Raw stdout text: the existing print staging without the newline.
		e.expr(x.args[0])
		e.line("call " + watPrintStr)
	case "int.to-string":
		e.expr(x.args[0])
		e.line("call " + watIntToString)
	case "int.mod-floor":
		// The prelude helper floors the remainder and fails code 29 on a
		// zero modulus.
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watIntModFloor)
	case "int.and", "int.or", "int.xor":
		// Unchecked limbwise bit ops (#231): inline i64 instructions, the
		// text.length pattern — no prelude helper needed without checks.
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line(map[string]string{
			"int.and": "i64.and",
			"int.or":  "i64.or",
			"int.xor": "i64.xor",
		}[x.text])
	case "int.shift-left", "int.shift-right":
		// The prelude helpers fence the count (int-shift-count, the 64-bit
		// build's int-shift-width) and check shift-left's overflow (#231).
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + map[string]string{
			"int.shift-left":  watIntShl,
			"int.shift-right": watIntShr,
		}[x.text])
	case "duration.new":
		e.expr(x.args[0]) // passthrough: Duration is Int's unboxed i64 repr
	case "duration.from-milliseconds":
		// the prelude range-checks before multiplying (fixed fail code 25);
		// Duration is Int's unboxed i64 repr, so the result flows through
		e.expr(x.args[0])
		e.line("call " + watDurationFromMs)
	case "duration.to-milliseconds":
		// time.Duration.Milliseconds is int64 division truncating toward
		// zero — i64.div_s, also at the MinInt64 edge; no helper needed
		e.expr(x.args[0])
		e.line("i64.const 1000000")
		e.line("i64.div_s")
	case "duration.parse":
		e.expr(x.args[0])
		e.line("call " + watDurationParse)
	case "duration.to-string":
		e.expr(x.args[0])
		e.line("call " + watDurationToString)
	case "read-line":
		e.expr(x.args[0])
		e.line("call " + watReadLine)
	case "console.read-all":
		e.line("call " + watReadAll)
	case "fail":
		// fail(code, message) builds error.new's Error at the fail call
		// and leaves through the same word exit a propagating try takes
		// (the top level traps with the message, as an unhandled try).
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("ref.null $zhex_map_str_ref")
		if e.readsPlace {
			e.stringConst("error.new")
			e.pushPlace(x.pos)
		} else {
			e.line("ref.null $zhex_string")
			e.line("ref.null $zhex_string")
			e.line("i32.const 0")
			e.line("i32.const 0")
		}
		e.line("call $zhex_error_new")
		tmp := e.temp("errarg", e.watLocalType(errorType))
		e.line("local.set " + tmp)
		e.line("i32.const 1")
		e.line("local.get " + tmp)
		e.line("struct.new " + watTypeResult)
		res := e.temp("res", "(ref null "+watTypeResult+")")
		e.line("local.set " + res)
		e.emitResultUnwrap(res, unitType)
		e.line("unreachable") // the unwrap always exits; value positions stay polymorphic
	case "error.new", "error.wrap", "error.cause", "error.code", "error.message",
		"error.detail", "error.operation", "error.file", "error.line", "error.column":
		for _, a := range x.args {
			e.expr(a)
		}
		e.errorWord(x)
	case "file.join":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watPathJoin)
	case "file.base", "file.extension", "file.directory-of":
		e.expr(x.args[0])
		e.line("call " + map[string]string{
			"file.base":         watPathBase,
			"file.extension":    watPathExtension,
			"file.directory-of": watPathDirOf,
		}[x.text])
	case "file.read":
		e.expr(x.args[0])
		e.line("call " + watFileRead)
	case "file.open":
		e.expr(x.args[0])
		e.line("call " + watFileOpen)
	case "file.read-line":
		e.expr(x.args[0])
		e.line("call " + watFileReadLine)
	case "file.close":
		e.expr(x.args[0])
		e.line("call " + watFileClose)
	case "file.write":
		e.expr(x.args[0])
		e.expr(x.args[1])
		if len(x.args) > 2 {
			e.expr(x.args[2]) // an explicit append flag; defaults fill omissions
		}
		e.pushBuiltinDefaults(x)
		e.line("call " + watFileWrite)
	case "file.write-bytes":
		e.expr(x.args[0])
		e.expr(x.args[1])
		if len(x.args) > 2 {
			e.expr(x.args[2])
		}
		e.pushBuiltinDefaults(x)
		e.line("call " + watFileWriteBytes)
	case "file.list":
		e.expr(x.args[0])
		e.line("call " + watFileList)
	case "file.exists":
		// the plain Bool form; the checked try/catch form fences with the
		// other checked collection operations (DESIGN-M3 §8)
		e.expr(x.args[0])
		e.line("call " + watFileExists)
	case "file.size":
		e.expr(x.args[0])
		e.line("call " + watFileSize)
	case "file.modified":
		// Deliberate browser/WASI fence: file.modified returns Instant, and
		// the compiled subset carries no temporal types beyond Duration.
		watFence(x.pos, x.text)
	// #335 byte reads: a deliberate browser/WASI scope fence, spelled out
	// beside the supported file words instead of left to the default. The
	// wasm host subset has no byte-read imports yet (DESIGN-M3 §8), so the
	// four words fail by name like file.free-space, and their Int trailing
	// defaults never reach pushBuiltinDefaults.
	case "file.read-bytes", "file.read-lossy", "file.open-bytes", "file.read-chunk":
		watFence(x.pos, x.text)
	case "file.make-folder":
		e.expr(x.args[0])
		if len(x.args) > 1 {
			e.expr(x.args[1]) // an explicit parents flag; defaults fill omissions
		}
		e.pushBuiltinDefaults(x)
		e.line("call " + watFileMakeFolder)
	case "file.delete":
		e.expr(x.args[0])
		e.line("call " + watFileDelete)
	case "file.delete-tree":
		e.expr(x.args[0])
		e.line("call " + watFileDeleteTree)
	case "file.move":
		e.expr(x.args[0])
		e.expr(x.args[1])
		if len(x.args) > 2 {
			e.expr(x.args[2]) // an explicit overwrite flag; defaults fill omissions
		}
		e.pushBuiltinDefaults(x)
		e.line("call " + watFileMove)
	case "file.set-mode", "file.write-private", "file.make-folder-private", "file.make-temp-folder", "file.lock", "file.unlock":
		// Deliberate browser/WASI fence (#340): permission bits and advisory
		// locking ship on the interpreter and native targets only — no
		// fs_chmod/fs_lock host imports are added to this build.
		watFence(x.pos, x.text)
	case "proc.spawn", "proc.write-line", "proc.write-bytes", "proc.close-stdin", "proc.read-line", "proc.wait", "proc.ended", "proc.kill":
		// Deliberate browser/WASI fence (#352): child processes ship on the
		// interpreter and native targets only — no process host imports are
		// added to this build, and no Proc value can exist here.
		watFence(x.pos, x.text)
	case "bytes.empty":
		e.line("call " + watBytesEmpty)
	case "bytes.from-list":
		e.expr(x.args[0])
		e.line("call " + watBytesFromList)
	case "bytes.to-list":
		e.expr(x.args[0])
		e.line("call " + watBytesToList)
	case "bytes.length":
		e.expr(x.args[0])
		e.line("call " + watBytesLength)
	case "bytes.at":
		e.expr(x.args[0])
		e.expr(x.args[1])
		if x.checkedCollection {
			e.line("call " + watBytesAtChecked)
		} else {
			e.line("call " + watBytesAtPlain)
		}
	case "bytes.slice":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.expr(x.args[2])
		e.line("call " + watBytesSlice)
	case "bytes.concat":
		e.expr(x.args[0])
		if x.checkedCollection {
			e.line("call " + watBytesConcatChecked)
		} else {
			e.line("call " + watBytesConcatPlain)
		}
	case "bytes.from-utf8":
		e.expr(x.args[0])
		e.line("call " + watBytesFromUTF8)
	case "bytes.to-utf8":
		e.expr(x.args[0])
		e.line("call " + watBytesToUTF8)
	case "bytes.to-utf8-lossy":
		e.expr(x.args[0])
		e.line("call " + watBytesToUTF8Lossy)
	case "buffer.new":
		e.line("call " + watBufferNew)
	case "buffer.add-line":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watBufferAddLine)
	case "buffer.line-count":
		e.expr(x.args[0])
		e.line("call " + watBufferLineCount)
	case "buffer.line":
		e.expr(x.args[0])
		e.expr(x.args[1])
		if x.checkedCollection {
			e.line("call " + watBufferLine)
		} else {
			e.line("call " + watBufferLinePlain)
		}
	case "buffer.set-line":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.expr(x.args[2])
		if x.checkedCollection {
			e.line("call " + watBufferSetLine)
		} else {
			e.line("call " + watBufferSetLinePlain)
		}
	case "buffer.append":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watBufferAppend)
	case "buffer.append-bytes":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watBufferAppendBytes)
	case "buffer.clear":
		e.expr(x.args[0])
		e.line("call " + watBufferClear)
	case "buffer.byte-length":
		e.expr(x.args[0])
		e.line("call " + watBufferByteLength)
	case "buffer.to-bytes":
		e.expr(x.args[0])
		e.line("call " + watBufferToBytes)
	case "buffer.to-text":
		// the strict Result (#342): try/catch unwrap it like file.read
		e.expr(x.args[0])
		e.line("call " + watBufferToText)
	case "buffer.to-text-lossy":
		e.expr(x.args[0])
		e.line("call " + watBufferToTextLossy)
	case "json.field", "json.text", "json.int", "json.bool", "json.list", "json.object":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.builtinCore(x)
	case "json.at":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.builtinCore(x)
	case "json.parse":
		e.expr(x.args[0])
		e.line("call " + watJsonParse)
	case "json.encode":
		e.expr(x.args[0])
		if x.jsonSchema == nil {
			e.line("ref.null " + watTypeJsonSchema) // Json tree path: no schema
		} else {
			e.boxEnv(x.args[0].typ) // uniform eqref value, M1 boxing
			e.emitSchemaCall(x.jsonSchema)
		}
		e.line("call " + watJsonEncode)
	case "json.decode":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.boxEnv(x.args[1].typ) // uniform eqref defaults, M1 boxing
		e.emitSchemaCall(x.jsonSchema)
		e.line("call " + watJsonDecode)
	case "xml.decode":
		// mirrors json.decode (DESIGN-M4 §2): boxed defaults, the M3 schema
		// builder (which also registers node names for `expected <Type>`),
		// then the pure prelude decode; works as a flow step the same way.
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.boxEnv(x.args[1].typ)
		e.emitSchemaCall(x.jsonSchema)
		e.line("call " + watXmlDecode)
	case "env.get":
		e.expr(x.args[0])
		e.line("call " + watEnvGet) // Option<String> as a plain eq reference
	case "env.load":
		if len(x.args) > 0 { // the only builtin whose default can be the sole argument
			e.expr(x.args[0])
		}
		e.pushBuiltinDefaults(x)
		e.line("call " + watEnvLoad)
	case "ok":
		if len(x.args) == 0 {
			e.wrapSuccess(unitType)
			break
		}
		e.expr(x.args[0])
		e.wrapSuccess(x.args[0].typ)
	case "err":
		e.expr(x.args[0])
		tmp := e.temp("errarg", e.watLocalType(errorType))
		e.line("local.set " + tmp)
		e.line("i32.const 1")
		e.line("local.get " + tmp)
		e.line("struct.new " + watTypeResult)
	case "list.new":
		_, inner, _ := collectionInner(x.typ)
		e.line("call " + watListNew(watSpecOf(inner)))
	case "list.append":
		_, inner, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.expr(x.args[1])
		if isUnitValue(inner) {
			e.line("ref.null eq")
		}
		e.line("call " + watListAppend(watSpecOf(inner)))
	case "list.length":
		_, inner, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.line("call " + watListLength(watSpecOf(inner)))
	case "list.is-empty":
		_, inner, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.line("call " + watListLength(watSpecOf(inner)))
		e.line("i64.eqz")
	case "list.contains":
		_, inner, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watListContains(watSpecOf(inner)))
	case "list.first", "list.last":
		// the end words (plain form only; try/catch fence with the other
		// checked collection operations): first/last read index 0 / len-1
		// through the plain get.
		_, inner, _ := collectionInner(x.inputType)
		spec := watSpecOf(inner)
		e.expr(x.args[0])
		e.line("call " + map[string]string{
			"list.first": watListFirst(spec),
			"list.last":  watListLast(spec),
		}[x.text])
		if spec == watSpecRef && !isUnitValue(inner) {
			e.castFromEqref(inner)
		}
	case "list.slice":
		_, inner, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.expr(x.args[1])
		if len(x.args) == 3 {
			e.expr(x.args[2])
		} else {
			e.line("i64.const 9223372036854775807")
		}
		e.line("call " + watListSlice(watSpecOf(inner)))
	case "array.new":
		_, inner, _ := collectionInner(x.typ)
		e.expr(x.args[0])
		e.expr(x.args[1])
		if isUnitValue(inner) {
			e.line("ref.null eq")
		}
		e.line("call " + watArrayNew(watSpecOf(inner)))
	case "array.length":
		_, inner, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.line("call " + watArrayLength(watSpecOf(inner)))
	case "text.reverse", "text.upper", "text.lower", "text.trim", "text.line-count", "text.word-count":
		e.expr(x.args[0])
		e.line("call " + map[string]string{
			"text.reverse":    watTextReverse,
			"text.upper":      watTextUpper,
			"text.lower":      watTextLower,
			"text.trim":       watTextTrim,
			"text.line-count": watTextLineCount,
			"text.word-count": watTextWordCount,
		}[x.text])
	case "text.length":
		// Inlined: the string is a code-point array (DESIGN-M2 §1).
		e.expr(x.args[0])
		e.line("array.len")
		e.line("i64.extend_i32_u")
	case "text.slice":
		e.expr(x.args[0])
		e.expr(x.args[1])
		if len(x.args) == 3 {
			e.expr(x.args[2])
		} else {
			e.line("i64.const 9223372036854775807")
		}
		e.line("call " + watTextSlice)
	case "text.index-of":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watTextIndexOf)
	case "text.contains":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watTextContains)
	case "text.lines":
		e.expr(x.args[0])
		e.line("call " + watTextLines)
	case "text.split":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watTextSplit)
	case "text.join":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watTextJoin)
	case "text.replace":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.expr(x.args[2])
		e.line("call " + watTextReplace)
	case "text.replace-once":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.expr(x.args[2])
		e.builtinCore(x)
	case "text.between":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.expr(x.args[2])
		e.builtinCore(x)
	case "text.starts-with":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watTextStartsWith)
	case "text.ends-with":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watTextEndsWith)
	case "text.to-int":
		e.expr(x.args[0])
		e.line("call " + watTextToInt)
	case "map.length":
		k, v := e.mapSpecs(x)
		e.expr(x.args[0])
		e.line("call " + watMapLength(k, v))
	case "map.contains":
		k, v := e.mapSpecs(x)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watMapContains(k, v))
	case "map.get":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.expr(x.args[2])
		if isUnitValue(x.args[2].typ) {
			e.line("ref.null eq")
		}
		e.builtinCore(x)
	case "map.put":
		k, v := e.mapSpecs(x)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.expr(x.args[2])
		if isUnitValue(x.args[2].typ) {
			e.line("ref.null eq")
		}
		e.line("call " + watMapPut(k, v)) // returns the same map (flows)
	case "map.remove":
		k, v := e.mapSpecs(x)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watMapRemove(k, v)) // returns the same map (flows)
	case "map.merge":
		k, v := e.mapSpecs(x)
		e.expr(x.args[0]) // target (only the target is guarded)
		e.expr(x.args[1])
		e.line("call " + watMapMerge(k, v)) // returns the target
	case "map.keys":
		k, v := e.mapSpecs(x)
		e.expr(x.args[0])
		e.line("call " + watMapKeys(k, v))
	case "map.values":
		k, v := e.mapSpecs(x)
		e.expr(x.args[0])
		e.line("call " + watMapValues(k, v))
	case "set.new":
		// A zero-arg word has no inputType; the result type names the domain.
		elemType, _ := setTypes(x.typ)
		e.line("call " + watMapNew(mapKeySpec(elemType), watSpecRef)) // the degenerate map: keys, no payload
	case "set.add":
		k, v := e.setSpecs(x)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("ref.null eq")             // no payload: the member is the key
		e.line("call " + watMapPut(k, v)) // present member is a payload rewrite
	case "set.remove":
		k, v := e.setSpecs(x)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watMapRemove(k, v)) // returns the same set (flows)
	case "set.contains":
		k, v := e.setSpecs(x)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watMapContains(k, v))
	case "set.length":
		k, v := e.setSpecs(x)
		e.expr(x.args[0])
		e.line("call " + watMapLength(k, v))
	case "set.values":
		k, _ := e.setSpecs(x)
		e.expr(x.args[0])
		e.line("call " + watSetValues(k))
	case "list.map":
		if _, cbResult, _ := functionTypeParts(x.args[1].typ); isUnitValue(cbResult) {
			// no void-result row exists in the callback grid (DESIGN-M4 §3a)
			watFence(x.pos, "callbacks with Unit results")
		}
		_, in, _ := collectionInner(x.inputType)
		_, out, _ := collectionInner(x.typ)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.markInvocation(x.pos)
		e.line("call " + watListMap(watSpecOf(in), watSpecOf(out)))
	case "list.filter":
		_, in, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watListFilter(watSpecOf(in)))
	case "list.fold":
		if _, stepResult, _ := functionTypeParts(x.args[2].typ); isUnitValue(stepResult) {
			watFence(x.pos, "callbacks with Unit results") // no void row (§3a)
		}
		_, in, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.expr(x.args[2])
		e.markInvocation(x.pos)
		e.line("call " + watListFold(watSpecOf(in), watSpecOf(x.args[1].typ)))
		e.castFromEqref(x.args[1].typ) // the fold helper returns (ref null eq)
	case "list.find":
		_, in, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watListFind(watSpecOf(in)))
	case "list.any":
		_, in, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watListAny(watSpecOf(in)))
	case "list.all":
		_, in, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watListAll(watSpecOf(in)))
	case "list.sort":
		_, in, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.line("call " + watListSort(watSpecOf(in)))
	case "list.sort-by":
		_, in, _ := collectionInner(x.inputType)
		_, key, _ := functionTypeParts(x.args[1].typ)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watListSortBy(watSpecOf(in), watSpecOf(key)))
	case "list.concat":
		_, inner, _ := collectionInner(x.typ)
		e.expr(x.args[0])
		e.line("call " + watListConcat(watSpecOf(inner)))
	case "list.append-all":
		_, inner, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watListAppendAll(watSpecOf(inner)))
	case "list.reverse":
		_, inner, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.line("call " + watListReverse(watSpecOf(inner)))
	case "list.remove-at":
		_, inner, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watListRemoveAt(watSpecOf(inner)))
	case "list.unique":
		_, inner, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.line("call " + watListUnique(watSpecOf(inner)))
	case "list.map-indexed":
		if _, cbResult, _ := functionTypeParts(x.args[1].typ); isUnitValue(cbResult) {
			watFence(x.pos, "callbacks with Unit results")
		}
		_, in, _ := collectionInner(x.inputType)
		_, out, _ := collectionInner(x.typ)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.markInvocation(x.pos)
		e.line("call " + watListMapIndexed(watSpecOf(in), watSpecOf(out)))
	case "list.zip-with":
		if _, cbResult, _ := functionTypeParts(x.args[2].typ); isUnitValue(cbResult) {
			watFence(x.pos, "callbacks with Unit results")
		}
		_, inA, _ := collectionInner(x.args[0].typ)
		_, inB, _ := collectionInner(x.args[1].typ)
		_, out, _ := collectionInner(x.typ)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.expr(x.args[2])
		e.markInvocation(x.pos)
		e.line("call " + watListZipWith(watSpecOf(inA), watSpecOf(inB), watSpecOf(out)))
	case "list.sort-with":
		_, in, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watListSortWith(watSpecOf(in)))
	case "list.try-map":
		_, in, _ := collectionInner(x.inputType)
		innerResult, _ := resultInner(x.typ)
		_, out, _ := collectionInner(innerResult)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.markInvocation(x.pos)
		e.line("call " + watListTryMap(watSpecOf(in), watSpecOf(out)))
	case "array.select":
		_, in, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watArraySelect(watSpecOf(in)))
	default:
		watFence(x.pos, x.text)
	}
}

// pushBuiltinDefaults emits the constant trailing defaults a builtin call
// site omitted, mirroring eval's runtime append from builtinTrailingDefaults
// (the values are constants, so emission is static). Each default renders by
// its table row's declared kind: a value struct cannot tell an Int 0 from
// Bool false or an empty String, and guessing from the value once rendered a
// default as a neighbouring argument's type.
func (e *watEmitter) pushBuiltinDefaults(x *expression) {
	d, ok := builtinTrailingDefaults[x.text]
	if !ok || len(x.args) >= d.arity {
		return
	}
	first := len(x.args) - (d.arity - len(d.values))
	for _, v := range d.values[first:] {
		switch d.kind {
		case intType:
			// the WAT lane carries Ints as i64; a default wider than that
			// fences like a wide literal instead of truncating
			if !v.number.Fits64() {
				watFence(x.pos, "integers beyond the signed 64-bit range")
			}
			e.linef("i64.const %d", v.number.AsInt64())
		case stringType:
			e.stringConst(v.text)
		default:
			if v.boolean {
				e.line("i32.const 1")
			} else {
				e.line("i32.const 0")
			}
		}
	}
}

// emitSchemaCall pushes one decode-schema reference for a typed json call
// site — `call $zjson_schema<N>` — and queues the builder function plus the
// make/get thunks its record nodes need: one per call site, no caching
// (DESIGN-M3 §6; the schema's func fields are watnames_m3's flagged
// deviation).
func (e *watEmitter) emitSchemaCall(s *jsonSchema) {
	name := watJsonSchemaBuilder(e.nextIDInt())
	e.appendSchemaFuncs(name, s)
	e.line("call " + name)
}

// appendSchemaFuncs emits the $zjson_schema<N> builder (post-order node
// construction, one local per schema node) and, per record node, the
// $zjson_make<N>/get<N> thunks converting between the record struct and the
// boxed-fields eqref array. Everything lands in the thunks section.
func (e *watEmitter) appendSchemaFuncs(name string, root *jsonSchema) {
	savedB, savedDepth := e.b, e.depth
	savedLocals, savedCount := e.locals, e.localCount
	savedBindings, savedTemps := e.bindings, e.temps
	e.b.Reset()
	e.depth, e.locals, e.localCount = 1, nil, 0
	e.bindings, e.temps = map[*binding]string{}, map[string]string{}
	defer func() {
		e.b, e.depth = savedB, savedDepth
		e.locals, e.localCount = savedLocals, savedCount
		e.bindings, e.temps = savedBindings, savedTemps
	}()

	leafKind := map[string]int{"int": watJsonSchemaInt, "bool": watJsonSchemaBool, "string": watJsonSchemaString}
	innerKind := map[string]int{"list": watJsonSchemaList, "map": watJsonSchemaMap, "option": watJsonSchemaOption}
	var records []struct {
		thunk  string
		isMake bool
		r      *recordType
	}
	// defs are the field defaults the types declare: one thunk each, so a
	// decode fills an omitted field afresh per record (#488).
	var defs []struct {
		thunk string
		expr  *expression
		typ   valueType
	}
	nodes := 0
	newLocal := func(typ string) string {
		local := fmt.Sprintf("$sn%d", nodes)
		nodes++
		e.locals = append(e.locals, local+" (ref null "+typ+")")
		return local
	}
	// Each schema node registers its Zhex type name beside the node ref in
	// the M4 names table (reset per build): the xml decode renders
	// `expected <Type>` failures with the interpreter's jsonSchema.typ
	// string — record names and aliases included — and nothing else reads
	// it (DESIGN-M4 §2b).
	e.locals = append(e.locals, "$zxml_tname (ref null "+watTypeString+")")
	e.line("(global.set " + watXmlNames + " (ref.null " + watTypeArrRef + "))")
	var build func(s *jsonSchema) string
	build = func(s *jsonSchema) string {
		local := newLocal(watTypeJsonSchema)
		switch s.kind {
		case "int", "bool", "string":
			e.linef("i32.const %d", leafKind[s.kind])
			e.line("ref.null " + watTypeJsonSchema)
			e.line("ref.null " + watTypeArrRef)
			e.line("ref.null " + watTypeJsonMakeFn)
			e.line("ref.null " + watTypeJsonGetFn)
		case "list", "map", "option":
			child := build(s.element)
			e.linef("i32.const %d", innerKind[s.kind])
			e.line("local.get " + child)
			e.line("ref.null " + watTypeArrRef)
			e.line("ref.null " + watTypeJsonMakeFn)
			e.line("ref.null " + watTypeJsonGetFn)
		case "record":
			r := e.byID[string(s.typ)]
			if r == nil {
				watFence(e.pos, string(s.typ))
			}
			children := make([]string, len(s.fields))
			for i := range s.fields {
				children[i] = build(s.fields[i].schema)
			}
			for i, f := range s.fields {
				e.stringConst(f.name)
				e.line("local.get " + children[i])
				if f.defExpr != nil {
					defThunk := watJsonDefThunk(e.nextIDInt())
					defs = append(defs, struct {
						thunk string
						expr  *expression
						typ   valueType
					}{defThunk, f.defExpr, r.fields[i].typ})
					e.line("ref.func " + defThunk)
				} else {
					e.line("ref.null " + watTypeJsonDefFn)
				}
				e.line("struct.new " + watTypeJsonField)
			}
			e.linef("array.new_fixed %s %d", watTypeArrRef, len(s.fields))
			arr := newLocal(watTypeArrRef)
			e.line("local.set " + arr)
			id := e.nextIDInt()
			makeName, getName := watJsonMakeThunk(id), watJsonGetThunk(id)
			records = append(records, struct {
				thunk  string
				isMake bool
				r      *recordType
			}{makeName, true, r})
			records = append(records, struct {
				thunk  string
				isMake bool
				r      *recordType
			}{getName, false, r})
			e.linef("i32.const %d", watJsonSchemaRecord)
			e.line("ref.null " + watTypeJsonSchema)
			e.line("local.get " + arr)
			e.line("ref.func " + makeName)
			e.line("ref.func " + getName)
		default:
			watFence(e.pos, "json schema "+s.kind)
		}
		e.line("struct.new " + watTypeJsonSchema)
		e.line("local.set " + local)
		e.stringConst(string(s.typ))
		e.line("local.set $zxml_tname")
		e.line("(global.set " + watXmlNames + " (call $zjson_arr_push (global.get " + watXmlNames + ") (local.get " + local + ")))")
		e.line("(global.set " + watXmlNames + " (call $zjson_arr_push (global.get " + watXmlNames + ") (local.get $zxml_tname)))")
		return local
	}
	rootLocal := build(root)
	e.line("local.get " + rootLocal)
	e.line("ref.as_non_null")
	e.thunks = append(e.thunks, e.funcText(name, nil, "(ref "+watTypeJsonSchema+")"))
	for _, rec := range records {
		// The thunks take everything through their params — no locals of
		// their own, so the builder's $sn locals must not leak into them —
		// and both are declared with the shared functype index: wasm-tools
		// does not match a separately declared, structurally identical
		// signature against the schema field's (ref null $zjson_*_fn).
		e.b.Reset()
		e.locals = nil
		if rec.isMake {
			// make: read the boxed fields in declaration order, unbox, and
			// build the record struct.
			for i, f := range rec.r.fields {
				e.line("local.get $f")
				e.linef("i32.const %d", i)
				e.line("array.get " + watTypeArrRef)
				e.unboxPayload(f.typ)
			}
			e.line("struct.new " + watRecordName(rec.r))
			e.thunks = append(e.thunks, e.funcText(rec.thunk,
				[]string{"(type " + watTypeJsonMakeFn + ")", "(param $f (ref " + watTypeArrRef + "))"}, "(ref null eq)"))
		} else {
			// get: read each field (re-casting the receiver per read), box,
			// and return the fields array.
			for i, f := range rec.r.fields {
				e.line("local.get $v")
				e.linef("ref.cast (ref %s)", watRecordName(rec.r))
				e.linef("struct.get %s $f%d", watRecordName(rec.r), i)
				e.boxEnv(f.typ)
			}
			e.linef("array.new_fixed %s %d", watTypeArrRef, len(rec.r.fields))
			e.thunks = append(e.thunks, e.funcText(rec.thunk,
				[]string{"(type " + watTypeJsonGetFn + ")", "(param $v (ref null eq))"}, "(ref null "+watTypeArrRef+")"))
		}
		e.thunkNames = append(e.thunkNames, rec.thunk) // ref.func targets must be declared
	}
	for _, d := range defs {
		// def: evaluate the type's field default, box it like a get-thunk
		// field, and return it; the decode walk calls it per omitted field.
		e.b.Reset()
		e.locals = nil
		e.bindings, e.temps = map[*binding]string{}, map[string]string{}
		e.expr(d.expr)
		e.boxEnv(d.typ)
		e.thunks = append(e.thunks, e.funcText(d.thunk,
			[]string{"(type " + watTypeJsonDefFn + ")"}, "(ref null eq)"))
		e.thunkNames = append(e.thunkNames, d.thunk)
	}
}

// printCall emits print for the printable types (Int, Bool, String, Unit,
// Duration). Since M3 the module owns the newline: every path composes into
// $zhex_print_line, and the host's print import sends raw bytes
// (DESIGN-M3 §1 Surprises 2).
func (e *watEmitter) printCall(x *expression) {
	e.expr(x.args[0])
	e.printCore(x, false)
}

// printCore emits print's lines with the argument already on the stack —
// shared by direct calls and the `print _` partial's thunk body (DESIGN-M4
// §3a). A thunk's Unit parameter carries a null placeholder the core drops;
// an expression of Unit pushes nothing, so only the thunk drops.
func (e *watEmitter) printCore(x *expression, stackHasArg bool) {
	switch x.inputType {
	case intType:
		e.line("call " + watIntToString)
		e.line("call " + watPrintLine)
	case stringType:
		e.line("call " + watPrintLine)
	case boolType:
		e.line("if")
		e.depth++
		e.stringConst("true")
		e.line("call " + watPrintLine)
		e.depth--
		e.line("else")
		e.depth++
		e.stringConst("false")
		e.line("call " + watPrintLine)
		e.depth--
		e.line("end")
	case bytesType:
		e.line("call " + watBytesSummary)
		e.line("call " + watPrintLine)
	case unitType:
		if stackHasArg {
			e.line("drop")
		}
		e.stringConst("")
		e.line("call " + watPrintLine)
	default:
		if isInlineRecordType(x.inputType) {
			e.line("call " + watInlinePrintName(x.inputType))
			e.line("call " + watPrintLine)
			return
		}
		watFence(x.pos, "print of "+string(x.inputType))
	}
}

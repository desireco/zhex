package lang

// The emitter side of the compiled Error words (#378).

// noteErrorUse records what the program can observe of an error's place, so
// that a program which cannot pays nothing for it.
func (e *watEmitter) noteErrorUse(x *expression) {
	if x.kind != "call" || x.word != nil || x.record != nil || x.binding != nil {
		return
	}
	switch x.text {
	case "error.operation", "error.file", "error.line", "error.column":
		e.readsPlace = true
	}
	if !x.partial {
		return
	}
	if _, result, ok := functionTypeParts(x.typ); ok && (isResult(result) || x.text == "error.new") {
		e.placedPartials = true
	}
}

// pushPlace pushes a file, line, and column: the call site's, or inside a
// partial's thunk the invocation's.
func (e *watEmitter) pushPlace(pos position) {
	if e.partialThunk {
		e.line("global.get $zhex_inv_file")
		e.line("global.get $zhex_inv_line")
		e.line("global.get $zhex_inv_column")
		return
	}
	e.stringConst(pos.file)
	e.linef("i32.const %d", pos.line)
	e.linef("i32.const %d", pos.column)
}

// stamp names the operation and position of the failed Result on the stack.
func (e *watEmitter) stamp(operation string, pos position) {
	if !e.readsPlace {
		return
	}
	e.stringConst(operation)
	e.pushPlace(pos)
	e.line("call $zhex_stamp")
}

// markInvocation says where the function value about to run is invoked. It
// leaves the operand stack as it was.
func (e *watEmitter) markInvocation(pos position) {
	if !e.readsPlace || !e.placedPartials {
		return
	}
	e.stringConst(pos.file)
	e.line("global.set $zhex_inv_file")
	e.linef("i32.const %d", pos.line)
	e.line("global.set $zhex_inv_line")
	e.linef("i32.const %d", pos.column)
	e.line("global.set $zhex_inv_column")
}

// errorWord emits one error.* call whose written arguments are on the stack.
func (e *watEmitter) errorWord(x *expression) {
	switch x.text {
	case "error.new":
		if len(x.args) < 3 {
			e.line("ref.null $zhex_map_str_ref")
		}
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
	case "error.wrap":
		if len(x.args) < 4 {
			e.line("ref.null $zhex_map_str_ref")
		}
		e.line("call $zhex_error_wrap")
	case "error.detail":
		e.line("call " + watErrorDetail)
	default:
		// code, message, operation, file, line, column, cause
		e.line("call $zhex_error_" + x.text[len("error."):])
	}
}

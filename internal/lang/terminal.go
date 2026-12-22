package lang

import "zhex/internal/zhexrt"

// terminalSizeType is terminal.size()'s canonical inline named record type.
var terminalSizeType = inlineRecordType([]parameter{
	{name: "cols", typ: intType},
	{name: "rows", typ: intType},
})

// terminalBuiltin evaluates the terminal.* host words. Raw mode, TTY
// detection, key decoding, and the window-size query live in zhexrt so the
// interpreter and compiled native programs share one implementation; this
// adapter maps values and diagnostics between the two runtimes.
func (r *runtime) terminalBuiltin(x *expression, args []value) (value, error) {
	switch x.text {
	case "terminal.stdin-is-tty":
		return value{boolean: zhexrt.StdinIsTTY()}, nil
	case "terminal.stdout-is-tty":
		return value{boolean: zhexrt.StdoutIsTTY()}, nil
	case "terminal.stderr-is-tty":
		return value{boolean: zhexrt.StderrIsTTY()}, nil
	case "terminal.enter-raw":
		res := zhexrt.TerminalEnterRaw(rtPos(x.pos))
		if res.Err != nil {
			return value{result: &inputResult{err: fromRT(res.Err)}}, nil
		}
		return value{result: &inputResult{}}, nil
	case "terminal.leave-raw":
		if _, err := rtFail(func() zhexrt.Unit { return zhexrt.TerminalLeaveRaw(rtPos(x.pos)) }); err != nil {
			return value{}, err
		}
		return value{}, nil
	case "terminal.read-key":
		var src zhexrt.KeySource
		if r.inputIsStdin {
			src = zhexrt.PlatformConsoleSource()
		}
		if src == nil {
			if pump := r.currentPump(); pump != nil {
				src = zhexrt.NewPumpKeySource(pump)
			} else {
				in := r.rawInput
				if in == nil {
					in = r.input
				}
				src = zhexrt.NewStdinKeySource(in)
			}
		}
		if r.heartbeat != nil {
			r.heartbeat.beginWait(x)
		}
		res := zhexrt.TerminalReadKey(rtPos(x.pos), args[0].number, r.cancel, src)
		if r.heartbeat != nil {
			r.heartbeat.endWait()
		}
		if res.Err != nil {
			return value{result: &inputResult{err: fromRT(res.Err)}}, nil
		}
		var opt value
		if res.Value.Some {
			opt = value{choice: &choiceValue{name: "Option.Some", variant: 1, fields: []value{{text: res.Value.Value}}}}
		} else {
			opt = value{choice: &choiceValue{name: "Option.None", variant: 0}}
		}
		return value{result: &inputResult{value: opt}}, nil
	case "terminal.size":
		res := zhexrt.TerminalSize(rtPos(x.pos))
		if res.Err != nil {
			return value{result: &inputResult{err: fromRT(res.Err)}}, nil
		}
		size := value{record: &recordValue{name: string(terminalSizeType), fields: []value{
			{number: res.Value.Cols},
			{number: res.Value.Rows},
		}}}
		return value{result: &inputResult{value: size}}, nil
	}
	return value{}, errorAt(x.pos, CodeUnsupportedCode, "unknown built-in operation %q", x.text)
}

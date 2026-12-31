package lang

import "zhex/internal/zhexrt"

// procOpenURL is the interpreter's seam over the shared runtime opener: the
// default calls zhexrt so interpreter and native behavior are single-sourced,
// and tests swap it to record calls or inject failures without ever
// launching a browser.
var procOpenURL = zhexrt.ProcOpenURL

// procRun is proc.run's seam twin: the default calls zhexrt so interpreter
// and native behavior are single-sourced, and tests swap it to inject
// malformed seam results without spawning a child.
var procRun = zhexrt.ProcRun

// processBuiltin evaluates the process host seam (#333): env.all's fresh
// sorted snapshot and the two proc words over the shared zhexrt runtime.
func (r *runtime) processBuiltin(x *expression, args []value) (value, error) {
	switch x.text {
	case "env.all":
		return mapRTValue(zhexrt.EnvAll()), nil
	case "proc.open-url":
		if r.memfs != nil {
			return value{result: &inputResult{err: errorAt(x.pos, CodeCheckFiles, "cannot run external process %q while check.files() is active: child processes cannot see in-memory test files", x.text)}}, nil
		}
		res := procOpenURL(rtPos(x.pos), args[0].text)
		if res.Err != nil {
			return value{result: &inputResult{err: fromRT(res.Err)}}, nil
		}
		return value{result: &inputResult{}}, nil
	case "proc.spawn":
		if r.memfs != nil {
			return value{result: &inputResult{err: errorAt(x.pos, CodeCheckFiles, "cannot run external process %q while check.files() is active: child processes cannot see in-memory test files", x.text)}}, nil
		}
		argv := make([]string, len(args[0].list.items))
		for i, item := range args[0].list.items {
			argv[i] = item.text
		}
		env := zhexrt.NewMap[string, string]()
		if args[3].mapping != nil {
			for _, entry := range args[3].mapping.rows() {
				zhexrt.MapPut(env, entry.key.text, entry.value.text)
			}
		}
		res := zhexrt.ProcSpawn(rtPos(x.pos), &zhexrt.List[string]{Items: argv}, args[1].text, args[2].boolean, env, args[4].text, r.cancel)
		if res.Err != nil {
			return value{result: &inputResult{err: fromRT(res.Err)}}, nil
		}
		return value{result: &inputResult{value: value{proc: res.Value}}}, nil
	case "proc.write-line":
		res := zhexrt.ProcWriteLine(rtPos(x.pos), args[0].proc, args[1].text, r.cancel)
		return procUnitResult(res), nil
	case "proc.write-bytes":
		res := zhexrt.ProcWriteBytes(rtPos(x.pos), args[0].proc, zhexrt.BytesFromBytes(args[1].data), r.cancel)
		return procUnitResult(res), nil
	case "proc.close-stdin":
		zhexrt.ProcCloseStdin(args[0].proc)
		return value{}, nil
	case "proc.kill":
		zhexrt.ProcKill(args[0].proc)
		return value{}, nil
	case "proc.read-line":
		if r.heartbeat != nil {
			r.heartbeat.beginWait(x)
		}
		res := zhexrt.ProcReadLine(rtPos(x.pos), args[0].proc, args[1].number, args[2].number, r.cancel)
		if r.heartbeat != nil {
			r.heartbeat.endWait()
		}
		if res.Err != nil {
			return value{result: &inputResult{err: fromRT(res.Err)}}, nil
		}
		if res.Value.Some {
			return value{result: &inputResult{value: value{choice: &choiceValue{name: "Option.Some", variant: 1, fields: []value{{text: res.Value.Value}}}}}}, nil
		}
		return value{result: &inputResult{value: value{choice: &choiceValue{name: "Option.None", variant: 0}}}}, nil
	case "proc.wait":
		if r.heartbeat != nil {
			r.heartbeat.beginWait(x)
		}
		res := zhexrt.ProcWait(rtPos(x.pos), args[0].proc, args[1].number, r.cancel)
		if r.heartbeat != nil {
			r.heartbeat.endWait()
		}
		if res.Err != nil {
			return value{result: &inputResult{err: fromRT(res.Err)}}, nil
		}
		return value{result: &inputResult{value: value{number: res.Value}}}, nil
	case "proc.ended":
		res := zhexrt.ProcEnded(args[0].proc)
		if res.Some {
			return value{choice: &choiceValue{name: "Option.Some", variant: 1, fields: []value{{number: res.Value}}}}, nil
		}
		return value{choice: &choiceValue{name: "Option.None", variant: 0}}, nil
	case "proc.run":
		if r.memfs != nil {
			return value{result: &inputResult{err: errorAt(x.pos, CodeCheckFiles, "cannot run external process %q while check.files() is active: child processes cannot see in-memory test files", x.text)}}, nil
		}
		argv := make([]string, len(args[0].list.items))
		for i, item := range args[0].list.items {
			argv[i] = item.text
		}
		env := zhexrt.NewMap[string, string]()
		if args[7].mapping != nil {
			for _, entry := range args[7].mapping.rows() {
				zhexrt.MapPut(env, entry.key.text, entry.value.text)
			}
		}
		res := procRun(rtPos(x.pos), &zhexrt.List[string]{Items: argv}, args[1].text,
			args[2].number, args[3].text, args[4].number, args[5].boolean, args[6].boolean, env, r.cancel)
		if res.Err != nil {
			return value{result: &inputResult{err: fromRT(res.Err)}}, nil
		}
		return value{result: &inputResult{value: jsonRTValue(res.Value)}}, nil
	}
	return value{}, errorAt(x.pos, CodeUnsupportedCode, "unknown built-in operation %q", x.text)
}

// procUnitResult wraps a Result[Unit] from the proc seam in the
// interpreter's inputResult.
func procUnitResult(res zhexrt.Result[zhexrt.Unit]) value {
	if res.Err != nil {
		return value{result: &inputResult{err: fromRT(res.Err)}}
	}
	return value{result: &inputResult{}}
}

// jsonRTValue converts one runtime Json tree into the interpreter's Json
// choice values, preserving object key order and number literals.
func jsonRTValue(n *zhexrt.Json) value {
	switch n.Kind {
	case 0:
		return value{choice: &choiceValue{name: "Json.Null"}}
	case 1:
		return value{choice: &choiceValue{name: "Json.Bool", variant: 1, fields: []value{{boolean: n.Bool}}}}
	case 2:
		return value{choice: &choiceValue{name: "Json.Text", variant: 2, fields: []value{{text: n.Text}}}}
	case 3:
		return value{choice: &choiceValue{name: "Json.Number", variant: 3, fields: []value{{text: n.Text}}}}
	case 4:
		items := make([]value, 0, len(n.List.Items))
		for _, item := range n.List.Items {
			items = append(items, jsonRTValue(item))
		}
		return value{choice: &choiceValue{name: "Json.List", variant: 4, fields: []value{{list: &listValue{items: items}}}}}
	default:
		m := &mapValue{keyType: stringType, index: make(map[mapKey]int)}
		if n.Object != nil {
			for _, entry := range n.Object.Entries {
				m.put(value{text: entry.Key}, jsonRTValue(entry.Value))
			}
		}
		return value{choice: &choiceValue{name: "Json.Object", variant: 5, fields: []value{{mapping: m}}}}
	}
}

// mapRTValue converts a runtime string-to-string map into the interpreter's
// insertion-ordered mapValue, the env.all snapshot shape.
func mapRTValue(m *zhexrt.Map[string, string]) value {
	out := &mapValue{keyType: stringType, index: make(map[mapKey]int)}
	if m != nil {
		for _, entry := range m.Entries {
			out.put(value{text: entry.Key}, value{text: entry.Value})
		}
	}
	return value{mapping: out}
}

package lang

import "zhex/internal/zhexrt"

// netValue holds one net resource: a NetResponse or a NetStream. Like the
// File and Buffer values it is a pointer in value, so names alias one
// resource — net.fetch returns the response, and net.response-stream returns
// the one body stream handle the response owns.
type netValue struct {
	response *zhexrt.NetResponse
	stream   *zhexrt.NetStream
	listener *zhexrt.NetListener
	request  *zhexrt.NetRequest
	writer   *zhexrt.NetResponseWriter
}

// netBuiltin evaluates the net.* host words. The HTTP transport, URL and
// header validation, classification, and the resource state live in zhexrt so
// the interpreter and compiled native programs share one implementation; this
// adapter maps values and diagnostics between the two runtimes.
func (r *runtime) netBuiltin(x *expression, args []value) (value, error) {
	switch x.text {
	case "net.fetch":
		headers := headerMap(args[2])
		res := zhexrt.NetFetch(rtPos(x.pos), args[0].text, args[1].text, headers,
			zhexrt.BytesFromBytes(args[3].asBytes()), args[4].number, r.cancel)
		if res.Err != nil {
			return resultVal(&inputResult{err: fromRT(res.Err)}), nil
		}
		return resultVal(&inputResult{value: netVal(&netValue{response: res.Value})}), nil
	case "net.status":
		return value{number: zhexrt.NetStatus(args[0].asNet().response)}, nil
	case "net.status-text":
		return value{text: zhexrt.NetStatusText(args[0].asNet().response)}, nil
	case "net.url":
		return value{text: zhexrt.NetURL(args[0].asNet().response)}, nil
	case "net.headers":
		return netHeadersValue(zhexrt.NetHeaders(args[0].asNet().response)), nil
	case "net.response-stream":
		return netVal(&netValue{stream: zhexrt.NetResponseStream(args[0].asNet().response)}), nil
	case "net.close-response":
		zhexrt.NetCloseResponse(args[0].asNet().response)
		return value{}, nil
	case "net.read-line":
		// The blocking streaming read: heartbeats name the wait, the shared
		// runtime consumes a pending cancellation before any early return.
		if r.heartbeat != nil {
			r.heartbeat.beginWait(x)
		}
		res := zhexrt.NetReadLine(rtPos(x.pos), args[0].asNet().stream, args[1].number, args[2].number, r.cancel)
		if r.heartbeat != nil {
			r.heartbeat.endWait()
		}
		if res.Err != nil {
			return resultVal(&inputResult{err: fromRT(res.Err)}), nil
		}
		return resultVal(&inputResult{value: netOptionValue(res.Value, func(item string) value {
			return value{text: item}
		})}), nil
	case "net.read-chunk":
		if r.heartbeat != nil {
			r.heartbeat.beginWait(x)
		}
		res := zhexrt.NetReadChunk(rtPos(x.pos), args[0].asNet().stream, args[1].number, args[2].number, r.cancel)
		if r.heartbeat != nil {
			r.heartbeat.endWait()
		}
		if res.Err != nil {
			return resultVal(&inputResult{err: fromRT(res.Err)}), nil
		}
		return resultVal(&inputResult{value: netOptionValue(res.Value, func(item zhexrt.Bytes) value {
			return bytesVal(zhexrt.BytesData(item))
		})}), nil
	case "net.used":
		return value{boolean: zhexrt.NetUsed(args[0].asNet().stream)}, nil
	case "net.close":
		zhexrt.NetClose(args[0].asNet().stream)
		return value{}, nil
	case "net.listen":
		res := zhexrt.NetListen(rtPos(x.pos), args[0].text, args[1].number)
		return netResult(x, res, func(l *zhexrt.NetListener) value {
			return netVal(&netValue{listener: l})
		})
	case "net.port":
		return value{number: zhexrt.NetPort(args[0].asNet().listener)}, nil
	case "net.accept":
		if r.heartbeat != nil {
			r.heartbeat.beginWait(x)
		}
		res := zhexrt.NetAccept(rtPos(x.pos), args[0].asNet().listener, args[1].number, r.cancel)
		if r.heartbeat != nil {
			r.heartbeat.endWait()
		}
		return netResult(x, res, func(req *zhexrt.NetRequest) value {
			if req == nil {
				return choiceVal(&choiceValue{name: "Option.None", variant: 0}) // Ok(Option.None): timeout
			}
			return choiceVal(&choiceValue{name: "Option.Some", variant: 1, fields: []value{netVal(&netValue{request: req})}})
		})
	case "net.method":
		return value{text: zhexrt.NetMethod(args[0].asNet().request)}, nil
	case "net.request-url":
		return value{text: zhexrt.NetRequestURL(args[0].asNet().request)}, nil
	case "net.request-headers":
		return netHeadersValue(zhexrt.NetRequestHeaders(args[0].asNet().request)), nil
	case "net.request-stream":
		return netVal(&netValue{stream: zhexrt.NetRequestStream(args[0].asNet().request)}), nil
	case "net.respond":
		res := zhexrt.NetRespond(rtPos(x.pos), args[0].asNet().request, args[1].number, args[2].text, headerMap(args[3]), bytesValue(args[4]), r.cancel)
		return netResult(x, res, func(zhexrt.Unit) value { return value{} })
	case "net.respond-stream":
		res := zhexrt.NetRespondStream(rtPos(x.pos), args[0].asNet().request, args[1].number, args[2].text, headerMap(args[3]), r.cancel)
		return netResult(x, res, func(w *zhexrt.NetResponseWriter) value {
			return netVal(&netValue{writer: w})
		})
	case "net.write-chunk":
		res := zhexrt.NetWriteChunk(rtPos(x.pos), args[0].asNet().writer, bytesValue(args[1]), r.cancel)
		return netResult(x, res, func(zhexrt.Unit) value { return value{} })
	case "net.finish-response":
		res := zhexrt.NetFinishResponse(rtPos(x.pos), args[0].asNet().writer)
		return netResult(x, res, func(zhexrt.Unit) value { return value{} })
	case "net.close-request":
		zhexrt.NetCloseRequest(args[0].asNet().request)
		return value{}, nil
	case "net.close-listener":
		zhexrt.NetCloseListener(args[0].asNet().listener)
		return value{}, nil
	}
	return value{}, errorAt(x.pos, CodeUnsupportedCode, "unknown built-in operation %q", x.text)
}

// netOptionValue maps a zhexrt Option<T> into the interpreter's Option
// choice value, with mapItem shaping the payload.
func netOptionValue[T any](opt zhexrt.Option[T], mapItem func(T) value) value {
	if opt.Some {
		return choiceVal(&choiceValue{name: "Option.Some", variant: 1, fields: []value{mapItem(opt.Value)}})
	}
	return choiceVal(&choiceValue{name: "Option.None", variant: 0})
}

// netHeadersValue wraps a fresh zhexrt header snapshot as the interpreter's
// insertion-ordered Map<String, List<String>> value.
func netHeadersValue(m *zhexrt.Map[string, *zhexrt.List[string]]) value {
	out := &mapValue{keyType: stringType, index: make(map[mapKey]int)}
	for _, entry := range m.Entries {
		items := make([]value, len(entry.Value.Items))
		for i, item := range entry.Value.Items {
			items[i] = value{text: item}
		}
		out.put(value{text: entry.Key}, listVal(&listValue{items: items}))
	}
	return mapVal(out)
}

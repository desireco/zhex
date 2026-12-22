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
		headers := zhexrt.NewMap[string, *zhexrt.List[string]]()
		for _, entry := range args[2].mapping.entries {
			items := make([]string, len(entry.value.list.items))
			for i, item := range entry.value.list.items {
				items[i] = item.text
			}
			zhexrt.MapPut(headers, entry.key.text, &zhexrt.List[string]{Items: items})
		}
		res := zhexrt.NetFetch(rtPos(x.pos), args[0].text, args[1].text, headers,
			zhexrt.BytesFromBytes(args[3].data), args[4].number, r.cancel)
		if res.Err != nil {
			return value{result: &inputResult{err: fromRT(res.Err)}}, nil
		}
		return value{result: &inputResult{value: value{net: &netValue{response: res.Value}}}}, nil
	case "net.status":
		return value{number: zhexrt.NetStatus(args[0].net.response)}, nil
	case "net.status-text":
		return value{text: zhexrt.NetStatusText(args[0].net.response)}, nil
	case "net.url":
		return value{text: zhexrt.NetURL(args[0].net.response)}, nil
	case "net.headers":
		return netHeadersValue(zhexrt.NetHeaders(args[0].net.response)), nil
	case "net.response-stream":
		return value{net: &netValue{stream: zhexrt.NetResponseStream(args[0].net.response)}}, nil
	case "net.close-response":
		zhexrt.NetCloseResponse(args[0].net.response)
		return value{}, nil
	}
	return value{}, errorAt(x.pos, CodeUnsupportedCode, "unknown built-in operation %q", x.text)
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
		out.put(value{text: entry.Key}, value{list: &listValue{items: items}})
	}
	return value{mapping: out}
}

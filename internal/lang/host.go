package lang

import (
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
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
	case "terminal.stdin-is-tty", "terminal.stdout-is-tty", "terminal.stderr-is-tty",
		"terminal.enter-raw", "terminal.leave-raw", "terminal.read-key", "terminal.size":
		return r.terminalBuiltin(x, args)
	case "net.fetch", "net.status", "net.status-text", "net.url", "net.headers", "net.response-stream", "net.close-response",
		"net.read-line", "net.read-chunk", "net.used", "net.close":
		return r.netBuiltin(x, args)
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
	case "map.length":
		return value{number: zhexrt.I64(int64(len(args[0].mapping.index)))}, nil
	case "map.contains":
		_, ok := args[0].mapping.index[args[0].mapping.key(args[1])]
		return value{boolean: ok}, nil
	case "map.get":
		m := args[0].mapping
		if i, ok := m.index[m.key(args[1])]; ok {
			return m.entries[i].value, nil
		}
		return args[2], nil
	case "map.put":
		if err := args[0].mapping.guard(x.pos, "map.put"); err != nil {
			return value{}, err
		}
		args[0].mapping.put(args[1], args[2])
		return args[0], nil
	case "map.remove":
		if err := args[0].mapping.guard(x.pos, "map.remove"); err != nil {
			return value{}, err
		}
		args[0].mapping.remove(args[1])
		return args[0], nil
	case "map.merge":
		if err := args[0].mapping.guard(x.pos, "map.merge"); err != nil {
			return value{}, err
		}
		args[0].mapping.merge(args[1].mapping)
		return args[0], nil
	case "map.keys", "map.values":
		// A read, so the traversal guard does not apply: extraction completes
		// before the fresh list escapes, the file.list shape.
		m := args[0].mapping
		rows := m.rows()
		if int64(len(rows)) > maxCollectionElements {
			return value{}, errorAt(x.pos, CodeCollectionLimit, "%s exceeds element limit", x.text)
		}
		items := make([]value, len(rows))
		for i, entry := range rows {
			if x.text == "map.keys" {
				items[i] = m.keyValue(entry.key)
			} else {
				items[i] = entry.value
			}
		}
		return value{list: &listValue{items: items}}, nil
	case "set.new":
		elem, _ := setTypes(x.typ)
		return value{set: &setValue{elemType: elem, index: make(map[mapKey]int)}}, nil
	case "set.add":
		if err := args[0].set.guard(x.pos, "set.add"); err != nil {
			return value{}, err
		}
		args[0].set.add(args[1])
		return args[0], nil
	case "set.remove":
		if err := args[0].set.guard(x.pos, "set.remove"); err != nil {
			return value{}, err
		}
		args[0].set.remove(args[1])
		return args[0], nil
	case "set.contains":
		return value{boolean: args[0].set.has(args[1])}, nil
	case "set.length":
		return value{number: zhexrt.I64(int64(len(args[0].set.index)))}, nil
	case "set.values":
		// A read, so the traversal guard does not apply, the map.keys shape.
		s := args[0].set
		rows := s.rows()
		if int64(len(rows)) > maxCollectionElements {
			return value{}, errorAt(x.pos, CodeCollectionLimit, "%s exceeds element limit", x.text)
		}
		items := make([]value, len(rows))
		for i, k := range rows {
			items[i] = s.keyValue(k)
		}
		return value{list: &listValue{items: items}}, nil
	case "array.new":
		return arrayNew(x.pos, args[0].list, args[1]), nil
	case "array.resize":
		return arrayResize(x.pos, args[0].array, args[1].list, args[2]), nil
	case "array.shape":
		items := make([]value, len(args[0].array.shape))
		for i, n := range args[0].array.shape {
			items[i] = value{number: zhexrt.I64(n)}
		}
		return value{list: &listValue{items: items}}, nil
	case "array.rank":
		return value{number: zhexrt.I64(int64(len(args[0].array.shape)))}, nil
	case "array.length":
		return value{number: zhexrt.I64(int64(len(args[0].array.items)))}, nil
	case "array.select":
		source := args[0].array
		if len(source.shape) != 2 {
			return value{}, errorAt(x.pos, CodeArrayRank, "array.select requires a rank-2 array, found rank %d", len(source.shape))
		}
		source.active++
		defer func() { source.active-- }()
		width := source.shape[1]
		kept := make([]value, 0, len(source.items))
		rows := 0
		for row := int64(0); row < source.shape[0]; row++ {
			// Each row is a fresh list; sharing the backing store would let an
			// append inside the predicate overwrite the source array.
			items := append([]value(nil), source.items[row*width:(row+1)*width]...)
			keep, err := r.callFunction(args[1].function, x.pos, value{list: &listValue{items: items}})
			if err != nil {
				return value{}, err
			}
			if keep.boolean {
				kept = append(kept, items...)
				rows++
			}
		}
		return value{array: &arrayValue{shape: []int64{int64(rows), width}, items: kept}}, nil
	case "list.new":
		return value{list: &listValue{}}, nil
	case "list.append":
		if args[0].list.active > 0 {
			return failedCollection(x.pos, CodeCollectionIterating, "list.append", "collection is being iterated", nil), nil
		}
		if len(args[0].list.items) >= maxCollectionElements {
			return failedCollection(x.pos, CodeCollectionLimit, "list.append", "list exceeds element limit", nil), nil
		}
		args[0].list.items = append(args[0].list.items, args[1])
		return value{result: &inputResult{value: args[0]}}, nil
	case "list.insert":
		if args[0].list.active > 0 {
			return failedCollection(x.pos, CodeCollectionIterating, "list.insert", "collection is being iterated", nil), nil
		}
		if len(args[0].list.items) >= maxCollectionElements {
			return failedCollection(x.pos, CodeCollectionLimit, "list.insert", "list exceeds element limit", nil), nil
		}
		index := args[1].number
		if !index.Fits64() || index.AsInt64() < 0 || index.AsInt64() > int64(len(args[0].list.items)) {
			return failedCollection(x.pos, CodeListRange, "list.insert", "list insert index is out of range", map[string]string{"index": zhexrt.Str(index), "length": strconv.Itoa(len(args[0].list.items))}), nil
		}
		at := index.AsInt64()
		rest := append([]value{args[2]}, args[0].list.items[at:]...)
		args[0].list.items = append(args[0].list.items[:at], rest...)
		return value{result: &inputResult{value: args[0]}}, nil
	case "list.concat":
		total := 0
		for _, outer := range args[0].list.items {
			if outer.list == nil {
				return value{}, errorAt(x.pos, CodeUnsupportedCode, "list.concat expected a List of Lists")
			}
			if len(outer.list.items) > maxCollectionElements-total {
				return failedCollection(x.pos, CodeCollectionLimit, "list.concat", "list exceeds element limit", nil), nil
			}
			total += len(outer.list.items)
		}
		items := make([]value, 0, total)
		for _, outer := range args[0].list.items {
			items = append(items, outer.list.items...)
		}
		return value{result: &inputResult{value: value{list: &listValue{items: items}}}}, nil
	case "list.append-all":
		receiver := args[0].list
		if receiver.active > 0 {
			return failedCollection(x.pos, CodeCollectionIterating, "list.append-all", "collection is being iterated", nil), nil
		}
		snapshot := append([]value(nil), args[1].list.items...)
		if len(snapshot) > maxCollectionElements-len(receiver.items) {
			return failedCollection(x.pos, CodeCollectionLimit, "list.append-all", "list exceeds element limit", nil), nil
		}
		receiver.items = append(receiver.items, snapshot...)
		return value{result: &inputResult{value: args[0]}}, nil
	case "list.reverse":
		source := args[0].list
		items := make([]value, len(source.items))
		for i, item := range source.items {
			items[len(source.items)-1-i] = item
		}
		return value{list: &listValue{items: items}}, nil
	case "list.remove-at":
		receiver := args[0].list
		if receiver.active > 0 {
			return failedCollection(x.pos, CodeCollectionIterating, "list.remove-at", "collection is being iterated", nil), nil
		}
		idx, ok := resolveIndex(args[1].number, int64(len(receiver.items)))
		if !ok {
			return failedCollection(x.pos, CodeListRange, "list.remove-at", "list index is out of range", map[string]string{"index": zhexrt.Str(args[1].number), "length": strconv.Itoa(len(receiver.items))}), nil
		}
		receiver.items = append(receiver.items[:idx], receiver.items[idx+1:]...)
		return value{result: &inputResult{value: args[0]}}, nil
	case "list.unique":
		source := args[0].list
		_, inner, _ := collectionInner(x.inputType)
		items := make([]value, 0, len(source.items))
		if inner == stringType {
			seen := make(map[string]struct{}, len(source.items))
			for _, item := range source.items {
				if _, ok := seen[item.text]; ok {
					continue
				}
				seen[item.text] = struct{}{}
				items = append(items, item)
			}
		} else {
			seen := make(map[i128]struct{}, len(source.items))
			for _, item := range source.items {
				if _, ok := seen[item.number]; ok {
					continue
				}
				seen[item.number] = struct{}{}
				items = append(items, item)
			}
		}
		return value{list: &listValue{items: items}}, nil
	case "list.first":
		if len(args[0].list.items) == 0 {
			return failedCollection(x.pos, CodeListRange, "list.first", "list index is out of range", map[string]string{"index": "0", "length": "0"}), nil
		}
		return value{result: &inputResult{value: args[0].list.items[0]}}, nil
	case "list.last":
		if len(args[0].list.items) == 0 {
			return failedCollection(x.pos, CodeListRange, "list.last", "list index is out of range", map[string]string{"index": "-1", "length": "0"}), nil
		}
		return value{result: &inputResult{value: args[0].list.items[len(args[0].list.items)-1]}}, nil
	case "list.slice":
		if len(args) == 3 {
			return listSlice(args[0].list, args[1].number, args[2].number, true), nil
		}
		return listSlice(args[0].list, args[1].number, i128{}, false), nil
	case "list.length":
		return value{number: zhexrt.I64(int64(len(args[0].list.items)))}, nil
	case "list.is-empty":
		return value{boolean: len(args[0].list.items) == 0}, nil
	case "list.map":
		source := args[0].list
		source.active++
		defer func() { source.active-- }()
		items := make([]value, 0, len(source.items))
		for _, item := range source.items {
			mapped, err := r.callFunction(args[1].function, x.pos, item)
			if err != nil {
				return value{}, err
			}
			items = append(items, mapped)
		}
		return value{list: &listValue{items: items}}, nil
	case "list.filter":
		source := args[0].list
		source.active++
		defer func() { source.active-- }()
		items := make([]value, 0, len(source.items))
		for _, item := range source.items {
			keep, err := r.callFunction(args[1].function, x.pos, item)
			if err != nil {
				return value{}, err
			}
			if keep.boolean {
				items = append(items, item)
			}
		}
		return value{list: &listValue{items: items}}, nil
	case "list.map-indexed":
		source := args[0].list
		source.active++
		defer func() { source.active-- }()
		items := make([]value, 0, len(source.items))
		for i, item := range source.items {
			mapped, err := r.callFunction(args[1].function, x.pos, value{number: zhexrt.I64(int64(i))}, item)
			if err != nil {
				return value{}, err
			}
			items = append(items, mapped)
		}
		return value{list: &listValue{items: items}}, nil
	case "list.zip-with":
		a, b := args[0].list, args[1].list
		a.active++
		defer func() { a.active-- }()
		b.active++
		defer func() { b.active-- }()
		n := len(a.items)
		if len(b.items) < n {
			n = len(b.items)
		}
		items := make([]value, 0, n)
		for i := 0; i < n; i++ {
			combined, err := r.callFunction(args[2].function, x.pos, a.items[i], b.items[i])
			if err != nil {
				return value{}, err
			}
			items = append(items, combined)
		}
		return value{list: &listValue{items: items}}, nil
	case "list.sort-with":
		source := args[0].list
		source.active++
		defer func() { source.active-- }()
		order := make([]int, len(source.items))
		for i := range order {
			order[i] = i
		}
		var callErr error
		sort.SliceStable(order, func(a, b int) bool {
			if callErr != nil {
				return false
			}
			cmp, err := r.callFunction(args[1].function, x.pos, source.items[order[a]], source.items[order[b]])
			if err != nil {
				callErr = err
				return false
			}
			return cmp.number.Negative()
		})
		if callErr != nil {
			return value{}, callErr
		}
		items := make([]value, len(source.items))
		for i, at := range order {
			items[i] = source.items[at]
		}
		return value{list: &listValue{items: items}}, nil
	case "list.try-map":
		source := args[0].list
		source.active++
		defer func() { source.active-- }()
		items := make([]value, 0, len(source.items))
		for _, item := range source.items {
			mapped, err := r.callFunction(args[1].function, x.pos, item)
			if err != nil {
				return value{}, err
			}
			if mapped.result == nil {
				return value{}, errorAt(x.pos, CodeUnsupportedCode, "list.try-map transform did not return a Result")
			}
			if mapped.result.err != nil {
				return value{result: &inputResult{err: mapped.result.err}}, nil
			}
			items = append(items, mapped.result.value)
		}
		return value{result: &inputResult{value: value{list: &listValue{items: items}}}}, nil
	case "list.fold":
		source := args[0].list
		source.active++
		defer func() { source.active-- }()
		accumulator := args[1]
		for _, item := range source.items {
			next, err := r.callFunction(args[2].function, x.pos, accumulator, item)
			if err != nil {
				return value{}, err
			}
			accumulator = next
		}
		return accumulator, nil
	case "list.find":
		source := args[0].list
		source.active++
		defer func() { source.active-- }()
		for _, item := range source.items {
			keep, err := r.callFunction(args[1].function, x.pos, item)
			if err != nil {
				return value{}, err
			}
			if keep.boolean {
				return value{choice: &choiceValue{name: "Option.Some", variant: 1, fields: []value{item}}}, nil
			}
		}
		return value{choice: &choiceValue{name: "Option.None", variant: 0}}, nil
	case "list.any":
		source := args[0].list
		source.active++
		defer func() { source.active-- }()
		for _, item := range source.items {
			keep, err := r.callFunction(args[1].function, x.pos, item)
			if err != nil {
				return value{}, err
			}
			if keep.boolean {
				return value{boolean: true}, nil
			}
		}
		return value{boolean: false}, nil
	case "list.all":
		source := args[0].list
		source.active++
		defer func() { source.active-- }()
		for _, item := range source.items {
			keep, err := r.callFunction(args[1].function, x.pos, item)
			if err != nil {
				return value{}, err
			}
			if !keep.boolean {
				return value{boolean: false}, nil
			}
		}
		return value{boolean: true}, nil
	case "list.contains":
		source := args[0].list
		source.active++
		defer func() { source.active-- }()
		_, inner, _ := collectionInner(x.inputType)
		for _, item := range source.items {
			if inner == stringType && item.text == args[1].text || inner != stringType && item.number == args[1].number {
				return value{boolean: true}, nil
			}
		}
		return value{boolean: false}, nil
	case "list.sort":
		_, inner, _ := collectionInner(x.inputType)
		items := args[0].list.items
		return value{list: &listValue{items: sortValuesStable(items, inner == stringType)}}, nil
	case "list.sort-by":
		source := args[0].list
		source.active++
		defer func() { source.active-- }()
		keys := make([]value, len(source.items))
		for i, item := range source.items {
			key, err := r.callFunction(args[1].function, x.pos, item)
			if err != nil {
				return value{}, err
			}
			keys[i] = key
		}
		_, keyResult, _ := functionTypeParts(x.args[1].typ)
		return value{list: &listValue{items: sortListStable(source.items, keys, keyResult == stringType)}}, nil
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
	case "int.to-string":
		return value{text: zhexrt.Str(args[0].number)}, nil
	case "int.mod-floor":
		n, modulus := args[0].number, args[1].number
		if modulus.IsZero() {
			return value{}, errorAt(x.pos, CodeDivisionZero, "int.mod-floor modulus is zero")
		}
		_, wrapped := zhexrt.DivMod(n, modulus)
		// Floored semantics: a nonzero result takes the modulus's sign, so
		// /'s truncation needs one adjustment; |wrapped| < |modulus| keeps
		// the sum in Int range.
		if !wrapped.IsZero() && wrapped.Negative() != modulus.Negative() {
			wrapped, _ = zhexrt.AddOvf(wrapped, modulus)
		}
		return value{number: wrapped}, nil
	case "int.and", "int.or", "int.xor":
		// Two's-complement bit operations over the full width — pure limb
		// logic, no failure modes.
		var bits func(a, b i128) i128
		switch x.text {
		case "int.and":
			bits = zhexrt.And
		case "int.or":
			bits = zhexrt.Or
		default:
			bits = zhexrt.Xor
		}
		return value{number: bits(args[0].number, args[1].number)}, nil
	case "int.popcount":
		return value{number: zhexrt.Popcount(args[0].number)}, nil
	case "int.count-trailing-zeros":
		return value{number: zhexrt.CountTrailingZeros(args[0].number)}, nil
	case "int.shift-left", "int.shift-right":
		// The js engine build carries the owner's 64-bit ruling (#231 rule
		// 3): a count of 64 or more fails int-shift-width at runtime there,
		// before the shared 128-bit body runs (shiftwidth_js.go).
		if shiftCountWide(args[1].number) {
			return value{}, errorAt(x.pos, CodeIntShiftWidth, "shift count of 64 or more exceeds this build's 64-bit Int width")
		}
		shift := zhexrt.ShiftRight
		if x.text == "int.shift-left" {
			shift = zhexrt.ShiftLeft
		}
		number, err := rtFail(func() i128 { return shift(rtPos(x.pos), args[0].number, args[1].number) })
		if err != nil {
			return value{}, err
		}
		return value{number: number}, nil
	case "text.reverse":
		return value{text: zhexrt.TextReverse(args[0].text)}, nil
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
	case "text.to-int":
		number, ok := zhexrt.Parse(args[0].text)
		if !ok {
			return value{result: &inputResult{err: errorAt(x.pos, CodeTextToInt, "%q is not a signed 128-bit decimal integer", args[0].text)}}, nil
		}
		return value{result: &inputResult{value: value{number: number}}}, nil
	case "text.length":
		return value{number: zhexrt.TextLength(args[0].text)}, nil
	case "text.line-count":
		return value{number: zhexrt.TextLineCount(args[0].text)}, nil

	case "text.word-count":
		return value{number: zhexrt.TextWordCount(args[0].text)}, nil
	case "text.upper":
		return value{text: zhexrt.TextUpper(args[0].text)}, nil
	case "text.lower":
		return value{text: zhexrt.TextLower(args[0].text)}, nil
	case "text.trim":
		return value{text: zhexrt.TextTrim(args[0].text)}, nil
	case "text.contains":
		return value{boolean: zhexrt.TextContains(args[0].text, args[1].text)}, nil
	case "text.index-of":
		return value{number: zhexrt.TextIndexOf(args[0].text, args[1].text)}, nil
	case "text.code-at":
		return value{number: zhexrt.TextCodeAt(args[0].text, args[1].number)}, nil
	case "text.slice":
		// An omitted end means the end of the text; the slice clamps.
		end := zhexrt.I64(math.MaxInt64)
		if len(args) == 3 {
			end = args[2].number
		}
		return value{text: zhexrt.TextSlice(rtPos(x.pos), args[0].text, args[1].number, end)}, nil
	case "text.replace":
		replaced, err := rtFail(func() string { return zhexrt.TextReplace(rtPos(x.pos), args[0].text, args[1].text, args[2].text) })
		if err != nil {
			return value{}, err
		}
		return value{text: replaced}, nil
	case "text.between":
		found, err := rtFail(func() zhexrt.Option[string] {
			return zhexrt.TextBetween(rtPos(x.pos), args[0].text, args[1].text, args[2].text)
		})
		if err != nil {
			return value{}, err
		}
		if !found.Some {
			return value{choice: &choiceValue{name: "Option.None", variant: 0}}, nil
		}
		return value{choice: &choiceValue{name: "Option.Some", variant: 1, fields: []value{{text: found.Value}}}}, nil
	case "text.replace-once":
		res, err := rtFail(func() zhexrt.Result[string] {
			return zhexrt.TextReplaceOnce(rtPos(x.pos), args[0].text, args[1].text, args[2].text)
		})
		if err != nil {
			return value{}, err
		}
		return rtStringResult(res), nil
	case "text.split", "text.lines":
		parts, err := rtFail(func() *zhexrt.List[string] {
			if x.text == "text.lines" {
				return zhexrt.TextLines(rtPos(x.pos), args[0].text)
			}
			return zhexrt.TextSplit(rtPos(x.pos), args[0].text, args[1].text)
		})
		if err != nil {
			return value{}, err
		}
		items := make([]value, len(parts.Items))
		for i, part := range parts.Items {
			items[i] = value{text: part}
		}
		return value{list: &listValue{items: items}}, nil
	case "text.join":
		parts := make([]string, len(args[0].list.items))
		for i, item := range args[0].list.items {
			parts[i] = item.text
		}
		return value{text: zhexrt.TextJoin(&zhexrt.List[string]{Items: parts}, args[1].text)}, nil
	case "text.to-code-points":
		points, err := rtFail(func() *zhexrt.List[zhexrt.Int] { return zhexrt.TextToCodePoints(rtPos(x.pos), args[0].text) })
		if err != nil {
			return value{}, err
		}
		items := make([]value, len(points.Items))
		for i, cp := range points.Items {
			items[i] = value{number: cp}
		}
		return value{list: &listValue{items: items}}, nil
	case "text.from-code-points":
		codes := make([]zhexrt.Int, len(args[0].list.items))
		for i, item := range args[0].list.items {
			codes[i] = item.number
		}
		text, err := rtFail(func() string { return zhexrt.TextFromCodePoints(rtPos(x.pos), &zhexrt.List[zhexrt.Int]{Items: codes}) })
		if err != nil {
			return value{}, err
		}
		return value{text: text}, nil
	case "text.starts-with":
		return value{boolean: zhexrt.TextStartsWith(args[0].text, args[1].text)}, nil
	case "text.ends-with":
		return value{boolean: zhexrt.TextEndsWith(args[0].text, args[1].text)}, nil
	case "text.repeat":
		text, err := rtFail(func() string { return zhexrt.TextRepeat(rtPos(x.pos), args[0].text, args[1].number) })
		if err != nil {
			return value{}, err
		}
		return value{text: text}, nil
	case "text.pad-left", "text.pad-right":
		pad := func(fn func(zhexrt.Pos, string, zhexrt.Int, string) string) (string, error) {
			return rtFail(func() string { return fn(rtPos(x.pos), args[0].text, args[1].number, args[2].text) })
		}
		var padded string
		var err error
		if x.text == "text.pad-left" {
			padded, err = pad(zhexrt.TextPadLeft)
		} else {
			padded, err = pad(zhexrt.TextPadRight)
		}
		if err != nil {
			return value{}, err
		}
		return value{text: padded}, nil
	case "text.wrap":
		// The pre-check mirrors zhexrt.TextWrap's so the shared body
		// cannot panic here; past it, the greedy law lives in one place.
		if int64(strings.Count(args[0].text, " "))+1 > maxCollectionElements {
			return value{}, errorAt(x.pos, CodeCollectionLimit, "text.wrap exceeds element limit")
		}
		wrapped := zhexrt.TextWrap(rtPos(x.pos), args[0].text, args[1].number)
		items := make([]value, len(wrapped.Items))
		for i, line := range wrapped.Items {
			items[i] = value{text: line}
		}
		return value{list: &listValue{items: items}}, nil
	case "text.insert":
		inserted, err := rtFail(func() string { return zhexrt.TextInsert(rtPos(x.pos), args[0].text, args[1].number, args[2].text) })
		if err != nil {
			return value{}, err
		}
		return value{text: inserted}, nil
	case "text.remove":
		return value{text: zhexrt.TextRemove(args[0].text, args[1].number, args[2].number)}, nil
	case "text.sentences":
		// The pre-check mirrors zhexrt.TextSentences' so the shared body
		// cannot panic here; past it, the boundary law lives in one place.
		if int64(zhexrt.SentenceCount(args[0].text)) > maxCollectionElements {
			return value{}, errorAt(x.pos, CodeCollectionLimit, "text.sentences exceeds element limit")
		}
		sentences := zhexrt.TextSentences(rtPos(x.pos), args[0].text)
		items := make([]value, len(sentences.Items))
		for i, sentence := range sentences.Items {
			items[i] = value{text: sentence}
		}
		return value{list: &listValue{items: items}}, nil
	case "bytes.empty":
		return value{}, nil
	case "bytes.from-list":
		items := make([]zhexrt.Int, len(args[0].list.items))
		for i, item := range args[0].list.items {
			items[i] = item.number
		}
		res := zhexrt.BytesFromList(rtPos(x.pos), &zhexrt.List[zhexrt.Int]{Items: items})
		if res.Err != nil {
			return value{result: &inputResult{err: fromRT(res.Err)}}, nil
		}
		return value{result: &inputResult{value: value{data: zhexrt.BytesData(res.Value)}}}, nil
	case "bytes.to-list":
		list, err := rtFail(func() *zhexrt.List[zhexrt.Int] {
			return zhexrt.BytesToList(rtPos(x.pos), zhexrt.BytesFromBytes(args[0].data))
		})
		if err != nil {
			return value{}, err
		}
		items := make([]value, len(list.Items))
		for i, n := range list.Items {
			items[i] = value{number: n}
		}
		return value{list: &listValue{items: items}}, nil
	case "bytes.length":
		return value{number: zhexrt.BytesLength(zhexrt.BytesFromBytes(args[0].data))}, nil
	case "bytes.at":
		res := zhexrt.BytesAt(rtPos(x.pos), zhexrt.BytesFromBytes(args[0].data), args[1].number)
		if res.Err != nil {
			return value{result: &inputResult{err: fromRT(res.Err)}}, nil
		}
		return value{result: &inputResult{value: value{number: res.Value}}}, nil
	case "bytes.slice":
		sliced := zhexrt.BytesSlice(zhexrt.BytesFromBytes(args[0].data), args[1].number, args[2].number)
		return value{data: zhexrt.BytesData(sliced)}, nil
	case "bytes.concat":
		chunks := make([]zhexrt.Bytes, len(args[0].list.items))
		for i, item := range args[0].list.items {
			chunks[i] = zhexrt.BytesFromBytes(item.data)
		}
		res := zhexrt.BytesConcat(rtPos(x.pos), &zhexrt.List[zhexrt.Bytes]{Items: chunks})
		if res.Err != nil {
			return value{result: &inputResult{err: fromRT(res.Err)}}, nil
		}
		return value{result: &inputResult{value: value{data: zhexrt.BytesData(res.Value)}}}, nil
	case "bytes.from-utf8":
		data, err := rtFail(func() zhexrt.Bytes {
			return zhexrt.BytesFromUTF8(rtPos(x.pos), args[0].text)
		})
		if err != nil {
			return value{}, err
		}
		return value{data: zhexrt.BytesData(data)}, nil
	case "bytes.to-utf8":
		res := zhexrt.BytesToUTF8(rtPos(x.pos), zhexrt.BytesFromBytes(args[0].data))
		if res.Err != nil {
			return value{result: &inputResult{err: fromRT(res.Err)}}, nil
		}
		return value{result: &inputResult{value: value{text: res.Value}}}, nil
	case "bytes.to-utf8-lossy":
		return value{text: zhexrt.BytesToUTF8Lossy(zhexrt.BytesFromBytes(args[0].data))}, nil
	// encoding, hash, and random words (#336)
	case "encoding.base64-encode":
		return value{text: zhexrt.Base64Encode(zhexrt.BytesFromBytes(args[0].data))}, nil
	case "encoding.base64-decode":
		return rtBytesResult(zhexrt.Base64Decode(rtPos(x.pos), args[0].text)), nil
	case "encoding.base64url-encode":
		return value{text: zhexrt.Base64URLEncode(zhexrt.BytesFromBytes(args[0].data))}, nil
	case "encoding.base64url-decode":
		return rtBytesResult(zhexrt.Base64URLDecode(rtPos(x.pos), args[0].text)), nil
	case "encoding.hex-encode":
		return value{text: zhexrt.HexEncode(zhexrt.BytesFromBytes(args[0].data))}, nil
	case "encoding.hex-decode":
		return rtBytesResult(zhexrt.HexDecode(rtPos(x.pos), args[0].text)), nil
	case "encoding.url-encode":
		return value{text: zhexrt.URLEncode(args[0].text)}, nil
	case "encoding.url-decode":
		return rtStringResult(zhexrt.URLDecode(rtPos(x.pos), args[0].text)), nil
	case "encoding.form-encode":
		return value{text: zhexrt.FormEncode(args[0].text)}, nil
	case "encoding.form-decode":
		return rtStringResult(zhexrt.FormDecode(rtPos(x.pos), args[0].text)), nil
	case "hash.sha256":
		return value{data: zhexrt.BytesData(zhexrt.SHA256(zhexrt.BytesFromBytes(args[0].data)))}, nil
	case "hash.hmac-sha256":
		return value{data: zhexrt.BytesData(zhexrt.HMACSHA256(zhexrt.BytesFromBytes(args[0].data), zhexrt.BytesFromBytes(args[1].data)))}, nil
	case "random.secure-bytes":
		return rtBytesResult(zhexrt.SecureBytes(rtPos(x.pos), args[0].number)), nil
	case "random.secure-int":
		res := zhexrt.SecureInt(rtPos(x.pos), args[0].number, args[1].number)
		if res.Err != nil {
			return value{result: &inputResult{err: fromRT(res.Err)}}, nil
		}
		return value{result: &inputResult{value: value{number: res.Value}}}, nil
	case "random.uuid":
		return rtStringResult(zhexrt.UUID(rtPos(x.pos))), nil

	// buffer words (#342): one byte-backed zhexrt.Buffer shared with the
	// native target; the receiver comes back from every mutation word.
	case "buffer.new":
		return value{buffer: &bufferValue{}}, nil
	case "buffer.add-line":
		return r.bufferMutation(x, args[0], func(b *zhexrt.Buffer) *zhexrt.Buffer {
			return zhexrt.BufferAddLine(rtPos(x.pos), b, args[1].text)
		})
	case "buffer.append":
		return r.bufferMutation(x, args[0], func(b *zhexrt.Buffer) *zhexrt.Buffer {
			return zhexrt.BufferAppend(rtPos(x.pos), b, args[1].text)
		})
	case "buffer.append-bytes":
		data := zhexrt.BytesFromBytes(args[1].data)
		return r.bufferMutation(x, args[0], func(b *zhexrt.Buffer) *zhexrt.Buffer {
			return zhexrt.BufferAppendBytes(rtPos(x.pos), b, data)
		})
	case "buffer.clear":
		return r.bufferMutation(x, args[0], zhexrt.BufferClear)
	case "buffer.line-count":
		count, err := rtFail(func() zhexrt.Int {
			return zhexrt.BufferLineCount(rtPos(x.pos), &args[0].buffer.Buffer)
		})
		if err != nil {
			return value{}, err
		}
		return value{number: count}, nil
	case "buffer.byte-length":
		return value{number: zhexrt.BufferByteLength(&args[0].buffer.Buffer)}, nil
	case "buffer.to-bytes":
		return value{data: zhexrt.BytesData(zhexrt.BufferToBytes(&args[0].buffer.Buffer))}, nil
	case "buffer.to-text-lossy":
		return value{text: zhexrt.BufferToTextLossy(&args[0].buffer.Buffer)}, nil
	case "buffer.line":
		res := zhexrt.BufferLine(rtPos(x.pos), &args[0].buffer.Buffer, args[1].number)
		if res.Err != nil {
			return value{result: &inputResult{err: fromRT(res.Err)}}, nil
		}
		return value{result: &inputResult{value: value{text: res.Value}}}, nil
	case "buffer.set-line":
		res := zhexrt.BufferSetLine(rtPos(x.pos), &args[0].buffer.Buffer, args[1].number, args[2].text)
		if res.Err != nil {
			return value{result: &inputResult{err: fromRT(res.Err)}}, nil
		}
		return value{result: &inputResult{value: args[0]}}, nil
	case "buffer.to-text":
		res := zhexrt.BufferToText(rtPos(x.pos), &args[0].buffer.Buffer)
		if res.Err != nil {
			return value{result: &inputResult{err: fromRT(res.Err)}}, nil
		}
		return value{result: &inputResult{value: value{text: res.Value}}}, nil
	case "file.read":
		if r.memfs != nil {
			text, err := r.memfs.readFile(x.pos, args[0].text)
			if err != nil {
				return value{result: &inputResult{err: err}}, nil
			}
			return value{result: &inputResult{value: value{text: text}}}, nil
		}
		text, err := readFile(x.pos, args[0].text)
		if err != nil {
			return value{result: &inputResult{err: err}}, nil
		}
		return value{result: &inputResult{value: value{text: text}}}, nil
	case "file.read-bytes":
		if r.memfs != nil {
			return r.memfs.readBytesFile(x.pos, args[0].text, args[1].number), nil
		}
		return readBytesFile(x.pos, args[0].text, args[1].number), nil
	case "file.read-lossy":
		if r.memfs != nil {
			text, err := r.memfs.readLossyFile(x.pos, args[0].text)
			if err != nil {
				return value{result: &inputResult{err: err}}, nil
			}
			return value{result: &inputResult{value: value{text: text}}}, nil
		}
		text, err := readLossyFile(x.pos, args[0].text)
		if err != nil {
			return value{result: &inputResult{err: err}}, nil
		}
		return value{result: &inputResult{value: value{text: text}}}, nil
	case "file.open":
		var f *fileValue
		var err error
		if r.memfs != nil {
			f, err = r.memfs.openFile(x.pos, args[0].text, fileModeLine)
		} else {
			f, err = openFile(x.pos, args[0].text)
		}
		if err != nil {
			return value{result: &inputResult{err: err}}, nil
		}
		return value{result: &inputResult{value: value{file: f}}}, nil
	case "file.open-bytes":
		var f *fileValue
		var err error
		if r.memfs != nil {
			f, err = r.memfs.openFile(x.pos, args[0].text, fileModeBytes)
		} else {
			f, err = openBytesFile(x.pos, args[0].text)
		}
		if err != nil {
			return value{result: &inputResult{err: err}}, nil
		}
		return value{result: &inputResult{value: value{file: f}}}, nil
	case "file.read-line":
		return args[0].file.readLine(x.pos), nil
	case "file.read-chunk":
		return args[0].file.readChunk(x.pos, args[1].number), nil
	case "file.close":
		args[0].file.close()
		return value{}, nil
	case "file.write":
		if r.memfs != nil {
			return r.memfs.writeData(x.pos, args[1].text, []byte(args[0].text), args[2].boolean, 0o644, r.memNow()), nil
		}
		return writeTextFile(x.pos, args[0].text, args[1].text, args[2].boolean), nil
	case "file.write-bytes":
		if r.memfs != nil {
			return r.memfs.writeData(x.pos, args[1].text, args[0].data, args[2].boolean, 0o644, r.memNow()), nil
		}
		return writeBytesFile(x.pos, args[0].data, args[1].text, args[2].boolean), nil
	case "file.list":
		if r.memfs != nil {
			return r.memfs.listDir(x.pos, args[0].text), nil
		}
		folder := args[0].text
		entries, err := osReadDir(folder)
		if err != nil {
			return value{result: &inputResult{err: inspectError(x.pos, CodeFileList, "cannot list %q: %v", folder, err)}}, nil
		}
		if len(entries) > maxCollectionElements {
			return value{result: &inputResult{err: errorAt(x.pos, CodeCollectionLimit, "file.list exceeds element limit")}}, nil
		}
		items := make([]value, len(entries))
		for i, entry := range entries {
			items[i] = value{text: entry.Name()}
		}
		return value{result: &inputResult{value: value{list: &listValue{items: items}}}}, nil
	case "file.exists":
		if r.memfs != nil {
			return r.memfs.exists(args[0].text), nil
		}
		if _, err := osStat(args[0].text); err != nil {
			if os.IsNotExist(err) {
				return value{result: &inputResult{value: value{boolean: false}}}, nil
			}
			return value{result: &inputResult{err: inspectError(x.pos, CodeFileExists, "cannot check %q: %v", args[0].text, err)}}, nil
		}
		return value{result: &inputResult{value: value{boolean: true}}}, nil
	case "file.size":
		if r.memfs != nil {
			return r.memfs.size(x.pos, args[0].text), nil
		}
		path := args[0].text
		info, err := osStat(path)
		if err != nil {
			return value{result: &inputResult{err: inspectError(x.pos, CodeFileSize, "cannot get the size of %q: %v", path, err)}}, nil
		}
		var size int64
		if !info.IsDir() {
			size = int64(info.Size())
		}
		return value{result: &inputResult{value: value{number: zhexrt.I64(size)}}}, nil
	case "file.modified":
		if r.memfs != nil {
			return r.memfs.modified(x.pos, args[0].text), nil
		}
		path := args[0].text
		info, err := osStat(path)
		if err != nil {
			return value{result: &inputResult{err: inspectError(x.pos, CodeFileModified, "cannot get the modification time of %q: %v", path, err)}}, nil
		}
		return value{result: &inputResult{value: value{moment: info.ModTime().UTC()}}}, nil
	case "file.free-space":
		if r.memfs != nil {
			return r.memfs.freeSpace(x.pos, args[0].text), nil
		}
		path := args[0].text
		avail, err := osFreeSpace(path)
		if err != nil {
			return value{result: &inputResult{err: inspectError(x.pos, CodeFileFreeSpace, "cannot get the free space for %q: %v", path, err)}}, nil
		}
		return value{result: &inputResult{value: value{number: zhexrt.I64(avail)}}}, nil
	case "file.join":
		return value{text: joinPath(args[0].text, args[1].text)}, nil
	case "file.base":
		return value{text: filepath.Base(args[0].text)}, nil
	case "file.extension":
		return value{text: filepath.Ext(args[0].text)}, nil
	case "file.directory-of":
		return value{text: filepath.Dir(args[0].text)}, nil
	case "file.make-folder":
		if r.memfs != nil {
			return r.memfs.makeFolder(x.pos, args[0].text, args[1].boolean, 0o755, CodeFileMakeFolder, "cannot create folder %q: %v", r.memNow()), nil
		}
		return createFolder(x.pos, args[0].text, args[1].boolean), nil
	case "file.make-temp-folder":
		if r.memfs != nil {
			return r.memfs.makeTempFolder(x.pos, args[0].text, r.memNow()), nil
		}
		res := zhexrt.FileMakeTempFolder(rtPos(x.pos), args[0].text)
		if res.Err != nil {
			return value{result: &inputResult{err: fromRT(res.Err)}}, nil
		}
		return value{result: &inputResult{value: value{text: res.Value}}}, nil
	case "file.delete":
		if r.memfs != nil {
			return r.memfs.deletePath(x.pos, args[0].text), nil
		}
		return deletePath(x.pos, args[0].text), nil
	case "file.delete-tree":
		if r.memfs != nil {
			return r.memfs.deleteTree(x.pos, args[0].text), nil
		}
		return deleteTree(x.pos, args[0].text), nil
	case "file.move":
		if r.memfs != nil {
			return r.memfs.movePath(x.pos, args[0].text, args[1].text, args[2].boolean), nil
		}
		return movePath(x.pos, args[0].text, args[1].text, args[2].boolean), nil
	case "file.sync":
		if r.memfs != nil {
			return r.memfs.syncPath(x.pos, args[0].text), nil
		}
		return syncPath(x.pos, args[0].text), nil
	case "file.set-mode":
		if r.memfs != nil {
			return r.memfs.setMode(x.pos, args[0].text, args[1].number), nil
		}
		return setMode(x.pos, args[0].text, args[1].number), nil
	case "file.write-private":
		if r.memfs != nil {
			return r.memfs.writeData(x.pos, args[1].text, []byte(args[0].text), false, 0o600, r.memNow()), nil
		}
		return writePrivate(x.pos, args[0].text, args[1].text), nil
	case "file.make-folder-private":
		if r.memfs != nil {
			return r.memfs.makeFolder(x.pos, args[0].text, args[1].boolean, 0o700, CodeFileMode, "cannot create private folder %q: %v", r.memNow()), nil
		}
		return makeFolderPrivate(x.pos, args[0].text, args[1].boolean), nil
	case "file.lock":
		if r.memfs != nil {
			return r.memfs.lockFile(x.pos, args[0].text, args[1].boolean, r.memNow()), nil
		}
		return lockFile(x.pos, args[0].text, args[1].boolean, args[2].boolean, r.cancel), nil
	case "file.unlock":
		if args[0].memLock != nil {
			args[0].memLock.unlock()
			return value{}, nil
		}
		zhexrt.LockUnlock(args[0].lock)
		return value{}, nil
	case "net.listen":
		res := zhexrt.NetListen(rtPos(x.pos), args[0].text, args[1].number)
		return netResult(x, res, func(l *zhexrt.NetListener) value {
			return value{net: &netValue{listener: l}}
		})
	case "net.port":
		return value{number: zhexrt.NetPort(args[0].net.listener)}, nil
	case "net.accept":
		res := zhexrt.NetAccept(rtPos(x.pos), args[0].net.listener, args[1].number, r.cancel)
		return netResult(x, res, func(req *zhexrt.NetRequest) value {
			if req == nil {
				return value{choice: &choiceValue{name: "Option.None", variant: 0}} // Ok(Option.None): timeout
			}
			return value{choice: &choiceValue{name: "Option.Some", variant: 1, fields: []value{{net: &netValue{request: req}}}}}
		})
	case "net.method":
		return value{text: zhexrt.NetMethod(args[0].net.request)}, nil
	case "net.request-url":
		return value{text: zhexrt.NetRequestURL(args[0].net.request)}, nil
	case "net.request-headers":
		return netHeadersValue(zhexrt.NetRequestHeaders(args[0].net.request)), nil
	case "net.request-stream":
		return value{net: &netValue{stream: zhexrt.NetRequestStream(args[0].net.request)}}, nil
	case "net.respond":
		res := zhexrt.NetRespond(rtPos(x.pos), args[0].net.request, args[1].number, args[2].text, headerMap(args[3]), bytesValue(args[4]), r.cancel)
		return netResult(x, res, func(zhexrt.Unit) value { return value{} })
	case "net.respond-stream":
		res := zhexrt.NetRespondStream(rtPos(x.pos), args[0].net.request, args[1].number, args[2].text, headerMap(args[3]), r.cancel)
		return netResult(x, res, func(w *zhexrt.NetResponseWriter) value {
			return value{net: &netValue{writer: w}}
		})
	case "net.write-chunk":
		res := zhexrt.NetWriteChunk(rtPos(x.pos), args[0].net.writer, bytesValue(args[1]), r.cancel)
		return netResult(x, res, func(zhexrt.Unit) value { return value{} })
	case "net.finish-response":
		res := zhexrt.NetFinishResponse(rtPos(x.pos), args[0].net.writer)
		return netResult(x, res, func(zhexrt.Unit) value { return value{} })
	case "net.close-request":
		zhexrt.NetCloseRequest(args[0].net.request)
		return value{}, nil
	case "net.close-listener":
		zhexrt.NetCloseListener(args[0].net.listener)
		return value{}, nil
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
	case "env.all", "proc.open-url", "proc.run", "proc.spawn", "proc.write-line", "proc.write-bytes", "proc.close-stdin", "proc.read-line", "proc.wait", "proc.ended", "proc.kill":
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

// bufferMutation runs one zhexrt Buffer mutation for a buffer.* word: the
// receiver is the call's value, and a cap failure surfaces through rtFail
// as the interpreter's runtime diagnostic with the word as its operation.
func (r *runtime) bufferMutation(x *expression, receiver value, mutate func(*zhexrt.Buffer) *zhexrt.Buffer) (value, error) {
	if _, err := rtFail(func() *zhexrt.Buffer { return mutate(&receiver.buffer.Buffer) }); err != nil {
		return value{}, err
	}
	return receiver, nil
}

func formatValue(v value, typ valueType) string {
	if v.function != nil {
		name, _, _ := strings.Cut(v.function.target.text, "@")
		return fmt.Sprintf("function(%s, %d remaining)", name, len(v.function.holes))
	}
	if _, ok := inlineRecordFields(typ); ok {
		return formatInlineRecordValue(v, typ)
	}
	switch typ {
	case intType:
		return zhexrt.Str(v.number)
	case boolType:
		return strconv.FormatBool(v.boolean)
	case stringType:
		return v.text
	case bytesType:
		return zhexrt.BytesSummary(zhexrt.BytesFromBytes(v.data))
	case unitType:
		return ""
	case errorType:
		return printed(v.fault)
	case bufferType:
		return fmt.Sprintf("buffer(%d bytes)", len(zhexrt.BufferData(&v.buffer.Buffer)))
	case fileType:
		return fmt.Sprintf("file(%q)", v.file.path)
	case lockType:
		if v.memLock != nil {
			return fmt.Sprintf("lock(%q)", v.memLock.path)
		}
		if v.lock == nil {
			return `lock("")`
		}
		return fmt.Sprintf("lock(%q)", v.lock.Path())
	case netResponseType:
		return zhexrt.NetResponseSummary(v.net.response)
	case netStreamType:
		return zhexrt.NetStreamSummary(v.net.stream)
	case netListenerType:
		return fmt.Sprintf("net-listener(%d)", zhexrt.NetPort(v.net.listener).AsInt64())
	case netRequestType:
		return "net-request(" + zhexrt.NetMethod(v.net.request) + ")"
	case netResponseWriterType:
		return "net-response-writer(" + zhexrt.NetWriterState(v.net.writer) + ")"
	case procType:
		return zhexrt.ProcSummary(v.proc)
	case dateType:
		return zhexrt.DateToString(zhexrt.Date(v.moment))
	case timeType:
		return zhexrt.TimeToString(zhexrt.Time(v.moment))
	case durationType:
		return zhexrt.DurationToString(zhexrt.Duration(v.number.AsInt64()))
	case instantType:
		return zhexrt.InstantToString(zhexrt.Instant(v.moment))
	case timezoneType:
		return zhexrt.TimeZoneName(zhexrt.TimeZoneAt(v.zone))
	case zonedType:
		return zhexrt.ZonedToString(zhexrt.ZonedDateTime(v.moment))
	}
	if v.set != nil {
		return fmt.Sprintf("set(%d members)", len(v.set.index))
	}
	if v.mapping != nil {
		return fmt.Sprintf("map(%d entries)", len(v.mapping.index))
	}
	if v.array != nil {
		return fmt.Sprintf("array(%d elements)", len(v.array.items))
	}
	if v.list != nil {
		return fmt.Sprintf("list(%d elements)", len(v.list.items))
	}
	if v.choice != nil {
		return fmt.Sprintf("choice(%s)", v.choice.name)
	}
	if v.record != nil {
		return fmt.Sprintf("record(%s)", v.record.name)
	}
	panic(fmt.Sprintf("unchecked print type %s", typ))
}

// formatInlineRecordValue renders an inline named record in canonical field
// order; String fields stay quoted and Bool lowercase, recursively.
func formatInlineRecordValue(v value, typ valueType) string {
	fields, ok := inlineRecordFields(typ)
	if !ok || v.record == nil {
		return fmt.Sprintf("record(%s)", typ)
	}
	parts := make([]string, len(fields))
	for i, field := range fields {
		parts[i] = field.name + ": " + formatInlineFieldValue(v.record.fields[i], field.typ)
	}
	return "(" + strings.Join(parts, ", ") + ")"
}

func formatInlineFieldValue(v value, typ valueType) string {
	if _, ok := inlineRecordFields(typ); ok {
		return formatInlineRecordValue(v, typ)
	}
	switch typ {
	case intType:
		return zhexrt.Str(v.number)
	case boolType:
		return strconv.FormatBool(v.boolean)
	case stringType:
		return strconv.Quote(v.text)
	}
	if _, isSet := setTypes(typ); isSet && v.set != nil {
		return renderSet(typ, v.set)
	}
	return formatValue(v, typ)
}

// renderSet shows a set's members in insertion order inside set braces;
// String members keep quotes so the element type stays visible, the shape
// json.encode emits.
func renderSet(typ valueType, s *setValue) string {
	rows := s.rows()
	parts := make([]string, len(rows))
	for i, k := range rows {
		switch typ {
		case "Set<String>":
			parts[i] = strconv.Quote(k.text)
		case "Set<Bool>":
			parts[i] = strconv.FormatBool(k.boolean)
		default:
			parts[i] = zhexrt.Str(k.number)
		}
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

// copyDetails snapshots the details map of error.new and error.wrap, so a
// later write to the caller's map does not reach the Error.
func copyDetails(m *mapValue) map[string]string {
	rows := m.rows()
	if len(rows) == 0 {
		return nil
	}
	details := make(map[string]string, len(rows))
	for _, entry := range rows {
		details[entry.key.text] = entry.value.text
	}
	return details
}

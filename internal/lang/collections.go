package lang

import (
	"sort"
	"strconv"
	"zhex/internal/zhexrt"
)

func isCheckedCollectionOperation(name string) bool {
	switch name {
	case "array.new", "array.resize", "list.append", "list.insert", "list.concat", "list.append-all", "list.remove-at", "list.first", "list.last", "bytes.at", "bytes.concat", "file.exists", "buffer.line", "buffer.set-line":
		return true
	}
	return false
}

// sortListStable returns a fresh list of items in ascending key order; equal
// keys keep source order. Keys are precomputed by the caller, evaluated once
// per element in source order before any comparison.
func sortValuesStable(items []value, byText bool) []value {
	sorted := append([]value(nil), items...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if byText {
			return sorted[i].text < sorted[j].text
		}
		return zhexrt.Cmp(sorted[i].number, sorted[j].number) < 0
	})
	return sorted
}

func sortListStable(items, keys []value, byText bool) []value {
	order := make([]int, len(items))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		if byText {
			return keys[order[a]].text < keys[order[b]].text
		}
		return zhexrt.Cmp(keys[order[a]].number, keys[order[b]].number) < 0
	})
	sorted := make([]value, len(items))
	for i, at := range order {
		sorted[i] = items[at]
	}
	return sorted
}

func failedCollectionErr(pos position, code Code, operation, message string, details map[string]string) error {
	d := errorAt(pos, code, "%s", message).(*diagnostic)
	d.operation, d.details = operation, details
	return d
}

func failedCollection(pos position, code Code, operation, message string, details map[string]string) value {
	return resultVal(&inputResult{err: failedCollectionErr(pos, code, operation, message, details)})
}

func resolveIndex(index i128, n int64) (int64, bool) {
	if !index.Fits64() {
		return 0, false
	}
	idx := index.AsInt64()
	if idx < 0 {
		idx += n
	}
	if idx < 0 || idx >= n {
		return 0, false
	}
	return idx, true
}

func listRead(pos position, list *listValue, index i128) value {
	idx, ok := resolveIndex(index, int64(len(list.items)))
	if !ok {
		return failedCollection(pos, CodeListRange, "list.index", "list index is out of range", map[string]string{"index": zhexrt.Str(index), "length": strconv.Itoa(len(list.items))})
	}
	return resultVal(&inputResult{value: list.items[idx]})
}

func listWrite(pos position, list *listValue, index i128, item value) value {
	if list.active > 0 {
		return failedCollection(pos, CodeCollectionIterating, "list.set", "collection is being iterated", nil)
	}
	idx, ok := resolveIndex(index, int64(len(list.items)))
	if !ok {
		return failedCollection(pos, CodeListRange, "list.set", "list index is out of range", map[string]string{"index": zhexrt.Str(index), "length": strconv.Itoa(len(list.items))})
	}
	list.items[idx] = item
	return resultVal(&inputResult{})
}

func listSlice(list *listValue, start, end i128, hasEnd bool) value {
	n := int64(len(list.items))
	s := zhexrt.ResolveSliceBound(start, n)
	e := n
	if hasEnd {
		e = zhexrt.ResolveSliceBound(end, n)
	}
	if s >= e {
		return listVal(&listValue{})
	}
	items := make([]value, e-s)
	copy(items, list.items[s:e])
	return listVal(&listValue{items: items})
}

func arrayShape(pos position, dims *listValue, operation string) ([]int64, int, value) {
	if len(dims.items) < 1 || len(dims.items) > 32 {
		return nil, 0, failedCollection(pos, CodeArrayRank, operation, "array rank must be between 1 and 32", map[string]string{"rank": strconv.Itoa(len(dims.items)), "min_rank": "1", "max_rank": "32"})
	}
	shape := make([]int64, len(dims.items))
	zero := false
	for i, v := range dims.items {
		if v.number.Negative() {
			return nil, 0, failedCollection(pos, CodeArrayShape, operation, "array extents cannot be negative", map[string]string{"axis": strconv.Itoa(i), "extent": zhexrt.Str(v.number)})
		}
		if !v.number.Fits64() {
			return nil, 0, failedCollection(pos, CodeCollectionLimit, operation, "array exceeds element limit", map[string]string{"limit": strconv.Itoa(maxCollectionElements)})
		}
		shape[i] = v.number.AsInt64()
		zero = zero || v.number.IsZero()
	}
	if zero {
		return shape, 0, value{}
	}
	count := int64(1)
	for _, n := range shape {
		if n > maxCollectionElements/count {
			return nil, 0, failedCollection(pos, CodeCollectionLimit, operation, "array exceeds element limit", map[string]string{"limit": strconv.Itoa(maxCollectionElements)})
		}
		count *= n
	}
	return shape, int(count), value{}
}
func arrayNew(pos position, dims *listValue, fill value) value {
	shape, count, failure := arrayShape(pos, dims, "array.new")
	if failure.asResult() != nil {
		return failure
	}
	items := make([]value, count)
	for i := range items {
		items[i] = fill
	}
	return resultVal(&inputResult{value: arrayVal(&arrayValue{shape: shape, items: items})})
}
func arrayOffset(pos position, a *arrayValue, indices []i128, operation string) (int64, error) {
	if len(indices) != len(a.shape) {
		return 0, failedCollectionErr(pos, CodeArrayRank, operation, "array index has the wrong rank", map[string]string{"rank": strconv.Itoa(len(indices)), "expected_rank": strconv.Itoa(len(a.shape))})
	}
	offset := int64(0)
	for i, index := range indices {
		idx, ok := resolveIndex(index, a.shape[i])
		if !ok {
			return 0, failedCollectionErr(pos, CodeArrayRange, operation, "array coordinate is out of range", map[string]string{"axis": strconv.Itoa(i), "index": zhexrt.Str(index), "extent": strconv.FormatInt(a.shape[i], 10)})
		}
		offset = offset*a.shape[i] + idx
	}
	return offset, nil
}
func arrayIndexPlain(pos position, a *arrayValue, indices []i128) (value, error) {
	offset, err := arrayOffset(pos, a, indices, "array.index")
	if err != nil {
		return value{}, err
	}
	return a.items[offset], nil
}
func arrayWritePlain(pos position, a *arrayValue, indices []i128, item value) (value, error) {
	if a.active > 0 {
		return value{}, failedCollectionErr(pos, CodeCollectionIterating, "array.set", "collection is being iterated", nil)
	}
	offset, err := arrayOffset(pos, a, indices, "array.set")
	if err != nil {
		return value{}, err
	}
	a.items[offset] = item
	return value{}, nil
}
func arrayIndex(pos position, a *arrayValue, indices []i128, item value, write bool) value {
	operation := "array.index"
	if write {
		operation = "array.set"
		if a.active > 0 {
			return failedCollection(pos, CodeCollectionIterating, operation, "collection is being iterated", nil)
		}
	}
	offset, err := arrayOffset(pos, a, indices, operation)
	if err != nil {
		return resultVal(&inputResult{err: err})
	}
	if write {
		a.items[offset] = item
		return resultVal(&inputResult{})
	}
	return resultVal(&inputResult{value: a.items[offset]})
}
func arrayResize(pos position, a *arrayValue, dims *listValue, fill value) value {
	if a.active > 0 {
		return failedCollection(pos, CodeCollectionIterating, "array.resize", "collection is being iterated", nil)
	}
	shape, count, failure := arrayShape(pos, dims, "array.resize")
	if failure.asResult() != nil {
		return failure
	}
	if len(shape) != len(a.shape) {
		return failedCollection(pos, CodeArrayRank, "array.resize", "array resize cannot change rank", map[string]string{"rank": strconv.Itoa(len(shape)), "expected_rank": strconv.Itoa(len(a.shape))})
	}
	items := make([]value, count)
	for i := range items {
		items[i] = fill
	}
	for old, v := range a.items {
		index := int64(old)
		offset := int64(0)
		stride := int64(1)
		fits := true
		for axis := len(shape) - 1; axis >= 0; axis-- {
			coord := index % a.shape[axis]
			index /= a.shape[axis]
			if coord >= shape[axis] {
				fits = false
				break
			}
			offset += coord * stride
			stride *= shape[axis]
		}
		if fits {
			items[offset] = v
		}
	}
	a.shape, a.items = shape, items
	return resultVal(&inputResult{value: arrayVal(a)})
}

// plainWriteResult promotes checked collection failures to runtime diagnostics.
func plainWriteResult(result value) (value, error) {
	if result.asResult().err != nil {
		return value{}, result.asResult().err
	}
	return value{}, nil
}

func plainReadResult(result value) (value, error) {
	if result.asResult().err != nil {
		return value{}, result.asResult().err
	}
	return result.asResult().value, nil
}

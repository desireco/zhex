package lang

import (
	"sort"
	"strconv"
	"zhex/internal/zhexrt"
)

func (r *runtime) collectionBuiltin(x *expression, args []value) (value, error) {
	switch x.text {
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
		at := int(index.AsInt64())
		items := append(args[0].list.items, value{})
		copy(items[at+1:], items[at:])
		items[at] = args[2]
		args[0].list.items = items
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
		src := args[1].list.items
		if len(src) > maxCollectionElements-len(receiver.items) {
			return failedCollection(x.pos, CodeCollectionLimit, "list.append-all", "list exceeds element limit", nil), nil
		}
		if receiver == args[1].list {
			src = append([]value(nil), src...)
		}
		receiver.items = append(receiver.items, src...)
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
		copy(receiver.items[idx:], receiver.items[idx+1:])
		receiver.items[len(receiver.items)-1] = value{}
		receiver.items = receiver.items[:len(receiver.items)-1]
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
	}
	return value{}, errorAt(x.pos, CodeUnsupportedCode, "unknown built-in operation %q", x.text)
}

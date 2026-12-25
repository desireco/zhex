package lang

// setValue is Zhex Set<T>: insertion-ordered members unique by value, keyed
// through the map-key machinery (the map-key domain is the set-element
// domain). Active guards traversal-shaped mutation words the way maps do.
type setValue struct {
	elemType valueType
	entries  []mapKey
	gone     []bool
	index    map[mapKey]int
	active   int
	gaps     int
}

func (s *setValue) key(v value) mapKey {
	switch s.elemType {
	case stringType:
		return mapKey{text: v.text}
	case intType:
		return mapKey{number: v.number}
	default:
		return mapKey{boolean: v.boolean}
	}
}

func (s *setValue) keyValue(k mapKey) value {
	switch s.elemType {
	case stringType:
		return value{text: k.text}
	case intType:
		return value{number: k.number}
	default:
		return value{boolean: k.boolean}
	}
}

func (s *setValue) has(v value) bool {
	_, ok := s.index[s.key(v)]
	return ok
}

// add inserts a member; an existing member is a no-op.
func (s *setValue) add(v value) {
	if s.gaps > len(s.entries)/2 && len(s.entries) > 32 {
		s.rows()
	}
	k := s.key(v)
	if _, ok := s.index[k]; ok {
		return
	}
	s.index[k] = len(s.entries)
	s.entries = append(s.entries, k)
	s.gone = append(s.gone, false)
}

func (s *setValue) rows() []mapKey {
	if s.gaps == 0 {
		return s.entries
	}
	out := s.entries[:0]
	for i, entry := range s.entries {
		if s.gone[i] {
			continue
		}
		s.index[entry] = len(out)
		out = append(out, entry)
	}
	clear(s.entries[len(out):])
	s.entries = out
	s.gone = make([]bool, len(out))
	s.gaps = 0
	return s.entries
}

// remove deletes a member, preserving order; an absent member is a no-op.
func (s *setValue) remove(v value) {
	k := s.key(v)
	i, ok := s.index[k]
	if !ok {
		return
	}
	delete(s.index, k)
	s.gone[i] = true
	s.gaps++
}

func (s *setValue) guard(pos position, operation string) error {
	if s.active == 0 {
		return nil
	}
	d := errorAt(pos, CodeCollectionIterating, "collection is being iterated").(*diagnostic)
	d.operation = operation
	return d
}

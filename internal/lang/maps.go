package lang

type mapKey struct {
	text    string
	number  i128
	boolean bool
}
type mapEntry struct {
	key   mapKey
	value value
	gone  bool
}
type mapValue struct {
	keyType valueType
	entries []mapEntry
	index   map[mapKey]int
	active  int
	gaps    int
}

func (m *mapValue) key(v value) mapKey {
	switch m.keyType {
	case stringType:
		return mapKey{text: v.text}
	case intType:
		return mapKey{number: v.number}
	default:
		return mapKey{boolean: v.boolean}
	}
}
func (m *mapValue) put(key, item value) {
	if m.gaps > len(m.entries)/2 && len(m.entries) > 32 {
		m.rows()
	}
	k := m.key(key)
	if i, ok := m.index[k]; ok {
		m.entries[i].value = item
		return
	}
	m.index[k] = len(m.entries)
	m.entries = append(m.entries, mapEntry{key: k, value: item})
}
func (m *mapValue) lookup(key value) value {
	if i, ok := m.index[m.key(key)]; ok {
		return value{choice: &choiceValue{name: "Option.Some", variant: 1, fields: []value{m.entries[i].value}}}
	}
	return value{choice: &choiceValue{name: "Option.None", variant: 0}}
}
func (m *mapValue) guard(pos position, operation string) error {
	if m.active == 0 {
		return nil
	}
	d := errorAt(pos, CodeCollectionIterating, "collection is being iterated").(*diagnostic)
	d.operation = operation
	return d
}
func (m *mapValue) remove(key value) {
	k := m.key(key)
	i, ok := m.index[k]
	if !ok {
		return
	}
	delete(m.index, k)
	m.entries[i].gone = true
	m.entries[i].value = value{}
	m.gaps++
}
func (m *mapValue) rows() []mapEntry {
	if m.gaps == 0 {
		return m.entries
	}
	out := m.entries[:0]
	for _, entry := range m.entries {
		if entry.gone {
			continue
		}
		m.index[entry.key] = len(out)
		out = append(out, entry)
	}
	clear(m.entries[len(out):])
	m.entries = out
	m.gaps = 0
	return m.entries
}
func (m *mapValue) merge(source *mapValue) {
	if m == source {
		return
	}
	for _, entry := range source.rows() {
		if i, ok := m.index[entry.key]; ok {
			m.entries[i].value = entry.value
		} else {
			m.index[entry.key] = len(m.entries)
			m.entries = append(m.entries, entry)
		}
	}
}

func (m *mapValue) keyValue(k mapKey) value {
	switch m.keyType {
	case stringType:
		return value{text: k.text}
	case intType:
		return value{number: k.number}
	default:
		return value{boolean: k.boolean}
	}
}

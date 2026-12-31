package zhexrt

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
)

// MaxElements is the collection element limit the interpreter enforces.
const MaxElements = 1000000

// List is Zhex List<T>: a pointer, so names share one list and Go's GC
// covers constructible cycles. Active counts in-progress traversals so
// mutation words can refuse.
type List[T any] struct {
	Items  []T
	Active int
}

// Option is Zhex Option<T>: Some carries a value, None does not.
type Option[T any] struct {
	Some  bool
	Value T
}

func Some[T any](v T) Option[T] { return Option[T]{Some: true, Value: v} }
func None[T any]() Option[T]    { return Option[T]{} }

// OptionEqual is == on Option<T>: two Nones, or two Somes with equal values.
func OptionEqual[T any](a, b Option[T], equal func(T, T) bool) bool {
	return a.Some == b.Some && (!a.Some || equal(a.Value, b.Value))
}

// ListEqual is == on List<T>: the same length and equal elements in order.
func ListEqual[T any](a, b *List[T], equal func(T, T) bool) bool {
	if len(a.Items) != len(b.Items) {
		return false
	}
	for i := range a.Items {
		if !equal(a.Items[i], b.Items[i]) {
			return false
		}
	}
	return true
}

// ArrayEqual is == on Array<T>: the same shape and equal elements in order.
func ArrayEqual[T any](a, b *Array[T], equal func(T, T) bool) bool {
	if len(a.Shape) != len(b.Shape) {
		return false
	}
	for i := range a.Shape {
		if a.Shape[i] != b.Shape[i] {
			return false
		}
	}
	if len(a.Items) != len(b.Items) {
		return false
	}
	for i := range a.Items {
		if !equal(a.Items[i], b.Items[i]) {
			return false
		}
	}
	return true
}

// SetEqual is == on Set<T>: the same members, whatever their order.
func SetEqual[T comparable](a, b *Set[T]) bool {
	if len(a.index) != len(b.index) {
		return false
	}
	for _, item := range a.Rows() {
		if _, ok := b.index[item]; !ok {
			return false
		}
	}
	return true
}

// MapEqual is == on Map<K, V>: the same keys and values, whatever their order.
func MapEqual[K comparable, V any](a, b *Map[K, V], equal func(V, V) bool) bool {
	if len(a.index) != len(b.index) {
		return false
	}
	for _, entry := range a.Rows() {
		at, ok := b.index[entry.Key]
		if !ok || !equal(entry.Value, b.Entries[at].Value) {
			return false
		}
	}
	return true
}

// Map is Zhex Map<K, V>: insertion-ordered entries plus an index. Active
// guards traversal.
type Map[K comparable, V any] struct {
	Entries []MapEntry[K, V]
	index   map[K]int
	Active  int
	gaps    int
}

type MapEntry[K comparable, V any] struct {
	Key   K
	Value V
}

func NewMap[K comparable, V any]() *Map[K, V] {
	return &Map[K, V]{index: map[K]int{}}
}

func (m *Map[K, V]) put(key K, item V) {
	if m.gaps > len(m.Entries)/2 && len(m.Entries) > 32 {
		m.Rows()
	}
	if i, ok := m.index[key]; ok {
		m.Entries[i].Value = item
		return
	}
	m.index[key] = len(m.Entries)
	m.Entries = append(m.Entries, MapEntry[K, V]{Key: key, Value: item})
}

// Rows compacts removed entries and returns insertion order.
func (m *Map[K, V]) Rows() []MapEntry[K, V] {
	if m.gaps == 0 {
		return m.Entries
	}
	out := m.Entries[:0]
	for i, entry := range m.Entries {
		// A removed entry is blank, and its key may be one that is there:
		// 0 or "". The index tells which place is the real one.
		if at, ok := m.index[entry.Key]; !ok || at != i {
			continue
		}
		m.index[entry.Key] = len(out)
		out = append(out, entry)
	}
	clear(m.Entries[len(out):])
	m.Entries = out
	m.gaps = 0
	return m.Entries
}

// MapOf builds the map of a constant from its keys and values, in their order.
func MapOf[K comparable, V any](keys []K, values []V) *Map[K, V] {
	m := NewMap[K, V]()
	for i, key := range keys {
		m.put(key, values[i])
	}
	return m
}

// MapPut replaces or appends and returns the receiver; MapPutAt is the
// literal-construction helper the emitter calls (no traversal guard, like
// the interpreter's map literal).
func MapPut[K comparable, V any](m *Map[K, V], key K, item V) *Map[K, V] {
	m.put(key, item)
	return m
}

func (m *Map[K, V]) lookup(key K) Option[V] {
	if i, ok := m.index[key]; ok {
		return Some(m.Entries[i].Value)
	}
	return None[V]()
}

// MapRemove deletes by key, preserving insertion order via tombstones and
// lazy compaction in Rows, and returns the receiver.
func MapRemove[K comparable, V any](pos Pos, operation string, m *Map[K, V], key K) *Map[K, V] {
	if err := m.guard(pos, operation); err != nil {
		panic(err)
	}
	m.remove(key)
	return m
}

func (m *Map[K, V]) remove(key K) {
	i, ok := m.index[key]
	if !ok {
		return
	}
	delete(m.index, key)
	m.Entries[i] = MapEntry[K, V]{}
	m.gaps++
}

func (m *Map[K, V]) guard(pos Pos, operation string) *Error {
	if m.Active == 0 {
		return nil
	}
	return &Error{Pos: pos, Code: "collection-iterating", Operation: operation, Message: "collection is being iterated"}
}

// Set is Zhex Set<T>: insertion-ordered members unique by value (the
// map-key domain). Active guards traversal-shaped mutation, the Map shape.
type Set[T comparable] struct {
	Entries []T
	index   map[T]int
	Active  int
	gaps    int
}

func NewSet[T comparable]() *Set[T] { return &Set[T]{index: map[T]int{}} }

func (s *Set[T]) put(item T) {
	if s.gaps > len(s.Entries)/2 && len(s.Entries) > 32 {
		s.Rows()
	}
	if _, ok := s.index[item]; ok {
		return
	}
	s.index[item] = len(s.Entries)
	s.Entries = append(s.Entries, item)
}

// Rows compacts removed members and returns insertion order.
func (s *Set[T]) Rows() []T {
	if s.gaps == 0 {
		return s.Entries
	}
	out := s.Entries[:0]
	for i, item := range s.Entries {
		// A removed entry is zeroed, and its zero value may still be a live
		// member elsewhere; the index tells which slot is real.
		if at, ok := s.index[item]; !ok || at != i {
			continue
		}
		s.index[item] = len(out)
		out = append(out, item)
	}
	clear(s.Entries[len(out):])
	s.Entries = out
	s.gaps = 0
	return s.Entries
}

func (s *Set[T]) remove(item T) {
	i, ok := s.index[item]
	if !ok {
		return
	}
	delete(s.index, item)
	var zero T
	s.Entries[i] = zero
	s.gaps++
}

func (s *Set[T]) guard(pos Pos, operation string) *Error {
	if s.Active == 0 {
		return nil
	}
	return &Error{Pos: pos, Code: "collection-iterating", Operation: operation, Message: "collection is being iterated"}
}

// SetAdd inserts a member (a present one is a no-op) and returns the
// receiver; SetRemove deletes one (an absent one is a no-op) and returns
// the receiver — the map.put/map.remove contract.
func SetAdd[T comparable](pos Pos, operation string, s *Set[T], item T) *Set[T] {
	if err := s.guard(pos, operation); err != nil {
		panic(err)
	}
	s.put(item)
	return s
}

func SetRemove[T comparable](pos Pos, operation string, s *Set[T], item T) *Set[T] {
	if err := s.guard(pos, operation); err != nil {
		panic(err)
	}
	s.remove(item)
	return s
}

func SetContains[T comparable](s *Set[T], item T) bool {
	_, ok := s.index[item]
	return ok
}

func SetLength[T comparable](s *Set[T]) Int { return I64(int64(len(s.index))) }

// SetValues extracts a fresh List in insertion order, the MapKeys shape.
func SetValues[T comparable](pos Pos, operation string, s *Set[T]) *List[T] {
	rows := s.Rows()
	if len(rows) > MaxElements {
		Fail(pos, "collection-limit", "%s exceeds element limit", operation)
	}
	items := make([]T, len(rows))
	copy(items, rows)
	return &List[T]{Items: items}
}

// SetStringInt, SetStringString, and SetStringBool render the print form:
// members in insertion order inside set braces, String members quoted so
// the element type stays visible — the interpreter's renderSet.
func SetStringInt(s *Set[Int]) string {
	return setBraces(s.Rows(), func(v Int) string { return Str(v) })
}

func SetStringString(s *Set[string]) string {
	return setBraces(s.Rows(), func(v string) string { return strconv.Quote(v) })
}

func SetStringBool(s *Set[bool]) string {
	return setBraces(s.Rows(), func(v bool) string { return strconv.FormatBool(v) })
}

func setBraces[T any](entries []T, show func(T) string) string {
	parts := make([]string, len(entries))
	for i, v := range entries {
		parts[i] = show(v)
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

// MapMerge merges source into m, replacing existing values on collisions,
// and returns m.
func MapMerge[K comparable, V any](pos Pos, m *Map[K, V], source *Map[K, V]) *Map[K, V] {
	if err := m.guard(pos, "map.merge"); err != nil {
		panic(err)
	}
	if m == source {
		return m
	}
	for _, entry := range source.Rows() {
		m.put(entry.Key, entry.Value)
	}
	return m
}

// MapLookup is the indexed read m[k]: Some(value) or None.
func MapLookup[K comparable, V any](m *Map[K, V], key K) Option[V] {
	return m.lookup(key)
}

// MapGet is map.get: the value under key, or fallback when the key is
// absent. The map is read, never changed.
func MapGet[K comparable, V any](m *Map[K, V], key K, fallback V) V {
	if i, ok := m.index[key]; ok {
		return m.Entries[i].Value
	}
	return fallback
}

// MapLength, MapContains, MapPutChecked, and MapSetHard are the map
// words; put-shaped mutation refuses under traversal (hard, the plain
// map.put contract).
func MapLength[K comparable, V any](m *Map[K, V]) Int { return I64(int64(len(m.index))) }

func MapContains[K comparable, V any](m *Map[K, V], key K) bool {
	_, ok := m.index[key]
	return ok
}

func MapPutChecked[K comparable, V any](pos Pos, operation string, m *Map[K, V], key K, item V) *Map[K, V] {
	if err := m.guard(pos, operation); err != nil {
		panic(err)
	}
	m.put(key, item)
	return m
}

func MapSetHard[K comparable, V any](pos Pos, m *Map[K, V], key K, item V) {
	if err := m.guard(pos, "map.set"); err != nil {
		panic(err)
	}
	m.put(key, item)
}

// MapKeys and MapValues extract fresh lists in insertion order.
func MapKeys[K comparable, V any](pos Pos, operation string, m *Map[K, V]) *List[K] {
	rows := m.Rows()
	if len(rows) > MaxElements {
		Fail(pos, "collection-limit", "%s exceeds element limit", operation)
	}
	items := make([]K, len(rows))
	for i, entry := range rows {
		items[i] = entry.Key
	}
	return &List[K]{Items: items}
}

func MapValues[K comparable, V any](pos Pos, operation string, m *Map[K, V]) *List[V] {
	rows := m.Rows()
	if len(rows) > MaxElements {
		Fail(pos, "collection-limit", "%s exceeds element limit", operation)
	}
	items := make([]V, len(rows))
	for i, entry := range rows {
		items[i] = entry.Value
	}
	return &List[V]{Items: items}
}

// ---------------------------------------------------------------- list words

func ListNew[T any]() *List[T] { return &List[T]{} }

// CollectAppend appends one collected element after the element-limit check;
// the builder is discarded by the caller on failure.
func CollectAppend[T any](pos Pos, l *List[T], item T) *List[T] {
	if len(l.Items) >= MaxElements {
		panic(&Error{Pos: pos, Code: "collection-limit", Message: "collect exceeds element limit"})
	}
	l.Items = append(l.Items, item)
	return l
}

// CollectAppendAll appends every element of src in order after a precheck;
// the builder is discarded by the caller on failure.
func CollectAppendAll[T any](pos Pos, l *List[T], src *List[T]) *List[T] {
	if len(src.Items) > MaxElements-len(l.Items) {
		panic(&Error{Pos: pos, Code: "collection-limit", Message: "collect exceeds element limit"})
	}
	l.Items = append(l.Items, src.Items...)
	return l
}

// ListAppend is a checked collection operation: the Result selects the
// failure (list-range-free; iteration and limit refuse here).
func ListAppend[T any](pos Pos, l *List[T], item T) Result[*List[T]] {
	if l.Active > 0 {
		return collectionFailure[*List[T]](pos, "collection-iterating", "list.append", "collection is being iterated", nil)
	}
	if len(l.Items) >= MaxElements {
		return collectionFailure[*List[T]](pos, "collection-limit", "list.append", "list exceeds element limit", nil)
	}
	l.Items = append(l.Items, item)
	return Ok(l)
}

func ListInsert[T any](pos Pos, l *List[T], index Int, item T) Result[*List[T]] {
	if l.Active > 0 {
		return collectionFailure[*List[T]](pos, "collection-iterating", "list.insert", "collection is being iterated", nil)
	}
	if len(l.Items) >= MaxElements {
		return collectionFailure[*List[T]](pos, "collection-limit", "list.insert", "list exceeds element limit", nil)
	}
	if !index.Fits64() || index.AsInt64() < 0 || index.AsInt64() >= int64(len(l.Items))+1 {
		return collectionFailure[*List[T]](pos, "list-range", "list.insert", "list insert index is out of range", map[string]string{"index": Str(index), "length": strconv.Itoa(len(l.Items))})
	}
	at := int(index.AsInt64())
	var zero T
	l.Items = append(l.Items, zero)
	copy(l.Items[at+1:], l.Items[at:])
	l.Items[at] = item
	return Ok(l)
}

// ListFirst and ListLast read the ends without changing the list; the
// empty failure mirrors the indexed read at 0 / len-1.
func ListFirst[T any](pos Pos, l *List[T]) Result[T] {
	if len(l.Items) == 0 {
		return collectionFailure[T](pos, "list-range", "list.first", "list index is out of range", map[string]string{"index": "0", "length": "0"})
	}
	return Ok(l.Items[0])
}

func ListLast[T any](pos Pos, l *List[T]) Result[T] {
	if len(l.Items) == 0 {
		return collectionFailure[T](pos, "list-range", "list.last", "list index is out of range", map[string]string{"index": "-1", "length": "0"})
	}
	return Ok(l.Items[len(l.Items)-1])
}

func resolveIndex(index Int, n int64) (int64, bool) {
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

// ResolveSliceBound resolves a single slice bound against list length n >= 0,
// clamping negative bounds (from the end) and out-of-range bounds to [0, n].
// Safe for all 128-bit Int values, including MinInt128 and MaxInt128.
func ResolveSliceBound(bound Int, n int64) int64 {
	if !bound.Fits64() {
		if bound.Negative() {
			return 0
		}
		return n
	}
	b := bound.AsInt64()
	if b < 0 {
		b += n
		if b < 0 {
			return 0
		}
		return b
	}
	if b > n {
		return n
	}
	return b
}

// ListSlice returns a fresh shallow copy of l.Items[start:end] using clamping
// half-open bounds with negative offsets from the end.
func ListSlice[T any](l *List[T], start, end Int) *List[T] {
	n := int64(len(l.Items))
	s := ResolveSliceBound(start, n)
	e := ResolveSliceBound(end, n)
	if s >= e {
		return &List[T]{}
	}
	items := make([]T, e-s)
	copy(items, l.Items[s:e])
	return &List[T]{Items: items}
}

// ListSliceFrom returns a fresh shallow copy of l.Items[start:] using clamping
// bounds with negative offsets from the end.
func ListSliceFrom[T any](l *List[T], start Int) *List[T] {
	return ListSlice(l, start, I64(int64(len(l.Items))))
}

// ListGet is the checked indexed read; plain reads harden the failure.
func ListGet[T any](pos Pos, l *List[T], index Int) Result[T] {
	idx, ok := resolveIndex(index, int64(len(l.Items)))
	if !ok {
		return collectionFailure[T](pos, "list-range", "list.index", "list index is out of range", map[string]string{"index": Str(index), "length": strconv.Itoa(len(l.Items))})
	}
	return Ok(l.Items[idx])
}

// ListGetHard is the plain indexed list read: inlineable with full negative
// index and bounds checks, panicking with list-range on out-of-range access.
func ListGetHard[T any](pos Pos, l *List[T], index Int) T {
	n := int64(len(l.Items))
	if index.Hi == int64(index.Lo)>>63 {
		i := int64(index.Lo)
		if i < 0 {
			i += n
		}
		if uint64(i) < uint64(n) {
			return l.Items[i]
		}
	}
	panic(&Error{Pos: pos, Code: "list-range", Operation: "list.index", Message: "list index is out of range"})
}

func ListSet[T any](pos Pos, l *List[T], index Int, item T) Result[Unit] {
	if l.Active > 0 {
		return collectionFailure[Unit](pos, "collection-iterating", "list.set", "collection is being iterated", nil)
	}
	idx, ok := resolveIndex(index, int64(len(l.Items)))
	if !ok {
		return collectionFailure[Unit](pos, "list-range", "list.set", "list index is out of range", map[string]string{"index": Str(index), "length": strconv.Itoa(len(l.Items))})
	}
	l.Items[idx] = item
	return Ok(Unit{})
}

// ListSetHard is the plain indexed list write: inlineable with traversal guard,
// negative index resolution, and bounds check.
func ListSetHard[T any](pos Pos, l *List[T], index Int, item T) {
	if l.Active > 0 {
		panic(&Error{Pos: pos, Code: "collection-iterating", Operation: "list.set", Message: "collection is being iterated"})
	}
	n := int64(len(l.Items))
	if index.Hi == int64(index.Lo)>>63 {
		i := int64(index.Lo)
		if i < 0 {
			i += n
		}
		if uint64(i) < uint64(n) {
			l.Items[i] = item
			return
		}
	}
	panic(&Error{Pos: pos, Code: "list-range", Operation: "list.set", Message: "list index is out of range"})
}

func ListLength[T any](l *List[T]) Int { return I64(int64(len(l.Items))) }

// The higher-order words take Go funcs (partials and word values close
// over generated code); callbacks cannot fail — the fallible-callback
// form fences at emission.

func ListMap[T, U any](l *List[T], f func(T) U) *List[U] {
	l.Active++
	defer func() { l.Active-- }()
	items := make([]U, 0, len(l.Items))
	for _, item := range l.Items {
		items = append(items, f(item))
	}
	return &List[U]{Items: items}
}

func ListFilter[T any](l *List[T], f func(T) bool) *List[T] {
	l.Active++
	defer func() { l.Active-- }()
	items := make([]T, 0, len(l.Items))
	for _, item := range l.Items {
		if f(item) {
			items = append(items, item)
		}
	}
	return &List[T]{Items: items}
}

func ListFold[T, U any](l *List[T], accumulator U, f func(U, T) U) U {
	l.Active++
	defer func() { l.Active-- }()
	for _, item := range l.Items {
		accumulator = f(accumulator, item)
	}
	return accumulator
}

func ListFind[T any](l *List[T], f func(T) bool) Option[T] {
	l.Active++
	defer func() { l.Active-- }()
	for _, item := range l.Items {
		if f(item) {
			return Some(item)
		}
	}
	return None[T]()
}

func ListAny[T any](l *List[T], f func(T) bool) bool {
	l.Active++
	defer func() { l.Active-- }()
	for _, item := range l.Items {
		if f(item) {
			return true
		}
	}
	return false
}

func ListAll[T any](l *List[T], f func(T) bool) bool {
	l.Active++
	defer func() { l.Active-- }()
	for _, item := range l.Items {
		if !f(item) {
			return false
		}
	}
	return true
}

func ListContains[T comparable](l *List[T], item T) bool {
	l.Active++
	defer func() { l.Active-- }()
	for _, entry := range l.Items {
		if entry == item {
			return true
		}
	}
	return false
}

// ListSortInts and ListSortStrings are sort's constrained overloads:
// fresh ascending copies, source unchanged, no traversal guard (the
// source is only read). Equal keys keep source order.

func ListSortInts(l *List[Int]) *List[Int] {
	sorted := append([]Int(nil), l.Items...)
	slices.SortStableFunc(sorted, Cmp)
	return &List[Int]{Items: sorted}
}

func ListSortStrings(l *List[string]) *List[string] {
	sorted := append([]string(nil), l.Items...)
	slices.SortStableFunc(sorted, cmp.Compare)
	return &List[string]{Items: sorted}
}

// ListSortByInt and ListSortByString rank any list by a key evaluated
// once per element in source order; equal keys keep source order.
func ListSortByInt[T any](l *List[T], key func(T) Int) *List[T] {
	l.Active++
	defer func() { l.Active-- }()
	keys := make([]Int, len(l.Items))
	for i, item := range l.Items {
		keys[i] = key(item)
	}
	return sortBy(l.Items, keys, Cmp)
}

func ListSortByString[T any](l *List[T], key func(T) string) *List[T] {
	l.Active++
	defer func() { l.Active-- }()
	keys := make([]string, len(l.Items))
	for i, item := range l.Items {
		keys[i] = key(item)
	}
	return sortBy(l.Items, keys, cmp.Compare[string])
}

func sortBy[T, K any](items []T, keys []K, compare func(a, b K) int) *List[T] {
	order := make([]int, len(items))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return compare(keys[a], keys[b]) })
	sorted := make([]T, len(items))
	for i, at := range order {
		sorted[i] = items[at]
	}
	return &List[T]{Items: sorted}
}

// ListConcat flattens one level of lists in source order. The limit is
// checked from lengths before allocating.
func ListConcat[T any](pos Pos, lists *List[*List[T]]) Result[*List[T]] {
	total := 0
	for _, inner := range lists.Items {
		if len(inner.Items) > MaxElements-total {
			return collectionFailure[*List[T]](pos, "collection-limit", "list.concat", "list exceeds element limit", nil)
		}
		total += len(inner.Items)
	}
	items := make([]T, 0, total)
	for _, inner := range lists.Items {
		items = append(items, inner.Items...)
	}
	return Ok(&List[T]{Items: items})
}

// ListAppendAll appends a snapshot of items onto l after the guard and
// limit prechecks; self-alias is safe.
func ListAppendAll[T any](pos Pos, l *List[T], items *List[T]) Result[*List[T]] {
	if l.Active > 0 {
		return collectionFailure[*List[T]](pos, "collection-iterating", "list.append-all", "collection is being iterated", nil)
	}
	if len(items.Items) > MaxElements-len(l.Items) {
		return collectionFailure[*List[T]](pos, "collection-limit", "list.append-all", "list exceeds element limit", nil)
	}
	if l == items {
		snapshot := append([]T(nil), items.Items...)
		l.Items = append(l.Items, snapshot...)
	} else {
		l.Items = append(l.Items, items.Items...)
	}
	return Ok(l)
}

// ListRemoveAt removes the element at index (negative counts from the end)
// after the guard and range prechecks; failures leave l unchanged.
func ListRemoveAt[T any](pos Pos, l *List[T], index Int) Result[*List[T]] {
	if l.Active > 0 {
		return collectionFailure[*List[T]](pos, "collection-iterating", "list.remove-at", "collection is being iterated", nil)
	}
	fail := func() Result[*List[T]] {
		return collectionFailure[*List[T]](pos, "list-range", "list.remove-at", "list index is out of range", map[string]string{"index": Str(index), "length": strconv.Itoa(len(l.Items))})
	}
	if !index.Fits64() {
		return fail()
	}
	at := index.AsInt64()
	if at < 0 {
		at += int64(len(l.Items))
	}
	if at < 0 || at >= int64(len(l.Items)) {
		return fail()
	}
	copy(l.Items[at:], l.Items[at+1:])
	var zero T
	l.Items[len(l.Items)-1] = zero
	l.Items = l.Items[:len(l.Items)-1]
	return Ok(l)
}

// ListReverse returns a fresh reversed copy sharing elements.
func ListReverse[T any](l *List[T]) *List[T] {
	items := make([]T, len(l.Items))
	for i, item := range l.Items {
		items[len(l.Items)-1-i] = item
	}
	return &List[T]{Items: items}
}

// ListUniqueInts keeps the first occurrence of each Int in source order.
func ListUniqueInts(l *List[Int]) *List[Int] {
	items := make([]Int, 0, len(l.Items))
	seen := make(map[Int]struct{}, len(l.Items))
	for _, item := range l.Items {
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		items = append(items, item)
	}
	return &List[Int]{Items: items}
}

// ListUniqueStrings keeps the first occurrence of each String in source order.
func ListUniqueStrings(l *List[string]) *List[string] {
	items := make([]string, 0, len(l.Items))
	seen := make(map[string]struct{}, len(l.Items))
	for _, item := range l.Items {
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		items = append(items, item)
	}
	return &List[string]{Items: items}
}

// ListMapIndexed calls f(index, item) with a zero-based Int index.
func ListMapIndexed[T, U any](l *List[T], f func(Int, T) U) *List[U] {
	l.Active++
	defer func() { l.Active-- }()
	items := make([]U, 0, len(l.Items))
	for i, item := range l.Items {
		items = append(items, f(I64(int64(i)), item))
	}
	return &List[U]{Items: items}
}

// ListZipWith pairs elements up to the shorter list, holding both guards.
func ListZipWith[A, B, C any](a *List[A], b *List[B], f func(A, B) C) *List[C] {
	a.Active++
	defer func() { a.Active-- }()
	b.Active++
	defer func() { b.Active-- }()
	n := len(a.Items)
	if len(b.Items) < n {
		n = len(b.Items)
	}
	items := make([]C, 0, n)
	for i := 0; i < n; i++ {
		items = append(items, f(a.Items[i], b.Items[i]))
	}
	return &List[C]{Items: items}
}

// ListSortWith returns a stable ascending copy ordered by the comparator sign.
func ListSortWith[T any](l *List[T], compare func(T, T) Int) *List[T] {
	l.Active++
	defer func() { l.Active-- }()
	order := make([]int, len(l.Items))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		return Cmp(compare(l.Items[a], l.Items[b]), I64(0))
	})
	items := make([]T, len(l.Items))
	for i, at := range order {
		items[i] = l.Items[at]
	}
	return &List[T]{Items: items}
}

// ListTryMap stops at the first failing callback and returns its error
// unchanged; no partial list escapes.
func ListTryMap[T, U any](l *List[T], f func(T) Result[U]) Result[*List[U]] {
	l.Active++
	defer func() { l.Active-- }()
	items := make([]U, 0, len(l.Items))
	for _, item := range l.Items {
		mapped := f(item)
		if mapped.Err != nil {
			return Result[*List[U]]{Err: mapped.Err}
		}
		items = append(items, mapped.Value)
	}
	return Ok(&List[U]{Items: items})
}

// ---------------------------------------------------------------- array words

// Array is Zhex Array<T>: a shape plus row-major items, shared by pointer.
type Array[T any] struct {
	Shape  []int64
	Items  []T
	Active int
}

func collectionFailure[T any](pos Pos, code, operation, message string, details map[string]string) Result[T] {
	return Result[T]{Err: &Error{Pos: pos, Code: code, Operation: operation, Message: message, Details: details}}
}

// ArrayNew is checked (array.new): rank 1..32, nonnegative extents, the
// product within the element limit.
func ArrayNew[T any](pos Pos, dims *List[Int], fill T) Result[*Array[T]] {
	shape, count, failure := arrayShape[T](pos, dims, "array.new")
	if failure != nil {
		return Result[*Array[T]]{Err: failure}
	}
	items := make([]T, count)
	for i := range items {
		items[i] = fill
	}
	return Ok(&Array[T]{Shape: shape, Items: items})
}

func arrayShape[T any](pos Pos, dims *List[Int], operation string) ([]int64, int, *Error) {
	if len(dims.Items) < 1 || len(dims.Items) > 32 {
		return nil, 0, &Error{Pos: pos, Code: "array-rank", Operation: operation, Message: "array rank must be between 1 and 32", Details: map[string]string{"rank": strconv.Itoa(len(dims.Items)), "min_rank": "1", "max_rank": "32"}}
	}
	shape := make([]int64, len(dims.Items))
	zero := false
	for i, v := range dims.Items {
		if v.Negative() {
			return nil, 0, &Error{Pos: pos, Code: "array-shape", Operation: operation, Message: "array extents cannot be negative", Details: map[string]string{"axis": strconv.Itoa(i), "extent": Str(v)}}
		}
		if !v.Fits64() {
			return nil, 0, &Error{Pos: pos, Code: "collection-limit", Operation: operation, Message: "array exceeds element limit", Details: map[string]string{"limit": strconv.Itoa(MaxElements)}}
		}
		shape[i] = v.AsInt64()
		zero = zero || v.IsZero()
	}
	if zero {
		return shape, 0, nil
	}
	count := int64(1)
	for _, n := range shape {
		if n > MaxElements/count {
			return nil, 0, &Error{Pos: pos, Code: "collection-limit", Operation: operation, Message: "array exceeds element limit", Details: map[string]string{"limit": strconv.Itoa(MaxElements)}}
		}
		count *= n
	}
	return shape, int(count), nil
}

// ArraySet is the checked indexed write; it refuses under traversal.
func ArraySet[T any](pos Pos, a *Array[T], indices []Int, item T) Result[Unit] {
	const operation = "array.set"
	if a.Active > 0 {
		return collectionFailure[Unit](pos, "collection-iterating", operation, "collection is being iterated", nil)
	}
	if len(indices) != len(a.Shape) {
		return collectionFailure[Unit](pos, "array-rank", operation, "array index has the wrong rank", map[string]string{"rank": strconv.Itoa(len(indices)), "expected_rank": strconv.Itoa(len(a.Shape))})
	}
	offset := int64(0)
	for i, index := range indices {
		idx, ok := resolveIndex(index, a.Shape[i])
		if !ok {
			return collectionFailure[Unit](pos, "array-range", operation, "array coordinate is out of range", map[string]string{"axis": strconv.Itoa(i), "index": Str(index), "extent": strconv.FormatInt(a.Shape[i], 10)})
		}
		offset = offset*a.Shape[i] + idx
	}
	a.Items[offset] = item
	return Ok(Unit{})
}

// ArrayResize keeps in-bounds elements at their old coordinates.
func ArrayResize[T any](pos Pos, a *Array[T], dims *List[Int], fill T) Result[*Array[T]] {
	if a.Active > 0 {
		return collectionFailure[*Array[T]](pos, "collection-iterating", "array.resize", "collection is being iterated", nil)
	}
	shape, count, failure := arrayShape[T](pos, dims, "array.resize")
	if failure != nil {
		return Result[*Array[T]]{Err: failure}
	}
	if len(shape) != len(a.Shape) {
		return collectionFailure[*Array[T]](pos, "array-rank", "array.resize", "array resize cannot change rank", map[string]string{"rank": strconv.Itoa(len(shape)), "expected_rank": strconv.Itoa(len(a.Shape))})
	}
	items := make([]T, count)
	for i := range items {
		items[i] = fill
	}
	for old, v := range a.Items {
		index := int64(old)
		offset := int64(0)
		stride := int64(1)
		fits := true
		for axis := len(shape) - 1; axis >= 0; axis-- {
			coord := index % a.Shape[axis]
			index /= a.Shape[axis]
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
	a.Shape, a.Items = shape, items
	return Ok(a)
}

// ArrayGet reads one element (the emitter arranges the Result's value;
// writes and reads share ArrayIndex's checks).
func ArrayGet[T any](pos Pos, a *Array[T], indices []Int) Result[T] {
	operation := "array.index"
	if len(indices) != len(a.Shape) {
		return collectionFailure[T](pos, "array-rank", operation, "array index has the wrong rank", map[string]string{"rank": strconv.Itoa(len(indices)), "expected_rank": strconv.Itoa(len(a.Shape))})
	}
	offset := int64(0)
	for i, index := range indices {
		idx, ok := resolveIndex(index, a.Shape[i])
		if !ok {
			return collectionFailure[T](pos, "array-range", operation, "array coordinate is out of range", map[string]string{"axis": strconv.Itoa(i), "index": Str(index), "extent": strconv.FormatInt(a.Shape[i], 10)})
		}
		offset = offset*a.Shape[i] + idx
	}
	return Ok(a.Items[offset])
}

// ArrayGet1Hard is the plain 1-D array read: inlineable with rank, negative
// index, and bounds checks, avoiding the []Int slice and Result wrapper.
func ArrayGet1Hard[T any](pos Pos, a *Array[T], i Int) T {
	if len(a.Shape) != 1 {
		panic(&Error{Pos: pos, Code: "array-rank", Operation: "array.index", Message: "array index has the wrong rank"})
	}
	n := a.Shape[0]
	if i.Hi == int64(i.Lo)>>63 {
		idx := int64(i.Lo)
		if idx < 0 {
			idx += n
		}
		if uint64(idx) < uint64(n) {
			return a.Items[idx]
		}
	}
	panic(&Error{Pos: pos, Code: "array-range", Operation: "array.index", Message: "array coordinate is out of range"})
}

// ArraySet1Hard is the plain 1-D array write: fast path for non-negative
// in-bounds access, delegating negative indices and errors to arraySet1Slow.
func ArraySet1Hard[T any](pos Pos, a *Array[T], i Int, item T) {
	if a.Active == 0 && len(a.Shape) == 1 && i.Hi == 0 && i.Lo < uint64(a.Shape[0]) {
		a.Items[i.Lo] = item
		return
	}
	arraySet1Slow(pos, a, i, item)
}

//go:noinline
func arraySet1Slow[T any](pos Pos, a *Array[T], i Int, item T) {
	res := ArraySet(pos, a, []Int{i}, item)
	if res.Err != nil {
		panic(res.Err)
	}
}

// ArrayGet2Hard is the plain 2-D array read: fast path for non-negative
// in-bounds coordinates without allocating []Int or Result, delegating
// negative indices and errors to arrayGet2Slow.
func ArrayGet2Hard[T any](pos Pos, a *Array[T], r, c Int) T {
	if len(a.Shape) == 2 && r.Hi|c.Hi == 0 {
		s0, s1 := uint64(a.Shape[0]), uint64(a.Shape[1])
		if r.Lo < s0 && c.Lo < s1 {
			return a.Items[r.Lo*s1+c.Lo]
		}
	}
	return arrayGet2Slow(pos, a, r, c)
}

//go:noinline
func arrayGet2Slow[T any](pos Pos, a *Array[T], r, c Int) T {
	res := ArrayGet(pos, a, []Int{r, c})
	if res.Err != nil {
		panic(res.Err)
	}
	return res.Value
}

// ArraySet2Hard is the plain 2-D array write: fast path for non-negative
// in-bounds coordinates with traversal guard, delegating negative indices
// and errors to arraySet2Slow.
func ArraySet2Hard[T any](pos Pos, a *Array[T], r, c Int, item T) {
	if a.Active == 0 && len(a.Shape) == 2 && r.Hi|c.Hi == 0 {
		s0, s1 := uint64(a.Shape[0]), uint64(a.Shape[1])
		if r.Lo < s0 && c.Lo < s1 {
			a.Items[r.Lo*s1+c.Lo] = item
			return
		}
	}
	arraySet2Slow(pos, a, r, c, item)
}

//go:noinline
func arraySet2Slow[T any](pos Pos, a *Array[T], r, c Int, item T) {
	res := ArraySet(pos, a, []Int{r, c}, item)
	if res.Err != nil {
		panic(res.Err)
	}
}

// ArraySelect keeps whole rank-2 rows passing the predicate; each row is
// a fresh list sharing the elements, the rectangle preserved.
func ArraySelect[T any](pos Pos, a *Array[T], f func(*List[T]) bool) *Array[T] {
	if len(a.Shape) != 2 {
		Fail(pos, "array-rank", "array.select requires a rank-2 array, found rank %d", len(a.Shape))
	}
	a.Active++
	defer func() { a.Active-- }()
	width := a.Shape[1]
	kept := make([]T, 0, len(a.Items))
	rows := 0
	for row := int64(0); row < a.Shape[0]; row++ {
		rowSlice := a.Items[row*width : (row+1)*width]
		items := append([]T(nil), rowSlice...)
		if f(&List[T]{Items: items}) {
			kept = append(kept, rowSlice...)
			rows++
		}
	}
	return &Array[T]{Shape: []int64{int64(rows), width}, Items: kept}
}

func ArrayLength[T any](a *Array[T]) Int { return I64(int64(len(a.Items))) }
func ArrayRank[T any](a *Array[T]) Int   { return I64(int64(len(a.Shape))) }

func ArrayShape[T any](a *Array[T]) *List[Int] {
	items := make([]Int, len(a.Shape))
	for i, n := range a.Shape {
		items[i] = I64(n)
	}
	return &List[Int]{Items: items}
}

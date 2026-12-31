package zhexrt

import "testing"

func TestCollectAppendLimitPanics(t *testing.T) {
	full := &List[Int]{Items: make([]Int, MaxElements)}
	defer func() {
		r := recover()
		e, ok := r.(*Error)
		if !ok || e.Code != "collection-limit" || e.Message != "collect exceeds element limit" {
			t.Fatalf("want collect collection-limit panic, got %v", r)
		}
	}()
	CollectAppend(At("test.zhex", 1, 1), full, I64(1))
}

func TestCollectAppendAllPrechecksBeforeAppend(t *testing.T) {
	dst := &List[Int]{Items: make([]Int, MaxElements-1)}
	src := &List[Int]{Items: []Int{I64(1), I64(2)}}
	defer func() {
		r := recover()
		e, ok := r.(*Error)
		if !ok || e.Code != "collection-limit" || len(dst.Items) != MaxElements-1 {
			t.Fatalf("want prechecked limit with unchanged builder, got %v (len %d)", r, len(dst.Items))
		}
	}()
	CollectAppendAll(At("test.zhex", 1, 1), dst, src)
}

func TestArraySelectIgnoresPredicateRowMutation(t *testing.T) {
	a := &Array[Int]{
		Shape: []int64{2, 2},
		Items: []Int{I64(1), I64(2), I64(3), I64(4)},
	}
	got := ArraySelect(At("test.zhex", 1, 1), a, func(row *List[Int]) bool {
		row.Items[0] = I64(999)
		return true
	})
	want := []Int{I64(1), I64(2), I64(3), I64(4)}
	if len(got.Items) != len(want) {
		t.Fatalf("len = %d, want %d", len(got.Items), len(want))
	}
	for i := range want {
		if got.Items[i] != want[i] {
			t.Fatalf("item[%d] = %s, want %s (predicate mutation leaked into output)", i, Str(got.Items[i]), Str(want[i]))
		}
	}
}

func TestListInsertAndAppendAll(t *testing.T) {
	l := &List[Int]{Items: []Int{I64(1), I64(3)}}
	if res := ListInsert(Pos{}, l, I64(1), I64(2)); res.Err != nil {
		t.Fatal(res.Err)
	}
	if res := ListInsert(Pos{}, l, I64(0), I64(0)); res.Err != nil {
		t.Fatal(res.Err)
	}
	if res := ListInsert(Pos{}, l, I64(4), I64(4)); res.Err != nil {
		t.Fatal(res.Err)
	}
	for i, want := range []int64{0, 1, 2, 3, 4} {
		if l.Items[i] != I64(want) {
			t.Fatalf("after insert l[%d] = %s, want %d", i, Str(l.Items[i]), want)
		}
	}
	// Self-alias and distinct append-all both work cleanly.
	other := &List[Int]{Items: []Int{I64(5), I64(6)}}
	if res := ListAppendAll(Pos{}, l, other); res.Err != nil {
		t.Fatal(res.Err)
	}
	if res := ListAppendAll(Pos{}, other, other); res.Err != nil {
		t.Fatal(res.Err)
	}
	if len(l.Items) != 7 || len(other.Items) != 4 || other.Items[2] != I64(5) || other.Items[3] != I64(6) {
		t.Fatalf("append-all mismatch: l=%v other=%v", l.Items, other.Items)
	}
}

func TestSortListsStable(t *testing.T) {
	// ListSortInts: ascending, original untouched.
	ints := &List[Int]{Items: []Int{I64(3), I64(-1), I64(2), I64(0), Min, Max}}
	sortedInts := ListSortInts(ints)
	wantInts := []Int{Min, I64(-1), I64(0), I64(2), I64(3), Max}
	for i, w := range wantInts {
		if sortedInts.Items[i] != w {
			t.Fatalf("ListSortInts[%d] = %s, want %s", i, Str(sortedInts.Items[i]), Str(w))
		}
	}
	if ints.Items[0] != I64(3) {
		t.Fatal("ListSortInts mutated source")
	}

	// ListSortStrings: ascending, original untouched.
	strs := &List[string]{Items: []string{"cherry", "apple", "banana", "apple"}}
	sortedStrs := ListSortStrings(strs)
	wantStrs := []string{"apple", "apple", "banana", "cherry"}
	for i, w := range wantStrs {
		if sortedStrs.Items[i] != w {
			t.Fatalf("ListSortStrings[%d] = %q, want %q", i, sortedStrs.Items[i], w)
		}
	}

	// ListSortByInt, ListSortByString, ListSortWith: stability on equal keys.
	type item struct {
		key  int64
		tag  string
		name string
	}
	src := &List[item]{Items: []item{
		{2, "b", "first-2"},
		{1, "a", "first-1"},
		{2, "b", "second-2"},
		{1, "a", "second-1"},
	}}
	byInt := ListSortByInt(src, func(x item) Int { return I64(x.key) })
	wantNames := []string{"first-1", "second-1", "first-2", "second-2"}
	for i, w := range wantNames {
		if byInt.Items[i].name != w {
			t.Fatalf("ListSortByInt[%d] = %q, want %q", i, byInt.Items[i].name, w)
		}
	}
	byStr := ListSortByString(src, func(x item) string { return x.tag })
	for i, w := range wantNames {
		if byStr.Items[i].name != w {
			t.Fatalf("ListSortByString[%d] = %q, want %q", i, byStr.Items[i].name, w)
		}
	}
	byCmp := ListSortWith(src, func(a, b item) Int { return I64(a.key - b.key) })
	for i, w := range wantNames {
		if byCmp.Items[i].name != w {
			t.Fatalf("ListSortWith[%d] = %q, want %q", i, byCmp.Items[i].name, w)
		}
	}
}

var (
	benchSortIntSink *List[Int]
	benchSortStrSink *List[string]
)

func BenchmarkSortInts(b *testing.B) {
	items := make([]Int, 256)
	for i := range items {
		items[i] = I64(int64((i * 73) % 256))
	}
	l := &List[Int]{Items: items}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		benchSortIntSink = ListSortInts(l)
	}
}

func BenchmarkSortStrings(b *testing.B) {
	items := make([]string, 256)
	for i := range items {
		items[i] = string([]byte{'a' + byte((i*17)%26), 'a' + byte((i*31)%26)})
	}
	l := &List[string]{Items: items}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		benchSortStrSink = ListSortStrings(l)
	}
}

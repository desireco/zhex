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

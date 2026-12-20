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

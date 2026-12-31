package zhexrt

import (
	"strconv"
	"testing"
	"time"
)

func TestMapRemoveCompactsInOrder(t *testing.T) {
	m := NewMap[string, int]()
	MapPut(m, "a", 1)
	MapPut(m, "b", 2)
	MapPut(m, "c", 3)
	MapRemove(Pos{}, "map.remove", m, "b")
	if got := MapLength(m); got != I64(2) {
		t.Fatalf("length = %v, want 2", got)
	}
	MapPut(m, "b", 4)
	rows := m.Rows()
	if len(rows) != 3 || rows[0].Key != "a" || rows[1].Key != "c" || rows[2].Key != "b" {
		t.Fatalf("rows = %#v", rows)
	}

	source := NewMap[string, int]()
	MapPut(source, "d", 5)
	MapRemove(Pos{}, "map.remove", source, "d")
	MapPut(source, "e", 6)
	MapMerge(Pos{}, m, source)
	rows = m.Rows()
	if rows[len(rows)-1].Key != "e" {
		t.Fatalf("merged rows = %#v", rows)
	}
}

func TestSetRemoveCompactsZeroAndReAddedValues(t *testing.T) {
	s := NewSet[string]()
	SetAdd(Pos{}, "set.add", s, "")
	SetAdd(Pos{}, "set.add", s, "a")
	SetAdd(Pos{}, "set.add", s, "b")
	SetRemove(Pos{}, "set.remove", s, "")
	SetRemove(Pos{}, "set.remove", s, "a")
	SetAdd(Pos{}, "set.add", s, "")
	rows := s.Rows()
	if len(rows) != 2 || rows[0] != "b" || rows[1] != "" {
		t.Fatalf("rows = %#v, want [b \"\"]", rows)
	}
	if !SetContains(s, "") || SetContains(s, "a") || !SetContains(s, "b") {
		t.Fatalf("unexpected membership after compaction")
	}
}

func TestListRemoveAtZerosVacatedTail(t *testing.T) {
	a, b, c := new(int), new(int), new(int)
	l := &List[*int]{Items: []*int{a, b, c}}
	backing := l.Items
	if res := ListRemoveAt(Pos{}, l, I64(1)); res.Err != nil {
		t.Fatalf("ListRemoveAt: %v", res.Err)
	}
	if len(l.Items) != 2 || l.Items[0] != a || l.Items[1] != c {
		t.Fatalf("items = %v", l.Items)
	}
	if backing[2] != nil {
		t.Fatalf("vacated tail slot retained pointer %p", backing[2])
	}
}

func TestListUniqueLinearScalingAndOrder(t *testing.T) {
	const n = 50000
	ints := make([]Int, 0, n+3)
	strs := make([]string, 0, n+3)
	for i := 0; i < n; i++ {
		ints = append(ints, I64(int64(i)))
		strs = append(strs, strconv.Itoa(i))
	}
	// Duplicates at the end must not disturb first-occurrence order.
	ints = append(ints, I64(0), I64(n/2), I64(n-1))
	strs = append(strs, "0", strconv.Itoa(n/2), strconv.Itoa(n-1))

	start := time.Now()
	uInts := ListUniqueInts(&List[Int]{Items: ints})
	uStrs := ListUniqueStrings(&List[string]{Items: strs})
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("ListUnique on %d elements took %v (expected linear time)", n, elapsed)
	}
	if len(uInts.Items) != n || uInts.Items[0] != I64(0) || uInts.Items[n-1] != I64(n-1) {
		t.Fatalf("uInts len=%d", len(uInts.Items))
	}
	if len(uStrs.Items) != n || uStrs.Items[0] != "0" || uStrs.Items[n-1] != strconv.Itoa(n-1) {
		t.Fatalf("uStrs len=%d", len(uStrs.Items))
	}
}

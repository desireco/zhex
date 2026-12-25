package zhexrt

import "testing"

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

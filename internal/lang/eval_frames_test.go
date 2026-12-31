package lang

import (
	"bytes"
	"strings"
	"testing"
	"unsafe"
)

func TestCompactValueSize(t *testing.T) {
	size := unsafe.Sizeof(value{})
	if size > 64 {
		t.Fatalf("unsafe.Sizeof(value{}) = %d bytes, want <= 64", size)
	}
	// Verify unboxed primitives produce zero allocations when constructed.
	if allocs := testing.AllocsPerRun(100, func() {
		_ = value{number: i128{Lo: 123}}
		_ = value{boolean: true}
		_ = value{text: "hello"}
		_ = value{}
		_ = bytesVal(nil)
	}); allocs != 0 {
		t.Fatalf("primitive value construction allocated %v times/op, want 0", allocs)
	}
	// Verify zero value accessors return nil/zero cleanly.
	var zero value
	if zero.asBytes() != nil || zero.asResult() != nil || zero.asFault() != nil ||
		zero.asBuffer() != nil || zero.asFile() != nil || zero.asLock() != nil ||
		zero.asMemLock() != nil || zero.asNet() != nil || zero.asProc() != nil ||
		zero.asRecord() != nil || zero.asList() != nil || zero.asArray() != nil ||
		zero.asChoice() != nil || zero.asMap() != nil || zero.asSet() != nil ||
		zero.asFunction() != nil || !zero.asMoment().IsZero() || zero.asZone() != nil {
		t.Fatal("zero value accessors returned non-zero")
	}
}

func TestSlotIndexedFrames(t *testing.T) {
	t.Run("dense slots for word and top-level bindings", func(t *testing.T) {
		source := `type Pair = record
    a: Int
    b: Int

type Box = choice
    Full(v: Int)
    Empty

word compute(x: Int, y: Int) -> Int
    var total = x + y
    let (a, b) = (a: 1, b: 2)
    total += a + b
    for i in range(0, 3)
        let doubled = i * 2
        total += doubled
    let m = match Box.Full(10)
        case Box.Full(v)
            v
        case Box.Empty
            0
    if Box.Full(5) is Box.Full(iv)
        total += iv
    let caught = text.to-int("bad") catch problem
        let _ = error.code(problem)
        7
    let xs = [n + 1 for n in range(0, 2)]
    total + m + caught + list.length(xs)

let top = compute(3, 4)
print(top)
`
		p, err := Compile("slots.zhex", source)
		if err != nil {
			t.Fatal(err)
		}
		if p.slotCount != 1 {
			t.Fatalf("Program.slotCount = %d, want 1", p.slotCount)
		}
		var compute *word
		for _, w := range p.words {
			if w.name == "compute" {
				compute = w
				break
			}
		}
		if compute == nil {
			t.Fatal("compute word not found")
		}
		if compute.slotCount < 12 {
			t.Fatalf("compute.slotCount = %d, want >= 12", compute.slotCount)
		}
		for i, param := range compute.params {
			if param.binding.slot != i {
				t.Fatalf("param %d (%s) slot = %d, want %d", i, param.name, param.binding.slot, i)
			}
		}
		var out bytes.Buffer
		if err := p.Run(strings.NewReader(""), &out); err != nil {
			t.Fatal(err)
		}
		if want := "40\n"; out.String() != want {
			t.Fatalf("got %q, want %q", out.String(), want)
		}
	})

	t.Run("mutual recursion and depth limit", func(t *testing.T) {
		source := `word is-even(n: Int) -> Bool
    if n == 0
        return true
    is-odd(n - 1)

word is-odd(n: Int) -> Bool
    if n == 0
        return false
    is-even(n - 1)

print(is-even(100))
print(is-odd(99))
print(is-even(255))
`
		var out bytes.Buffer
		if err := Run("mutual.zhex", source, strings.NewReader(""), &out); err != nil {
			t.Fatal(err)
		}
		if want := "true\ntrue\nfalse\n"; out.String() != want {
			t.Fatalf("got %q, want %q", out.String(), want)
		}

		// Frame 257 must fail with depth-limit.
		tooDeep := `word dive(n: Int) -> Int
    if n == 0
        return 0
    dive(n - 1)

print(dive(256))
`
		err := Run("deep.zhex", tooDeep, strings.NewReader(""), &out)
		if err == nil {
			t.Fatal("expected depth-limit error, got nil")
		}
		if d, ok := err.(*diagnostic); !ok || d.code != CodeDepthLimit {
			t.Fatalf("got %v, want depth-limit", err)
		}
	})

	t.Run("defer captures snapshot and inner bindings", func(t *testing.T) {
		source := `word fail-it() -> Unit
    fail("boom", "failed")

word run-defer() -> Int
    var x = 10
    defer fail-it() catch problem
        let tag = error.code(problem)
        let extra = x + 5
        print(tag + ":" + extra)
    x = 99
    x

print(run-defer())
`
		var out bytes.Buffer
		if err := Run("defer.zhex", source, strings.NewReader(""), &out); err != nil {
			t.Fatal(err)
		}
		if want := "boom:15\n99\n"; out.String() != want {
			t.Fatalf("got %q, want %q", out.String(), want)
		}
	})

	t.Run("word default expression with local bindings", func(t *testing.T) {
		source := `word total(xs: List<Int> = [n * 2 for n in range(1, 4)]) -> Int
    var s = 0
    for v in xs
        s += v
    s

print(total())
print(total([10, 20]))
`
		var out bytes.Buffer
		if err := Run("default.zhex", source, strings.NewReader(""), &out); err != nil {
			t.Fatal(err)
		}
		if want := "12\n30\n"; out.String() != want {
			t.Fatalf("got %q, want %q", out.String(), want)
		}
	})

	t.Run("popFrame clears popped slots", func(t *testing.T) {
		var r runtime
		base := r.pushFrame(4)
		r.frameStack[base] = value{text: "hello"}
		r.frameStack[base+1] = value{number: i128{Lo: 42}}
		r.popFrame(base)
		if len(r.frameStack) != 0 {
			t.Fatalf("len(frameStack) = %d, want 0", len(r.frameStack))
		}
		backing := r.frameStack[:4]
		for i, v := range backing {
			if v.text != "" || !v.number.IsZero() {
				t.Fatalf("slot %d not cleared after popFrame: %+v", i, v)
			}
		}
	})

	t.Run("REPL mixes top-level bindings with slot-indexed words", func(t *testing.T) {
		var out bytes.Buffer
		s := NewSession(strings.NewReader(""), &out, nil, nil)
		defer s.Close()
		if _, err := s.Enter("let base = 10\n"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Enter("word add-twice(a: Int, b: Int) -> Int\n    let sum = a + b\n    sum * 2\n"); err != nil {
			t.Fatal(err)
		}
		echo, err := s.Enter("add-twice(base, 5)\n")
		if err != nil {
			t.Fatal(err)
		}
		if echo != "30" {
			t.Fatalf("got %q, want 30", echo)
		}
		exported, err := s.Export()
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(exported, "let base: Int = 10") {
			t.Fatalf("export missing base: %s", exported)
		}
	})
}

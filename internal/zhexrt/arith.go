package zhexrt

import "math/bits"

// The panicking arithmetic the generated code emits: every operation the
// interpreter treats as a hard runtime diagnostic (integer overflow,
// division by zero) panics with a positioned *Error, which Run renders —
// never a raw Go panic escaping. Operation names mirror the interpreter's
// (the operator symbol).

func Add(pos Pos, a, b Int) Int {
	lo, carry := bits.Add64(a.Lo, b.Lo, 0)
	hi := int64(uint64(a.Hi) + uint64(b.Hi) + carry)
	if ((a.Hi ^ hi) & (b.Hi ^ hi)) < 0 {
		panic(&Error{Pos: pos, Code: "integer-overflow", Operation: "+", Message: "integer overflow"})
	}
	return Int{Lo: lo, Hi: hi}
}

func Sub(pos Pos, a, b Int) Int {
	lo, borrow := bits.Sub64(a.Lo, b.Lo, 0)
	hi := int64(uint64(a.Hi) - uint64(b.Hi) - borrow)
	if ((a.Hi ^ b.Hi) & (a.Hi ^ hi)) < 0 {
		panic(&Error{Pos: pos, Code: "integer-overflow", Operation: "-", Message: "integer overflow"})
	}
	return Int{Lo: lo, Hi: hi}
}

func Mul(pos Pos, a, b Int) Int {
	if a.Hi == int64(a.Lo)>>63 && b.Hi == int64(b.Lo)>>63 {
		hi, lo := bits.Mul64(a.Lo, b.Lo)
		hi -= uint64(a.Hi) & b.Lo
		hi -= uint64(b.Hi) & a.Lo
		return Int{Lo: lo, Hi: int64(hi)}
	}
	return mulSlow(pos, a, b)
}

//go:noinline
func mulSlow(pos Pos, a, b Int) Int {
	product, overflow := MulOvf(a, b)
	if overflow {
		FailOp(pos, "integer-overflow", "*", "integer overflow")
	}
	return product
}

func Neg(pos Pos, a Int) Int {
	if a == Min {
		panic(&Error{Pos: pos, Code: "integer-overflow", Operation: "-", Message: "integer overflow"})
	}
	return twos(a)
}

func Div(pos Pos, a, b Int) Int {
	if a.Hi|b.Hi == 0 && b.Lo != 0 {
		return Int{Lo: a.Lo / b.Lo}
	}
	return divSlow(pos, a, b)
}

//go:noinline
func divSlow(pos Pos, a, b Int) Int {
	if b.IsZero() {
		FailOp(pos, "division-zero", "/", "division or remainder by zero")
	}
	if a == Min && b == I64(-1) {
		FailOp(pos, "integer-overflow", "/", "integer overflow")
	}
	q, _ := DivMod(a, b)
	return q
}

func Rem(pos Pos, a, b Int) Int {
	if a.Hi|b.Hi == 0 && b.Lo != 0 {
		return Int{Lo: a.Lo % b.Lo}
	}
	return remSlow(pos, a, b)
}

//go:noinline
func remSlow(pos Pos, a, b Int) Int {
	if b.IsZero() {
		FailOp(pos, "division-zero", "%", "division or remainder by zero")
	}
	if a == Min && b == I64(-1) {
		return I64(0)
	}
	_, r := DivMod(a, b)
	return r
}

// ModFloor is int.mod-floor: the floored modulo whose nonzero result has the
// modulus's sign. A zero modulus fails division-zero with the word's own
// message; |remainder| < |modulus| keeps the sign adjustment in range.
func ModFloor(pos Pos, a, b Int) Int {
	if b.IsZero() {
		FailOp(pos, "division-zero", "int.mod-floor", "int.mod-floor modulus is zero")
	}
	_, r := DivMod(a, b)
	if !r.IsZero() && r.Negative() != b.Negative() {
		r, _ = AddOvf(r, b)
	}
	return r
}

// ShiftLeft is int.shift-left (#231): the mathematical a·2^n, failing the
// existing integer-overflow code exactly like * does when that value leaves
// the signed range. Zero shifted by any count stays zero and never fails;
// a negative count is the int-shift-count runtime fault in every build.
// 64-bit builds (wasm, the browser engine) fence counts of 64 or more with
// int-shift-width before this body runs.
func ShiftLeft(pos Pos, a, n Int) Int {
	if n.Negative() {
		FailOp(pos, "int-shift-count", "int.shift-left", "shift count is negative")
	}
	if a.IsZero() {
		return Int{}
	}
	k, inWidth := shiftCount(n)
	if !inWidth {
		FailOp(pos, "integer-overflow", "int.shift-left", "integer overflow")
	}
	r := shl(a, k)
	// Exact when the truncating shift reverses under the arithmetic one;
	// any bit lost to the width or the sign edge makes it differ.
	if shr(r, k) != a {
		FailOp(pos, "integer-overflow", "int.shift-left", "integer overflow")
	}
	return r
}

// ShiftRight is int.shift-right (#231): the arithmetic, sign-keeping shift —
// mathematically floor(a/2^n) — which never overflows. Counts past the
// width clamp to the mathematical result: 0, or −1 for negative values.
// A negative count is the int-shift-count runtime fault in every build.
func ShiftRight(pos Pos, a, n Int) Int {
	if n.Negative() {
		FailOp(pos, "int-shift-count", "int.shift-right", "shift count is negative")
	}
	k, inWidth := shiftCount(n)
	if !inWidth {
		if a.Negative() {
			return Int{Lo: ^uint64(0), Hi: -1}
		}
		return Int{}
	}
	return shr(a, k)
}

// RangeStep fails range-step on a zero range step; a non-zero step passes.
// The native emitter calls it once before a range loop's first pass.
func RangeStep(pos Pos, step Int) {
	if step.IsZero() {
		FailOp(pos, "range-step", "range", "range step must not be 0")
	}
}

// RangeNext advances a range counter by step. Stepping past the edge of Int
// ends the loop there: it answers end, which the loop condition rejects, so
// no overflow fault fires.
func RangeNext(n, step, end Int) Int {
	next, overflow := AddOvf(n, step)
	if overflow {
		return end
	}
	return next
}

// Word-call depth: the interpreter's 256-frame limit (#96) applies to
// every user-word call, so every generated word enters and leaves. The
// limit failure is a hard diagnostic (never catchable), hence a panic.
const MaxDepth = 256

var depth int

// CheckWordDepth enforces the 256-frame call-depth limit for proven leaf
// words without mutating depth or installing a defer LeaveWord frame.
func CheckWordDepth(pos Pos, name string) {
	if depth >= MaxDepth {
		panic(&Error{Pos: pos, Code: "depth-limit", Operation: name, Message: "word call depth limit of 256 exceeded"})
	}
}

func EnterWord(pos Pos, name string) {
	CheckWordDepth(pos, name)
	depth++
}

func LeaveWord() { depth-- }

// Depth and SetDepth let defer frames restore the active word-call depth when
// a hard panic unwinds past non-defer frames that omit defer LeaveWord.
func Depth() int     { return depth }
func SetDepth(d int) { depth = d }

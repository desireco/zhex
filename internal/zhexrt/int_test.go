package zhexrt

import (
	"math"
	"math/big"
	"math/rand"
	"sync"
	"testing"
)

// TestMulOvfPinsTheSchoolbookEdges pins multiply's overflow verdicts on the
// limb edges, including the mid-accumulation whose carries (c1 and c2 both
// 1) used to reach bits.Add64 as one carry-in of 2 — past its 0-or-1
// contract. The split keeps the same verdicts: (2^65-1)^2 must overflow.
func TestMulOvfPinsTheSchoolbookEdges(t *testing.T) {
	wide := Int{Lo: math.MaxUint64, Hi: 1} // 2^65 - 1, both mid carries set
	half := Int{Lo: 1 << 63}               // 2^63
	for _, tc := range []struct {
		name      string
		a, b, got Int
		overflow  bool
	}{
		{"small", I64(3), I64(4), I64(12), false},
		{"negative", I64(-3), I64(4), I64(-12), false},
		{"max by one", Max, I64(1), Max, false},
		{"min by one", Min, I64(1), Min, false},
		{"square of 2^63 fits", half, half, Int{Lo: 0, Hi: 1 << 62}, false}, // 2^126
		{"square of 2^65-1 overflows", wide, wide, Int{}, true},
		{"square of max overflows", Max, Max, Int{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, overflow := MulOvf(tc.a, tc.b)
			if got != tc.got || overflow != tc.overflow {
				t.Fatalf("MulOvf(%s, %s) = (%s, %v), want (%s, %v)", Str(tc.a), Str(tc.b), Str(got), overflow, Str(tc.got), tc.overflow)
			}
		})
	}
}

// bigDivMod is the test-local math/big oracle: independent of the runtime's
// own conversion helpers, so a fast-path bug cannot hide behind shared code.
func bigDivMod(a, b Int) (Int, Int) {
	toBig := func(v Int) *big.Int {
		n := new(big.Int).SetUint64(v.Lo)
		hi := new(big.Int).SetUint64(uint64(v.Hi))
		n.Or(n, hi.Lsh(hi, 64))
		if v.Negative() {
			n.Sub(n, new(big.Int).Lsh(big.NewInt(1), 128))
		}
		return n
	}
	fromBig := func(n *big.Int) Int {
		mask := new(big.Int).SetUint64(math.MaxUint64)
		lo := new(big.Int).And(n, mask)
		hi := new(big.Int).And(new(big.Int).Rsh(n, 64), mask)
		return Int{Lo: lo.Uint64(), Hi: int64(hi.Uint64())}
	}
	q, r := new(big.Int), new(big.Int)
	q.QuoRem(toBig(a), toBig(b), r)
	return fromBig(q), fromBig(r)
}

func checkDivMod(t *testing.T, a, b Int) {
	t.Helper()
	gotQ, gotR := DivMod(a, b)
	wantQ, wantR := bigDivMod(a, b)
	if gotQ != wantQ || gotR != wantR {
		t.Fatalf("DivMod(%s, %s) = (%s, %s), want (%s, %s)", Str(a), Str(b), Str(gotQ), Str(gotR), Str(wantQ), Str(wantR))
	}
}

func TestDivModMatchesMathBigOverEdges(t *testing.T) {
	edges := []Int{
		{},
		I64(1),
		I64(-1),
		I64(2),
		I64(-2),
		I64(math.MaxInt64),
		I64(math.MinInt64),
		Int{Lo: math.MaxUint64, Hi: 0}, // 2^64 - 1
		Int{Lo: 0, Hi: 1},              // 2^64
		Int{Lo: math.MaxUint64, Hi: math.MaxInt64}, // Max
		Int{Lo: 0, Hi: math.MinInt64},              // Min
		Int{Lo: 1, Hi: math.MinInt64},              // Min + 1
		Int{Lo: math.MaxUint64, Hi: math.MinInt64}, // Min - 1 wrapped, arbitrary wide negative
		Int{Lo: 0, Hi: -1},                         // -2^64
		Int{Lo: math.MaxUint64, Hi: -1},            // -1 (same value as I64(-1), different spelling edge)
	}
	for k := uint(0); k < 128; k++ {
		var pos Int
		if k < 64 {
			pos = Int{Lo: uint64(1) << k}
		} else {
			pos = Int{Hi: int64(1) << (k - 64)}
		}
		edges = append(edges, pos, twos(pos))
	}
	for _, a := range edges {
		for _, b := range edges {
			if b.IsZero() {
				continue
			}
			checkDivMod(t, a, b)
		}
	}
}

func TestDivModMatchesMathBigOverRandomPairs(t *testing.T) {
	rng := rand.New(rand.NewSource(289))
	next := func() Int {
		return Int{Lo: rng.Uint64(), Hi: int64(rng.Uint64())}
	}
	for i := 0; i < 3_000_000; i++ {
		a, b := next(), next()
		if b.IsZero() {
			b = I64(1)
		}
		gotQ, gotR := DivMod(a, b)
		wantQ, wantR := bigDivMod(a, b)
		if gotQ != wantQ || gotR != wantR {
			t.Fatalf("pair %d: DivMod(%s, %s) = (%s, %s), want (%s, %s)", i, Str(a), Str(b), Str(gotQ), Str(gotR), Str(wantQ), Str(wantR))
		}
	}
}

var divModSinkQ, divModSinkR Int

func TestDivModSmallDivisorDoesNotAllocate(t *testing.T) {
	a := Int{Lo: math.MaxUint64, Hi: 1} // wide dividend, small divisor
	allocs := testing.AllocsPerRun(100, func() {
		divModSinkQ, divModSinkR = DivMod(a, I64(97))
	})
	if allocs != 0 {
		t.Fatalf("DivMod with a 64-bit divisor allocates %.1f times, want 0", allocs)
	}
}

func BenchmarkDivModSmall(b *testing.B) {
	for i := 0; i < b.N; i++ {
		divModSinkQ, divModSinkR = DivMod(I64(123456789), I64(97))
	}
}

func BenchmarkDivModWideDividend(b *testing.B) {
	a := Int{Lo: math.MaxUint64, Hi: 1}
	for i := 0; i < b.N; i++ {
		divModSinkQ, divModSinkR = DivMod(a, I64(97))
	}
}

func testToBigOracle(v Int) *big.Int {
	n := new(big.Int).SetUint64(v.Lo)
	hi := new(big.Int).SetUint64(uint64(v.Hi))
	n.Or(n, hi.Lsh(hi, 64))
	if v.Negative() {
		n.Sub(n, new(big.Int).Lsh(big.NewInt(1), 128))
	}
	return n
}

func testFromBigOracle(n *big.Int) (Int, bool) {
	min128 := new(big.Int).Neg(new(big.Int).Lsh(big.NewInt(1), 127))
	max128 := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 127), big.NewInt(1))
	if n.Cmp(min128) < 0 || n.Cmp(max128) > 0 {
		return Int{}, true
	}
	mask := new(big.Int).SetUint64(math.MaxUint64)
	lo := new(big.Int).And(n, mask)
	hi := new(big.Int).And(new(big.Int).Rsh(n, 64), mask)
	return Int{Lo: lo.Uint64(), Hi: int64(hi.Uint64())}, false
}

func TestIntAddSubMulBoundaries(t *testing.T) {
	edges := []Int{
		{},
		I64(1),
		I64(-1),
		I64(2),
		I64(-2),
		I64(math.MaxInt64),
		I64(math.MaxInt64 - 1),
		I64(math.MinInt64),
		I64(math.MinInt64 + 1),
		{Lo: 1 << 63, Hi: 0},         // +2^63
		{Lo: (1 << 63) + 1, Hi: 0},   // 2^63 + 1
		{Lo: math.MaxUint64, Hi: 0},  // 2^64 - 1
		{Lo: 0, Hi: 1},               // 2^64
		{Lo: 0, Hi: -1},              // -2^64
		{Lo: math.MaxUint64, Hi: -2}, // -2^64 - 1
		{Lo: math.MaxUint64 - 1, Hi: math.MaxInt64}, // Max - 1
		Max,
		Min,
		{Lo: 1, Hi: math.MinInt64},  // Min + 1
		{Lo: math.MaxUint64, Hi: 1}, // 2^65 - 1
	}
	for _, k := range []uint{31, 32, 62, 63, 64, 65, 125, 126} {
		var p Int
		if k < 64 {
			p = Int{Lo: uint64(1) << k}
		} else {
			p = Int{Hi: int64(1) << (k - 64)}
		}
		edges = append(edges, p, twos(p))
	}

	for _, a := range edges {
		ba := testToBigOracle(a)
		for _, b := range edges {
			bb := testToBigOracle(b)

			// AddOvf
			gotAdd, ovfAdd := AddOvf(a, b)
			wantAdd, wantAddOvf := testFromBigOracle(new(big.Int).Add(ba, bb))
			if ovfAdd != wantAddOvf || (!ovfAdd && gotAdd != wantAdd) {
				t.Fatalf("AddOvf(%s, %s) = (%s, %v), want (%s, %v)", Str(a), Str(b), Str(gotAdd), ovfAdd, Str(wantAdd), wantAddOvf)
			}

			// SubOvf
			gotSub, ovfSub := SubOvf(a, b)
			wantSub, wantSubOvf := testFromBigOracle(new(big.Int).Sub(ba, bb))
			if ovfSub != wantSubOvf || (!ovfSub && gotSub != wantSub) {
				t.Fatalf("SubOvf(%s, %s) = (%s, %v), want (%s, %v)", Str(a), Str(b), Str(gotSub), ovfSub, Str(wantSub), wantSubOvf)
			}

			// MulOvf
			gotMul, ovfMul := MulOvf(a, b)
			wantMul, wantMulOvf := testFromBigOracle(new(big.Int).Mul(ba, bb))
			if ovfMul != wantMulOvf || (!ovfMul && gotMul != wantMul) {
				t.Fatalf("MulOvf(%s, %s) = (%s, %v), want (%s, %v)", Str(a), Str(b), Str(gotMul), ovfMul, Str(wantMul), wantMulOvf)
			}
		}
	}
}

func TestDivModInt64AndMinInt128Edges(t *testing.T) {
	pos := At("t.zhex", 1, 1)

	// MinInt64 / -1 overflows int64 but fits in signed 128-bit as +2^63.
	q, r := DivMod(I64(math.MinInt64), I64(-1))
	wantQ := Int{Lo: 1 << 63, Hi: 0}
	if q != wantQ || !r.IsZero() {
		t.Fatalf("DivMod(MinInt64, -1) = (%s, %s), want (+2^63, 0)", Str(q), Str(r))
	}
	if got := Div(pos, I64(math.MinInt64), I64(-1)); got != wantQ {
		t.Fatalf("Div(MinInt64, -1) = %s, want +2^63", Str(got))
	}

	// Min / -1 overflows 128-bit on Div, yields 0 on Rem.
	if err := catchFail(t, "Div(Min, -1)", func() { Div(pos, Min, I64(-1)) }); err.Code != "integer-overflow" {
		t.Fatalf("Div(Min, -1) err = %+v, want integer-overflow", err)
	}
	if got := Rem(pos, Min, I64(-1)); !got.IsZero() {
		t.Fatalf("Rem(Min, -1) = %s, want 0", Str(got))
	}

	// Division/remainder by zero fail with division-zero.
	if err := catchFail(t, "Div(1, 0)", func() { Div(pos, I64(1), I64(0)) }); err.Code != "division-zero" {
		t.Fatalf("Div(1, 0) err = %+v, want division-zero", err)
	}
	if err := catchFail(t, "Rem(1, 0)", func() { Rem(pos, I64(1), I64(0)) }); err.Code != "division-zero" {
		t.Fatalf("Rem(1, 0) err = %+v, want division-zero", err)
	}
}

func TestArithFastPathsMatchOracles(t *testing.T) {
	pos := At("arith.zhex", 7, 3)
	edges := []Int{
		{},
		I64(1),
		I64(-1),
		I64(2),
		I64(-2),
		I64(48271),
		I64(math.MaxInt64),
		I64(math.MinInt64),
		{Lo: 1 << 63, Hi: 0},
		{Lo: math.MaxUint64, Hi: 0},
		{Lo: 0, Hi: 1},
		{Lo: 0, Hi: -1},
		Max,
		Min,
	}
	for _, a := range edges {
		for _, b := range edges {
			wantAdd, ovfAdd := AddOvf(a, b)
			if ovfAdd {
				err := catchFail(t, "Add overflow", func() { Add(pos, a, b) })
				if err.Code != "integer-overflow" || err.Operation != "+" || err.Pos != pos {
					t.Fatalf("Add(%s,%s) err = %+v", Str(a), Str(b), err)
				}
			} else if got := Add(pos, a, b); got != wantAdd {
				t.Fatalf("Add(%s,%s) = %s, want %s", Str(a), Str(b), Str(got), Str(wantAdd))
			}

			wantSub, ovfSub := SubOvf(a, b)
			if ovfSub {
				err := catchFail(t, "Sub overflow", func() { Sub(pos, a, b) })
				if err.Code != "integer-overflow" || err.Operation != "-" || err.Pos != pos {
					t.Fatalf("Sub(%s,%s) err = %+v", Str(a), Str(b), err)
				}
			} else if got := Sub(pos, a, b); got != wantSub {
				t.Fatalf("Sub(%s,%s) = %s, want %s", Str(a), Str(b), Str(got), Str(wantSub))
			}

			wantMul, ovfMul := MulOvf(a, b)
			if ovfMul {
				err := catchFail(t, "Mul overflow", func() { Mul(pos, a, b) })
				if err.Code != "integer-overflow" || err.Operation != "*" || err.Pos != pos {
					t.Fatalf("Mul(%s,%s) err = %+v", Str(a), Str(b), err)
				}
			} else if got := Mul(pos, a, b); got != wantMul {
				t.Fatalf("Mul(%s,%s) = %s, want %s", Str(a), Str(b), Str(got), Str(wantMul))
			}

			if b.IsZero() {
				if err := catchFail(t, "Div zero", func() { Div(pos, a, b) }); err.Code != "division-zero" || err.Operation != "/" {
					t.Fatalf("Div(%s,0) err = %+v", Str(a), err)
				}
				if err := catchFail(t, "Rem zero", func() { Rem(pos, a, b) }); err.Code != "division-zero" || err.Operation != "%" {
					t.Fatalf("Rem(%s,0) err = %+v", Str(a), err)
				}
				continue
			}
			if a == Min && b == I64(-1) {
				if err := catchFail(t, "Div Min/-1", func() { Div(pos, a, b) }); err.Code != "integer-overflow" || err.Operation != "/" {
					t.Fatalf("Div(Min,-1) err = %+v", err)
				}
				if got := Rem(pos, a, b); !got.IsZero() {
					t.Fatalf("Rem(Min,-1) = %s, want 0", Str(got))
				}
				continue
			}
			wantQ, wantR := DivMod(a, b)
			if gotQ := Div(pos, a, b); gotQ != wantQ {
				t.Fatalf("Div(%s,%s) = %s, want %s", Str(a), Str(b), Str(gotQ), Str(wantQ))
			}
			if gotR := Rem(pos, a, b); gotR != wantR {
				t.Fatalf("Rem(%s,%s) = %s, want %s", Str(a), Str(b), Str(gotR), Str(wantR))
			}
		}
	}
}

func TestIntBigConversionsAndParseBoundaries(t *testing.T) {
	vals := []Int{
		{},
		I64(1),
		I64(-1),
		I64(math.MaxInt64),
		I64(math.MinInt64),
		{Lo: 1 << 63, Hi: 0},
		{Lo: math.MaxUint64, Hi: 0},
		{Lo: 0, Hi: 1},
		{Lo: 0, Hi: -1},
		Max,
		Min,
		{Lo: 1, Hi: math.MinInt64},
	}
	for _, v := range vals {
		b := ToBig(v)
		want := testToBigOracle(v)
		if b.Cmp(want) != 0 {
			t.Fatalf("ToBig(%s) = %s, want %s", Str(v), b, want)
		}
		snap := new(big.Int).Set(b)
		if got := FromBig(b); got != v {
			t.Fatalf("FromBig(%s) = %s, want %s", b, Str(got), Str(v))
		}
		if b.Cmp(snap) != 0 {
			t.Fatalf("FromBig mutated its input: %s -> %s", snap, b)
		}
	}

	for _, tc := range []struct {
		text string
		want Int
		ok   bool
	}{
		{"0", I64(0), true},
		{"  -9223372036854775808  ", I64(math.MinInt64), true},
		{"9223372036854775807", I64(math.MaxInt64), true},
		{"170141183460469231731687303715884105727", Max, true},
		{"170141183460469231731687303715884105728", Int{}, false},
		{"-170141183460469231731687303715884105728", Min, true},
		{"-170141183460469231731687303715884105729", Int{}, false},
		{"not-a-number", Int{}, false},
	} {
		got, ok := Parse(tc.text)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Fatalf("Parse(%q) = (%s, %v), want (%s, %v)", tc.text, Str(got), ok, Str(tc.want), tc.ok)
		}
	}

	// Concurrent Parse/ToBig/FromBig must be race-free (hoisted constants read-only).
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 500; i++ {
				v, ok := Parse("170141183460469231731687303715884105727")
				if !ok || v != Max {
					t.Errorf("concurrent Parse(Max) = %s, %v", Str(v), ok)
					return
				}
				if FromBig(ToBig(Min)) != Min {
					t.Errorf("concurrent ToBig/FromBig(Min) mismatch")
					return
				}
			}
		}()
	}
	wg.Wait()
}

var (
	intBenchSink    Int
	intBenchOvfSink bool
)

func BenchmarkAddOvfSmall(b *testing.B) {
	x, y := I64(123456789), I64(987654321)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		intBenchSink, intBenchOvfSink = AddOvf(x, y)
	}
}

func BenchmarkSubOvfSmall(b *testing.B) {
	x, y := I64(987654321), I64(123456789)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		intBenchSink, intBenchOvfSink = SubOvf(x, y)
	}
}

func BenchmarkMulOvfSmall(b *testing.B) {
	x, y := I64(123456789), I64(987654321)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		intBenchSink, intBenchOvfSink = MulOvf(x, y)
	}
}

func BenchmarkMulOvfSigned64(b *testing.B) {
	x, y := I64(-123456789), I64(987654321)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		intBenchSink, intBenchOvfSink = MulOvf(x, y)
	}
}

func BenchmarkDivModSigned64(b *testing.B) {
	x, y := I64(-123456789), I64(97)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		divModSinkQ, divModSinkR = DivMod(x, y)
	}
}

func BenchmarkParseWide(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		intBenchSink, intBenchOvfSink = Parse("170141183460469231731687303715884105727")
	}
}

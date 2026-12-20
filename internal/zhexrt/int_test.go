package zhexrt

import (
	"math"
	"math/big"
	"math/rand"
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

package zhexrt

import (
	"bytes"
	"errors"
	"io"
	"regexp"
	"testing"
)

// swapRandomReader installs r as the entropy seam for one test and restores
// the OS CSPRNG afterwards.
func swapRandomReader(t *testing.T, r io.Reader) {
	t.Helper()
	saved := RandomReader
	RandomReader = r
	t.Cleanup(func() { RandomReader = saved })
}

// countingReader fails every read and records that one happened.
type entropyFailingReader struct{ reads int }

func (f *entropyFailingReader) Read(p []byte) (int, error) {
	f.reads++
	return 0, errors.New("entropy source unavailable")
}

func assertRandomFailure[T any](t *testing.T, res Result[T], op, reason, message string, details map[string]string) {
	t.Helper()
	if res.Err == nil {
		t.Fatalf("wanted a failed Result for %s (%s)", op, reason)
	}
	if res.Err.Code != "random-error" {
		t.Errorf("code = %q, want random-error", res.Err.Code)
	}
	if res.Err.Operation != op {
		t.Errorf("operation = %q, want %q", res.Err.Operation, op)
	}
	if res.Err.Message != message {
		t.Errorf("message = %q, want %q", res.Err.Message, message)
	}
	if res.Err.Details["reason"] != reason {
		t.Errorf("reason = %q, want %q (details %v)", res.Err.Details["reason"], reason, res.Err.Details)
	}
	for name, want := range details {
		if res.Err.Details[name] != want {
			t.Errorf("detail %q = %q, want %q", name, res.Err.Details[name], want)
		}
	}
}

func TestRandomSecureBytesLengthsAndRange(t *testing.T) {
	pos := At("t.zhex", 1, 1)
	if MaxSecureBytes != 1<<20 {
		t.Fatalf("MaxSecureBytes = %d, want 1048576", MaxSecureBytes)
	}
	for _, n := range []int64{0, 1, 16, 1024, MaxSecureBytes} {
		res := SecureBytes(pos, I64(n))
		if res.Err != nil {
			t.Fatalf("secure-bytes(%d): %v", n, res.Err)
		}
		if got := len(BytesData(res.Value)); int64(got) != n {
			t.Fatalf("secure-bytes(%d) returned %d bytes", n, got)
		}
	}
	for _, tc := range []struct {
		name string
		n    Int
	}{
		{"negative", I64(-1)},
		{"one over", I64(1048577)},
		{"wide", Max},
		{"min", Min},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertRandomFailure(t, SecureBytes(pos, tc.n), "random.secure-bytes", "invalid-argument",
				"random.secure-bytes count must be between 0 and 1048576, found "+Str(tc.n),
				map[string]string{"limit": "1048576"})
		})
	}
	// Zero returns empty without reading the reader.
	failing := &entropyFailingReader{}
	swapRandomReader(t, failing)
	res := SecureBytes(pos, I64(0))
	if res.Err != nil || len(BytesData(res.Value)) != 0 {
		t.Fatalf("secure-bytes(0) = %v, %v", res.Value, res.Err)
	}
	if failing.reads != 0 {
		t.Fatalf("secure-bytes(0) read the entropy source %d times", failing.reads)
	}
	// The bound check runs before the entropy read too.
	assertRandomFailure(t, SecureBytes(pos, I64(-1)), "random.secure-bytes", "invalid-argument",
		"random.secure-bytes count must be between 0 and 1048576, found -1", map[string]string{"limit": "1048576"})
	if failing.reads != 0 {
		t.Fatalf("secure-bytes(-1) read the entropy source %d times", failing.reads)
	}
	// The bytes come from the reader in order.
	swapRandomReader(t, bytes.NewReader([]byte{1, 2, 3, 4, 5, 6}))
	res = SecureBytes(pos, I64(4))
	if res.Err != nil || string(BytesData(res.Value)) != string([]byte{1, 2, 3, 4}) {
		t.Fatalf("secure-bytes(4) = % x, %v", BytesData(res.Value), res.Err)
	}
}

func TestRandomEntropyFailure(t *testing.T) {
	pos := At("t.zhex", 1, 1)
	swapRandomReader(t, &entropyFailingReader{})
	assertRandomFailure(t, SecureBytes(pos, I64(16)), "random.secure-bytes", "entropy", "random.secure-bytes could not read OS entropy", nil)
	assertRandomFailure(t, SecureInt(pos, I64(1), I64(10)), "random.secure-int", "entropy", "random.secure-int could not read OS entropy", nil)
	assertRandomFailure(t, UUID(pos), "random.uuid", "entropy", "random.uuid could not read OS entropy", nil)
	// A short read is an entropy failure as well.
	swapRandomReader(t, bytes.NewReader([]byte{1, 2, 3}))
	assertRandomFailure(t, SecureBytes(pos, I64(16)), "random.secure-bytes", "entropy", "random.secure-bytes could not read OS entropy", nil)
	assertRandomFailure(t, UUID(pos), "random.uuid", "entropy", "random.uuid could not read OS entropy", nil)
	// Degenerate ranges and counts never touch the reader.
	failing := &entropyFailingReader{}
	swapRandomReader(t, failing)
	if res := SecureInt(pos, I64(5), I64(5)); res.Err != nil || res.Value != I64(5) {
		t.Fatalf("secure-int(5, 5) = %s, %v", Str(res.Value), res.Err)
	}
	if res := SecureBytes(pos, I64(0)); res.Err != nil || len(BytesData(res.Value)) != 0 {
		t.Fatalf("secure-bytes(0) = %v, %v", res.Value, res.Err)
	}
	if failing.reads != 0 {
		t.Fatalf("degenerate calls read the entropy source %d times", failing.reads)
	}
}

func TestRandomSecureIntBoundsAndUniformity(t *testing.T) {
	pos := At("t.zhex", 1, 1)
	// min == max is deterministic, including negatives and the extremes.
	for _, pair := range [][2]Int{{I64(0), I64(0)}, {I64(5), I64(5)}, {I64(-7), I64(-7)}, {Min, Min}, {Max, Max}} {
		if res := SecureInt(pos, pair[0], pair[1]); res.Err != nil || res.Value != pair[0] {
			t.Fatalf("secure-int(%s, %s) = %s, %v", Str(pair[0]), Str(pair[1]), Str(res.Value), res.Err)
		}
	}
	for _, pair := range [][2]Int{{I64(1), I64(0)}, {I64(-1), I64(-2)}, {Max, Min}, {I64(0), Min}} {
		assertRandomFailure(t, SecureInt(pos, pair[0], pair[1]), "random.secure-int", "invalid-argument",
			"random.secure-int requires min <= max", nil)
	}
	// Every draw lands inside the range, across signs and the full width.
	for _, pair := range [][2]Int{{I64(-10), I64(-1)}, {I64(-5), I64(5)}, {I64(0), I64(9)}, {Min, Max}, {Min, I64(0)}, {I64(0), Max}, {Min, I64(100)}, {I64(-100), Max}} {
		for i := 0; i < 200; i++ {
			res := SecureInt(pos, pair[0], pair[1])
			if res.Err != nil {
				t.Fatalf("secure-int(%s, %s): %v", Str(pair[0]), Str(pair[1]), res.Err)
			}
			if Cmp(res.Value, pair[0]) < 0 || Cmp(res.Value, pair[1]) > 0 {
				t.Fatalf("secure-int(%s, %s) returned %s, outside the range", Str(pair[0]), Str(pair[1]), Str(res.Value))
			}
		}
	}
	// Coarse spread over ten values: every value appears in 2,000 draws.
	seen := make(map[Int]bool)
	for i := 0; i < 2000; i++ {
		seen[SecureInt(pos, I64(0), I64(9)).Value] = true
	}
	if len(seen) != 10 {
		t.Fatalf("secure-int(0, 9) produced %d distinct values in 2,000 draws", len(seen))
	}
	// Deterministic readers pin the full-width edges: span 2^128 reads 16
	// bytes, zero giving Min and 0xFF giving Max.
	swapRandomReader(t, bytes.NewReader(make([]byte, 16)))
	if res := SecureInt(pos, Min, Max); res.Err != nil || res.Value != Min {
		t.Fatalf("secure-int(Min, Max) over zero bytes = %s, %v", Str(res.Value), res.Err)
	}
	swapRandomReader(t, bytes.NewReader(bytes.Repeat([]byte{0xff}, 16)))
	if res := SecureInt(pos, Min, Max); res.Err != nil || res.Value != Max {
		t.Fatalf("secure-int(Min, Max) over ff bytes = %s, %v", Str(res.Value), res.Err)
	}
	// Rejection sampling: span 10 reads one byte masked to four bits; 0x0f
	// is out of range and rejected, the next byte 0x03 is the answer.
	swapRandomReader(t, bytes.NewReader([]byte{0x0f, 0x03}))
	if res := SecureInt(pos, I64(-10), I64(-1)); res.Err != nil || res.Value != I64(-7) {
		t.Fatalf("rejection sampling = %s, %v; want -7", Str(res.Value), res.Err)
	}
	swapRandomReader(t, bytes.NewReader([]byte{0x03}))
	if res := SecureInt(pos, I64(0), I64(9)); res.Err != nil || res.Value != I64(3) {
		t.Fatalf("accepted first sample = %s, %v; want 3", Str(res.Value), res.Err)
	}
}

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func TestUUIDv4ShapeAndVersionBits(t *testing.T) {
	pos := At("t.zhex", 1, 1)
	// Live: shape, version, variant, and uniqueness.
	seen := make(map[string]bool)
	for i := 0; i < 100; i++ {
		res := UUID(pos)
		if res.Err != nil {
			t.Fatalf("uuid: %v", res.Err)
		}
		if len(res.Value) != 36 || !uuidPattern.MatchString(res.Value) {
			t.Fatalf("uuid %q is not a lowercase RFC 4122 v4 string", res.Value)
		}
		if seen[res.Value] {
			t.Fatalf("uuid %q repeated", res.Value)
		}
		seen[res.Value] = true
	}
	// Reader bytes 00..0f pin the layout: version 4 in the third group,
	// the RFC 4122 variant bits in the fourth, lowercase hyphenated hex.
	swapRandomReader(t, bytes.NewReader([]byte{0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f}))
	res := UUID(pos)
	if res.Err != nil || res.Value != "00010203-0405-4607-8809-0a0b0c0d0e0f" {
		t.Fatalf("uuid over 00..0f = %q, %v", res.Value, res.Err)
	}
	// All-ones bytes keep the variant constrained to 10xx.
	swapRandomReader(t, bytes.NewReader(bytes.Repeat([]byte{0xff}, 16)))
	res = UUID(pos)
	if res.Err != nil || res.Value != "ffffffff-ffff-4fff-bfff-ffffffffffff" {
		t.Fatalf("uuid over ff bytes = %q, %v", res.Value, res.Err)
	}
	swapRandomReader(t, &entropyFailingReader{})
	assertRandomFailure(t, UUID(pos), "random.uuid", "entropy", "random.uuid could not read OS entropy", nil)
}

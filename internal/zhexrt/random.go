package zhexrt

import (
	"crypto/rand"
	"io"
	"math/big"
	"strconv"
	"strings"
)

// The random words: cryptographically secure randomness from the OS
// CSPRNG, shared by the interpreter and the native target. Failures live
// inside the Result under the random-error code with a reason detail.

// RandomReader is the entropy seam behind random.*: the OS CSPRNG
// (crypto/rand) in production; tests swap it to pin the edges and the
// entropy failures.
var RandomReader io.Reader = rand.Reader

// MaxSecureBytes caps random.secure-bytes at 1 MiB so one request cannot
// pin the entropy source for an unbounded count.
const MaxSecureBytes = 1 << 20

// randomFailure builds a random.* failure: the code is shared, the
// operation names the word, and the reason rides in the details.
func randomFailure[T any](pos Pos, operation, reason, message string, details map[string]string) Result[T] {
	all := make(map[string]string, len(details)+1)
	for name, value := range details {
		all[name] = value
	}
	all["reason"] = reason
	return Result[T]{Err: &Error{Pos: pos, Code: "random-error", Operation: operation, Message: message, Details: all}}
}

// SecureBytes is random.secure-bytes: exactly n bytes from the OS CSPRNG,
// 0 <= n <= MaxSecureBytes. Zero returns empty without reading entropy.
func SecureBytes(pos Pos, n Int) Result[Bytes] {
	if n.Negative() || !n.Fits64() || n.AsInt64() > MaxSecureBytes {
		return randomFailure[Bytes](pos, "random.secure-bytes", "invalid-argument",
			"random.secure-bytes count must be between 0 and "+strconv.Itoa(MaxSecureBytes)+", found "+Str(n),
			map[string]string{"limit": strconv.Itoa(MaxSecureBytes)})
	}
	if n.IsZero() {
		return Ok(Bytes{})
	}
	buf := make([]byte, int(n.AsInt64()))
	if _, err := io.ReadFull(RandomReader, buf); err != nil {
		return randomFailure[Bytes](pos, "random.secure-bytes", "entropy", "random.secure-bytes could not read OS entropy", nil)
	}
	return Ok(Bytes{data: buf})
}

// SecureInt is random.secure-int: a uniform integer in [min, max] inclusive
// through crypto/rand.Int's rejection sampling (no modulo bias). The span
// is computed in unbounded integers because max - min + 1 can exceed the
// signed 128-bit width — the full range spans 2^128. A single-value range
// returns min without reading entropy; min > max fails.
func SecureInt(pos Pos, minimum, maximum Int) Result[Int] {
	if Cmp(minimum, maximum) > 0 {
		return randomFailure[Int](pos, "random.secure-int", "invalid-argument", "random.secure-int requires min <= max", nil)
	}
	if minimum == maximum {
		return Ok(minimum)
	}
	span := new(big.Int).Add(new(big.Int).Sub(ToBig(maximum), ToBig(minimum)), big.NewInt(1))
	n, err := rand.Int(RandomReader, span)
	if err != nil {
		return randomFailure[Int](pos, "random.secure-int", "entropy", "random.secure-int could not read OS entropy", nil)
	}
	return Ok(FromBig(n.Add(n, ToBig(minimum))))
}

// UUID is random.uuid: an RFC 4122 version 4 UUID as a lowercase hyphenated
// String — 16 CSPRNG bytes with the version and variant bits set.
func UUID(pos Pos) Result[string] {
	var buf [16]byte
	if _, err := io.ReadFull(RandomReader, buf[:]); err != nil {
		return randomFailure[string](pos, "random.uuid", "entropy", "random.uuid could not read OS entropy", nil)
	}
	buf[6] = (buf[6] & 0x0f) | 0x40 // version 4
	buf[8] = (buf[8] & 0x3f) | 0x80 // the RFC 4122 variant (10xx)
	const lowerHexDigits = "0123456789abcdef"
	var out strings.Builder
	out.Grow(36)
	for i, c := range buf {
		if i == 4 || i == 6 || i == 8 || i == 10 {
			out.WriteByte('-')
		}
		out.WriteByte(lowerHexDigits[c>>4])
		out.WriteByte(lowerHexDigits[c&15])
	}
	return Ok(out.String())
}

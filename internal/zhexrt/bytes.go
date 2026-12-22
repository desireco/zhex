package zhexrt

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// MaxBytes is the byte allocation cap for Bytes values (64 MiB): generous
// enough for images and HTTP bodies, small enough that runaway allocations
// fail with bytes-limit before the runtime tries to allocate them.
const MaxBytes = 64 << 20

// Bytes is Zhex Bytes: an immutable sequence of bytes, the binary twin of
// String. data is unexported; no operation mutates it, and slices share the
// immutable backing (Go/interpreter O(1); wasm copies).
type Bytes struct {
	data []byte
}

// BytesEmpty returns the empty Bytes value.
func BytesEmpty() Bytes { return Bytes{} }

// BytesFromBytes wraps a fresh byte slice, taking ownership. Callers must
// never mutate the slice after handing it over.
func BytesFromBytes(data []byte) Bytes { return Bytes{data: data} }

// BytesData exposes the read-only backing slice to the interpreter, which
// stores the bytes directly in its own value. Callers must never mutate it.
func BytesData(b Bytes) []byte { return b.data }

// BytesFromUTF8 encodes a Zhex String (always valid UTF-8) into Bytes.
func BytesFromUTF8(pos Pos, text string) Bytes {
	if len(text) > MaxBytes {
		Fail(pos, "bytes-limit", "bytes exceeds 64 MiB limit")
	}
	return Bytes{data: []byte(text)}
}

// BytesFromList validates every element is 0..255 before allocating, then
// builds the Bytes value. The first offending value fails inside the Result
// naming the value.
func BytesFromList(pos Pos, values *List[Int]) Result[Bytes] {
	if len(values.Items) > MaxBytes {
		return collectionFailure[Bytes](pos, "bytes-limit", "bytes.from-list", "bytes exceeds 64 MiB limit", nil)
	}
	for _, item := range values.Items {
		if item.Negative() || !item.Fits64() || item.AsInt64() > 255 {
			return collectionFailure[Bytes](pos, "bytes-range", "bytes.from-list",
				fmt.Sprintf("bytes.from-list byte %s is outside 0..255", Str(item)), nil)
		}
	}
	data := make([]byte, len(values.Items))
	for i, item := range values.Items {
		data[i] = byte(item.AsInt64())
	}
	return Ok(Bytes{data: data})
}

// BytesToList extracts one Int per byte, failing collection-limit past the
// shared 1,000,000 element cap.
func BytesToList(pos Pos, data Bytes) *List[Int] {
	if len(data.data) > MaxElements {
		Fail(pos, "collection-limit", "bytes.to-list exceeds element limit")
	}
	items := make([]Int, len(data.data))
	for i, b := range data.data {
		items[i] = I64(int64(b))
	}
	return &List[Int]{Items: items}
}

// BytesLength returns the number of bytes.
func BytesLength(data Bytes) Int { return I64(int64(len(data.data))) }

// BytesAt reads one byte with the List negative-index law, failing
// bytes-range inside the Result when the index is outside -n..n-1.
func BytesAt(pos Pos, data Bytes, index Int) Result[Int] {
	n := int64(len(data.data))
	if !index.Fits64() {
		return collectionFailure[Int](pos, "bytes-range", "bytes.at", "byte index is out of range",
			map[string]string{"index": Str(index), "length": strconv.Itoa(int(n))})
	}
	idx := index.AsInt64()
	if idx < 0 {
		idx += n
	}
	if idx < 0 || idx >= n {
		return collectionFailure[Int](pos, "bytes-range", "bytes.at", "byte index is out of range",
			map[string]string{"index": Str(index), "length": strconv.Itoa(int(n))})
	}
	return Ok(I64(int64(data.data[idx])))
}

// BytesSlice returns a Bytes over the clamped half-open range [start, end),
// sharing the immutable backing (O(1)).
func BytesSlice(data Bytes, start, end Int) Bytes {
	n := int64(len(data.data))
	s := ResolveSliceBound(start, n)
	e := ResolveSliceBound(end, n)
	if s >= e {
		return Bytes{}
	}
	return Bytes{data: data.data[s:e:e]}
}

// BytesSliceFrom returns a Bytes over the clamped range [start, len).
func BytesSliceFrom(data Bytes, start Int) Bytes {
	return BytesSlice(data, start, I64(int64(len(data.data))))
}

// BytesConcat joins chunks in order in one allocation after pre-checking
// the total against MaxBytes.
func BytesConcat(pos Pos, chunks *List[Bytes]) Result[Bytes] {
	total := 0
	for _, chunk := range chunks.Items {
		if len(chunk.data) > MaxBytes-total {
			return collectionFailure[Bytes](pos, "bytes-limit", "bytes.concat", "bytes exceeds 64 MiB limit", nil)
		}
		total += len(chunk.data)
	}
	if total == 0 {
		return Ok(Bytes{})
	}
	data := make([]byte, 0, total)
	for _, chunk := range chunks.Items {
		data = append(data, chunk.data...)
	}
	return Ok(Bytes{data: data})
}

// BytesEqual compares two Bytes values byte-for-byte.
func BytesEqual(a, b Bytes) bool { return bytes.Equal(a.data, b.data) }

// BytesSummary is the print/render form: bytes(<length>).
func BytesSummary(data Bytes) string { return fmt.Sprintf("bytes(%d)", len(data.data)) }

// UTF8DecodeStrict validates data as UTF-8 and returns it as a String.
func UTF8DecodeStrict(data []byte) (string, bool) {
	if !utf8.Valid(data) {
		return "", false
	}
	return string(data), true
}

// UTF8DecodeLossy decodes data as UTF-8 using the pinned Unicode
// maximal-subpart replacement rule (WHATWG / Python errors="replace"): on a
// malformed sequence, emit one U+FFFD for the maximal valid subpart and
// reprocess the offending byte.
func UTF8DecodeLossy(data []byte) string {
	if utf8.Valid(data) {
		return string(data)
	}
	var b strings.Builder
	b.Grow(len(data))
	i := 0
	for i < len(data) {
		c := data[i]
		if c < 0x80 {
			b.WriteByte(c)
			i++
			continue
		}
		// Determine the expected length and first-continuation range.
		var need int
		var lo, hi byte = 0x80, 0xBF
		switch {
		case c >= 0xC2 && c <= 0xDF:
			need = 2
		case c == 0xE0:
			need, lo = 3, 0xA0
		case c >= 0xE1 && c <= 0xEC:
			need = 3
		case c == 0xED:
			need, hi = 3, 0x9F
		case c >= 0xEE && c <= 0xEF:
			need = 3
		case c == 0xF0:
			need, lo = 4, 0x90
		case c >= 0xF1 && c <= 0xF3:
			need = 4
		case c == 0xF4:
			need, hi = 4, 0x8F
		default:
			// Invalid lead: C0, C1, F5..FF, or a lone continuation.
			b.WriteRune(utf8.RuneError)
			i++
			continue
		}
		// Consume the maximal valid prefix of continuations.
		j := i + 1
		valid := 1
		ok := true
		for k := 1; k < need; k++ {
			if j >= len(data) {
				ok = false
				break
			}
			b1 := data[j]
			if k == 1 {
				if b1 < lo || b1 > hi {
					ok = false
					break
				}
			} else if b1 < 0x80 || b1 > 0xBF {
				ok = false
				break
			}
			j++
			valid++
		}
		if !ok {
			// Emit one U+FFFD for lead + valid continuations, reprocess the
			// failing byte (or stop at end of input).
			b.WriteRune(utf8.RuneError)
			i += valid
			continue
		}
		// Decode the validated sequence.
		r, _ := utf8.DecodeRune(data[i:j])
		b.WriteRune(r)
		i = j
	}
	return b.String()
}

// BytesToUTF8 decodes strict UTF-8, failing bytes-utf8 inside the Result.
func BytesToUTF8(pos Pos, data Bytes) Result[string] {
	text, ok := UTF8DecodeStrict(data.data)
	if !ok {
		return collectionFailure[string](pos, "bytes-utf8", "bytes.to-utf8", "bytes.to-utf8 input is not valid UTF-8", nil)
	}
	return Ok(text)
}

// BytesToUTF8Lossy decodes with the pinned maximal-subpart rule; total.
func BytesToUTF8Lossy(data Bytes) string {
	return UTF8DecodeLossy(data.data)
}

package zhexrt

import (
	"bytes"
	"strconv"
	"unicode/utf8"
)

// Buffer is Zhex Buffer: one mutable byte-backed accumulator for text and
// binary data, behind a pointer so names alias one buffer. data holds the
// bytes; emptyLine marks the single empty line add-line("") leaves on an
// otherwise empty buffer (the \n-join contract), set only while
// len(data) == 0. Every growing word checks MaxBytes before it allocates
// and leaves the buffer untouched when it fails.
type Buffer struct {
	data           []byte
	emptyLine      bool
	utf8KnownValid bool
}

// Buffer failure messages, fixed across targets.
const (
	bufferLimitMessage = "buffer exceeds 64 MiB limit"
	bufferUTF8Message  = "buffer content is not valid UTF-8"
)

// BufferNew returns an empty buffer.
func BufferNew() *Buffer { return &Buffer{utf8KnownValid: true} }

// validUTF8 reports whether b.data is valid UTF-8, skipping the O(N) scan
// when the buffer is already known to contain only valid UTF-8 bytes.
func (b *Buffer) validUTF8() bool {
	if b.utf8KnownValid {
		return true
	}
	if UTF8Valid(b.data) {
		b.utf8KnownValid = true
		return true
	}
	return false
}

// BufferData exposes the live bytes read-only (the interpreter's session
// export and profiling read it); callers must never mutate the slice.
func BufferData(b *Buffer) []byte { return b.data }

// BufferEmptyLine reports whether the buffer holds the empty-line marker.
func BufferEmptyLine(b *Buffer) bool { return b.emptyLine }

// hasContent is the add-line separator test: bytes, or the empty-line marker.
func (b *Buffer) hasContent() bool { return len(b.data) > 0 || b.emptyLine }

// settle keeps the marker canonical: emptyLine is set only while the
// buffer holds no bytes.
func (b *Buffer) settle() {
	if len(b.data) > 0 {
		b.emptyLine = false
	}
}

// bufferReserve fails bytes-limit before any allocation when need more
// bytes would carry the buffer past MaxBytes (overflow-safe: need is only
// ever compared against the remaining room).
func bufferReserve(pos Pos, operation string, b *Buffer, need int) {
	if need > MaxBytes-len(b.data) {
		FailOp(pos, "bytes-limit", operation, bufferLimitMessage)
	}
}

func bufferLimitFailure[T any](pos Pos, operation string) Result[T] {
	return collectionFailure[T](pos, "bytes-limit", operation, bufferLimitMessage, nil)
}

func bufferUTF8Failure[T any](pos Pos, operation string) Result[T] {
	return collectionFailure[T](pos, "buffer-utf8", operation, bufferUTF8Message, nil)
}

// BufferAppend appends the UTF-8 bytes of text with no separator and
// returns the receiver; append(b, "") is a no-op.
func BufferAppend(pos Pos, b *Buffer, text string) *Buffer {
	bufferReserve(pos, "buffer.append", b, len(text))
	b.data = append(b.data, text...)
	b.settle()
	return b
}

// BufferAppendBytes appends a copy of data's bytes and returns the
// receiver; the empty Bytes is a no-op.
func BufferAppendBytes(pos Pos, b *Buffer, data Bytes) *Buffer {
	bufferReserve(pos, "buffer.append-bytes", b, len(data.data))
	if len(data.data) == 0 {
		return b
	}
	if b.utf8KnownValid && !utf8.Valid(data.data) {
		b.utf8KnownValid = false
	}
	b.data = append(b.data, data.data...)
	b.settle()
	return b
}

// BufferAddLine appends one line under the \n-join contract: a buffer
// with content gets "\n" first, so add-line("a"); add-line("b") reads
// "a\nb" with no trailing newline. add-line("") on an empty buffer sets
// the empty-line marker instead (one line, zero bytes).
func BufferAddLine(pos Pos, b *Buffer, line string) *Buffer {
	if !b.hasContent() && line == "" {
		b.emptyLine = true
		return b
	}
	need := len(line)
	if b.hasContent() {
		need++
	}
	bufferReserve(pos, "buffer.add-line", b, need)
	if b.hasContent() {
		b.data = append(b.data, '\n')
	}
	b.data = append(b.data, line...)
	b.settle()
	return b
}

// BufferClear resets the buffer to zero bytes in O(1) (capacity is kept)
// and returns the receiver.
func BufferClear(b *Buffer) *Buffer {
	b.data = b.data[:0]
	b.emptyLine = false
	b.utf8KnownValid = true
	return b
}

// BufferByteLength returns the number of bytes; total.
func BufferByteLength(b *Buffer) Int { return I64(int64(len(b.data))) }

// BufferToBytes returns a fresh immutable snapshot: an exact copy, so later
// mutations never alias it. Total; an empty buffer gives the empty Bytes.
func BufferToBytes(b *Buffer) Bytes {
	if len(b.data) == 0 {
		return Bytes{}
	}
	out := make([]byte, len(b.data))
	copy(out, b.data)
	return Bytes{data: out}
}

// BufferToText decodes strict UTF-8, failing buffer-utf8 inside the Result.
func BufferToText(pos Pos, b *Buffer) Result[string] {
	if !b.validUTF8() {
		return bufferUTF8Failure[string](pos, "buffer.to-text")
	}
	return Ok(string(b.data))
}

// BufferToTextLossy decodes with the pinned maximal-subpart rule; total.
func BufferToTextLossy(b *Buffer) string { return UTF8DecodeLossy(b.data) }

// UTF8Valid reports whether data is well-formed UTF-8 (no allocation).
func UTF8Valid(data []byte) bool { return utf8.Valid(data) }

// LineCount is the buffer line view over data: 0 when empty (unless the
// empty-line marker is set), otherwise 1 + the number of "\n" bytes — a
// plain \n-delimited split that keeps a trailing empty line.
func LineCount(data []byte, emptyLine bool) int64 {
	if len(data) == 0 {
		if emptyLine {
			return 1
		}
		return 0
	}
	return 1 + int64(bytes.Count(data, []byte{'\n'}))
}

// LineRange returns the byte offsets [start, end) of the index-th
// \n-delimited segment of data (the trailing empty segment included), or
// ok == false when index is outside 0..LineCount-1.
func LineRange(data []byte, index int64) (start, end int64, ok bool) {
	start = 0
	for i, c := range data {
		if c != '\n' {
			continue
		}
		if index == 0 {
			return start, int64(i), true
		}
		index--
		start = int64(i) + 1
	}
	if index == 0 {
		return start, int64(len(data)), true
	}
	return 0, 0, false
}

// bufferRangeFailure is the shared buffer-range diagnostic for line and
// set-line: the fixed message plus the index and line-count details.
func bufferRangeFailure[T any](pos Pos, operation string, index Int, lineCount int64) Result[T] {
	return collectionFailure[T](pos, "buffer-range", operation,
		"buffer index "+Str(index)+" is outside 0.."+strconv.FormatInt(lineCount-1, 10),
		map[string]string{"index": Str(index), "line-count": strconv.FormatInt(lineCount, 10)})
}

// BufferLineCount returns the line-view count; a plain Int that raises the
// runtime buffer-utf8 diagnostic when the bytes are not valid UTF-8.
func BufferLineCount(pos Pos, b *Buffer) Int {
	if !b.validUTF8() {
		FailOp(pos, "buffer-utf8", "buffer.line-count", bufferUTF8Message)
	}
	return I64(LineCount(b.data, b.emptyLine))
}

// bufferLineBounds validates UTF-8 first (buffer-utf8) and then the index
// (buffer-range), returning the segment offsets.
func bufferLineBounds(pos Pos, operation string, b *Buffer, index Int) (start, end int64, failure *Error) {
	if !b.validUTF8() {
		return 0, 0, bufferUTF8Failure[*Buffer](pos, operation).Err
	}
	count := LineCount(b.data, b.emptyLine)
	start, end, ok := LineRange(b.data, boundsIndex(index, count))
	if !ok {
		return 0, 0, bufferRangeFailure[*Buffer](pos, operation, index, count).Err
	}
	return start, end, nil
}

// boundsIndex resolves an index for LineRange: a 128-bit index that does
// not fit 64 bits or falls outside 0..count-1 becomes -1, which no
// segment matches.
func boundsIndex(index Int, count int64) int64 {
	if !index.Fits64() {
		return -1
	}
	idx := index.AsInt64()
	if idx < 0 || idx >= count {
		return -1
	}
	return idx
}

// BufferLine returns the index-th \n-delimited line as a String; invalid
// UTF-8 and an out-of-range index both fail inside the Result.
func BufferLine(pos Pos, b *Buffer, index Int) Result[string] {
	start, end, failure := bufferLineBounds(pos, "buffer.line", b, index)
	if failure != nil {
		return Result[string]{Err: failure}
	}
	return Ok(string(b.data[start:end]))
}

// BufferSetLine replaces the index-th line's bytes with line's UTF-8
// bytes, preserving the surrounding "\n" delimiters, and succeeds with the
// receiver. Line breaks inside line become line breaks in later views. A
// failure (buffer-utf8, buffer-range, or the bytes-limit cap on the
// resulting byte length) leaves the buffer unchanged; replacing the only
// line with "" keeps one empty line.
func BufferSetLine(pos Pos, b *Buffer, index Int, line string) Result[*Buffer] {
	start, end, failure := bufferLineBounds(pos, "buffer.set-line", b, index)
	if failure != nil {
		return Result[*Buffer]{Err: failure}
	}
	oldLen := len(b.data)
	segLen := int(end - start)
	delta := len(line) - segLen
	newLen := oldLen + delta
	if newLen > MaxBytes {
		return bufferLimitFailure[*Buffer](pos, "buffer.set-line")
	}
	switch {
	case delta > 0:
		if cap(b.data) >= newLen {
			b.data = b.data[:newLen]
			// The tail moves right; Go's copy is a memmove, so the overlap
			// is safe.
			copy(b.data[int(end)+delta:], b.data[int(end):oldLen])
		} else {
			newCap := max(newLen, cap(b.data)*2)
			if newCap > MaxBytes {
				newCap = MaxBytes
			}
			grown := make([]byte, newLen, newCap)
			copy(grown, b.data[:start])
			copy(grown[int(end)+delta:], b.data[int(end):])
			b.data = grown
		}
	case delta < 0:
		copy(b.data[int(end)+delta:], b.data[int(end):])
		b.data = b.data[:newLen]
	}
	copy(b.data[start:], line)
	if newLen == 0 {
		b.emptyLine = true
	} else {
		b.emptyLine = false
	}
	return Ok(b)
}

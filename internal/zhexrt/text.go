package zhexrt

import (
	"math"
	"runtime"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
	"unsafe"
)

// The text words, moved from the interpreter's host functions: the same
// rune semantics, the same failure codes and messages.

// MaxAllocBytes is the largest single byte allocation the Go runtime
// accepts — runtime.maxAlloc, 1<<48 bytes (256 TiB) of heap address space
// on 64-bit targets and 1<<32 (4 GiB) under js/wasm, whose linear memory
// stops there (runtime/malloc.go's heapAddrBits is the source of both
// numbers). A repeat or pad whose result would pass it fails with the
// word's range code; past that boundary makeslice panics instead of
// failing, and no word may let a program value reach it.
var MaxAllocBytes uint64 = 1 << 48

func init() {
	if runtime.GOARCH == "wasm" {
		MaxAllocBytes = 1 << 32
	}
	if strconv.IntSize == 32 && MaxAllocBytes > math.MaxInt {
		MaxAllocBytes = math.MaxInt
	}
}

// Quote renders s as a double-quoted Go/Zhex string literal, matching the
// interpreter's print of inline named record String fields.
func Quote(s string) string { return strconv.Quote(s) }

// BoolString renders a Bool the way print does.
func BoolString(v bool) string { return strconv.FormatBool(v) }

func TextReverse(s string) string {
	runes := []rune(s)
	for i, j := 0, len(runes)-1; i < j; i, j = i+1, j-1 {
		runes[i], runes[j] = runes[j], runes[i]
	}
	return string(runes)
}

func TextLength(s string) Int { return I64(int64(utf8.RuneCountInString(s))) }

func TextLineCount(s string) Int {
	if s == "" {
		return I64(0)
	}
	count := int64(strings.Count(s, "\n"))
	if !strings.HasSuffix(s, "\n") {
		count++
	}
	return I64(count)
}

// TextLines answers the lines TextLineCount counts, without their ends. A \r
// belongs to the line end only before a \n.
func TextLines(pos Pos, s string) *List[string] {
	count := strings.Count(s, "\n")
	if s != "" && !strings.HasSuffix(s, "\n") {
		count++
	}
	if count > MaxElements {
		Fail(pos, "collection-limit", "text.lines exceeds element limit")
	}
	lines := make([]string, 0, count)
	for s != "" {
		line, rest, ended := strings.Cut(s, "\n")
		if ended {
			line = strings.TrimSuffix(line, "\r")
		}
		lines = append(lines, line)
		s = rest
	}
	return &List[string]{Items: lines}
}

var asciiSpace = [256]uint8{'\t': 1, '\n': 1, '\v': 1, '\f': 1, '\r': 1, ' ': 1}

// TextWordCount counts whitespace-separated fields with strings.Fields
// semantics in a single allocation-free pass (ASCII lookup table with
// branchless transition and unicode.IsSpace fallback for multi-byte UTF-8).
func TextWordCount(s string) Int {
	var count int64
	var inWord uint8
	for i := 0; i < len(s); {
		b := s[i]
		if b < utf8.RuneSelf {
			isWord := 1 - asciiSpace[b]
			count += int64(isWord &^ inWord)
			inWord = isWord
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if unicode.IsSpace(r) {
			inWord = 0
		} else if inWord == 0 {
			inWord = 1
			count++
		}
		i += size
	}
	return I64(count)
}

func TextUpper(s string) string {
	hasLower := false
	for i := 0; i < len(s); i++ {
		b := s[i]
		if b >= utf8.RuneSelf {
			return strings.ToUpper(s)
		}
		hasLower = hasLower || ('a' <= b && b <= 'z')
	}
	if !hasLower {
		return s
	}
	buf := make([]byte, len(s))
	for i := 0; i < len(s); i++ {
		b := s[i]
		if 'a' <= b && b <= 'z' {
			b -= 'a' - 'A'
		}
		buf[i] = b
	}
	return unsafe.String(unsafe.SliceData(buf), len(buf))
}

func TextLower(s string) string {
	hasUpper := false
	for i := 0; i < len(s); i++ {
		b := s[i]
		if b >= utf8.RuneSelf {
			return strings.ToLower(s)
		}
		hasUpper = hasUpper || ('A' <= b && b <= 'Z')
	}
	if !hasUpper {
		return s
	}
	buf := make([]byte, len(s))
	for i := 0; i < len(s); i++ {
		b := s[i]
		if 'A' <= b && b <= 'Z' {
			b += 'a' - 'A'
		}
		buf[i] = b
	}
	return unsafe.String(unsafe.SliceData(buf), len(buf))
}
func TextTrim(s string) string  { return strings.TrimSpace(s) }
func TextContains(s, sub string) bool {
	return strings.Contains(s, sub)
}
func TextStartsWith(s, prefix string) bool { return strings.HasPrefix(s, prefix) }
func TextEndsWith(s, suffix string) bool   { return strings.HasSuffix(s, suffix) }

func TextIndexOf(s, sub string) Int {
	at := strings.Index(s, sub)
	if at < 0 {
		return I64(-1)
	}
	return I64(int64(utf8.RuneCountInString(s[:at])))
}

// TextCodeAt returns the Unicode code point at 0-based character index, or -1
// when index is out of bounds. Allocates nothing; uses a tight ASCII byte scan
// when all bytes up to index are ASCII.
func TextCodeAt(s string, index Int) Int {
	if index.Negative() || !index.Fits64() {
		return I64(-1)
	}
	want := index.AsInt64()
	if want >= int64(len(s)) {
		return I64(-1)
	}
	ascii := true
	for i := int64(0); i <= want; i++ {
		if s[i] >= utf8.RuneSelf {
			ascii = false
			break
		}
	}
	if ascii {
		return I64(int64(s[want]))
	}
	var cur int64
	for _, r := range s {
		if cur == want {
			return I64(int64(r))
		}
		cur++
	}
	return I64(-1)
}

// runeRangeByteOffsets maps clamped half-open code-point bounds [start, end)
// onto UTF-8 byte offsets in s without allocating a []rune slice.
func runeRangeByteOffsets(s string, start, end Int) (int, int) {
	if start.Negative() {
		start = I64(0)
	}
	if end.Negative() || Cmp(start, end) >= 0 {
		return 0, 0
	}
	if !start.Fits64() {
		return 0, 0
	}
	sIdx := start.AsInt64()
	if sIdx >= int64(len(s)) {
		return 0, 0
	}
	eIdx := int64(len(s))
	if end.Fits64() && end.AsInt64() < eIdx {
		eIdx = end.AsInt64()
	}
	startByte, endByte := len(s), len(s)
	var runeIdx int64
	for i := 0; i < len(s); {
		if runeIdx == sIdx {
			startByte = i
		}
		if runeIdx == eIdx {
			endByte = i
			break
		}
		if s[i] < utf8.RuneSelf {
			i++
		} else {
			_, size := utf8.DecodeRuneInString(s[i:])
			i += size
		}
		runeIdx++
	}
	if startByte >= endByte {
		return 0, 0
	}
	return startByte, endByte
}

func TextSlice(pos Pos, s string, start, end Int) string {
	sb, eb := runeRangeByteOffsets(s, start, end)
	return s[sb:eb]
}

// TextSliceFrom is text.slice with the end omitted: the end of the text.
func TextSliceFrom(pos Pos, s string, start Int) string {
	return TextSlice(pos, s, start, I64(int64(len(s))))
}

func TextReplace(pos Pos, s, old, new string) string {
	if old == "" {
		Fail(pos, "replace-empty", "text.replace old text is empty")
	}
	return strings.ReplaceAll(s, old, new)
}

// TextBetween is text.between: the text between the first from and the first
// to after it, without either; None when from or to is absent.
func TextBetween(pos Pos, raw, from, to string) Option[string] {
	if from == "" {
		Fail(pos, "replace-empty", "text.between from text is empty")
	}
	if to == "" {
		Fail(pos, "replace-empty", "text.between to text is empty")
	}
	start := strings.Index(raw, from)
	if start < 0 {
		return None[string]()
	}
	rest := raw[start+len(from):]
	end := strings.Index(rest, to)
	if end < 0 {
		return None[string]()
	}
	return Some(rest[:end])
}

// TextReplaceOnce is text.replace-once: the text with its single occurrence
// of old replaced, or a text-once failure carrying how often old occurred.
func TextReplaceOnce(pos Pos, raw, old, new string) Result[string] {
	if old == "" {
		Fail(pos, "replace-empty", "text.replace-once old text is empty")
	}
	count := strings.Count(raw, old)
	if count != 1 {
		message := "text.replace-once old text occurs " + strconv.Itoa(count) + " times"
		return Result[string]{Err: &Error{Pos: pos, Code: "text-once", Operation: "text.replace-once", Message: message, Details: map[string]string{"count": strconv.Itoa(count)}}}
	}
	return Ok(strings.Replace(raw, old, new, 1))
}

func TextSplit(pos Pos, s, sep string) *List[string] {
	if sep == "" {
		if s == "" {
			return &List[string]{Items: []string{}}
		}
		parts := make([]string, 0, min(len(s), MaxElements))
		for i := 0; i < len(s); {
			if len(parts) >= MaxElements {
				Fail(pos, "collection-limit", "text.split exceeds element limit")
			}
			if s[i] < utf8.RuneSelf {
				parts = append(parts, s[i:i+1])
				i++
			} else {
				_, size := utf8.DecodeRuneInString(s[i:])
				parts = append(parts, s[i:i+size])
				i += size
			}
		}
		return &List[string]{Items: parts}
	}
	if len(sep) == 1 {
		c := sep[0]
		first := strings.IndexByte(s, c)
		if first < 0 {
			return &List[string]{Items: []string{s}}
		}
		parts := []string{s[:first]}
		s = s[first+1:]
		for {
			if len(parts) >= MaxElements {
				Fail(pos, "collection-limit", "text.split exceeds element limit")
			}
			i := strings.IndexByte(s, c)
			if i < 0 {
				parts = append(parts, s)
				return &List[string]{Items: parts}
			}
			parts = append(parts, s[:i])
			s = s[i+1:]
		}
	}
	first := strings.Index(s, sep)
	if first < 0 {
		return &List[string]{Items: []string{s}}
	}
	parts := []string{s[:first]}
	s = s[first+len(sep):]
	for {
		if len(parts) >= MaxElements {
			Fail(pos, "collection-limit", "text.split exceeds element limit")
		}
		i := strings.Index(s, sep)
		if i < 0 {
			parts = append(parts, s)
			return &List[string]{Items: parts}
		}
		parts = append(parts, s[:i])
		s = s[i+len(sep):]
	}
}

func TextJoin(l *List[string], sep string) string {
	return strings.Join(l.Items, sep)
}

func TextToCodePoints(pos Pos, s string) *List[Int] {
	count := int64(utf8.RuneCountInString(s))
	if count > MaxElements {
		Fail(pos, "collection-limit", "text.to-code-points exceeds element limit")
	}
	items := make([]Int, 0, count)
	for _, r := range s {
		items = append(items, I64(int64(r)))
	}
	return &List[Int]{Items: items}
}

func TextFromCodePoints(pos Pos, l *List[Int]) string {
	var b strings.Builder
	for _, item := range l.Items {
		cp := item
		// Surrogate halves have no UTF-8 encoding; rune(cp) is safe past
		// these guards because cp already fits a valid code point.
		if cp.Negative() || !cp.Fits64() || cp.AsInt64() > 0x10FFFF || cp.AsInt64() >= 0xD800 && cp.AsInt64() <= 0xDFFF {
			Fail(pos, "text-code-point", "text.from-code-points code point %s is invalid", Str(cp))
		}
		b.WriteRune(rune(cp.AsInt64()))
	}
	return b.String()
}

// The #196 text editing words. repeat and the pad pair validate their
// numeric arguments as bug signals (the replace-empty law); wrap, insert,
// and remove are total — wrap adopts pdf-doc's _wrap semantics verbatim
// and insert/remove clamp like TextSlice.

func TextRepeat(pos Pos, s string, n Int) string {
	if n.Negative() {
		Fail(pos, "text-repeat-count", "text.repeat count is negative")
	}
	// A count whose result the runtime cannot allocate is out of range, not
	// a build: makeslice rejects anything past MaxAllocBytes.
	if !n.Fits64() || len(s) > 0 && uint64(n.AsInt64()) > MaxAllocBytes/uint64(len(s)) {
		Fail(pos, "text-repeat-count", "text.repeat count %s is out of range", Str(n))
	}
	if len(s) == 0 || n.IsZero() {
		return ""
	}
	return strings.Repeat(s, int(n.AsInt64()))
}

// textPad validates the shared pad contract and returns the fill prefix:
// width at or below the text's code-point length pads nothing, and the
// fill is exactly one code point so any target width stays reachable.
func textPad(pos Pos, word, s string, width Int, fill string) string {
	if width.Negative() {
		Fail(pos, "text-pad-width", "%s width is negative", word)
	}
	if utf8.RuneCountInString(fill) != 1 {
		Fail(pos, "text-pad-fill", "%s fill must be exactly one code point", word)
	}
	length := int64(utf8.RuneCountInString(s))
	if !width.Fits64() {
		Fail(pos, "text-pad-width", "%s width %s is out of range", word, Str(width))
	}
	if w := width.AsInt64(); w > length {
		// The final text is the pad plus s itself, so both sides must fit
		// the makeslice law.
		if uint64(w-length) > (MaxAllocBytes-uint64(len(s)))/uint64(len(fill)) {
			Fail(pos, "text-pad-width", "%s width %s is out of range", word, Str(width))
		}
		return strings.Repeat(fill, int(w-length))
	}
	return ""
}

func TextPadLeft(pos Pos, s string, width Int, fill string) string {
	return textPad(pos, "text.pad-left", s, width, fill) + s
}

func TextPadRight(pos Pos, s string, width Int, fill string) string {
	return s + textPad(pos, "text.pad-right", s, width, fill)
}

// TextWrap is the greedy word wrap pdf-doc's _wrap established: split on
// single spaces with empty fields skipped, a line breaks before the first
// word that no longer fits, an over-long word overflows alone, and text
// with no words wraps to one empty line. Width counts code points.
func TextWrap(pos Pos, s string, width Int) *List[string] {
	// Lines never outnumber words, so the space count bounds them before
	// anything materializes — the text.split limit.
	if int64(strings.Count(s, " "))+1 > MaxElements {
		Fail(pos, "collection-limit", "text.wrap exceeds element limit")
	}
	var maxW int64
	wideLimit := false
	if width.Negative() {
		maxW = -1
	} else if width.Fits64() {
		maxW = width.AsInt64()
	} else {
		wideLimit = true
	}
	lines := []string{}
	var cur strings.Builder
	var curLen int64
	any := false
	rest := s
	for {
		w, next, hasSpace := strings.Cut(rest, " ")
		if w != "" {
			wLen := int64(utf8.RuneCountInString(w))
			if !any {
				cur.WriteString(w)
				curLen = wLen
				any = true
			} else if wideLimit || curLen+1+wLen <= maxW {
				cur.WriteByte(' ')
				cur.WriteString(w)
				curLen += 1 + wLen
			} else {
				lines = append(lines, cur.String())
				cur.Reset()
				cur.WriteString(w)
				curLen = wLen
			}
		}
		if !hasSpace {
			break
		}
		rest = next
	}
	if any {
		lines = append(lines, cur.String())
	} else {
		lines = append(lines, "")
	}
	return &List[string]{Items: lines}
}

// TextInsert places inserted at the code-point index, 0 through the length
// inclusive (the length appends); an index outside that range fails
// text-range, the list.insert law: negatives do not count from the end.
func TextInsert(pos Pos, s string, index Int, inserted string) string {
	fail := func(length int) {
		panic(&Error{Pos: pos, Code: "text-range", Operation: "text.insert", Message: "text insert index is out of range",
			Details: map[string]string{"index": Str(index), "length": strconv.Itoa(length)}})
	}
	if index.Negative() || !index.Fits64() || index.AsInt64() > int64(len(s)) {
		fail(utf8.RuneCountInString(s))
	}
	want := index.AsInt64()
	var runeIdx int64
	atByte := -1
	for i := 0; i < len(s); {
		if runeIdx == want {
			atByte = i
			break
		}
		if s[i] < utf8.RuneSelf {
			i++
		} else {
			_, size := utf8.DecodeRuneInString(s[i:])
			i += size
		}
		runeIdx++
	}
	if atByte < 0 && runeIdx == want {
		atByte = len(s)
	}
	if atByte < 0 {
		fail(int(runeIdx))
	}
	return s[:atByte] + inserted + s[atByte:]
}

// TextRemove is TextSlice's mirror image: the same clamped half-open
// range, removed instead of kept — an empty or inverted range is a no-op.
func TextRemove(s string, start, end Int) string {
	sb, eb := runeRangeByteOffsets(s, start, end)
	if sb == eb {
		return s
	}
	return s[:sb] + s[eb:]
}

// forEachSentence walks s's sentences in order under the #218 boundary
// law: a terminator (. ! ?) closes a sentence, the closing quotes and
// brackets " ' ” ’ ) ] stay attached to it, and the next whitespace or
// the end of the text ends it — so consecutive terminators stay together
// and the whitespace between sentences is dropped. A stretch with no
// terminator runs to the next boundary; there is no abbreviation list, so
// "Dr." and "e.g." end a sentence.
func forEachSentence(s string, visit func(sentence string)) {
	start, closed := -1, false
	for i, r := range s {
		if unicode.IsSpace(r) {
			if closed {
				visit(s[start:i])
				start, closed = -1, false
			}
			continue
		}
		if start < 0 {
			start = i
		}
		switch {
		case strings.ContainsRune(".!?", r):
			closed = true
		case !strings.ContainsRune("\"'”’)]", r):
			closed = false
		}
	}
	if start >= 0 {
		visit(s[start:])
	}
}

// SentenceCount counts a text's sentences without building anything: the
// limit pre-check, made before any list materializes.
func SentenceCount(s string) int {
	count := 0
	forEachSentence(s, func(string) { count++ })
	return count
}

// TextSentences is text.sentences: the sentences as a fresh list, failing
// collection-limit past the element limit — the text.split limit.
func TextSentences(pos Pos, s string) *List[string] {
	count := SentenceCount(s)
	if int64(count) > MaxElements {
		Fail(pos, "collection-limit", "text.sentences exceeds element limit")
	}
	items := make([]string, 0, count)
	forEachSentence(s, func(sentence string) { items = append(items, sentence) })
	return &List[string]{Items: items}
}

package zhexrt

import (
	"reflect"
	"strings"
	"testing"
)

// TestRepeatAndPadFailBeforeAllocation pins the guard that keeps the Go
// runtime's makeslice law inside the words: a count or width whose result
// the runtime cannot allocate fails with the word's range code as a
// panic-and-recover diagnostic, never as a raw makeslice panic.
func TestRepeatAndPadFailBeforeAllocation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		call   func()
		code   string
		result string
	}{
		{"repeat beyond the heap", func() { TextRepeat(At("f.zhex", 1, 7), "x", I64(1<<62)) },
			"text-repeat-count", "text.repeat count 4611686018427387904 is out of range"},
		{"repeat wider than int64", func() { TextRepeat(At("f.zhex", 1, 7), "ab", Max) },
			"text-repeat-count", "text.repeat count 170141183460469231731687303715884105727 is out of range"},
		{"pad-left beyond the heap", func() { TextPadLeft(At("f.zhex", 1, 7), "x", I64(1<<62), "0") },
			"text-pad-width", "text.pad-left width 4611686018427387904 is out of range"},
		{"pad-right beyond the heap", func() { TextPadRight(At("f.zhex", 1, 7), "x", I64(1<<62), "0") },
			"text-pad-width", "text.pad-right width 4611686018427387904 is out of range"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got *Error
			func() {
				defer func() { r := recover(); got, _ = r.(*Error) }()
				tc.call()
			}()
			if got == nil {
				t.Fatalf("wanted a %s failure, got none (a raw panic was swallowed)", tc.code)
			}
			if got.Code != tc.code || got.Message != tc.result {
				t.Fatalf("got %s: %q, want %s: %q", got.Code, got.Message, tc.code, tc.result)
			}
		})
	}
}

// TestRepeatAndPadHappyPaths pins that the guard leaves ordinary use alone:
// zero counts, empty texts, and exact-length pads keep their #196 results.
func TestRepeatAndPadHappyPaths(t *testing.T) {
	if got := TextRepeat(At("f.zhex", 1, 1), "ab", I64(3)); got != "ababab" {
		t.Fatalf(`TextRepeat("ab", 3) = %q`, got)
	}
	if got := TextRepeat(At("f.zhex", 1, 1), "ab", I64(0)); got != "" {
		t.Fatalf(`TextRepeat("ab", 0) = %q`, got)
	}
	if got := TextRepeat(At("f.zhex", 1, 1), "", I64(1<<62)); got != "" {
		t.Fatalf(`TextRepeat("", 1<<62) = %q`, got)
	}
	if got := TextPadLeft(At("f.zhex", 1, 1), "7", I64(3), "."); got != "..7" {
		t.Fatalf(`TextPadLeft("7", 3, ".") = %q`, got)
	}
	if got := TextPadRight(At("f.zhex", 1, 1), "abc", I64(3), "0"); got != "abc" {
		t.Fatalf(`TextPadRight("abc", 3, "0") = %q`, got)
	}
}

func TestQuote(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"ok", `"ok"`},
		{"a\nb", `"a\nb"`},
		{"q\"x", `"q\"x"`},
	} {
		if got := Quote(tc.in); got != tc.want {
			t.Errorf("Quote(%q) = %s, want %s", tc.in, got, tc.want)
		}
	}
}

func TestBoolString(t *testing.T) {
	if BoolString(true) != "true" || BoolString(false) != "false" {
		t.Fatal("BoolString mismatch")
	}
}

func TestTextSliceInsertRemoveEdgeCases(t *testing.T) {
	pos := At("t.zhex", 1, 1)
	for _, tc := range []struct {
		s          string
		start, end Int
		wantSlice  string
		wantRemove string
	}{
		{"abcdef", I64(1), I64(4), "bcd", "aef"},
		{"abcdef", I64(-5), I64(2), "ab", "cdef"},
		{"abcdef", I64(2), I64(100), "cdef", "ab"},
		{"abcdef", I64(4), I64(2), "", "abcdef"},
		{"abcdef", I64(0), I64(-1), "", "abcdef"},
		{"abcdef", Max, Max, "", "abcdef"},
		{"abcdef", Min, Max, "abcdef", ""},
		{"héllo🌍!", I64(1), I64(6), "éllo🌍", "h!"},
		{"héllo🌍!", I64(5), I64(7), "🌍!", "héllo"},
		{"héllo🌍!", I64(7), I64(10), "", "héllo🌍!"},
		{"", I64(0), I64(5), "", ""},
	} {
		if got := TextSlice(pos, tc.s, tc.start, tc.end); got != tc.wantSlice {
			t.Errorf("TextSlice(%q, %s, %s) = %q, want %q", tc.s, Str(tc.start), Str(tc.end), got, tc.wantSlice)
		}
		if got := TextRemove(tc.s, tc.start, tc.end); got != tc.wantRemove {
			t.Errorf("TextRemove(%q, %s, %s) = %q, want %q", tc.s, Str(tc.start), Str(tc.end), got, tc.wantRemove)
		}
	}
	if allocs := testing.AllocsPerRun(100, func() {
		if TextSlice(pos, "hello world from zhex", I64(6), I64(11)) != "world" {
			t.Fatal("mismatch")
		}
	}); allocs != 0 {
		t.Fatalf("TextSlice allocated %v times, want 0", allocs)
	}
	if got := TextInsert(pos, "héllo🌍", I64(0), "["); got != "[héllo🌍" {
		t.Fatalf("TextInsert(0) = %q", got)
	}
	if got := TextInsert(pos, "héllo🌍", I64(2), "!"); got != "hé!llo🌍" {
		t.Fatalf("TextInsert(2) = %q", got)
	}
	if got := TextInsert(pos, "héllo🌍", I64(6), "]"); got != "héllo🌍]" {
		t.Fatalf("TextInsert(end) = %q", got)
	}
	for _, bad := range []Int{I64(-1), I64(7), Max} {
		var got *Error
		func() {
			defer func() { got, _ = recover().(*Error) }()
			TextInsert(pos, "héllo🌍", bad, "x")
		}()
		if got == nil || got.Code != "text-range" || got.Details["length"] != "6" {
			t.Fatalf("TextInsert(%s) err = %+v, want text-range with length 6", Str(bad), got)
		}
	}
}

func TestTextWrapEdgeCasesAndLinear(t *testing.T) {
	pos := At("t.zhex", 1, 1)
	for _, tc := range []struct {
		s     string
		width Int
		want  []string
	}{
		{"", I64(10), []string{""}},
		{"   ", I64(10), []string{""}},
		{"  a   bb  ccc ", I64(4), []string{"a bb", "ccc"}},
		{"héllo wörld", I64(5), []string{"héllo", "wörld"}},
		{"a b c", I64(0), []string{"a", "b", "c"}},
		{"a b c", I64(-5), []string{"a", "b", "c"}},
		{"a b c", Max, []string{"a b c"}},
	} {
		got := TextWrap(pos, tc.s, tc.width).Items
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("TextWrap(%q, %s) = %v, want %v", tc.s, Str(tc.width), got, tc.want)
		}
	}
	// Many words on one wide line must stay fast (O(n), not O(n^2)).
	wide := strings.Repeat("ab ", 20000)
	got := TextWrap(pos, wide, I64(100000)).Items
	if len(got) != 1 || len(got[0]) != 20000*3-1 {
		t.Fatalf("wide wrap produced %d line(s) of len %d", len(got), len(got[0]))
	}
}

func TestTextWordCountMatchesStringsFields(t *testing.T) {
	cases := []string{
		"",
		" ",
		"\t\n\v\f\r ",
		"hello",
		"  hello  ",
		"a b c",
		"a\tb\nc\vd\fe\rf",
		"  one   two\t\tthree\n\nfour  ",
		"\u0085",
		"\u00a0",
		"\u1680",
		"\u2000",
		"\u200a",
		"\u2028",
		"\u2029",
		"\u202f",
		"\u205f",
		"\u3000",
		"a\u00a0b\u3000c",
		"café\u2000naïve\u0085日本語\u3000🌍",
		"aé",
		"éa",
		"\xff",
		"a\xffb",
		"a \xff b",
		"\xff\xfe\xfd",
		"  \u3000 leading\tand\u00a0trailing \u2028 ",
	}
	for _, s := range cases {
		want := I64(int64(len(strings.Fields(s))))
		if got := TextWordCount(s); got != want {
			t.Errorf("TextWordCount(%q) = %s, want %s", s, Str(got), Str(want))
		}
	}
	// Exhaustive parity with strings.Fields across every valid Unicode code point.
	for r := rune(0); r <= 0x10FFFF; r++ {
		if r >= 0xD800 && r <= 0xDFFF {
			continue
		}
		s := "a" + string(r) + "b"
		want := I64(int64(len(strings.Fields(s))))
		if got := TextWordCount(s); got != want {
			t.Fatalf("TextWordCount(%q) (U+%04X) = %s, want %s", s, r, Str(got), Str(want))
		}
	}
	// Zero allocations on both ASCII and Unicode inputs.
	ascii := "  the quick brown fox\tjumps over\nthe lazy dog  "
	if allocs := testing.AllocsPerRun(100, func() {
		if TextWordCount(ascii) != I64(9) {
			t.Fatal("mismatch")
		}
	}); allocs != 0 {
		t.Fatalf("TextWordCount(ASCII) allocated %v times, want 0", allocs)
	}
	uni := "café\u00a0naïve\u3000日本語 🌍\u2000zhex"
	if allocs := testing.AllocsPerRun(100, func() {
		if TextWordCount(uni) != I64(5) {
			t.Fatal("mismatch")
		}
	}); allocs != 0 {
		t.Fatalf("TextWordCount(Unicode) allocated %v times, want 0", allocs)
	}
}

var textWordCountSink Int

func BenchmarkTextWordCountASCII(b *testing.B) {
	s := strings.Repeat("the quick brown fox jumps over the lazy dog\n", 100)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		textWordCountSink = TextWordCount(s)
	}
}

func BenchmarkTextWordCountUnicode(b *testing.B) {
	s := strings.Repeat("café\u00a0naïve\u3000日本語 🌍\u2000zhex ", 100)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		textWordCountSink = TextWordCount(s)
	}
}

func TestTextUpperLowerParityAndZeroAlloc(t *testing.T) {
	cases := []string{
		"",
		"ABC123!@#",
		"abc123!@#",
		"Hello, World! 42",
		"already UPPER",
		"already lower",
		"café naïve ß İ i",
		"ASCII then é",
		"é then ASCII",
	}
	for _, s := range cases {
		if got, want := TextUpper(s), strings.ToUpper(s); got != want {
			t.Errorf("TextUpper(%q) = %q, want %q", s, got, want)
		}
		if got, want := TextLower(s), strings.ToLower(s); got != want {
			t.Errorf("TextLower(%q) = %q, want %q", s, got, want)
		}
	}
	if allocs := testing.AllocsPerRun(100, func() {
		if TextUpper("ALREADY_UPPER_123") != "ALREADY_UPPER_123" {
			t.Fatal("mismatch")
		}
		if TextLower("already_lower_123") != "already_lower_123" {
			t.Fatal("mismatch")
		}
	}); allocs != 0 {
		t.Fatalf("unchanged ASCII TextUpper/TextLower allocated %v times, want 0", allocs)
	}
}

func TestTextSplitParityAndLimit(t *testing.T) {
	pos := At("split.zhex", 1, 1)
	for _, tc := range []struct{ s, sep string }{
		{"", ""},
		{"abc", ""},
		{"héllo🌍", ""},
		{"", ","},
		{",", ","},
		{",,", ","},
		{"a,b,c", ","},
		{"a,b,", ","},
		{"no-sep-here", ","},
		{"ababa", "aba"},
		{"a::b::::c", "::"},
		{"héllo::🌍", "::"},
	} {
		got := TextSplit(pos, tc.s, tc.sep).Items
		want := strings.Split(tc.s, tc.sep)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("TextSplit(%q, %q) = %#v, want %#v", tc.s, tc.sep, got, want)
		}
	}

	// Exact MaxElements succeeds; MaxElements+1 fails collection-limit.
	atLimit := strings.Repeat(",", MaxElements-1)
	if got := len(TextSplit(pos, atLimit, ",").Items); got != MaxElements {
		t.Fatalf("at limit len = %d, want %d", got, MaxElements)
	}
	overLimit := strings.Repeat(",", MaxElements)
	if err := catchFail(t, "TextSplit over limit", func() { TextSplit(pos, overLimit, ",") }); err.Code != "collection-limit" {
		t.Fatalf("over limit err = %+v", err)
	}
	overEmpty := strings.Repeat("a", MaxElements+1)
	if err := catchFail(t, "TextSplit empty over limit", func() { TextSplit(pos, overEmpty, "") }); err.Code != "collection-limit" {
		t.Fatalf("over empty limit err = %+v", err)
	}
}

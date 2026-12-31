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

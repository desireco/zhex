package lang

import (
	"strings"
	"testing"
)

// compileNative is the emission seam's test helper: check a program and
// return its Go source (or the checker/fence error).
func compileNative(t *testing.T, source string) (string, error) {
	t.Helper()
	return CompileNativeSource("native.zhex", source, nil)
}

// TestNativeEmitsReadableGo pins the artifact's shape: a word becomes a
// Go function with a concrete signature, arithmetic names the zhexrt
// operations, and the entry runs through zhexrt.Run — the readable-output
// acceptance criterion of #185.
func TestNativeEmitsReadableGo(t *testing.T) {
	source := "word double(n: Int) -> Int\n    n * 2\n\nprint(int.to-string(double(21)))\n"
	goSource, err := compileNative(t, source)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"func double(n zhexrt.Int, __site zhexrt.Pos) zhexrt.Int {",
		"zhexrt.Mul(_",
		"zhexrt.Print(_",
		"func main() {\n\tzhexrt.Run(zhexMain)\n}",
		"zhexrt.EnterWord(",
	} {
		if !strings.Contains(goSource, want) {
			t.Fatalf("emitted Go misses %q:\n%s", want, goSource)
		}
	}
}

// TestNativeFenceNamesTheConstruct: out-of-subset constructs fail with
// the pinned not-available-in-build code and a diagnostic naming them.
func TestNativeFenceNamesTheConstruct(t *testing.T) {
	for _, tc := range []struct{ name, source, construct string }{
		{"json.decode", "type C = record\n    n: Int\nlet c = json.decode(\"{\\\"n\\\": 1}\", C(0)) try\n", "json.decode"},
		{"xml.decode", "type C = record\n    n: Int\nlet c = xml.decode(\"<c n=\\\"1\\\"/>\", C(0)) try\n", "xml.decode"},
		{"temporal words", "let t = date.new(2026, 1, 1)\n", "date.new"},
		{"free space", "let free = file.free-space(\".\") try\n", "file.free-space"},
		{"generic choices", "type Maybe<T> = choice\n    None\n    Some(value: T)\nlet m = Maybe.Some(1)\n", "generic choice"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := compileNative(t, tc.source)
			if err == nil {
				t.Fatalf("%s compiled; expected a not-available-in-build fence", tc.name)
			}
			if !strings.Contains(err.Error(), "not available in this build") || !strings.Contains(err.Error(), tc.construct) {
				t.Fatalf("fence mismatch: %v", err)
			}
		})
	}
}

// TestNativeCheckerErrorsPassThrough: a type error renders exactly as
// run's, before any Go is produced.
func TestNativeCheckerErrorsPassThrough(t *testing.T) {
	_, err := compileNative(t, "print(a-b)\n")
	if err == nil || !strings.Contains(err.Error(), `native.zhex:1:7: unknown name "a-b"`) {
		t.Fatalf("err = %v", err)
	}
}

// TestNativeInlineFlowEmitsTheBlockShapes pins the one-line flow's Go: the
// try step keeps its unwrap-and-return (the backend once dropped a try flow
// step), the steps thread through calls, and a word-tail pipe assigns the
// word's result — the same emission the block form produces (#240).
func TestNativeInlineFlowEmitsTheBlockShapes(t *testing.T) {
	source := "word double(n: Int) -> Int\n    n + n\nlet n = \"42\" |> text.to-int try |> double\nword tail() -> Int\n    4 |> double\nprint(int.to-string(n + tail()))\n"
	goSource, err := compileNative(t, source)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"zhexrt.ToInt(",      // the try step's fallible call
		".Err != nil {",      // its unwrap propagates before the next step
		".Value",             // the unwrapped success threads into double
		"n = double(",        // the let-bound pipe's last step assigns n
		"zhexrt.I64(4)",      // the word-tail pipe's seed
		"__result = double(", // the tail pipe's step assigns the word result
	} {
		if !strings.Contains(goSource, want) {
			t.Fatalf("emitted Go misses %q:\n%s", want, goSource)
		}
	}
	// Exactly one unwrap: the single try step, not one per pipe.
	if got := strings.Count(goSource, ".Err != nil {"); got != 1 {
		t.Fatalf("unwrap count = %d, want 1:\n%s", got, goSource)
	}
}

// TestNativeLoopLabelsOnlyWhenNeeded: Go rejects unused labels, so loops with
// no break/continue stay unlabeled, while a loop holding a match-arm
// break/continue gets a label that the emitted control statement targets.
func TestNativeLoopLabelsOnlyWhenNeeded(t *testing.T) {
	plain := "var n = 0\nwhile n < 2\n    n = n + 1\nfor i in range(0, 2)\n    print(int.to-string(i))\nlet xs = [1]\nfor x in xs\n    print(int.to-string(x))\nfor line in file.stream(\"x\")\n    print(line)\n"
	goSource, err := compileNative(t, plain)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(goSource, "__zhexLoop") {
		t.Fatalf("loops without break/continue must stay unlabeled:\n%s", goSource)
	}
	labeled := "var n = 0\nwhile n < 5\n    n = n + 1\n    match Option.Some(n)\n        case Option.Some(v)\n            if v == 3\n                break\n        case Option.None\n            print(\"none\")\nprint(int.to-string(n))\n"
	goSource, err = compileNative(t, labeled)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"__zhexLoop1:", "break __zhexLoop1"} {
		if !strings.Contains(goSource, want) {
			t.Fatalf("emitted Go misses %q:\n%s", want, goSource)
		}
	}
}

func TestNativeRecursiveDefaultsFence(t *testing.T) {
	for _, source := range []string{
		"word recur(n: Int = recur()) -> Int\n    n\nprint(recur())\n",
		"word recur(n: Int, other: Int = recur(1)) -> Int\n    other\nlet f = recur(_)\nprint(f(1))\n",
	} {
		_, err := compileNative(t, source)
		if err == nil || !strings.Contains(err.Error(), "recursive word defaults is not available in this build") {
			t.Fatalf("expected positioned recursive-default fence, got %v", err)
		}
	}
}

// One program must always generate the same Go source. The embedded sources
// are keyed by path in a map, whose iteration order changes from run to run.
func TestNativeEmissionIsDeterministic(t *testing.T) {
	entry := "use a\nuse b\nuse c\n\nprint(a.one() + b.two() + c.three())\n"
	resolve := mapResolver(map[string]string{
		"a.zhex": "word one() -> Int\n    1\n",
		"b.zhex": "word two() -> Int\n    2\n",
		"c.zhex": "word three() -> Int\n    3\n",
	})
	first, err := CompileNativeSource("entry.zhex", entry, resolve)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 30; i++ {
		again, err := CompileNativeSource("entry.zhex", entry, resolve)
		if err != nil {
			t.Fatal(err)
		}
		if again != first {
			t.Fatalf("emission is not deterministic:\n%s\n---\n%s", first, again)
		}
	}
	// The sources follow their paths, the entry last.
	last := -1
	for _, path := range []string{"a.zhex", "b.zhex", "c.zhex", "entry.zhex"} {
		at := strings.Index(first, "zhexrt.Sources[\""+path+"\"]")
		if at <= last {
			t.Fatalf("sources are not listed by path:\n%s", first)
		}
		last = at
	}
}

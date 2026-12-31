package lang

import (
	"strings"
	"testing"
)

func TestEffectsEnvIsolationWithGuardedCopies(t *testing.T) {
	// Ensure guarding empty body/otherwise/handler copies still isolates
	// bindings in non-empty branches and catch handlers.
	src := strings.Join([]string{
		"word parse(s: String) -> Int",
		"    let x = text.to-int(s) catch problem",
		"        let _ = error.code(problem)",
		"        0",
		"    if x > 0",
		"        let n = text.to-int(s) try",
		"        return n",
		"    x",
		"",
		"print(parse(\"42\") try)",
		"",
	}, "\n")
	var out strings.Builder
	if err := Run("t.zhex", src, strings.NewReader(""), &out); err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if out.String() != "42\n" {
		t.Fatalf("got %q, want 42\\n", out.String())
	}
}

func TestPassedScopeIsolationWithGuardedCopies(t *testing.T) {
	// `if ... is Option.Some(double)` shadows `double` inside `if` body only,
	// not in `else` or after the `if`, where bare `double` remains a word value.
	src := strings.Join([]string{
		"word double(n: Int) -> Int",
		"    n * 2",
		"",
		"word run(opt: Option<Int>) -> Int",
		"    if opt is Option.Some(double)",
		"        double + 1",
		"    else",
		"        let ys = list.map([1, 2], double)",
		"        ys[1] try",
		"",
		"print(run(Option.Some(10)) try)",
		"print(run(Option.None) try)",
		"",
	}, "\n")
	var out strings.Builder
	if err := Run("t.zhex", src, strings.NewReader(""), &out); err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if out.String() != "11\n4\n" {
		t.Fatalf("got %q, want 11\\n4\\n", out.String())
	}
}

func TestParserCallArgumentsLazyNamesAndCheckDepth(t *testing.T) {
	// Positional-only call leaves argNames/argNamePos nil.
	p, err := parse("t.zhex", "f(1, 2, 3)\n")
	if err != nil {
		t.Fatalf("parse positional: %v", err)
	}
	call := p.body[0].expr
	if call.argNames != nil || call.argNamePos != nil {
		t.Fatalf("positional call allocated argNames=%v argNamePos=%v", call.argNames, call.argNamePos)
	}
	if len(call.args) != 3 {
		t.Fatalf("positional args len = %d, want 3", len(call.args))
	}

	// Mixed positional + named call pads leading empty names and positions.
	p, err = parse("t.zhex", "f(1, 2, third: 3, fourth: 4,)\n")
	if err != nil {
		t.Fatalf("parse mixed: %v", err)
	}
	call = p.body[0].expr
	wantNames := []string{"", "", "third", "fourth"}
	if len(call.argNames) != len(wantNames) || len(call.argNamePos) != len(wantNames) {
		t.Fatalf("argNames=%v argNamePos=%v", call.argNames, call.argNamePos)
	}
	for i, want := range wantNames {
		if call.argNames[i] != want {
			t.Errorf("argNames[%d] = %q, want %q", i, call.argNames[i], want)
		}
	}
	if call.argNamePos[2].column != 9 || call.argNamePos[3].column != 19 {
		t.Errorf("unexpected argNamePos: %+v", call.argNamePos)
	}

	// Deep nesting still triggers CodeNestingLimit.
	deep := "let x = " + strings.Repeat("1 + ", 260) + "1\n"
	_, err = parse("t.zhex", deep)
	if err == nil {
		t.Fatal("expected nesting limit error")
	}
	info, ok := UnwrapDiagnostic(err)
	if !ok || Code(info.Code) != CodeNestingLimit {
		t.Fatalf("got %v, want %s", err, CodeNestingLimit)
	}
}

func TestInspectTypeErrorReusesParsedAST(t *testing.T) {
	src := strings.Join([]string{
		"const BASE = 10",
		"word add(a: Int, b: Int) -> Int",
		"    a + b",
		"let ok = add(1, 2)",
		"let bad = add(1, \"nope\")",
		"",
	}, "\n")
	info, err := Inspect("t.zhex", src, nil)
	if err == nil {
		t.Fatal("expected type error")
	}
	if info == nil || info.checked || info.program == nil {
		t.Fatalf("expected unchecked FileInfo with parsed program, got %+v", info)
	}
	syms := info.Symbols()
	if len(syms) != 2 || syms[0].Name != "add" && syms[1].Name != "add" {
		t.Fatalf("unexpected symbols: %+v", syms)
	}
	// Parse error still returns nil program with non-nil FileInfo.
	info2, err2 := Inspect("t.zhex", "let x = (\n", nil)
	if err2 == nil || info2 == nil || info2.program != nil || info2.checked {
		t.Fatalf("unexpected parse error Inspect result: info=%+v err=%v", info2, err2)
	}
}

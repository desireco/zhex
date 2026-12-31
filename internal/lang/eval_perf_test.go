package lang

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestEvalArgStackNoAliasingAtEscapeSites(t *testing.T) {
	src := strings.Join([]string{
		"type Pair = choice",
		"    Two(a: Int, b: String)",
		"    Empty",
		"",
		"word add(a: Int, b: Int) -> Int",
		"    a + b",
		"",
		"word bump(n: Int) -> Int",
		"    add(n, 1)",
		"",
		"word nested(n: Int) -> Int",
		"    if n <= 0",
		"        1",
		"    else",
		"        add(nested(n - 1), bump(n))",
		"",
		"word with-default(a: Int, b: Int = nested(6)) -> Int",
		"    add(a, b)",
		"",
		"word defer-check(out: List<String>) -> Unit",
		"    for i in range(0, 5)",
		"        defer list.append(out, $\"d-{i}-{bump(i)}\")",
		"        let _ = nested(5)",
		"    pass",
		"",
		"word fail-on(n: Int) -> Int",
		"    if n == 2",
		"        fail(\"boom\", \"two\")",
		"    n * 10",
		"",
		"word call-add-fail(i: Int) -> Int",
		"    add(i, fail-on(i) try)",
		"",
		"word main()",
		"    # 1. choiceValue escape inside loop",
		"    let pairs: List<Pair> = []",
		"    for i in range(0, 10)",
		"        let p = Pair.Two(i, $\"v-{i}\")",
		"        let _ = add(i * 100, i * 200)",
		"        list.append(pairs, p)",
		"    var pair-sum = 0",
		"    var pair-ok = true",
		"    for i in range(0, 10)",
		"        match pairs[i] try",
		"            case Pair.Two(a, b)",
		"                pair-sum += a",
		"                if b != $\"v-{i}\"",
		"                    pair-ok = false",
		"            case Pair.Empty",
		"                pair-ok = false",
		"    print($\"pairs:{pair-sum}:{value.show(pair-ok)}\")",
		"",
		"    # 2. partialValue escape inside loop",
		"    let fns: List<(Int) -> Int> = []",
		"    for i in range(0, 8)",
		"        let f = add(i, _)",
		"        let _ = nested(5)",
		"        list.append(fns, f)",
		"    var fn-sum = 0",
		"    for i in range(0, 8)",
		"        let f = fns[i] try",
		"        fn-sum += f(10)",
		"    print($\"partials:{fn-sum}\")",
		"",
		"    # 3. defer argument capture across argStack reuse",
		"    let log: List<String> = []",
		"    defer-check(log)",
		"    print(text.join(log, \",\"))",
		"",
		"    # 4. deep nested calls + default evaluating nested calls (argStack growth)",
		"    print($\"default:{with-default(100)}\")",
		"",
		"    # 5. callbacks with nested calls",
		"    let mapped = list.map([1, 2, 3, 4], nested)",
		"    print(text.join(list.map(mapped, int.to-string), \",\"))",
		"",
		"    # 6. error unwinding during argument evaluation",
		"    var err-sum = 0",
		"    for i in range(0, 5)",
		"        let v = call-add-fail(i) catch -1",
		"        err-sum += v",
		"    print($\"err:{err-sum}\")",
		"",
		"    # 7. flow steps with choices and nested calls",
		"    let flowed = flow 5",
		"        add(10)",
		"        bump",
		"    print($\"flow:{flowed}\")",
		"",
	}, "\n")
	var out bytes.Buffer
	if err := Run("t.zhex", src, strings.NewReader(""), &out); err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	want := strings.Join([]string{
		"pairs:45:true",
		"partials:108",
		"d-4-5,d-3-4,d-2-3,d-1-2,d-0-1",
		"default:128",
		"3,6,10,15",
		"err:87",
		"flow:16",
		"",
	}, "\n")
	if out.String() != want {
		t.Fatalf("output mismatch:\ngot:\n%s\nwant:\n%s", out.String(), want)
	}
}

type testPrintWriter struct {
	buf      bytes.Buffer
	flushes  int
	short    bool
	writeErr error
	flushErr error
}

func (w *testPrintWriter) Write(p []byte) (int, error) {
	if w.writeErr != nil {
		return 0, w.writeErr
	}
	w.buf.Write(p)
	if w.short && len(p) > 0 {
		return len(p) - 1, nil
	}
	return len(p), nil
}

func (w *testPrintWriter) Flush() error {
	w.flushes++
	return w.flushErr
}

func TestPrintScratchBufferAndWriterContracts(t *testing.T) {
	big := strings.Repeat("é", 25000) // > 64KB UTF-8
	src := "print(\"\")\nprint(\"hello café\")\nprint(text.repeat(\"é\", 25000))\nprint(\"after\")\n"
	w := &testPrintWriter{}
	if err := Run("t.zhex", src, strings.NewReader(""), w); err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	want := "\nhello café\n" + big + "\nafter\n"
	if w.buf.String() != want {
		t.Fatalf("output mismatch (len got %d, want %d)", w.buf.Len(), len(want))
	}
	if w.flushes != 4 {
		t.Fatalf("flushes = %d, want 4", w.flushes)
	}

	// Short write fails with CodeConsoleOutput.
	wShort := &testPrintWriter{short: true}
	err := Run("t.zhex", "print(\"hi\")\n", strings.NewReader(""), wShort)
	info, ok := UnwrapDiagnostic(err)
	if !ok || Code(info.Code) != CodeConsoleOutput {
		t.Fatalf("short write got %v, want %s", err, CodeConsoleOutput)
	}

	// Write error fails with CodeConsoleOutput.
	wErr := &testPrintWriter{writeErr: errors.New("broken pipe")}
	err = Run("t.zhex", "print(\"hi\")\n", strings.NewReader(""), wErr)
	info, ok = UnwrapDiagnostic(err)
	if !ok || Code(info.Code) != CodeConsoleOutput {
		t.Fatalf("write error got %v, want %s", err, CodeConsoleOutput)
	}

	// Flush error fails with CodeConsoleOutput.
	wFlushErr := &testPrintWriter{flushErr: errors.New("flush failed")}
	err = Run("t.zhex", "print(\"hi\")\n", strings.NewReader(""), wFlushErr)
	info, ok = UnwrapDiagnostic(err)
	if !ok || Code(info.Code) != CodeConsoleOutput {
		t.Fatalf("flush error got %v, want %s", err, CodeConsoleOutput)
	}
}

func TestPreResolvedBuiltinDispatchCoverage(t *testing.T) {
	loopOnly := map[string]bool{
		"range": true, "file.stream": true, "console.lines": true,
	}
	for _, name := range hostWords {
		if loopOnly[name] {
			continue
		}
		if id := lookupBuiltinID(name); id == builtinUnresolved {
			t.Errorf("host word %q resolved to builtinUnresolved", name)
		}
	}

	// Checked calls carry pre-resolved builtinOp, builtinHasDefaults, and builtinUnwrapChecked.
	src := strings.Join([]string{
		"let xs: List<Int> = []",
		"list.append(xs, 1)",
		"let a = list.append(xs, 2) try",
		"let b = text.upper(\"hi\")",
		"print(b)",
		"print(list.length(a))",
		"",
	}, "\n")
	prog, err := Compile("t.zhex", src)
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}
	// Statement 1: unchecked list.append -> builtinListAppend, builtinUnwrapChecked=true
	call1 := prog.body[1].expr
	if call1.builtinOp != builtinListAppend || !call1.builtinUnwrapChecked || call1.builtinHasDefaults {
		t.Errorf("unchecked list.append: op=%d unwrap=%v defaults=%v", call1.builtinOp, call1.builtinUnwrapChecked, call1.builtinHasDefaults)
	}
	// Statement 2: checked list.append try -> builtinListAppend, builtinUnwrapChecked=false
	call2 := prog.body[2].expr.left
	if call2.builtinOp != builtinListAppend || call2.builtinUnwrapChecked {
		t.Errorf("checked list.append: op=%d unwrap=%v", call2.builtinOp, call2.builtinUnwrapChecked)
	}
	// Statement 3: text.upper -> builtinTextUpper
	call3 := prog.body[3].expr
	if call3.builtinOp != builtinTextUpper || call3.builtinUnwrapChecked || call3.builtinHasDefaults {
		t.Errorf("text.upper: op=%d unwrap=%v defaults=%v", call3.builtinOp, call3.builtinUnwrapChecked, call3.builtinHasDefaults)
	}
	// Statement 4: print -> builtinPrint
	call4 := prog.body[4].expr
	if call4.builtinOp != builtinPrint || call4.builtinUnwrapChecked || call4.builtinHasDefaults {
		t.Errorf("print: op=%d unwrap=%v defaults=%v", call4.builtinOp, call4.builtinUnwrapChecked, call4.builtinHasDefaults)
	}
}

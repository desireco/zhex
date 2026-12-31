package lang

import (
	"bytes"
	"errors"
	"os"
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

func TestEvalHotLoopOpsCallFastAndArrayPlain(t *testing.T) {
	src := strings.Join([]string{
		"word scalar-only(n: Int, flag: Bool) -> Int",
		"    var acc = 0",
		"    for i in range(0, n)",
		"        if flag and i == 3",
		"            continue",
		"        acc += i",
		"    acc",
		"",
		"word with-text(n: Int, prefix: String = \"v\") -> String",
		"    prefix + \":\" + n",
		"",
		"word main()",
		"    # 1. scalar-only + callFast",
		"    print(scalar-only(6, true))",
		"    # 2. explicit step 1, negative bounds, MaxInt64 boundary, >64-bit i128 range",
		"    var neg-sum = 0",
		"    for i in range(-3, 3, 1)",
		"        neg-sum += i",
		"    print(neg-sum)",
		"    var hi-count = 0",
		"    let max64 = 9223372036854775807",
		"    for i in range(max64 - 2, max64)",
		"        hi-count += 1",
		"    print(hi-count)",
		"    var wide-count = 0",
		"    for i in range(max64 + 1, max64 + 4)",
		"        wide-count += 1",
		"    print(wide-count)",
		"    # 3. 2D, 4D, and 5D plain array reads/writes (stack buf & heap fallback)",
		"    let a2 = array.new([3, 4], 0)",
		"    for r in range(0, 3)",
		"        for c in range(0, 4)",
		"            a2[r, c] = r * 10 + c",
		"    print(a2[2, 3])",
		"    let a4 = array.new([2, 2, 2, 2], 0)",
		"    a4[1, 0, 1, 1] = 77",
		"    print(a4[1, 0, 1, 1])",
		"    let a5 = array.new([2, 2, 2, 2, 2], 0)",
		"    a5[1, 1, 0, 1, 0] = 99",
		"    print(a5[1, 1, 0, 1, 0])",
		"    # 4. checked array index still yields Result",
		"    let bad = a2[9, 0] catch -1",
		"    print(bad)",
		"    # 5. pointer-slot word with default and named arg",
		"    print(with-text(5))",
		"    print(with-text(5, prefix: \"k\"))",
		"",
	}, "\n")
	prog, err := Compile("hot.zhex", src)
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}
	var scalarWord, textWord, mainWord *word
	for _, w := range prog.words {
		switch w.name {
		case "scalar-only":
			scalarWord = w
		case "with-text":
			textWord = w
		case "main":
			mainWord = w
		}
	}
	if scalarWord == nil || scalarWord.hasPtrSlots {
		t.Fatalf("scalar-only hasPtrSlots = %v, want false", scalarWord != nil && scalarWord.hasPtrSlots)
	}
	if textWord == nil || !textWord.hasPtrSlots {
		t.Fatalf("with-text hasPtrSlots = %v, want true", textWord != nil && textWord.hasPtrSlots)
	}
	// First statement in main is print(scalar-only(6, true)): inner call must have callFast=true.
	innerCall := mainWord.body[0].expr.args[0]
	if !innerCall.callFast {
		t.Fatalf("scalar-only(6, true) callFast = false, want true")
	}
	// Last two print statements call with-text with omitted default and named arg: callFast must be false.
	nBody := len(mainWord.body)
	if mainWord.body[nBody-2].expr.args[0].callFast {
		t.Fatalf("with-text(5) callFast = true, want false (omitted default)")
	}
	if mainWord.body[nBody-1].expr.args[0].callFast {
		t.Fatalf("with-text(5, prefix: \"k\") callFast = true, want false (named arg)")
	}
	var out bytes.Buffer
	if err := prog.Run(strings.NewReader(""), &out); err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	want := "12\n-3\n2\n3\n23\n77\n99\n-1\nv:5\nk:5\n"
	if out.String() != want {
		t.Fatalf("output mismatch:\ngot:\n%s\nwant:\n%s", out.String(), want)
	}
}

func TestFindDottedNamesAndXMLIntegerForm(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"List<http.Request, json.Value>", []string{"http.Request", "json.Value"}},
		{"a.b.c", []string{"a.b"}},
		{"a..b", nil},
		{"foo_1-2.bar_3-4", []string{"foo_1-2.bar_3-4"}},
		{"plain", nil},
		{".leading", nil},
		{"trailing.", nil},
	}
	for _, tc := range cases {
		got := findDottedNames(tc.in)
		if len(got) != len(tc.want) {
			t.Fatalf("findDottedNames(%q) = %v, want %v", tc.in, got, tc.want)
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Fatalf("findDottedNames(%q) = %v, want %v", tc.in, got, tc.want)
			}
		}
	}

	intCases := []struct {
		in   string
		want bool
	}{
		{"0", true},
		{"+42", true},
		{"-9999999999999999999999999999999999999999999", true},
		{"", false},
		{"+", false},
		{"-", false},
		{"12a", false},
		{"1.0", false},
		{" 1", false},
	}
	for _, tc := range intCases {
		if got := isXMLIntegerForm(tc.in); got != tc.want {
			t.Fatalf("isXMLIntegerForm(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestFileNextLineLongLinesAndChompEdgeCases(t *testing.T) {
	dir := t.TempDir()
	longASCII := strings.Repeat("a", 10000)
	longUTF8 := strings.Repeat("é", 4000)
	content := "first\r\nsecond\n\n" + longASCII + "\r\n" + longUTF8 + "\nlast-with-cr\r"
	path := dir + "/lines.txt"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := openFile(position{file: "t.zhex", line: 1, column: 1}, path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.close()
	want := []string{"first", "second", "", longASCII, longUTF8, "last-with-cr\r"}
	for i, w := range want {
		got, ok, err := f.nextLine(position{file: "t.zhex", line: 1, column: 1})
		if err != nil || !ok {
			t.Fatalf("line %d: got (%q, %v, %v), want %q", i, got, ok, err, w)
		}
		if got != w {
			t.Fatalf("line %d: len got %d want %d", i, len(got), len(w))
		}
	}
	if _, ok, err := f.nextLine(position{file: "t.zhex", line: 1, column: 1}); err != nil || ok {
		t.Fatalf("expected EOF, got ok=%v err=%v", ok, err)
	}

	// Invalid UTF-8 in a long line (>4 KiB) fails CodeFileUTF8.
	badPath := dir + "/bad.txt"
	if err := os.WriteFile(badPath, append([]byte(strings.Repeat("x", 5000)), 0xff, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	bf, err := openFile(position{file: "t.zhex", line: 1, column: 1}, badPath)
	if err != nil {
		t.Fatal(err)
	}
	defer bf.close()
	if _, _, err := bf.nextLine(position{file: "t.zhex", line: 1, column: 1}); err == nil {
		t.Fatal("expected UTF-8 failure on invalid long line")
	}

	// Empty file read returns empty string cleanly.
	emptyPath := dir + "/empty.txt"
	if err := os.WriteFile(emptyPath, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := readFile(position{file: "t.zhex", line: 1, column: 1}, emptyPath)
	if err != nil || got != "" {
		t.Fatalf("readFile(empty) = (%q, %v), want (\"\", nil)", got, err)
	}
}

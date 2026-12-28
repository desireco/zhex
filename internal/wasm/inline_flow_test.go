package wasm

import (
	"bytes"
	"path/filepath"
	"testing"

	"zhex/internal/lang"
)

func TestWasmInlineFlowInExpressions(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	source := `type Point = record
    x: Int
    y: Int

word double(n: Int) -> Int
    n + n

word inc(n: Int) -> Int
    n + 1

word dec(n: Int) -> Int
    n - 1

word add(a: Int, b: Int) -> Int
    a + b

word compute(x: Int) -> Result<Int, Error>
    if x > 0
        return x |> double |> inc |> ok
    let bad = text.to-int("bad") try
    return bad |> ok

word parse-print(raw: String)
    print(raw |> text.to-int try |> double)

print(compute(4) try)
print(compute(0) catch -1)
print(3 |> double |> inc)
print(add(2 |> double, 3 |> inc))
print(add(2 |> add 1, 3 |> add 4))
let p = Point(x: 5 |> double, y: 6 |> inc)
print(p.x)
print(p.y)
print((3 |> double) + 1)
print("n=" + (4 |> double |> int.to-string))
let xs = [1] |> list.append(2 |> double |> inc) |> list.append(3 |> double)
if (xs |> list.length) > 2
    print(xs[(1 |> dec)])
    print(xs[(2 |> dec)])
    print(xs[(3 |> dec)])
var n = 3
var total = 0
while (n |> dec) > 0
    total = total + n
    n = n - 1
print(total)
print((3 |> double) |> inc)
print(((2 |> inc) |> double) + 1)
parse-print("21") try
print((text.to-int("bad") catch 5) |> double)
print(text.to-int("bad") catch (4 |> double))
`
	var wantOut bytes.Buffer
	if err := lang.Run("entry.zhex", source, nil, &wantOut); err != nil {
		t.Fatalf("interpret: %v", err)
	}
	wasmPath := filepath.Join(t.TempDir(), "inline_flow.wasm")
	if err := Compile("entry.zhex", source, wasmPath, nil, lang.WatSkinBrowser); err != nil {
		t.Fatalf("Compile: %v", err)
	}
	gotOut, gotErr, code := runNode(t, wasmPath)
	if code != 0 || gotErr != "" {
		t.Fatalf("wasm run failed: code=%d stderr=%q", code, gotErr)
	}
	if gotOut != wantOut.String() {
		t.Fatalf("stdout mismatch:\ngot:  %q\nwant: %q", gotOut, wantOut.String())
	}
}

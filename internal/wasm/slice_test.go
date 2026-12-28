package wasm

import (
	"bytes"
	"path/filepath"
	"testing"

	"zhex/internal/lang"
)

// TestWasmSlice pins list slicing (#247) in the WebAssembly backend across
// all three element specializations (i64 Int, i32 Bool, ref String/Record),
// all four bracket forms, 2-arg and 3-arg list.slice, negative bounds,
// clamping, fresh-copy independence, active iteration, flows, partials, and
// chained indexing/slicing.
func TestWasmSlice(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	source := `type Tag = record
    name: String

let xs = [10, 20, 30, 40, 50]
print(list.length(xs[1:4]))
print(xs[1:4][0])
print(xs[1:4][2])
print(list.length(xs[:3]))
print(xs[:3][2])
print(list.length(xs[2:]))
print(xs[2:][0])
print(list.length(xs[:]))
print(xs[:][4])

print(list.length(list.slice(xs, 1, 4)))
print(list.slice(xs, 1, 4)[1])
print(list.length(list.slice(xs, -2)))
print(list.slice(xs, -2)[0])
print(list.slice(xs, -2)[1])

print(list.length(xs[-100:100]))
print(list.length(xs[4:1]))
print(list.length(xs[2:2]))
print(list.length(xs[-100:-50]))
print(list.length(xs[10:20]))

let empty: List<Int> = []
print(list.length(empty[:]))
print(list.length(empty[-5:5]))

let copy = xs[1:3]
copy[0] = 99
list.append(copy, 100)
print(xs[1])
print(list.length(xs))
print(copy[0])
print(list.length(copy))

var total = 0
for v in xs
    total = total + v + list.length(xs[1:])
print(total)

let flags = [true, false, true, false]
let fsub = flags[1:3]
print(list.length(fsub))
if not fsub[0] and fsub[1]
    print("flags-ok")

let words = ["a", "b", "c", "d"]
let wsub = words[-2:]
print(list.length(wsub))
print(wsub[0])
print(wsub[1])

let tags = [Tag("x"), Tag("y"), Tag("z")]
let tsub = tags[1:]
print(list.length(tsub))
print(tsub[0].name)
print(tsub[1].name)

print(xs[1:5][0])
print(xs[1:5][-1])
print(xs[1:5][1:3][1])
let tailLen = xs[-3:] |> list.length
print(tailLen)

let piped = flow xs
with list
    slice(1, 4)
print(list.length(piped))
print(piped[0])

let head3: (List<Int>) -> List<Int> = list.slice(_, 0, 3)
let tail2: (List<Int>) -> List<Int> = list.slice(_, -2)
print(list.length(head3(xs)))
print(head3(xs)[2])
print(list.length(tail2(xs)))
print(tail2(xs)[0])
`
	var wantOut bytes.Buffer
	if err := lang.Run("slice.zhex", source, nil, &wantOut); err != nil {
		t.Fatalf("interpret: %v", err)
	}

	wasmPath := filepath.Join(t.TempDir(), "slice.wasm")
	if err := Compile("slice.zhex", source, wasmPath, nil, lang.WatSkinBrowser); err != nil {
		t.Fatalf("Compile: %v", err)
	}
	gotOut, gotErr, code := runNode(t, wasmPath)
	if code != 0 {
		t.Fatalf("node exited %d: stderr=%q", code, gotErr)
	}
	if gotOut != wantOut.String() {
		t.Fatalf("wasm stdout mismatch:\ngot:\n%s\nwant:\n%s", gotOut, wantOut.String())
	}
}

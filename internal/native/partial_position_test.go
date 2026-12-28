package native

import "testing"

// TestNativePartialFailurePosition pins #432. A partial that fails reports
// where it was invoked, as in the interpreter, not where it was made.
func TestNativePartialFailurePosition(t *testing.T) {
	t.Parallel()
	const xs = "let xs = [1, 2, 3]\n"
	for _, tc := range []struct{ name, source string }{
		{"remove-at", xs + "let drop = list.remove-at(xs, _)\nprint(\"made\")\ndrop(9)\n"},
		{"list-insert", xs + "let put = list.insert(xs, _, 0)\nput(9)\n"},
		{"list-slice-read", xs + "let at = array.new(_, 0)\nat([0 - 1])\n"},
		{"array-resize", "let a = array.new([2], 0)\nlet grow = array.resize(a, _, 0)\ngrow([0 - 1])\n"},
		{"first", "let empty: List<Int> = []\nlet head = list.first(_)\nhead(empty)\n"},
		{"buffer-line", "let b = buffer.new()\nlet at = buffer.line(b, _)\nat(9)\n"},
		{"buffer-set-line", "let b = buffer.new()\nlet set = buffer.set-line(b, _, \"x\")\nset(9)\n"},
		{"bytes-at", "let data = bytes.empty()\nlet at = bytes.at(data, _)\nat(9)\n"},
		{"text-slice", "let cut = text.insert(\"ac\", _, \"b\")\nprint(\"made\")\ncut(9)\n"},
		{"shift", "let s = int.shift-left(1, _)\ns(200)\n"},
		{"word-argument", xs + "let drop = list.remove-at(xs, _)\nlet out = list.map([9], drop)\nprint(\"unreachable\")\n"},
		{"shift-in-map", "let m = int.shift-left(1, _)\nlet out = list.map([200], m)\n"},
		{"shift-sort-key", "let f = int.shift-left(200, _)\nlet out = list.sort-by([1, 200], f)\n"},
		{"partial-of-map", "let m = int.shift-left(1, _)\nlet over = list.map(_, m)\nprint(\"made\")\nlet out = over([200])\n"},
		{"flow-step", xs + "let drop = list.remove-at(xs, _)\nflow 9\n    drop\n    list.length\n"},
		{"inline-flow", xs + "let drop = list.remove-at(xs, _)\nlet out = 9 |> drop\n"},
		{"stored-in-record", xs + "type H = record\n    m: (Int) -> Int\nlet h = H(int.shift-left(1, _))\nlet m = h.m\nm(200)\n"},
		{"stored-in-list", "let ms = [int.shift-left(1, _)]\nlet m = ms[0]\nm(200)\n"},
		{"appended", "let ms: List<(Int) -> Int> = []\nlet more = list.append(ms, int.shift-left(1, _))\nlet m = more[0]\nm(200)\n"},
		{"appended-std", "use std/math\nlet ms: List<(Int) -> Int> = []\nlet more = list.append(ms, math.min(_, 2))\nlet m = more[0]\nprint(m(5))\n"},
		{"passed-to-word", "word apply(f: (Int) -> Int) -> Int\n    f(200)\nlet m = int.shift-left(1, _)\nprint(apply(m))\n"},
		{"nested-argument", "let m = int.shift-left(1, _)\nlet one = int.shift-left(_, 2)\nprint(m(one(100)))\n"},
		{"deferred", "word go() -> Unit\n    let m = int.shift-left(1, _)\n    defer m(200)\n    print(\"body\")\ngo()\n"},
		{"word-partial-depth", "word down(n: Int, k: Int) -> Int\n    let again = down(_, k)\n    again(n + 1)\nlet go = down(_, 1)\ngo(0)\n"},
		{"read-only-error", "let parse = text.to-int(_)\nlet n = parse(\"x\") catch problem\n    print(error.line(problem))\n    print(error.column(problem))\n    0\nprint(n)\n"},
		{"json-decode", "type S = record\n    a: Int\nlet read = json.decode(_, S(1))\nlet v = read(\"x\") catch problem\n    print(error.line(problem))\n    print(error.column(problem))\n    S(2)\nprint(v.a)\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			diffCase(t, tc.name, tc.source, "")
		})
	}
}

package native

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zhex/internal/lang"
)

func TestNativeReviewBooleanGrouping(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, source string }{
		{"not-group", "let a = false\nlet b = true\nif not (a or b)\n    print(\"true\")\nelse\n    print(\"false\")\n"},
		{"left-group", "let a = true\nlet b = false\nlet c = false\nif (a or b) and c\n    print(\"true\")\nelse\n    print(\"false\")\n"},
		{"equality-group", "let a = true\nlet b = false\nlet c = false\nif a == (b == c)\n    print(\"true\")\nelse\n    print(\"false\")\n"},
	} {
		t.Run(tc.name, func(t *testing.T) { diffCase(t, tc.name, tc.source, "") })
	}
}

func TestNativeReviewRangeBoundsOnce(t *testing.T) {
	t.Parallel()
	diffCase(t, "range-bounds", "word bound() -> Int\n    print(\"bound\")\n    2\nfor n in range(0, bound())\n    print(n)\n", "")
	diffCase(t, "range-snapshot", "var end = 2\nfor n in range(0, end)\n    end = 0\n    print(n)\n", "")
}

func TestNativeReviewBlockAssignments(t *testing.T) {
	t.Parallel()
	diffCase(t, "block-assign", "var x = 1\nx = if true\n    2\nelse\n    3\nprint(x)\nx = match Option.Some(4)\n    case Option.Some(value)\n        value\n    case Option.None\n        0\nprint(x)\n", "")
}

func TestNativeReviewUnusedBindings(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, source string }{
		{"list-neither", "for index, value in [1]\n    print(\"once\")\n"},
		{"list-index", "for index, value in [1]\n    print(index)\n"},
		{"list-value", "for index, value in [1]\n    print(value)\n"},
		{"array-neither", "let a = array.new([1], 7)\nfor indexes, value in a\n    print(\"once\")\n"},
		{"array-index", "let a = array.new([1], 7)\nfor indexes, value in a\n    print(indexes[0])\n"},
		{"array-value", "let a = array.new([1], 7)\nfor indexes, value in a\n    print(value)\n"},
		{"map-neither", "for value in {\"a\": 1}\n    print(\"once\")\n"},
		{"map-dual-neither", "for key, value in {\"a\": 1}\n    print(\"once\")\n"},
		{"match-option", "match Option.Some(1)\n    case Option.Some(value)\n        print(\"some\")\n    case Option.None\n        print(\"none\")\n"},
		{"match-json", "let j = json.parse(\"1\") try\nmatch j\n    case Json.Number(value)\n        print(\"number\")\n    case _\n        print(\"other\")\n"},
	} {
		t.Run(tc.name, func(t *testing.T) { diffCase(t, tc.name, tc.source, "") })
	}
	t.Run("stream", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "input.txt")
		if err := os.WriteFile(path, []byte("one\ntwo\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		diffCase(t, "stream-unused", fmt.Sprintf("for line in file.stream(%q)\n    print(\"line\")\n", path), "")
	})
}

func TestNativeReviewArrayShape(t *testing.T) {
	t.Parallel()
	diffCase(t, "array-shape-text", "let a = array.new([2], \"a\")\nprint(array.shape(a)[0])\n", "")
}

func TestNativeReviewRelativeOutput(t *testing.T) {
	t.Parallel()
	requireGo(t)
	// t.TempDir(): a hard kill must never leave the output tree inside the
	// repository; the relative `-o program` build inside it still exercises
	// the bare binary name the CLI passes.
	outDir := filepath.Join(t.TempDir(), "program")
	if err := Compile("program.zhex", "print(\"hi\")\n", outDir, nil); err != nil {
		t.Fatal(err)
	}
	out, diag, code := runBinary(t, filepath.Join(outDir, "program"), "")
	if out != "hi\n" || diag != "" || code != 0 {
		t.Fatalf("stdout=%q stderr=%q status=%d", out, diag, code)
	}
}

func TestNativeReviewEvaluationOrder(t *testing.T) {
	t.Parallel()
	const words = "word first() -> Int\n    print(\"first\")\n    1\nword second() -> String\n    print(\"second\")\n    \"2\"\nword add(a: Int, b: Int) -> Int\n    a + b\n"
	for _, tc := range []struct{ name, source string }{
		{"call-order", "print(add(first(), text.to-int(second()) try))\n"},
		{"binary-order", "print(first() + text.to-int(second()) try)\n"},
		{"list-order", "let xs = [first(), text.to-int(second()) try]\nprint(xs[0] + xs[1])\n"},
		{"map-order", "let m = {\"a\": first(), \"b\": text.to-int(second()) try}\nprint(map.length(m))\n"},
		{"record-order", "type Pair = record\n    a: Int\n    b: Int\nlet p = Pair(first(), text.to-int(second()) try)\nprint(p.a + p.b)\n"},
		{"named-record-order", "type Pair = record\n    a: Int\n    b: Int\nlet p = Pair(b: first(), a: text.to-int(second()) try)\nprint(p.a + p.b)\n"},
		{"named-record-inline-order", "type Pair = record\n    a: String\n    b: Int\nlet p = Pair(b: first(), a: second())\nprint(p.a + p.b)\n"},
		{"index-order", "word values() -> List<Int>\n    print(\"receiver\")\n    [10, 20, 30]\nprint(values()[text.to-int(second()) try])\n"},
		{"write-order", "let xs = [0, 0, 0]\nxs[first()] = text.to-int(second()) try\nprint(xs[1])\n"},
		{"write-block-order", "let xs = [0, 0, 0]\nxs[first()] = if true\n    text.to-int(second()) try\nelse\n    0\nprint(xs[1])\n"},
		{"default-order", "word defaulted() -> Int\n    print(\"default\")\n    2\nword finish(a: Int, b: Int = [defaulted()][0]) -> Int\n    a + b\nprint(finish(first()))\n"},
		{"short-circuit-order", "word yes() -> Bool\n    print(\"left\")\n    true\nif yes() or text.to-int(second()) try == 2\n    print(\"true\")\n"},
	} {
		t.Run(tc.name, func(t *testing.T) { diffCase(t, tc.name, words+tc.source, "") })
	}
}

func TestNativeReviewPartialDefaultTiming(t *testing.T) {
	t.Parallel()
	diffCase(t, "partial-default-time", "word defaulted() -> Int\n    print(\"default\")\n    2\nword finish(a: Int, b: Int = [defaulted()][0]) -> Int\n    a + b\nlet f = finish(_)\nprint(\"created\")\nprint(f(1))\nprint(f(2))\n", "")
}

func TestNativeReviewModuleDefaults(t *testing.T) {
	t.Parallel()
	requireGo(t)
	const moduleSource = "word _default() -> Int\n    print(\"default\")\n    2\nword finish(a: Int = _default()) -> Int\n    a\n"
	resolve := func(name string) (lang.ModuleSource, bool) {
		return lang.ModuleSource{Path: "defaults.zhex", Source: moduleSource}, name == "defaults"
	}
	outDir := filepath.Join(t.TempDir(), "defaults")
	if err := Compile("main.zhex", "use defaults\nprint(defaults.finish())\n", outDir, resolve); err != nil {
		t.Fatal(err)
	}
	out, diag, code := runBinary(t, filepath.Join(outDir, "defaults"), "")
	if out != "default\n2\n" || diag != "" || code != 0 {
		t.Fatalf("stdout=%q stderr=%q status=%d", out, diag, code)
	}
}

func TestNativeReviewUnusedBlockValues(t *testing.T) {
	t.Parallel()
	diffCase(t, "unused-block", "let unused = if true\n    print(\"effect\")\n    1\nelse\n    0\nlet other = flow \"flow effect\"\n    print\n", "")
}

func TestNativeReviewIdentifierCollisions(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, source string }{
		{"runtime-local", "let zhexrt = 1\nprint(zhexrt)\n"},
		{"runtime-word", "word zhexrt() -> Int\n    1\nprint(zhexrt())\n"},
		{"later-word", "word caller(later: Int) -> Int\n    later(2)\nword later(n: Int) -> Int\n    n + 1\nprint(caller(1))\n"},
		{"position-local", "let _p2_1 = 1\nprint(_p2_1 + 1)\n"},
	} {
		t.Run(tc.name, func(t *testing.T) { diffCase(t, tc.name, tc.source, "") })
	}
}

func TestNativeReviewColonSourcePath(t *testing.T) {
	t.Parallel()
	const name, source = "C:/source/program", "print(1 / 0)\n"
	wantOut, wantDiag, wantCode := interpret(t, name, source, "")
	outDir := filepath.Join(t.TempDir(), "colon-path")
	if err := Compile(name+".zhex", source, outDir, nil); err != nil {
		t.Fatal(err)
	}
	out, diag, code := runBinary(t, filepath.Join(outDir, "colon-path"), "")
	if out != wantOut || diag != wantDiag || code != wantCode {
		t.Fatalf("native stdout=%q stderr=%q status=%d; interpreter stdout=%q stderr=%q status=%d", out, diag, code, wantOut, wantDiag, wantCode)
	}
}

func TestNativeReviewMapMergeOrder(t *testing.T) {
	t.Parallel()
	diffCase(t, "map-merge-order", "word source() -> Map<String, Int>\n    print(\"source\")\n    {\"a\": 1}\nword target() -> Map<String, Int>\n    print(\"target\")\n    let m: Map<String, Int> = {}\n    m\nlet merged = map.merge(target(), source())\nprint(map.length(merged))\n", "")
}

func TestNativeReviewImportedSignatureTypes(t *testing.T) {
	t.Parallel()
	const moduleSource = "type Pair = record\n    x: Int\ntype Nested = record\n    pair: Pair\n"
	resolve := func(name string) (lang.ModuleSource, bool) {
		return lang.ModuleSource{Path: "model.zhex", Source: moduleSource}, name == "model"
	}
	outDir := filepath.Join(t.TempDir(), "types")
	if err := Compile("main.zhex", "use model\nword show(p: model.Nested) -> Int\n    p.pair.x\nprint(\"ready\")\n", outDir, resolve); err != nil {
		t.Fatal(err)
	}
	out, diag, code := runBinary(t, filepath.Join(outDir, "types"), "")
	if out != "ready\n" || diag != "" || code != 0 {
		t.Fatalf("stdout=%q stderr=%q status=%d", out, diag, code)
	}
}

func TestNativeReviewImportedRecordTypes(t *testing.T) {
	t.Parallel()
	const shapes = `type Leaf = record
    n: Int

type Item = record
    leaf: Leaf

type ListItem = record
    leaves: List<Leaf>

type MapItem = record
    leaves: Map<String, Leaf>

type OptionItem = record
    leaf: Option<Leaf>

type Box = choice
    Empty
    Full(leaf: Leaf)
`
	cases := []struct{ name, entry, want string }{
		{"record-in-record", "use shapes\nprint(shapes.Item(shapes.Leaf(1)).leaf.n)\n", "1\n"},
		{"record-in-list", "use shapes\nlet item = shapes.ListItem([shapes.Leaf(2)])\nprint(item.leaves[0].n)\n", "2\n"},
		{"record-in-map", "use shapes\nlet item = shapes.MapItem({\"k\": shapes.Leaf(3)})\nmatch item.leaves[\"k\"]\n    case Option.Some(leaf)\n        print(leaf.n)\n    case Option.None\n        print(0)\n", "3\n"},
		{"record-in-option", "use shapes\nlet item = shapes.OptionItem(Option.Some(shapes.Leaf(4)))\nmatch item.leaf\n    case Option.Some(leaf)\n        print(leaf.n)\n    case Option.None\n        print(0)\n", "4\n"},
		{"choice-holds-record", "use shapes\nmatch shapes.Box.Full(shapes.Leaf(5))\n    case shapes.Box.Empty\n        print(0)\n    case shapes.Box.Full(leaf)\n        print(leaf.n)\n", "5\n"},
	}
	resolve := func(name string) (lang.ModuleSource, bool) {
		if name == "shapes" {
			return lang.ModuleSource{Path: "shapes.zhex", Source: shapes}, true
		}
		return lang.ModuleSource{}, false
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var interpreted strings.Builder
			if err := lang.RunWithModules("main.zhex", tc.entry, strings.NewReader(""), &interpreted, nil, nil, resolve); err != nil {
				t.Fatalf("interpret: %v", err)
			}
			if interpreted.String() != tc.want {
				t.Fatalf("interpreted output = %q, want %q", interpreted.String(), tc.want)
			}
			outDir := filepath.Join(t.TempDir(), tc.name)
			if err := Compile("main.zhex", tc.entry, outDir, resolve); err != nil {
				t.Fatalf("Compile: %v", err)
			}
			out, stderr, code := runBinary(t, filepath.Join(outDir, binaryName(outDir)), "")
			if code != 0 || stderr != "" || out != interpreted.String() {
				t.Fatalf("native parity failed: code=%d stderr=%q\ncompiled: %q\ninterpreted: %q", code, stderr, out, interpreted.String())
			}
		})
	}
}

func TestNativeReviewNestedDefaultCalls(t *testing.T) {
	t.Parallel()
	diffCase(t, "nested-default", "word f(a: Int, b: Int = 1) -> Int\n    a + b\nprint(f(f(1)))\n", "")
}

// TestNativeReviewDepthLimitCallSite pins the depth-limit diagnostic at the
// 257th call's site — the interpreter reports the call, not the callee's
// declaration — for self and mutual recursion.
func TestNativeReviewDepthLimitCallSite(t *testing.T) {
	t.Parallel()
	diffCase(t, "depth-self",
		"word count(n: Int) -> Int\n    count(n - 1)\nprint(\"before\")\nprint(count(3))\n", "")
	diffCase(t, "depth-mutual",
		"word ping(n: Int) -> Int\n    pong(n - 1)\nword pong(n: Int) -> Int\n    ping(n - 1)\nprint(\"before\")\nprint(ping(3))\n", "")
}

// TestNativeLeafWordDepthLimit verifies a proven leaf word invoked as frame
// 256 succeeds and as frame 257 fails depth-limit at the leaf call site,
// matching the interpreter byte-for-byte.
func TestNativeLeafWordDepthLimit(t *testing.T) {
	t.Parallel()
	program := `word leaf(n: Int) -> Int
    n + 1

word dive(depth: Int, n: Int) -> Int
    if depth == 0
        return leaf(n)
    dive(depth - 1, n)

`
	// dive(254, 6) enters 255 frames of dive, then leaf is frame 256 (allowed).
	diffCase(t, "leaf-depth-256", program+"print(dive(254, 6))\n", "")
	// dive(255, 6) enters 256 frames of dive, then leaf is frame 257 (depth-limit).
	diffCase(t, "leaf-depth-257", program+"print(dive(255, 6))\n", "")
}

// TestNativeReviewFixtureGaps runs the differential shapes no fixture
// covered before this review: the path words on the empty string, the
// three until-then unexercised sort-by routines (Bool elements by Int and
// String keys, Int elements by a String key), and a stdin line longer than
// the read-line buffer's 4096-byte starting capacity.
func TestNativeReviewFixtureGaps(t *testing.T) {
	t.Parallel()
	diffCase(t, "paths-empty",
		"print(file.directory-of(\"\"))\nprint(file.base(\"\"))\nprint(file.extension(\"\"))\nprint(file.join(\"\", \"\"))\nprint(file.join(\"\", \"b\"))\nprint(file.join(\"a\", \"\"))\n", "")
	diffCase(t, "sort-by-shapes",
		"word flag-rank(flag: Bool) -> Int\n    if flag\n        1\n    else\n        0\n\nword flag-word(flag: Bool) -> String\n    if flag\n        \"yes\"\n    else\n        \"no\"\n\nword text-key(n: Int) -> String\n    int.to-string(n)\n\nlet flags = [true, false, true, false]\nfor flag in list.sort-by(flags, flag-rank(_))\n    print(flag)\nfor flag in list.sort-by(flags, flag-word(_))\n    print(flag)\nfor n in list.sort-by([2, 10, 1, 10, 2], text-key(_))\n    print(n)\n", "")
	diffCase(t, "readline-long",
		"let long = read-line(\"\") try\nprint(text.length(long))\nlet short = read-line(\"\") try\nprint(short)\n", strings.Repeat("a", 5000)+"\nshort\n")
}

// TestNativeReviewFlowTry pins the postfix try on a flow step: the step's
// Result unwraps and its failure propagates exactly as the interpreter does
// (eval unwraps at each step), in the four shapes — a discarded step at top
// level, a step feeding a later step, a step as a block tail, and a step
// inside a word with an inferred Result signature.
func TestNativeReviewFlowTry(t *testing.T) {
	t.Parallel()
	missing := filepath.Join(t.TempDir(), "missing.txt")
	for _, tc := range []struct{ name, source string }{
		{"flow-try-discard", fmt.Sprintf("print(\"before\")\nflow %q\n    file.read try\nprint(\"done\")\n", missing)},
		{"flow-try-feed", fmt.Sprintf("print(\"before\")\nflow %q\n    file.read try\n    text.length\n    print\nprint(\"done\")\n", missing)},
		{"flow-try-tail", fmt.Sprintf("print(\"before\")\nlet n = flow %q\n    file.read try\n    text.length\nprint(n)\n", missing)},
		{"flow-try-word", fmt.Sprintf("word length-of(path: String)\n    flow path\n        file.read try\n        text.length\nprint(\"before\")\nlet n = length-of(%q) try\nprint(n)\n", missing)},
	} {
		t.Run(tc.name, func(t *testing.T) { diffCase(t, tc.name, tc.source, "") })
	}
}

package lang

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCheckAssertionsPass(t *testing.T) {
	source := `type Point = record
    x: Int
    y: Int

type Shape = choice
    Circle(radius: Int)
    Empty

let a = Point(1, 2)
let b = Point(1, 2)
check.equal(1 + 1, 2)
check.equal(1 + 1, 2, "addition")
check.equal(true, true)
check.equal("zhex", "zh" + "ex")
check.equal([1, 2, 3], [1, 2, 3])
check.equal([[1, 2], [3]], [[1, 2], [3]])
check.equal(array.new([2, 2], 7), array.new([2, 2], 7))

# Map equality ignores insertion order.
let m1 = {"a": 1, "b": 2}
let m2 = {"b": 2, "a": 1}
check.equal(m1, m2)

# Set equality ignores insertion order.
let emptySet1: Set<String> = set.new()
let set1 = set.add(set.add(emptySet1, "x"), "y")
let emptySet2: Set<String> = set.new()
let set2 = set.add(set.add(emptySet2, "y"), "x")
check.equal(set1, set2)

# Option, records, and choices.
let o1: Option<Int> = Option.Some(42)
let o2: Option<Int> = Option.Some(42)
let o3: Option<Int> = Option.None
check.equal(o1, o2)
check.equal(o3, Option.None)
check.equal(Option.None, o3)
check.equal(a, b)
check.equal(Shape.Circle(5), Shape.Circle(5))
check.equal(Shape.Empty, Shape.Empty)

# Bidirectional inference with empty collections.
let empty: List<Int> = []
check.equal(empty, [])
check.equal([], empty)
let emptyMap: Map<String, Int> = {}
check.equal(emptyMap, {})
check.equal({}, emptyMap)

# Json deep equality (object key order ignored).
let j1 = json.parse("{\"a\":1,\"b\":[true,null,\"hi\"]}") try
let j2 = json.parse("{\"b\":[true,null,\"hi\"],\"a\":1}") try
check.equal(j1, j2)

# Temporal value types.
let d1 = date.new(2026, 12, 2)
let d2 = date.parse("2026-12-02") try
check.equal(d1, d2)
let t1 = time.new(10, 30, 0)
let t2 = time.parse("10:30:00") try
check.equal(t1, t2)
check.equal(duration.new(5000000000), duration.parse("5s") try)
let i1 = instant.parse("2026-12-02T00:00:00Z") try
let i2 = instant.parse("2026-12-02T00:00:00Z") try
check.equal(i1, i2)
let tz1 = timezone.load("UTC") try
let tz2 = timezone.load("UTC") try
check.equal(tz1, tz2)
check.equal(zoned.new(d1, t1, tz1), zoned.new(d2, t2, tz2))

# check.not-equal, check.true, check.false.
check.not-equal(1, 2)
check.not-equal([1, 2], [2, 1], "order matters")
check.not-equal(Point(1, 2), Point(1, 3))
check.not-equal(Shape.Circle(5), Shape.Empty)
check.true(1 < 2)
check.true(1 < 2, "ordering")
check.false(1 > 2)
check.false(1 > 2, "ordering")
`
	var out strings.Builder
	if err := Run("check_pass.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestCheckAssertionsFailuresAndDiffs(t *testing.T) {
	cases := []struct {
		name     string
		source   string
		wantCode Code
		wantSubs []string
	}{
		{
			name:     "scalar int",
			source:   "check.equal(4000, 6000)\n",
			wantCode: CodeCheckEqual,
			wantSubs: []string{"4000", "6000", "check_fail.zhex:1:1"},
		},
		{
			name:     "scalar with label",
			source:   "check.equal(4000, 6000, \"part 1\")\n",
			wantCode: CodeCheckEqual,
			wantSubs: []string{"part 1", "4000", "6000"},
		},
		{
			name:     "list element diff",
			source:   "check.equal([10, 20, 99, 30], [10, 20, 10, 30])\n",
			wantCode: CodeCheckEqual,
			wantSubs: []string{"index 2", "99", "10"},
		},
		{
			name:     "list length mismatch",
			source:   "check.equal([1, 2], [1, 2, 3])\n",
			wantCode: CodeCheckEqual,
			wantSubs: []string{"length", "2", "3"},
		},
		{
			name:     "array shape mismatch",
			source:   "check.equal(array.new([2, 3], 0), array.new([3, 2], 0))\n",
			wantCode: CodeCheckEqual,
			wantSubs: []string{"shape"},
		},
		{
			name:     "map value diff",
			source:   "check.equal({\"a\": 1, \"b\": 2}, {\"a\": 1, \"b\": 9})\n",
			wantCode: CodeCheckEqual,
			wantSubs: []string{"key \"b\"", "2", "9"},
		},
		{
			name:     "map missing key",
			source:   "check.equal({\"a\": 1}, {\"a\": 1, \"b\": 2})\n",
			wantCode: CodeCheckEqual,
			wantSubs: []string{"missing key", "\"b\""},
		},
		{
			name:     "set mismatch",
			source:   "let e1: Set<Int> = set.new()\nlet a = set.add(e1, 1)\nlet e2: Set<Int> = set.new()\nlet b = set.add(e2, 2)\ncheck.equal(a, b)\n",
			wantCode: CodeCheckEqual,
			wantSubs: []string{"1", "2"},
		},
		{
			name: "record field diff",
			source: `type Point = record
    x: Int
    y: Int

check.equal(Point(1, 2), Point(1, 9))
`,
			wantCode: CodeCheckEqual,
			wantSubs: []string{".y", "2", "9"},
		},
		{
			name: "choice variant diff",
			source: `type Shape = choice
    Circle(radius: Int)
    Empty

check.equal(Shape.Circle(5), Shape.Empty)
`,
			wantCode: CodeCheckEqual,
			wantSubs: []string{"Shape.Circle", "Shape.Empty"},
		},
		{
			name:     "check.not-equal fails",
			source:   "check.not-equal([1, 2], [1, 2], \"should differ\")\n",
			wantCode: CodeCheckNotEqual,
			wantSubs: []string{"should differ", "[1, 2]"},
		},
		{
			name:     "check.true fails",
			source:   "check.true(1 == 2, \"math\")\n",
			wantCode: CodeCheckTrue,
			wantSubs: []string{"math", "true", "false"},
		},
		{
			name:     "check.false fails",
			source:   "check.false(1 == 1, \"math\")\n",
			wantCode: CodeCheckFalse,
			wantSubs: []string{"math", "false", "true"},
		},
		{
			name:     "check.fail fails",
			source:   "check.fail(\"unreachable branch\")\n",
			wantCode: CodeCheckFail,
			wantSubs: []string{"unreachable branch"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out strings.Builder
			err := Run("check_fail.zhex", tc.source, strings.NewReader(""), &out)
			if err == nil {
				t.Fatalf("expected failure, got nil")
			}
			d, ok := err.(*diagnostic)
			if !ok {
				t.Fatalf("expected *diagnostic, got %T: %v", err, err)
			}
			if d.code != tc.wantCode {
				t.Fatalf("code = %q, want %q (err: %v)", d.code, tc.wantCode, err)
			}
			rendered := err.Error()
			for _, sub := range tc.wantSubs {
				if !strings.Contains(rendered, sub) {
					t.Errorf("rendered error missing %q:\n%s", sub, rendered)
				}
			}
			rawJSON, ok := Report(err)
			if !ok {
				t.Fatalf("Report(err) returned ok=false")
			}
			var report struct {
				Code string `json:"code"`
				URL  string `json:"url"`
			}
			if err := json.Unmarshal([]byte(rawJSON), &report); err != nil {
				t.Fatalf("invalid JSON report: %v", err)
			}
			if report.Code != string(tc.wantCode) {
				t.Errorf("JSON code = %q, want %q", report.Code, tc.wantCode)
			}
			if !strings.HasSuffix(report.URL, "#"+string(tc.wantCode)) {
				t.Errorf("JSON url = %q, want suffix #%s", report.URL, tc.wantCode)
			}
		})
	}
}

func TestCheckLargeValueTruncation(t *testing.T) {
	source := `var a: List<Int> = []
var b: List<Int> = []
for i in range(0, 200)
    a = list.append(a, i)
    b = list.append(b, i)
b = list.append(b, 999)
check.equal(a, b)
`
	var out strings.Builder
	err := Run("large.zhex", source, strings.NewReader(""), &out)
	if err == nil {
		t.Fatal("expected failure")
	}
	if len(err.Error()) > 1000 {
		t.Errorf("expected truncated diagnostic for large list, got %d bytes:\n%s", len(err.Error()), err.Error())
	}
}

func TestCheckTypeErrorsAndRestrictions(t *testing.T) {
	cases := []struct {
		name     string
		source   string
		wantCode Code
	}{
		{
			name:     "mismatched types",
			source:   "check.equal(1, \"1\")\n",
			wantCode: CodeArgumentType,
		},
		{
			name:     "non-string label",
			source:   "check.equal(1, 1, 42)\n",
			wantCode: CodeArgumentType,
		},
		{
			name:     "too few args",
			source:   "check.equal(1)\n",
			wantCode: CodeArgumentCount,
		},
		{
			name:     "too many args",
			source:   "check.equal(1, 1, \"a\", \"b\")\n",
			wantCode: CodeArgumentCount,
		},
		{
			name:     "check.true non-bool",
			source:   "check.true(1)\n",
			wantCode: CodeArgumentType,
		},
		{
			name:     "check.false non-bool",
			source:   "check.false(\"no\")\n",
			wantCode: CodeArgumentType,
		},
		{
			name:     "check.fail non-string",
			source:   "check.fail(1)\n",
			wantCode: CodeArgumentType,
		},
		{
			name:     "reject Unit in check.equal",
			source:   "word noop() -> Unit\n    print \"hi\"\ncheck.equal(noop(), noop())\n",
			wantCode: CodeArgumentType,
		},
		{
			name:     "reject Buffer in check.equal",
			source:   "check.equal(buffer.new(), buffer.new())\n",
			wantCode: CodeArgumentType,
		},
		{
			name:     "reject Error in check.equal",
			source:   "check.equal(error.new(\"a\", \"b\"), error.new(\"a\", \"b\"))\n",
			wantCode: CodeArgumentType,
		},
		{
			name:     "reject function in check.equal",
			source:   "word inc(n: Int) -> Int\n    n + 1\ncheck.equal(inc(_), inc(_))\n",
			wantCode: CodeArgumentType,
		},
		{
			name:     "reject partial check.equal",
			source:   "let f = check.equal(_, 1)\n",
			wantCode: CodeArgumentType,
		},
		{
			name:     "reject partial check.not-equal",
			source:   "let f = check.not-equal(_, 1)\n",
			wantCode: CodeArgumentType,
		},
		{
			name:     "reject partial check.true",
			source:   "let f = check.true(_)\n",
			wantCode: CodeArgumentType,
		},
		{
			name:     "reject partial check.false",
			source:   "let f = check.false(_)\n",
			wantCode: CodeArgumentType,
		},
		{
			name:     "reject partial check.fail",
			source:   "let f = check.fail(_)\n",
			wantCode: CodeArgumentType,
		},
		{
			name:     "reject catch on check.equal",
			source:   "check.equal(1, 2) catch\n    print \"caught\"\n",
			wantCode: CodeTryInput,
		},
		{
			name:     "use check reserved",
			source:   "use check\n",
			wantCode: CodeUseReserved,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Compile("bad.zhex", tc.source)
			if err == nil {
				t.Fatalf("expected compile error %s, got nil", tc.wantCode)
			}
			d, ok := err.(*diagnostic)
			if !ok {
				t.Fatalf("expected *diagnostic, got %T: %v", err, err)
			}
			if d.code != tc.wantCode {
				t.Fatalf("code = %q, want %q (err: %v)", d.code, tc.wantCode, err)
			}
		})
	}
}

func TestCheckWorksInWordsAndFlows(t *testing.T) {
	source := `word verify(n: Int)
    check.equal(n, 42)
    flow n
        check.equal 42
    flow n
    with check
        equal(42)
        not-equal(0)

verify(42)
`
	var out strings.Builder
	if err := Run("flow_check.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestCheckBuildFences(t *testing.T) {
	sources := []string{
		"check.equal(1, 1)\n",
		"check.not-equal(1, 2)\n",
		"check.true(true)\n",
		"check.false(false)\n",
		"check.fail(\"boom\")\n",
	}
	for _, src := range sources {
		if _, err := CompileWat("fence.zhex", src, nil, WatSkinBrowser); err == nil {
			t.Errorf("CompileWat(%q) succeeded, want %s", src, CodeNotAvailableInBuild)
		} else if d, ok := err.(*diagnostic); !ok || d.code != CodeNotAvailableInBuild {
			t.Errorf("CompileWat(%q) err = %v, want %s", src, err, CodeNotAvailableInBuild)
		}
		if _, err := CompileNativeSource("fence.zhex", src, nil); err == nil {
			t.Errorf("CompileNativeSource(%q) succeeded, want %s", src, CodeNotAvailableInBuild)
		} else if d, ok := err.(*diagnostic); !ok || d.code != CodeNotAvailableInBuild {
			t.Errorf("CompileNativeSource(%q) err = %v, want %s", src, err, CodeNotAvailableInBuild)
		}
	}
}

func TestCheckEqualTruncatesValidUTF8(t *testing.T) {
	source := "let a = \"a\" + text.repeat(\"é\", 100)\ncheck.equal(a, \"x\")\n"
	err := Run("utf8.zhex", source, strings.NewReader(""), &strings.Builder{})
	if err == nil {
		t.Fatal("expected check.equal failure")
	}
	if !utf8.ValidString(err.Error()) {
		t.Fatalf("error message contains invalid UTF-8: %q", err.Error())
	}
	if report, ok := Report(err); !ok || !utf8.ValidString(report) {
		t.Fatalf("report contains invalid UTF-8: ok=%v %q", ok, report)
	}
}

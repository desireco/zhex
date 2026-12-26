package lang

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestSeveralPatterns(t *testing.T) {
	source, err := os.ReadFile("../wasm/testdata/several-patterns.zhex")
	if err != nil {
		t.Fatal(err)
	}
	got, err := runTextBlock(t, string(source))
	if err != nil || got != "true\nround\nother\ntrue\nunused match value\n" {
		t.Fatalf("error %v, output %q", err, got)
	}
	if formatted, err := FormatSource(string(source)); err != nil || formatted != string(source) {
		t.Fatalf("error %v, formatted %q", err, formatted)
	}
}

func TestSeveralPatternsRefused(t *testing.T) {
	cases := []struct{ source, at, message string }{
		{"let o: Option<Int> = Option.None\nmatch o\n    case Option.None, Option.Some\n        print(1)\n", "3:23", "carries a value and stands alone in its case"},
		{"word f(s: String) -> Bool\n    match s\n        case \"x\",\n            true\n        case _\n            false\n", "3:18", "expected pattern after comma"},
		{"word f(s: String) -> Bool\n    match s\n        case \"x\", \"x\"\n            true\n        case _\n            false\n", "3:19", "duplicate case"},
		{"type S = choice\n    Empty\n    Full(n: Int)\nword f(s: S) -> Bool\n    match s\n        case S.Full(n), S.Empty\n            true\n        case _\n            false\n", "6:14", "a pattern that gives names stands alone in its case"},
		{"word f(s: String) -> Bool\n    match s\n        case _, \"x\"\n            true\n        case _\n            false\n", "3:14", "case _ already takes everything"},
		{"type S = choice\n    Empty\n    Full\nword f(s: S) -> Bool\n    match s\n        case S.Empty\n            true\n", "5:5", "match must cover every variant"},
	}
	for _, tc := range cases {
		var out bytes.Buffer
		err := Run("bad.zhex", tc.source, strings.NewReader(""), &out)
		if err == nil || !strings.Contains(err.Error(), tc.message) || !strings.Contains(err.Error(), "bad.zhex:"+tc.at+":") {
			t.Fatalf("wanted %q at %s, got %v", tc.message, tc.at, err)
		}
	}
}

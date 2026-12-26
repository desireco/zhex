package lang

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestIntBoolMatch(t *testing.T) {
	source, err := os.ReadFile("../wasm/testdata/number-bool-match.zhex")
	if err != nil {
		t.Fatal(err)
	}
	got, err := runTextBlock(t, string(source))
	if err != nil || got != "fine\nnot there\nhex\nnegative\nsomething else\non\noff\nthousand\n" {
		t.Fatalf("error %v, output %q", err, got)
	}
	if formatted, err := FormatSource(string(source)); err != nil || formatted != string(source) {
		t.Fatalf("error %v, formatted %q", err, formatted)
	}
}

func TestIntBoolMatchRefused(t *testing.T) {
	cases := []struct{ source, at, message, hint string }{
		{"word f(n: Int) -> Bool\n    match n\n        case 1\n            true\n", "2:5", "match on Int must have a default case", ""},
		{"word f(n: Int) -> Bool\n    match n\n        case 1, 1\n            true\n        case _\n            false\n", "3:17", "duplicate case 1", ""},
		{"word f(n: Int) -> Bool\n    match n\n        case One\n            true\n        case _\n            false\n", "3:14", "case patterns on Int must be whole numbers", ""},
		{"word f(n: Int) -> Bool\n    match n\n        case \"one\"\n            true\n        case _\n            false\n", "3:14", "case patterns on Int must be whole numbers", ""},
		{"word f(b: Bool) -> Bool\n    match b\n        case true\n            true\n", "2:5", "match on Bool must have a default case: no case matches false", ""},
		{"word f(b: Bool) -> Bool\n    match b\n        case true, true\n            true\n        case _\n            false\n", "3:20", "duplicate case true", ""},
		{"word f(b: Bool) -> Bool\n    match b\n        case 1\n            true\n        case _\n            false\n", "3:14", "case patterns on Bool must be true or false", ""},
		{"word f(b: Bool) -> Bool\n    match b\n        case true, false\n            true\n        case _\n            false\n", "5:14", "default case must be last and reachable", "remove the default case"},
		{"word f(s: String) -> Bool\n    match s\n        case 1\n            true\n        case _\n            false\n", "3:14", "case patterns on String must be literals", ""},
		{"match [1]\n    case _\n        pass\n", "1:1", "match requires a choice, String, Int, or Bool value", ""},
	}
	for _, tc := range cases {
		var out bytes.Buffer
		err := Run("bad.zhex", tc.source, strings.NewReader(""), &out)
		if err == nil || !strings.Contains(err.Error(), tc.message) || !strings.Contains(err.Error(), "bad.zhex:"+tc.at+":") {
			t.Fatalf("wanted %q at %s, got %v", tc.message, tc.at, err)
		}
		if tc.hint != "" && !strings.Contains(err.Error(), "hint: "+tc.hint) {
			t.Fatalf("wanted hint %q, got %v", tc.hint, err)
		}
	}
}

func TestIntBoolMatchRepl(t *testing.T) {
	var out bytes.Buffer
	s := NewSession(strings.NewReader(""), &out, nil, nil)
	echo, err := s.Enter("match 404\n    case 200, 204\n        \"fine\"\n    case 404\n        \"not there\"\n    case _\n        \"other\"")
	if err != nil {
		t.Fatal(err)
	}
	if echo != "not there" {
		t.Fatalf("echo %q", echo)
	}
}

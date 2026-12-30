package lang

import (
	"strings"
	"testing"
)

// TestAgentCommonErrorHints pins the five high-frequency agent mistakes (#589)
// so each diagnostic names what to write instead.
func TestAgentCommonErrorHints(t *testing.T) {
	cases := []struct {
		name     string
		source   string
		wantHint string
	}{
		{
			name:     "list plus list typed",
			source:   "let xs = [\"a\"]\nlet ys = xs + [\"b\"]\n",
			wantHint: "lists are joined with list.concat([a, b])",
		},
		{
			name:     "list plus list inferred",
			source:   "word f(xs)\n    xs + [\"b\"]\nprint(f([\"a\"]))\n",
			wantHint: "lists are joined with list.concat([a, b])",
		},
		{
			name:     "list.concat two args typed",
			source:   "let a = [\"x\"]\nlet b = [\"y\"]\nlet c = list.concat(a, b)\n",
			wantHint: "list.concat takes one list of lists",
		},
		{
			name:     "list.concat two args inferred",
			source:   "word f(a, b)\n    list.concat(a, b)\nprint(f([\"a\"], [\"b\"]))\n",
			wantHint: "list.concat takes one list of lists",
		},
		{
			name:     "list.concat flat list inferred",
			source:   "word f(a)\n    list.concat(a)\nprint(f([\"a\"]))\n",
			wantHint: "list.concat takes one list of lists",
		},
		{
			name:     "catch inside list comprehension",
			source:   "let m = {\"a\": 1}\nlet xs = [m[k] catch 0 for k in [\"a\"]]\n",
			wantHint: "bind the value on a line before, or use map.get(m, key, fallback)",
		},
		{
			name:     "keyword as let name",
			source:   "let then = 1\n",
			wantHint: "is a keyword; take another name",
		},
		{
			name:     "keyword as parameter name",
			source:   "word x(word: String) -> String\n    word\n",
			wantHint: "is a keyword; take another name",
		},
		{
			name:     "range outside loop in untyped word",
			source:   "word f()\n    range(0, 3)\n",
			wantHint: "range stands in for and in [… for …]",
		},
		{
			name:     "range outside loop at top level",
			source:   "let r = range(0, 3)\n",
			wantHint: "for n in range(0, 3) or [n for n in range(0, 3)]",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Compile("main.zhex", tc.source)
			if err == nil {
				t.Fatalf("expected error for %q, got nil", tc.source)
			}
			if !strings.Contains(err.Error(), tc.wantHint) {
				t.Fatalf("got error:\n%v\nwant hint containing %q", err, tc.wantHint)
			}
		})
	}
}

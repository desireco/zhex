package lang

import (
	"fmt"
	"strings"
	"testing"
)

// The checker's word on whether cases cover a type, and whether one can be
// reached, against trying every value (#531): all sequences of up to four
// cases over a pair of Bools.
func TestMatchCoverageAgainstEveryValue(t *testing.T) {
	parts := []string{"true", "false", "_"}
	takes := func(part string, value bool) bool { return part == "_" || part == fmt.Sprint(value) }
	var patterns [][2]string
	for _, a := range parts {
		for _, b := range parts {
			patterns = append(patterns, [2]string{a, b})
		}
	}
	values := [][2]bool{{true, true}, {true, false}, {false, true}, {false, false}}
	tried := 0
	var walk func(cases []int)
	walk = func(cases []int) {
		if len(cases) > 0 {
			tried++
			left := map[[2]bool]bool{}
			for _, value := range values {
				left[value] = true
			}
			reachable := true
			var body strings.Builder
			for _, n := range cases {
				taken := 0
				for value := range left {
					if takes(patterns[n][0], value[0]) && takes(patterns[n][1], value[1]) {
						delete(left, value)
						taken++
					}
				}
				reachable = reachable && taken > 0
				fmt.Fprintf(&body, "        case Pair.Both(%s, %s)\n            1\n", patterns[n][0], patterns[n][1])
			}
			_, err := Compile("cover.zhex", "type Pair = choice\n    Both(a: Bool, b: Bool)\nword f(p: Pair) -> Int\n    match p\n"+body.String())
			switch {
			case !reachable:
				if err == nil || !strings.Contains(err.Error(), "can never be reached") && !strings.Contains(err.Error(), "duplicate case") {
					t.Fatalf("a case that cannot be reached: %v\n%s", err, body.String())
				}
			case len(left) > 0:
				if err == nil || !strings.Contains(err.Error(), "no case matches Pair.Both(") {
					t.Fatalf("%d values are left: %v\n%s", len(left), err, body.String())
				}
			case err != nil:
				t.Fatalf("complete, and refused: %v\n%s", err, body.String())
			}
			if !reachable {
				return
			}
		}
		if len(cases) == 4 {
			return
		}
		for n := range patterns {
			walk(append(append([]int(nil), cases...), n))
		}
	}
	walk(nil)
	t.Logf("%d matches", tried)
}

func TestMatchCoverageOverFields(t *testing.T) {
	pair := "type M = choice\n    P(a: Option<Int>, b: Bool)\nword f(m: M) -> Int\n    match m\n"
	for _, c := range []struct{ body, want string }{
		{"        case M.P(Option.Some(x), true)\n            x\n        case M.P(_, false)\n            1\n        case M.P(Option.None, true)\n            2\n", ""},
		{"        case M.P(Option.Some(3), true)\n            3\n        case M.P(_, false)\n            1\n        case M.P(Option.None, true)\n            2\n", "no case matches M.P(Option.Some(_), true)"},
		{"        case M.P(_, true)\n            3\n        case M.P(_, false)\n            1\n        case M.P(Option.None, _)\n            2\n", "can never be reached"},
	} {
		_, err := Compile("cover.zhex", pair+c.body)
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("want %q, got %v", c.want, err)
		}
	}
}

func TestLawRefusesNestedPattern(t *testing.T) {
	p, err := Compile("law.zhex", "type S = choice\n    Sq(side: Int)\n    Em\nword target(o: Option<S>) -> Int\n    match o\n        case Option.Some(S.Sq(n))\n            n\n        case _\n            0\nword requires(o: Option<S>) -> Bool\n    true\nword expects(o: Option<S>, n: Int) -> Bool\n    true\n")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.ExportLeanLaw(Law{Word: "target", Requires: "requires", Expects: "expects"}); err == nil || !strings.Contains(err.Error(), "a pattern inside a pattern") {
		t.Fatalf("got %v", err)
	}
}

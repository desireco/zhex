package lang

import (
	"go/ast"
	goparser "go/parser"
	gotoken "go/token"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// costNotesFor compiles source and returns the notes' kinds and messages.
func costNotesFor(t *testing.T, source string) (*Program, string) {
	t.Helper()
	p, err := CompileModules("loops.zhex", source, nil)
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	FormatCostNotes(&out, p.CostNotes(), false)
	return p, out.String()
}

// loopHeaders is one program line per loop statement kind the parser makes.
var loopHeaders = map[string]string{
	"while":          "while more",
	"for":            "for i in range(0, 2)",
	"for-collection": "for x in xs",
	"for-lines":      "for line in file.stream(\"a.txt\")",
	"for-console":    "for line in console.lines()",
}

// TestCostCountsEveryLoopKind pins #424: every loop form counts toward loop
// depth and the in-loop notes.
func TestCostCountsEveryLoopKind(t *testing.T) {
	for _, kind := range loopKinds {
		header, ok := loopHeaders[kind]
		if !ok {
			t.Fatalf("loop kind %q has no program here", kind)
		}
		t.Run(kind, func(t *testing.T) {
			p, notes := costNotesFor(t, "let xs = [1, 2]\nvar more = false\n"+header+"\n    let part = list.slice(xs, 0, 1)\n    print(list.length(part))\n")
			if last := p.body[len(p.body)-1]; last.kind != kind {
				t.Fatalf("%q parsed as %q", header, last.kind)
			}
			if !strings.Contains(notes, "list.slice inside a loop") {
				t.Fatalf("no in-loop note: %q", notes)
			}
			nested := "let xs = [1, 2]\nvar more = false\n"
			for depth := range 3 {
				nested += strings.Repeat("    ", depth) + header + "\n"
			}
			nested += "            print(\"x\")\n"
			if _, notes := costNotesFor(t, nested); !strings.Contains(notes, "loop-depth 3") {
				t.Fatalf("no loop-depth note: %q", notes)
			}
		})
	}
}

func TestCostCountsCollectAndConditionLoops(t *testing.T) {
	const xs = "let xs = [1, 2]\n"
	for _, tc := range []struct{ name, source, want string }{
		{"collect", xs + "let out = collect\n    for x in xs\n        list.slice(xs, 0, 1)\n", "list.slice inside a loop"},
		{"comprehension", xs + "let out = [list.slice(xs, 0, 1) for x in xs]\n", "list.slice inside a loop"},
		{"comprehension-depth", xs + "let out = [list.length(xs) for a in xs for b in xs for c in xs]\n", "loop-depth 3"},
		{"while-condition", xs + "while list.contains(xs, 3)\n    pass\n", "list.contains inside a loop"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, notes := costNotesFor(t, tc.source); !strings.Contains(notes, tc.want) {
				t.Fatalf("want %q in %q", tc.want, notes)
			}
		})
	}
}

// TestEveryParsedStatementKindIsLoopOrNot reads the statement kinds out of
// parser.go: a new one fails here until it joins loopKinds or the list of
// kinds that do not repeat.
func TestEveryParsedStatementKindIsLoopOrNot(t *testing.T) {
	once := []string{"assign", "break", "continue", "defer", "expression", "flow", "if", "let", "let-pattern", "pass", "return", "var"}
	file, err := goparser.ParseFile(gotoken.NewFileSet(), "parser.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	literal := func(x ast.Expr) {
		if lit, ok := x.(*ast.BasicLit); ok && lit.Kind == gotoken.STRING {
			kind, err := strconv.Unquote(lit.Value)
			if err != nil {
				t.Fatal(err)
			}
			found = append(found, kind)
		}
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			// s.kind = "..."
			if sel, ok := n.Lhs[0].(*ast.SelectorExpr); ok && sel.Sel.Name == "kind" {
				if x, ok := sel.X.(*ast.Ident); ok && x.Name == "s" {
					literal(n.Rhs[0])
				}
			}
		case *ast.CompositeLit:
			// statement{kind: "..."}
			if name, ok := n.Type.(*ast.Ident); ok && name.Name == "statement" {
				for _, element := range n.Elts {
					if pair, ok := element.(*ast.KeyValueExpr); ok {
						if key, ok := pair.Key.(*ast.Ident); ok && key.Name == "kind" {
							literal(pair.Value)
						}
					}
				}
			}
		}
		return true
	})
	for _, kind := range found {
		if !slices.Contains(loopKinds, kind) && !slices.Contains(once, kind) {
			t.Errorf("parser.go makes statement kind %q: add it to loopKinds if it repeats its body", kind)
		}
	}
	for _, kind := range loopKinds {
		if !slices.Contains(found, kind) {
			t.Errorf("loopKinds names %q, which parser.go does not make", kind)
		}
	}
}

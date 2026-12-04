package lang

import (
	"os"
	"strings"
	"testing"
)

func TestExportLeanLawFromCheckedImport(t *testing.T) {
	const lawSource = `use math

word allows(n: Int) -> Bool
    n != -170141183460469231731687303715884105728

word expects(n: Int, result: Int) -> Bool
    if n < 0
        result >= 0 and result == 0 - n
    else
        result == n
`
	const path = "../../examples/modules/math.zhex"
	math, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	law := Law{Word: "math.abs", Requires: "allows", Expects: "expects"}
	export := func(source string) string {
		t.Helper()
		p, err := CompileModules("absolute-law.zhex", lawSource, func(name string) (ModuleSource, bool) {
			return ModuleSource{Path: path, Source: source}, name == "math"
		})
		if err != nil {
			t.Fatal(err)
		}
		out, err := p.ExportLeanLaw(law)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	first := export(string(math))
	if second := export(string(math)); second != first {
		t.Fatal("export is not deterministic")
	}
	if strings.Contains(first, "math.gcd") || strings.Contains(first, "math.lcm") {
		t.Fatalf("unrelated definitions were exported:\n%s", first)
	}
	for _, part := range []string{"def «word:math.abs»", "Laws.sub", "Laws.inRange input0", "«word:math.abs» 0 input0 = .ok result", "«word:expects» 0 input0 result = .ok true"} {
		if !strings.Contains(first, part) {
			t.Errorf("missing %q in export:\n%s", part, first)
		}
	}
	changed := export(strings.Replace(string(math), "else\n        n", "else\n        0", 1))
	if changed == first {
		t.Fatal("change to imported implementation did not change the export")
	}
}

func TestExportLeanLawRejectsUnsupportedDependencies(t *testing.T) {
	const entry = `use dependency

word requires(n: Int) -> Bool
    true

word expects(n: Int, result: Int) -> Bool
    n == result
`
	for _, tc := range []struct{ name, dependency, want string }{
		{"host call", "word target(n: Int) -> Int\n    console.args-count()\n", "call to console.args-count"},
		{"recursive call", "word target(n: Int) -> Int\n    target(n)\n", "recursive call to target"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := CompileModules("law.zhex", entry, func(name string) (ModuleSource, bool) {
				return ModuleSource{Path: "dependency.zhex", Source: tc.dependency}, name == "dependency"
			})
			if err != nil {
				t.Fatal(err)
			}
			out, err := p.ExportLeanLaw(Law{Word: "dependency.target", Requires: "requires", Expects: "expects"})
			if out != "" || err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "dependency.zhex:2:") {
				t.Fatalf("export = %q, error = %v", out, err)
			}
		})
	}
}

func TestExportLeanLawPassesActiveDepthToDirectCalls(t *testing.T) {
	const source = `word identity(n: Int) -> Int
    n

word wrap(n: Int) -> Int
    let result = identity(n)
    result

word requires(n: Int) -> Bool
    true

word expects(n: Int, result: Int) -> Bool
    n == result
`
	p, err := Compile("depth-law.zhex", source)
	if err != nil {
		t.Fatal(err)
	}
	model, err := p.ExportLeanLaw(Law{Word: "wrap", Requires: "requires", Expects: "expects"})
	if err != nil {
		t.Fatal(err)
	}
	callee := strings.Index(model, "def «word:identity»")
	caller := strings.Index(model, "def «word:wrap»")
	if callee < 0 || caller <= callee || !strings.Contains(model[caller:], "«word:identity» _activeDepth ") {
		t.Fatalf("wrapper must pass its current depth to the exported callee:\n%s", model)
	}
}

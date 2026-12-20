package lang

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

func TestAliasIsTransparentForAnnotationsAndWords(t *testing.T) {
	source := "type Names = List<String>\ntype Count = Int\nword size(names: Names) -> Count\n    list.length(names)\nlet names: Names = [\"Ada\"]\nprint(size(names))\n"
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "1\n" {
		t.Fatal(out.String())
	}
}
func TestAliasForwardReferencesAndCycles(t *testing.T) {
	source := "type Names = Later\ntype Later = List<String>\nlet names: Names = []\nprint(list.length(names))\n"
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"type A = B\ntype B = A\n", "type A = List<A>\n", "type Count = Int\nlet n = Count(2)\n", "type A<T> = List<T>\n"} {
		if _, err := Compile("test.zhex", bad); err == nil {
			t.Errorf("accepted invalid alias:\n%s", bad)
		}
	}
}
func TestAliasCannotHideResultObligation(t *testing.T) {
	source := "type Pending = Result<Int, ParseError>\nword discard(p: Pending) -> Unit\n    print(1)\ndiscard(text.to-int(\"bad\"))\n"
	if _, err := Compile("test.zhex", source); err == nil {
		t.Fatal("alias hid Result parameter")
	}
}
func TestAliasModulePrivacyAndImports(t *testing.T) {
	resolve := func(name string) (ModuleSource, bool) {
		if name == "model" {
			return ModuleSource{Path: "model.zhex", Source: "type Names = List<String>\nword size(names: Names) -> Int\n    list.length(names)\n"}, true
		}
		return ModuleSource{}, false
	}
	source := "use model\nlet names: model.Names = [\"Ada\"]\nprint(model.size(names))\n"
	var out bytes.Buffer
	if err := RunWithModules("main.zhex", source, strings.NewReader(""), &out, nil, nil, resolve); err != nil {
		t.Fatal(err)
	}
	if out.String() != "1\n" {
		t.Fatal(out.String())
	}
	for _, body := range []string{"type _Hidden = record\n    n: Int\ntype Public = _Hidden\n", "type _Names = List<String>\nword leak(names: _Names) -> Int\n    list.length(names)\n"} {
		res := func(name string) (ModuleSource, bool) {
			return ModuleSource{Path: "model.zhex", Source: body}, name == "model"
		}
		if _, err := CompileModules("main.zhex", "use model\n", res); err == nil {
			t.Errorf("accepted private alias leak:\n%s", body)
		}
	}
}

func TestPrivateAliasCannotLeakThroughPublicChoice(t *testing.T) {
	resolve := func(name string) (ModuleSource, bool) {
		return ModuleSource{Path: "model.zhex", Source: "type _Names = List<String>\ntype Public = choice\n    Value(names: _Names)\n"}, name == "model"
	}
	if _, err := CompileModules("main.zhex", "use model\n", resolve); err == nil {
		t.Fatal("public choice leaked a private alias")
	}
}
func TestAliasResultFamilyMustBeKnown(t *testing.T) {
	if _, err := Compile("test.zhex", "type Bad = Result<Int, Bogus>\n"); err == nil {
		t.Fatal("accepted unknown Result family through alias")
	}
}

func TestForwardPublicAliasCannotErasePrivateAlias(t *testing.T) {
	body := "type Public = Later\ntype Later = _Hidden\ntype _Hidden = Int\n"
	resolve := func(name string) (ModuleSource, bool) {
		return ModuleSource{Path: "model.zhex", Source: body}, name == "model"
	}
	if _, err := CompileModules("main.zhex", "use model\n", resolve); err == nil {
		t.Fatal("forward public alias erased private alias name")
	}
}

func TestAliasResultReturnAndREPL(t *testing.T) {
	source := "type Parsed = Result<Int, ParseError>\nword parse(raw: String) -> Parsed\n    ok(text.to-int(raw) try)\nprint(parse(\"7\") try)\n"
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "7\n" {
		t.Fatal(out.String())
	}
	s := NewSession(strings.NewReader(""), &out, nil, nil)
	if _, err := s.Enter("type Names = List<String>\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Enter("let names: Names = [\"Ada\"]\n"); err != nil {
		t.Fatal(err)
	}
	if echo, err := s.Enter("list.length(names)\n"); err != nil || echo != "1" {
		t.Fatalf("echo %q error %v", echo, err)
	}
}
func TestAliasDepthLimit(t *testing.T) {
	var source strings.Builder
	for i := 0; i < 258; i++ {
		fmt.Fprintf(&source, "type A%d = A%d\n", i, i+1)
	}
	source.WriteString("type A258 = Int\n")
	if _, err := Compile("test.zhex", source.String()); err == nil {
		t.Fatal("accepted excessive alias chain")
	} else if d, ok := err.(*diagnostic); !ok || d.code != CodeNestingLimit {
		t.Fatalf("wanted nesting-limit, got %v", err)
	}
}

func TestAliasExpandedTypeDepthIsBounded(t *testing.T) {
	var source strings.Builder
	for i := 0; i < 130; i++ {
		fmt.Fprintf(&source, "type A%d = List<List<A%d>>\n", i, i+1)
	}
	source.WriteString("type A130 = Int\n")
	if _, err := Compile("test.zhex", source.String()); err == nil {
		t.Fatal("accepted alias expansion deeper than type nesting limit")
	}
}

func TestImportedAliasExpansionRespectsNestingLimit(t *testing.T) {
	inner := strings.Repeat("List<", 130) + "Int" + strings.Repeat(">", 130)
	resolve := func(name string) (ModuleSource, bool) {
		return ModuleSource{Path: "model.zhex", Source: "type Base = " + inner + "\ntype Public = Base\n"}, name == "model"
	}
	outer := strings.Repeat("List<", 130) + "model.Public" + strings.Repeat(">", 130)
	_, err := CompileModules("main.zhex", "use model\ntype TooDeep = "+outer+"\n", resolve)
	if err == nil {
		t.Fatal("accepted excessive nesting through imported alias")
	}
}

func TestAliasKeywordIsRejected(t *testing.T) {
	// The keyword is spelled by concatenation so a mechanical spelling
	// sweep cannot rewrite the rejection's own source.
	_, err := Compile("test.zhex", "type Names = ali"+"as List<String>\n")
	if err == nil || !strings.Contains(err.Error(), "not part of type declarations") {
		t.Fatalf("expected alias-keyword rejection, got %v", err)
	}
}

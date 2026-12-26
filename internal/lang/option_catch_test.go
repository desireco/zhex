package lang

import (
	"os"
	"strings"
	"testing"
)

// catch on an Option (#520). The program with every case is
// internal/wasm/testdata/option-catch.zhex, which the native and WebAssembly
// targets run too.
func TestOptionCatch(t *testing.T) {
	source, err := os.ReadFile("../wasm/testdata/option-catch.zhex")
	if err != nil {
		t.Fatal(err)
	}
	want := "2\n9\n2\nasked 2\n2\n37\n-1\n36\n0\n36\nno Eve\n-1\nAda 36\n36\nstop\n30\nnobody\nAda\n6\n5\n3\n2\nfalse stays\nspare\n-1|4\n40negative\n7\n2\n1\nnothing kept\n"
	got, err := runTextBlock(t, string(source))
	if err != nil || got != want {
		t.Fatalf("error %v, output %q", err, got)
	}
	if formatted, err := FormatSource(string(source)); err != nil || formatted != string(source) {
		t.Fatalf("error %v, formatted %q", err, formatted)
	}
}

// A word without types is read from its catch, and from its calls.
func TestOptionCatchInferred(t *testing.T) {
	got, err := runTextBlock(t, "word or-zero(n)\n    n catch 0\nword age(ages: Map<String, Int>)\n    ages[\"Ada\"] catch 0\nprint(or-zero(Option.Some(3)))\nprint(age({\"Bob\": 1}))\ndefer print(env.get(\"ZHEX_520\") catch \"bye\")\n")
	if err != nil || got != "3\n0\nbye\n" {
		t.Fatalf("error %v, output %q", err, got)
	}
}

func TestOptionCatchRefused(t *testing.T) {
	for _, c := range []struct{ name, src, at, message, hint string }{
		{"another type", "print(env.get(\"A\") catch 5)\n", "1:20", "catch fallback must have type String, found Int", ""},
		{"a name for the error", "let v = env.get(\"A\") catch problem\n    \"x\"\nprint(v)\n", "1:22", "an Option has no error to name, only nothing", "write catch (problem)"},
		{"try", "word f() -> Result<String, Error>\n    ok(env.get(\"A\") try)\n", "2:21", "try requires a Result, found Option<String>", "give a fallback with catch"},
		{"try, inferred", "word f()\n    env.get(\"A\") try\n", "2:18", "try requires a Result, found Option<String>", "give a fallback with catch"},
		{"neither", "print(5 catch 1)\n", "1:9", "catch requires a Result or an Option, found Int", ""},
		{"in a const", "const a = Option.Some(1) catch 2\n", "1:26", "", ""},
		{"no value", "let v = env.get(\"A\") catch\n    print(\"x\")\nprint(v)\n", "1:22", "catch fallback must have type String, found Unit", ""},
	} {
		_, err := runTextBlock(t, c.src)
		if err == nil {
			t.Errorf("%s: accepted", c.name)
			continue
		}
		if said := err.Error(); !strings.Contains(said, "text-block.zhex:"+c.at+": ") || !strings.Contains(said, c.message) || !strings.Contains(said, c.hint) {
			t.Errorf("%s: want %s %q, hint %q, got:\n%s", c.name, c.at, c.message, c.hint, said)
		}
	}
}

func TestInspectOptionCatch(t *testing.T) {
	info, err := Inspect("main.zhex", "let ages = {\"Ada\": 36}\nlet age = ages[\"Ada\"] catch 0\nprint(age)\n", nil)
	if err != nil {
		t.Fatal(err)
	}
	if hover, ok := info.HoverAt(3, 7); !ok || !strings.Contains(hover.Contents, "age: Int") {
		t.Fatalf("hover %+v", hover)
	}
}

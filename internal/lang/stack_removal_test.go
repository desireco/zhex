package lang

import (
	"bytes"
	"strings"
	"testing"
)

// The #316 removal: Stack<T> is gone — the type, the eight stack words,
// the stack-range diagnostic, and the reserved stack module name. The
// names now fail the ordinary unknown checks, and a module may claim the
// stack prefix like any other non-reserved name.

func TestStackTypeIsRemoved(t *testing.T) {
	err := Run("bad.zhex", "let s: Stack<Int> = [1]\nprint(s)\n", strings.NewReader(""), &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), `unknown type "Stack<Int>"`) {
		t.Fatalf("wanted unknown-type diagnostic, got %v", err)
	}
	if d, ok := err.(*diagnostic); !ok || d.code != CodeUnknownType {
		t.Fatalf("wanted code unknown-type, got %v", err)
	}
}

func TestStackWordsAreRemoved(t *testing.T) {
	for _, source := range []string{
		"let s = [1]\nstack.push(s, 3)\nprint(1)\n",
		"let xs = [1, 2]\nprint(stack.pop(xs))\n",
		"let xs = [1, 2]\nprint(stack.peek(xs))\n",
		"let xs = [1, 2]\nprint(stack.length(xs))\n",
		"let xs = [1, 2]\nstack.dup(xs)\nprint(1)\n",
		"let xs = [1, 2]\nstack.swap(xs)\nprint(1)\n",
		"let xs = [1, 2]\nstack.drop(xs)\nprint(1)\n",
	} {
		err := Run("bad.zhex", source, strings.NewReader(""), &strings.Builder{})
		if err == nil || !strings.Contains(err.Error(), `unknown word "stack.`) {
			t.Fatalf("%s: wanted unknown-word diagnostic, got %v", source, err)
		}
		if d, ok := err.(*diagnostic); !ok || d.code != CodeUnknownWord {
			t.Fatalf("%s: wanted code unknown-word, got %v", source, err)
		}
	}
	err := Run("bad.zhex", "let s: Set<Int> = set.new()\nstack.new()\nprint(1)\n", strings.NewReader(""), &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), `unknown word "stack.new"`) {
		t.Fatalf("wanted unknown-word diagnostic for stack.new, got %v", err)
	}
}

func TestWithStackNamespaceIsGone(t *testing.T) {
	err := Run("bad.zhex", "let xs = [1, 2]\nlet top = flow xs\nwith stack\n    push 7\nprint(top)\n", strings.NewReader(""), &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), `with step "push" resolves neither as "stack.push" nor as a word in scope`) {
		t.Fatalf("wanted with-step diagnostic, got %v", err)
	}
	if d, ok := err.(*diagnostic); !ok || d.code != CodeWithStep {
		t.Fatalf("wanted code with-step, got %v", err)
	}
}

func TestStackModuleNameIsFree(t *testing.T) {
	p, err := CompileModules("main.zhex", "use stack\nprint(stack.bump(4))\n", mapResolver(map[string]string{
		"main.zhex":  "use stack\nprint(stack.bump(4))\n",
		"stack.zhex": "word bump(n: Int) -> Int\n    n + 1\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := p.Run(strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "5\n" {
		t.Fatal(out.String())
	}
}
